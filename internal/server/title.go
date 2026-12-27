package server

import (
	"context"
	"strings"
	"time"

	"moshpit/internal/session"

	"github.com/charmbracelet/x/ansi"
)

type titleJob struct {
	runID  int
	cancel context.CancelFunc
}

// The title may arrive after the turn ends or a follow-up starts. Its lifetime
// belongs to the chat, not the process streaming the first reply.
func (s *server) startTitle(c *session.Chat, provider string) {
	id, provisional := c.ID, c.Title
	agent, prompt := c.Agent, c.Messages[0].Text
	ctx, cancel := context.WithTimeout(s.ctx, 30*time.Second)
	s.titles[id] = titleJob{runID: c.RunID, cancel: cancel}
	s.harnessTask(agent, func() {
		defer cancel()
		title := s.runner.Title(ctx, agent, provider, prompt)
		if title == "" || ctx.Err() != nil {
			words := strings.Fields(provisional)
			title = ansi.Truncate(strings.Join(words[:min(7, len(words))], " "), 48, "…")
		}
		s.post(func() {
			if _, ok := s.titles[id]; !ok {
				return
			}
			delete(s.titles, id)
			chat := s.chat(id)
			if chat == nil || chat.Title != provisional || title == provisional {
				return
			}
			chat.Title = title
			s.changed(chat, "")
			s.flush()
		})
	})
}

func (s *server) cancelTitle(id int) {
	if job, ok := s.titles[id]; ok {
		job.cancel()
		delete(s.titles, id)
	}
}
