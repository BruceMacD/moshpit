package server

import (
	"context"
	"crypto/rand"
	"errors"
	"slices"
	"strings"
	"time"
	"unicode"

	"moshpit/internal/harness"
	"moshpit/internal/session"
)

type run struct {
	ctx        context.Context
	chatID     int
	token      string
	changed    chan struct{}
	cancel     context.CancelFunc
	reply      chan bool
	question   *pendingQuestion
	input      chan harness.Input
	steering   *pendingSteer
	tools      []activeTool
	usage      turnUsage
	needsTitle bool
	cancelled  bool // Set on the state loop, including a cancel racing the final event.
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
	if cmd.RunID != c.RunID || cmd.Agent != c.Agent || cmd.Model != c.Model {
		return errors.New("chat changed; review it before sending")
	}
	// Preserve indentation and trailing newlines from expanded attachments.
	if cmd.Draft == nil {
		cmd.Text = strings.TrimSpace(cmd.Text)
	}
	if cmd.Kind == session.StartLoop {
		return s.startLoop(p, c, cmd)
	}
	if cmd.Kind == session.Steer {
		return s.steer(c, p, cmd, nil)
	}
	if c.Status == "working" || c.Mailbox != nil {
		_, err := s.enqueue(c, cmd.Text, cmd.Images, 0)
		return err
	}
	return s.startPrompt(p, c, cmd.Text, 0, c == p.pending, cmd.Images...)
}

// Only a terminal submission consumes a draft or changes the saved selection.
func (s *server) startPrompt(p *peer, c *session.Chat, text string, sender int, fresh bool, images ...session.Image) error {
	return s.startTurn(p, c, session.QueuedPrompt{Text: text, SenderID: sender, Images: images}, fresh)
}

func (s *server) startTurn(p *peer, c *session.Chat, input session.QueuedPrompt, fresh bool) error {
	text, sender := input.Text, input.SenderID
	if strings.TrimSpace(text) == "" {
		return errors.New("empty prompt")
	}
	if c.Status == "working" {
		return errors.New("this agent is already working")
	}
	prev := *c
	if len(c.Messages) == 0 {
		c.Title = session.PromptTitle(text)
	}
	queued := input.RunID != 0
	if queued {
		// Dequeue, receipt and transcript commit together before the CLI starts.
		c.Mailbox = session.NewMailbox(slices.Clone(c.Mailbox.Items[1:]))
	} else {
		if c.Mailbox != nil {
			return errors.New("chat has pending messages")
		}
		s.state.LastRunID++
		input.RunID = s.state.LastRunID
	}
	c.RunID, c.Status, c.Unread = input.RunID, "working", false
	// Automatic turns while waiting continue the same task. A new prompt
	// from a terminal or another chat starts a new one.
	if prev.Status != "waiting" || p != nil || sender != 0 || queued {
		c.ContinuationOf = 0
	} else if c.ContinuationOf == 0 {
		c.ContinuationOf = prev.RunID
	}
	startingLoop := c.Loop != nil && c.Loop.ID == 0
	if startingLoop {
		c.Loop.ID = c.RunID
	}
	c.RunApprovalMode = c.ApprovalMode
	usage := beginUsage(c)
	c.Suggestion = ""
	c.RunStartedAt = time.Now().UTC()
	c.LastUsedAt = c.RunStartedAt
	if p != nil {
		c.Draft, c.Cursor, c.Scroll, c.Attachments = "", 0, session.Latest, nil
	} else if sender != 0 {
		if queued {
			c.Receipts = slices.Clone(c.Receipts)
			r := queuedReceipt(c, c.RunID)
			if r == nil {
				*c = prev
				return errors.New("missing queued receipt")
			}
			r.Status, r.Start = "working", len(c.Messages)
		} else {
			c.Receipts = append(c.Receipts, session.Receipt{
				RunID: c.RunID, SenderID: sender, Start: len(c.Messages), Status: "working",
				PendingDelivery: fresh && c.ParentID == sender,
			})
		}
		text = peerPrompt(sender, text)
	}
	prompt := session.Message{Role: "user", Text: text}
	c.Append(prompt)
	selected := s.state.SelectedID
	if fresh {
		s.state.Chats = append(s.state.Chats, *c)
		if p != nil {
			s.state.SelectedID = c.ID
		}
	}
	if err := s.save(0); err != nil {
		if fresh {
			s.state.Chats = s.state.Chats[:len(s.state.Chats)-1]
			s.state.SelectedID = selected
		}
		*c = prev
		return err
	}
	s.cancelPrediction(c.ID)
	if fresh {
		// The first prompt can arrive without a preceding draft. Its
		// one-message transcript is also the entire delta for its author.
		s.notifyOthers(p, session.Event{Kind: session.Created, Chat: c})
		if p != nil {
			p.pending = nil
			s.send(p, session.Event{Kind: session.Changed, Chat: c})
		}
	} else {
		s.changed(c, "", prompt)
	}
	id, runID := c.ID, c.RunID
	ctx, cancel := context.WithCancel(s.ctx)
	r := &run{
		ctx: ctx, cancel: cancel, chatID: id, token: rand.Text(),
		usage:   usage,
		input:   make(chan harness.Input, 1),
		changed: make(chan struct{}), reply: make(chan bool, 1), needsTitle: len(prev.Messages) == 0,
	}
	s.runs[runID] = r
	req := harness.Request{
		Agent: c.Agent, Prompt: text, Images: input.Images, Model: c.Model, Thinking: c.Thinking, Speed: c.Speed,
		Directory: c.Directory(), SessionID: c.SessionID, ApprovalMode: c.RunApprovalMode,
		MCP: &harness.MCP{Socket: s.socket, Token: r.token}, Steer: r.input,
	}
	suggestions := (p != nil || queued && sender == 0) && !startingLoop
	lease := s.reserveHarness(c.Agent)
	s.workers.Go(func() {
		defer lease.release()
		s.runAgent(r, runID, req, suggestions, lease)
	})
	return nil
}

