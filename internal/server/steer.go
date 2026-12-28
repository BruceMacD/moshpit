package server

import (
	"errors"
	"fmt"
	"strings"

	"moshpit/internal/harness"
	"moshpit/internal/session"
)

func peerPrompt(id int, text string) string {
	return fmt.Sprintf("[From Moshpit session %d]\n\n%s", id, strings.TrimSpace(text))
}

type pendingSteer struct {
	cmd   session.Command
	peer  *peer
	reply chan error
}

// Steering belongs to one exact turn. It never silently becomes a new run
// if that turn finishes before the harness acknowledges the input.
func (s *server) steer(c *session.Chat, p *peer, cmd session.Command, reply chan error) error {
	if !session.SupportsSteering(c.Agent) {
		return errors.New("this harness only supports queued follow-ups")
	}
	r := s.runs[c.RunID]
	if r == nil || r.cancelled || c.RunID != cmd.RunID {
		return errStale
	}
	if c.Approval != nil {
		return errors.New("answer the pending approval before steering")
	}
	if c.Question != nil {
		return errors.New("answer the pending question before steering")
	}
	if strings.TrimSpace(cmd.Text) == "" {
		return errors.New("empty steering message")
	}
	if r.steering != nil {
		return errors.New("waiting for the previous steering message")
	}
	select {
	case r.input <- harness.Input{Text: cmd.Text, Images: cmd.Images}:
	default:
		return errors.New("live steering unavailable")
	}
	cmd.Images = nil
	r.steering = &pendingSteer{cmd: cmd, peer: p, reply: reply}
	c.Steering = true
	if p != nil {
		c.Draft, c.Cursor, c.Scroll, c.Attachments = "", 0, session.Latest, nil
	}
	s.changed(c, "")
	return nil
}

func (s *server) resolveSteer(c *session.Chat, r *run, err error) {
	input := r.steering
	if input == nil {
		return
	}
	r.steering, c.Steering = nil, false
	if input.reply != nil {
		input.reply <- err
	} else if err != nil {
		if c.Draft == "" {
			if d := input.cmd.Draft; d != nil {
				c.Draft, c.Cursor, c.Attachments = d.Text, d.Cursor, d.Attachments
			} else {
				c.Draft, c.Cursor = input.cmd.Text, len(input.cmd.Text)
			}
		}
		s.fail(input.peer, input.cmd, fmt.Errorf("steering unconfirmed: %w", err))
	}
}
