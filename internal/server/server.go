// Package server owns the workspace, SQLite writes and agent lifetimes.
package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"sync"
	"time"

	"moshpit/internal/harness"
	"moshpit/internal/session"
)

type Storage interface {
	Load(context.Context) (session.State, error)
	Save(context.Context, *session.State, int) error
}

// Only the Serve loop mutates state. Network I/O, worktrees, model discovery
// and agents run independently and submit work to that loop.
type server struct {
	socket       string
	state        session.State
	store        Storage
	runner       harness.Runner
	installed    [session.AgentCount]bool
	updates      harnessUpdates
	clients      map[*peer]bool
	runs         map[int]*run
	loops        map[int]*loop
	predictions  map[int]*run // A finished turn can still have a CLI returning a suggestion.
	titles       map[int]titleJob
	nextRequest  int
	ctx          context.Context
	stop         context.CancelFunc
	jobs         chan func()
	workers      sync.WaitGroup
	checkpoint   *time.Timer
	retryResults <-chan time.Time
	dirty        bool
}

type peer struct {
	net.Conn
	out          chan []byte
	attached     bool
	watchUpdates bool
	cwd          string
	pending      *session.Chat // blank composer, private to this connection
}

func (s *server) refreshHarnesses() {
	for i := range session.Agents {
		// A package manager can briefly remove a link while replacing it.
		if s.updates.slots[i].installing != nil {
			continue
		}
		s.installed[i] = harness.Installed(i)
	}
}

func Serve(ctx context.Context, listener net.Listener, db Storage, runner harness.Runner) error {
	state, err := db.Load(ctx)
	if err != nil {
		listener.Close()
		return fmt.Errorf("load sessions: %w", err)
	}
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	s := &server{socket: listener.Addr().String(), state: state, store: db, runner: runner, ctx: ctx, stop: stop,
		clients: make(map[*peer]bool), runs: make(map[int]*run), predictions: make(map[int]*run),
		titles: make(map[int]titleJob), loops: make(map[int]*loop), jobs: make(chan func()),
		checkpoint: time.NewTimer(time.Second)}
	s.checkpoint.Stop()
	// Older workspaces kept gaps when a pin was removed.
	if s.compactPins() {
		s.scheduleSave()
	}
	s.refreshHarnesses()
	var acceptErr error
	s.workers.Go(func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				s.post(func() { acceptErr = err; s.stop() })
				return
			}
			if !s.post(func() { s.connect(conn) }) {
				conn.Close()
				return
			}
		}
	})
	s.resumeQueues()
	s.resumeDeliveries()
	if s.hasAutomaticUpdates() {
		s.checkUpdates(false)
	}
	for ctx.Err() == nil {
		select {
		case job := <-s.jobs:
			job()
		case <-s.checkpoint.C:
			s.flush()
		case <-s.retryResults:
			s.retryResults = nil
			s.resumeQueues()
			s.resumeDeliveries()
		case <-ctx.Done():
		}
	}
	s.checkpoint.Stop()
	for i := range s.state.Chats {
		c := &s.state.Chats[i]
		s.stopLoop(c)
		// Explicit shutdown cancels outstanding work, including idle waits.
		// Crash recovery, in contrast, uses the last committed receipts.
		for j := range c.Receipts {
			c.Receipts[j].PendingDelivery = false
			if c.Receipts[j].Status == "queued" {
				c.Receipts[j].Status = "cancelled"
			}
		}
		c.Mailbox = nil
		if c.Status == "waiting" {
			c.Status = "cancelled"
		}
		if c.Status == "working" {
			if r := s.runs[c.RunID]; r != nil {
				s.resolveSteer(c, r, errStale)
			}
			c.Status, c.Approval, c.Question = "cancelled", nil, nil
			c.RunStartedAt = time.Time{}
			c.RunStep = ""
			c.Append(session.Message{Role: "notice", Text: "Run cancelled."})
			c.FinishReceipt("cancelled")
		}
	}
	// Commit before releasing the singleton lock, so a new server never
	// restores a stale snapshot from the previous process.
	saveErr := s.save(0)
	listener.Close()
	s.broadcast(session.Event{Kind: session.Stopped})
	for p := range s.clients {
		close(p.out)
	}
	s.workers.Wait()
	return errors.Join(acceptErr, saveErr)
}

