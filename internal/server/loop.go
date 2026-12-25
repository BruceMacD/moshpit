package server

import (
	"errors"
	"time"

	"moshpit/internal/session"
)

// Keep the submitted prompt and image bytes separate from broadcast chat
// metadata. Later drafts, model changes and ordinary turns can all coexist.
type loop struct {
	text   string
	images []session.Image
	runID  int // Last scheduled turn, which may differ from the chat's latest turn.
	timer  *time.Timer
}

func (s *server) startLoop(p *peer, c *session.Chat, cmd session.Command) error {
	if c.Loop != nil {
		return errors.New("use /stop before starting another loop in this chat")
	}
	if cmd.Interval < time.Second {
		return errors.New("loop interval must be at least 1s")
	}
	// Include the schedule in the first turn's normal creation/update event.
	c.Loop = &session.Loop{Interval: cmd.Interval}
	if err := s.startPrompt(p, c, cmd.Text, 0, c == p.pending, cmd.Images...); err != nil {
		c.Loop = nil
		return err
	}
	id := c.ID
	l := &loop{text: cmd.Text, images: cmd.Images, runID: c.RunID}
	s.loops[id] = l
	l.timer = time.AfterFunc(cmd.Interval, func() {
		s.post(func() { s.tickLoop(id, l) })
	})
	return nil
}

func (s *server) tickLoop(id int, l *loop) {
	// A timer may have fired just before a stop, replacement or deletion.
	if s.loops[id] != l || s.ctx.Err() != nil {
		return
	}
	c := s.chat(id)
	l.timer.Reset(c.Loop.Interval)
	if c.Status == "working" || c.Mailbox != nil {
		return
	}
	if err := s.startPrompt(nil, c, l.text, 0, false, l.images...); err != nil {
		s.stopLoop(c)
		msg := session.Message{Role: "notice", Text: "Loop stopped: " + err.Error()}
		c.Status = "error"
		c.Append(msg)
		s.reportCompletion(c, "Loop stopped · see transcript", msg)
		return
	}
	l.runID = c.RunID
}

func (s *server) stopLoop(c *session.Chat) {
	if l := s.loops[c.ID]; l != nil {
		l.timer.Stop()
		delete(s.loops, c.ID)
		c.Loop = nil
	}
}

func (s *server) cancelLoop(c *session.Chat, cmd session.Command) error {
	if c.Loop == nil || c.Loop.ID != cmd.LoopID {
		return errStale
	}
	// A new scheduled turn can race /stop. Never cancel a different user's
	// intervening manual turn based on an outdated run ID.
	if c.Status == "working" && (c.RunID == cmd.RunID || c.RunID == s.loops[c.ID].runID) {
		if err := s.cancelRun(c, c.RunID); err != nil {
			return err
		}
	}
	s.stopLoop(c)
	s.changed(c, "Loop stopped")
	return nil
}
