package server

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"pit/internal/harness"
	"pit/internal/session"
)

type run struct {
	cancel     context.CancelFunc
	reply      chan bool
	tools      []activeTool
	needsTitle bool
	provider   string
}

type activeTool struct{ id, step string }

// Parallel tools may finish out of order, including with no output at all.
func (r *run) step(e harness.Event, msg session.Message) string {
	switch e.Kind {
	case "tool":
		step := session.Summary(e.Step)
		if step == "" {
			step = msg.Step()
		}
		if e.ToolID != "" {
			r.tools = append(r.tools, activeTool{e.ToolID, step})
		}
		return step
	case "result":
		r.tools = slices.DeleteFunc(r.tools, func(t activeTool) bool { return t.id == e.ToolID })
		if n := len(r.tools); n > 0 {
			return r.tools[n-1].step
		}
	}
	return msg.Step()
}

func (s *server) prompt(p *peer, c *session.Chat, cmd session.Command) error {
	text := strings.TrimSpace(cmd.Text)
	if text == "" {
		return errors.New("empty prompt")
	}
	if c.Status == "working" {
		return errors.New("this agent is already working")
	}
	if cmd.RunID != c.RunID || cmd.Agent != c.Agent || cmd.Model != c.Model {
		return errors.New("chat changed; review it before sending")
	}
	prev := *c
	if len(c.Messages) == 0 {
		c.Title = session.PromptTitle(text)
	}
	s.state.LastRunID++
	c.RunID, c.Status, c.Unread = s.state.LastRunID, "working", false
	c.RunStartedAt = time.Now().UTC()
	c.Draft, c.Cursor, c.Scroll = "", 0, session.Latest
	prompt := session.Message{Role: "user", Text: text}
	c.Append(prompt)
	selected := s.state.SelectedID
	if c == p.pending {
		s.state.Chats = append(s.state.Chats, *c)
		s.state.SelectedID = c.ID
	}
	if err := s.save(0); err != nil {
		if c == p.pending {
			s.state.Chats = s.state.Chats[:len(s.state.Chats)-1]
			s.state.SelectedID = selected
		}
		*c = prev
		return err
	}
	if c == p.pending {
		// The first prompt can arrive without a preceding draft. Its
		// one-message transcript is also the entire delta for its author.
		p.pending = nil
		s.notifyOthers(p, session.Event{Kind: session.Created, Chat: c})
		s.send(p, session.Event{Kind: session.Changed, Chat: c})
	} else {
		s.changed(c, "", prompt)
	}
	id, runID := c.ID, c.RunID
	ctx, cancel := context.WithCancel(s.ctx)
	r := &run{cancel: cancel, reply: make(chan bool, 1), needsTitle: len(prev.Messages) == 0}
	s.runs[runID] = r
	req := harness.Request{
		Agent: c.Agent, Prompt: text, Model: c.Model, Thinking: c.Thinking,
		Directory: c.ProjectPath, SessionID: c.SessionID,
	}
	if filepath.IsAbs(c.Worktree) {
		req.Directory = c.Worktree
	}
	s.workers.Go(func() {
		defer cancel()
		events := make(chan harness.Event, 128)
		var result error
		s.workers.Go(func() {
			defer close(events)
			emit := func(event harness.Event) {
				select {
				case events <- event:
				case <-ctx.Done():
				}
			}
			req.Approve = func(detail string) bool {
				emit(harness.Event{Kind: "approval", Text: detail})
				select {
				case yes := <-r.reply:
					return yes
				case <-ctx.Done():
					return false
				}
			}
			result = s.runner.Run(ctx, req, emit)
			if ctx.Err() != nil {
				result = ctx.Err()
			}
		})
		for first := range events {
			batch := collect(first, events)
			if !s.post(func() {
				if s.runs[runID] == r {
					s.apply(s.chat(id), batch)
				}
			}) {
				return
			}
		}
		s.post(func() {
			if s.runs[runID] != r {
				return
			}
			delete(s.runs, runID)
			s.finish(s.chat(id), result)
		})
	})
	return nil
}

// Limit redraws and IPC to frame-sized batches, even under token bursts.
func collect(first harness.Event, events <-chan harness.Event) []harness.Event {
	batch := []harness.Event{first}
	timer := time.NewTimer(12 * time.Millisecond)
	defer timer.Stop()
	for len(batch) < 128 {
		select {
		case e, ok := <-events:
			if !ok {
				return batch
			}
			batch = append(batch, e)
		case <-timer.C:
			return batch
		}
	}
	return batch
}

func (s *server) apply(c *session.Chat, events []harness.Event) {
	var delta session.Chat
	persist := false
	r := s.runs[c.RunID]
	for _, e := range events {
		switch e.Kind {
		case "provider":
			r.provider = e.Text
		case "session":
			if c.SessionID != e.SessionID {
				c.SessionID = e.SessionID
				persist = true
			}
		case "approval":
			s.nextApproval++
			c.Approval = &session.Approval{ID: s.nextApproval, Text: e.Text}
			c.Unread = true
		case "text", "thinking", "tool", "result":
			role := e.Kind
			if role == "text" {
				role = "agent"
			}
			msg := session.Message{Role: role, Text: e.Text}
			c.RunStep = r.step(e, msg)
			delta.Append(msg)
		}
	}
	c.Append(delta.Messages...)
	if persist {
		s.flush()
	} else if len(delta.Messages) > 0 || c.Approval != nil {
		s.scheduleSave()
	}
	s.changed(c, "", delta.Messages...)
	if r.needsTitle && len(c.Messages) > 1 && (c.Agent != session.Pi || r.provider != "") {
		r.needsTitle = false
		s.startTitle(c, r.provider)
	}
}

func (s *server) finish(c *session.Chat, err error) {
	name := session.Agents[c.Agent].Name
	c.Status, c.Approval, c.Unread = "done", nil, true
	c.RunStartedAt = time.Time{}
	c.RunStep = ""
	notice := "✓ " + name + " finished"
	var delta []session.Message
	if err != nil {
		text := name + " error: " + err.Error()
		c.Status, notice = "error", name+" failed · see transcript"
		if errors.Is(err, context.Canceled) {
			c.Status, notice, text = "cancelled", name+" run cancelled", "Run cancelled."
		}
		delta = []session.Message{{Role: "notice", Text: text}}
		c.Append(delta...)
	}
	s.changed(c, notice, delta...)
	s.flush()
}
