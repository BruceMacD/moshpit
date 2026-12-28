package server

import (
	"context"
	"errors"

	"moshpit/internal/session"
)

type pendingQuestion struct {
	ctx   context.Context
	reply chan []session.Answer
}

func (r *run) wakeWaiters() {
	close(r.changed)
	r.changed = make(chan struct{})
}

// The harness may withdraw a question while the turn continues. Give each
// request its own reply channel so a late response cannot answer its successor.
func (s *server) askQuestions(ctx context.Context, r *run, runID int, questions []session.Question) []session.Answer {
	p := &pendingQuestion{ctx, make(chan []session.Answer, 1)}
	if !s.post(func() {
		if s.runs[runID] != r || r.cancelled || ctx.Err() != nil || len(questions) == 0 || r.question != nil {
			p.reply <- nil
			return
		}
		c := s.chat(r.chatID)
		s.nextRequest++
		r.question = p
		c.Question = &session.QuestionSet{ID: s.nextRequest, Questions: questions}
		c.Unread = true
		r.wakeWaiters()
		s.changed(c, "")
	}) {
		return nil
	}
	select {
	case answers := <-p.reply:
		return answers
	case <-r.ctx.Done():
	case <-ctx.Done():
		s.post(func() {
			if s.runs[runID] == r && r.question == p {
				c := s.chat(r.chatID)
				c.Question, r.question, c.Unread = nil, nil, c.Approval != nil
				s.changed(c, "")
			}
		})
	}
	return nil
}

func (s *server) respond(c *session.Chat, cmd session.Command) error {
	r := s.runs[c.RunID]
	if r == nil || r.cancelled || cmd.RunID != c.RunID {
		return errStale
	}
	q := c.Question
	if q == nil || q.ID != cmd.QuestionID || r.question == nil || r.question.ctx.Err() != nil {
		return errors.New("this question is no longer pending")
	}
	if len(cmd.Answers) != 0 && len(cmd.Answers) != len(q.Questions) {
		return errors.New("answer all questions or skip the request")
	}
	for i, answer := range cmd.Answers {
		if err := q.Questions[i].Validate(answer); err != nil {
			return err
		}
	}
	r.question.reply <- cmd.Answers
	c.Question, r.question, c.Unread = nil, nil, c.Approval != nil
	// Native tool output may include the answer. Don't copy private input
	// into the transcript, draft, or a second client's composer.
	s.changed(c, "")
	return nil
}