// QuitAll clears queues, loops and pending deliveries. An update must let
// these finish first, including work waiting for a harness install.
func (s *server) idleForRestart() bool {
	if len(s.runs) != 0 || len(s.loops) != 0 || s.retryResults != nil {
		return false
	}
	for i, slot := range s.updates.slots {
		if slot.users != 0 || slot.installing != nil || s.updates.rows[i].Status == session.WaitingForIdle {
			return false
		}
	}
	for i := range s.state.Chats {
		c := &s.state.Chats[i]
		if c.Mailbox != nil || c.Status == "waiting" {
			return false
		}
	}
	return true
}

func (s *server) post(job func()) bool {
	select {
	case s.jobs <- job:
		return true
	case <-s.ctx.Done():
		return false
	}
}

func (s *server) connect(conn net.Conn) {
	p := &peer{Conn: conn, out: make(chan []byte, 128)}
	s.clients[p] = true
	s.workers.Go(func() {
		defer conn.Close()
		for data := range p.out {
			conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
			if _, err := conn.Write(data); err != nil {
				return
			}
		}
	})
	s.workers.Go(func() {
		defer s.post(func() {
			s.disconnect(p)
			if s.dirty {
				s.flush()
			}
		})
		dec := json.NewDecoder(conn)
		var lastAttachments *session.Attachments
		for first := true; ; first = false {
			var cmd session.Command
			if dec.Decode(&cmd) != nil {
				return
			}
			if d := cmd.Draft; d != nil {
				if d.ReuseAttachments {
					d.Attachments, d.ReuseAttachments = lastAttachments, false
				}
				lastAttachments = d.Attachments
			}
			if cmd.Kind == session.Prompt || cmd.Kind == session.StartLoop || cmd.Kind == session.Steer {
				lastAttachments = nil
			}
			if first && cmd.Kind == session.MCP {
				s.serveMCP(conn, dec.Buffered(), cmd.Text)
				return
			}
			if !s.post(func() {
				if s.clients[p] {
					if err := s.handle(p, cmd); err != nil {
						s.fail(p, cmd, err)
					}
				}
			}) {
				return
			}
		}
	})
}

func (s *server) disconnect(p *peer) {
	if s.clients[p] {
		delete(s.clients, p)
		p.Close()
		close(p.out)
	}
}

// Serialize while the loop owns the snapshot. A stalled terminal must not
// block an agent or another terminal; it can reconnect for a fresh snapshot.
func (s *server) send(to *peer, event session.Event) {
	if len(s.clients) == 0 {
		return
	}
	data, err := json.Marshal(event)
	if err != nil {
		panic(err) // session.Event contains only JSON primitives and structs.
	}
	data = append(data, '\n')
	for p := range s.clients {
		if p != to && (to != nil || !p.attached) {
			continue
		}
		select {
		case p.out <- data:
		default:
			s.disconnect(p)
		}
	}
}

func (s *server) broadcast(event session.Event) { s.send(nil, event) }

func (s *server) fail(p *peer, cmd session.Command, err error) {
	cmd.Images, cmd.Answers = nil, nil
	s.send(p, session.Event{Kind: session.Failure, Failed: &cmd, Notice: err.Error()})
}

func (s *server) changed(c *session.Chat, notice string, messages ...session.Message) {
	patch := *c
	patch.Messages = messages
	patch.UsageReports = nil // Only attach and explicit requests carry reports.
	patch.Draft, patch.Cursor, patch.Scroll, patch.Attachments = "", 0, 0, nil
	s.broadcast(session.Event{Kind: session.Changed, Chat: &patch, Notice: notice})
}

func (s *server) save(deleted int) error {
	if err := s.store.Save(context.Background(), &s.state, deleted); err != nil {
		return fmt.Errorf("SQLite save failed: %w", err)
	}
	s.dirty = false
	s.checkpoint.Stop()
	return nil
}

func (s *server) scheduleSave() {
	if !s.dirty {
		s.dirty = true
		s.checkpoint.Reset(500 * time.Millisecond)
	}
}

func (s *server) flush() {
	if err := s.save(0); err != nil {
		s.dirty = false
		s.broadcast(session.Event{Kind: session.Failure, Notice: err.Error()})
	}
}

func (s *server) chat(id int) *session.Chat {
	for i := range s.state.Chats {
		if s.state.Chats[i].ID == id {
			return &s.state.Chats[i]
		}
	}
	return nil
}

var errStale = errors.New("this run is no longer active")
