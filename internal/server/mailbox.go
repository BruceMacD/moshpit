package server

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"moshpit/internal/session"
)

// Reserve a run ID now so peers can wait on or cancel a queued message
// without ever acquiring control over the turn in progress.
func (s *server) enqueue(c *session.Chat, text string, images []session.Image, sender int) (int, error) {
	if strings.TrimSpace(text) == "" {
		return 0, errors.New("empty prompt")
	}
	var items []session.QueuedPrompt
	if c.Mailbox != nil {
		items = c.Mailbox.Items
	}
	prev := *c
	s.state.LastRunID++
	id := s.state.LastRunID
	item := session.QueuedPrompt{RunID: id, SenderID: sender, Text: text, Images: images}
	c.Mailbox = session.NewMailbox(append(slices.Clone(items), item))
	if sender == 0 {
		c.Draft, c.Cursor, c.Scroll, c.Attachments = "", 0, session.Latest, nil
	} else {
		c.Receipts = append(c.Receipts, session.Receipt{RunID: id, SenderID: sender, Start: -1, Status: "queued"})
	}
	if err := s.save(0); err != nil {
		*c = prev
		return 0, err
	}
	s.changed(c, "")
	return id, nil
}

func queuedReceipt(c *session.Chat, id int) *session.Receipt {
	for i := len(c.Receipts) - 1; i >= 0; i-- {
		r := &c.Receipts[i]
		if r.RunID == id && r.Status == "queued" {
			return r
		}
	}
	return nil
}

func (s *server) unqueue(c *session.Chat, id int) error {
	if c.Mailbox == nil {
		return errStale
	}
	items := c.Mailbox.Items
	i := slices.IndexFunc(items, func(item session.QueuedPrompt) bool { return item.RunID == id })
	if i < 0 {
		return errStale
	}
	prev := c.Mailbox
	c.Mailbox = session.NewMailbox(slices.Delete(slices.Clone(items), i, i+1))
	r := queuedReceipt(c, id)
	if r != nil {
		r.Status = "cancelled"
	}
	if err := s.save(0); err != nil {
		c.Mailbox = prev
		if r != nil {
			r.Status = "queued"
		}
		return err
	}
	if active := s.runs[c.RunID]; active != nil {
		close(active.changed)
		active.changed = make(chan struct{})
	}
	s.changed(c, "")
	return nil
}

func (s *server) resumeQueues() {
	for i := range s.state.Chats {
		s.drain(&s.state.Chats[i])
	}
}

func (s *server) drain(c *session.Chat) {
	if c.Status == "working" || c.Mailbox == nil || s.ctx.Err() != nil {
		return
	}
	if err := s.startTurn(nil, c, c.Mailbox.Items[0], false); err != nil && s.retryResults == nil {
		s.broadcast(session.Event{Kind: session.Failure, Notice: fmt.Sprintf("Queued message retained: %v", err)})
		s.retryResults = time.After(5 * time.Second)
	}
}