func (s *server) runAgent(r *run, runID int, req harness.Request, suggestions bool, lease harnessLease) {
	defer r.cancel()
	events := make(chan harness.Event, 128)
	drained := make(chan struct{})
	s.workers.Go(func() {
		defer close(drained)
		for first := range events {
			batch := collect(first, events)
			if !s.post(func() {
				if s.runs[runID] == r {
					s.apply(s.chat(r.chatID), batch)
				}
			}) {
				return
			}
		}
	})
	emit := func(event harness.Event) {
		select {
		case events <- event:
		case <-r.ctx.Done():
		}
	}
	req.AskApproval = func(detail session.Approval) bool {
		emit(harness.Event{Kind: "approval", Approval: &detail})
		select {
		case yes := <-r.reply:
			return yes
		case <-r.ctx.Done():
			return false
		}
	}
	req.AskQuestions = func(ctx context.Context, questions []session.Question) []session.Answer {
		return s.askQuestions(ctx, r, runID, questions)
	}
	// Drain the final text before advertising completion. A native prediction
	// can then use the same process while the chat is already available.
	finished := false
	finish := func(err error, predicting bool) {
		finished = true
		close(events)
		<-drained
		if r.ctx.Err() != nil {
			err = r.ctx.Err()
		}
		s.post(func() {
			if s.runs[runID] != r {
				return
			}
			if r.cancelled {
				err = context.Canceled
			}
			if predicting && err == nil {
				s.predictions[r.chatID] = r
			}
			s.resolveSteer(s.chat(r.chatID), r, errors.New("turn ended before steering was confirmed"))
			delete(s.runs, runID)
			s.finish(s.chat(r.chatID), err)
			close(r.changed)
		})
	}
	if suggestions {
		req.Suggest = func(read func() string) {
			finish(nil, true)
			s.readPrediction(r, read)
		}
	}
	if err := lease.wait(r.ctx); err != nil {
		finish(err, false)
		return
	}
	if err := s.runner.Run(r.ctx, req, emit); !finished {
		finish(err, false)
	}
}

func (s *server) readPrediction(r *run, read func() string) {
	var text string
	if r.ctx.Err() == nil {
		timer := time.AfterFunc(10*time.Second, r.cancel)
		text = strings.TrimSpace(read())
		timer.Stop()
	}
	if r.ctx.Err() != nil || len(text) > 512 || strings.HasPrefix(text, "/") ||
		strings.IndexFunc(text, func(c rune) bool { return !unicode.IsPrint(c) }) >= 0 {
		text = ""
	}
	s.post(func() {
		if s.predictions[r.chatID] != r {
			return
		}
		delete(s.predictions, r.chatID)
		if text != "" {
			c := s.chat(r.chatID)
			c.Suggestion = text
			s.changed(c, "")
		}
	})
}

func (s *server) cancelPrediction(id int) {
	if r := s.predictions[id]; r != nil {
		r.cancel()
		delete(s.predictions, id)
	}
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
	var persist, usageChanged bool
	r := s.runs[c.RunID]
	for _, e := range events {
		switch e.Kind {
		case "steered", "steer_error":
			if r.steering == nil {
				continue
			}
			if e.Kind == "steer_error" {
				s.resolveSteer(c, r, errors.New(e.Text))
			} else {
				delta.Append(session.Message{Role: "user", Text: r.steering.cmd.Text})
				s.resolveSteer(c, r, nil)
			}
			persist = true
		case "provider":
			r.provider = e.Text
		case "usage":
			r.usage.apply(c, e.Usage)
			usageChanged = true
		case "session":
			if c.SessionID != e.SessionID {
				c.SessionID = e.SessionID
				persist = true
			}
		case "approval":
			s.nextRequest++
			c.Approval = e.Approval
			c.Approval.ID = s.nextRequest
			c.Unread = true
			r.wakeWaiters()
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
	} else if len(delta.Messages) > 0 || c.Approval != nil || usageChanged {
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
	c.Status, c.Approval, c.Question = "done", nil, nil
	c.RunStartedAt = time.Time{}
	c.RunApprovalMode = session.Ask
	c.RunStep = ""
	notice := "✓ " + name + " finished"
	var delta []session.Message
	if err != nil {
		text := name + " error: " + err.Error()
		c.Status, notice = "error", name+" failed · see transcript"
		if errors.Is(err, context.Canceled) {
			c.Status, notice, text = "cancelled", name+" run cancelled", "Run cancelled."
		} else if l := s.loops[c.ID]; l != nil && l.runID == c.RunID {
			s.stopLoop(c)
			text += "\nLoop stopped."
			notice = name + " failed · loop stopped"
		}
		delta = []session.Message{{Role: "notice", Text: text}}
		c.Append(delta...)
	}
	c.FinishReceipt(c.Status)
	if c.ParentID == 0 {
		pending := s.delegations(c.ID)
		if err != nil {
			setPending(pending, false)
		} else if len(pending) > 0 {
			c.Status = "waiting"
		}
	}
	if c.Mailbox != nil && err == nil {
		s.drain(c)
	}
	if c.Status != "working" {
		s.reportCompletion(c, notice, delta...)
		if err != nil {
			// Publish the failure or cancellation before the next prompt.
			s.drain(c)
		}
	}
	if c.ParentID != 0 {
		s.deliverResults(s.chat(c.ParentID))
	} else if c.Status == "waiting" {
		s.deliverResults(c)
	}
}

// Deliver child results through their parent. Input requests still notify the
// user immediately, but only a final top-level result gets a completion alert.
func (s *server) reportCompletion(c *session.Chat, notice string, delta ...session.Message) {
	c.Unread = c.ParentID == 0 && c.Status != "waiting" && c.Mailbox == nil
	if !c.Unread {
		notice = ""
	}
	s.changed(c, notice, delta...)
	s.flush()
}
