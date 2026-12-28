package harness

import (
	"context"
	"io"
	"time"

	"moshpit/internal/session"
)

// The protocol loop owns stdin. While an answer is pending we keep reading
// output, including withdrawals, timeouts and EOF. Only one question set is
// shown at a time, even if the agent starts several tools in parallel.
type stream struct {
	ctx   context.Context
	out   io.Closer
	read  chan any
	done  chan error
	queue []*dialog
}

type dialog struct {
	id      string
	cancel  context.CancelFunc
	ask     func() []session.Answer
	answers chan []session.Answer
	reply   func([]session.Answer) error
}

func (w *wire) listen(emit func(Event), send func(Request) error) {
	if w.live == nil || w.live.Steer == nil {
		return
	}
	req := *w.live
	w.steer = func(msg Input) {
		req.Prompt, req.Images = msg.Text, msg.Images
		if err := send(req); err != nil {
			emit(Event{Kind: "steer_error", Text: err.Error()})
		}
	}
}

func (w wire) Decode(v any) error {
	s := w.stream
	if s == nil || w.steer == nil && len(s.queue) == 0 {
		return w.Decoder.Decode(v)
	}
	// Request one frame at a time so subsequent RPCs never lose a frame.
	if s.read == nil {
		s.read, s.done = make(chan any), make(chan error)
		go func() {
			for dst := range s.read {
				s.done <- w.Decoder.Decode(dst)
			}
		}()
	}
	s.read <- v
	var in <-chan Input
	if w.steer != nil {
		in = w.live.Steer
	}
	for {
		var answers <-chan []session.Answer
		if len(s.queue) > 0 {
			answers = s.queue[0].answers
		}
		select {
		case err := <-s.done:
			return err
		case msg, ok := <-in:
			if !ok {
				in = nil
				continue
			}
			w.steer(msg)
		case a := <-answers:
			d := s.queue[0]
			d.cancel()
			s.queue = s.queue[1:]
			if err := d.reply(a); err != nil {
				s.out.Close()
				<-s.done
				return err
			}
			s.start()
		}
	}
}

func (w wire) ask(id string, timeout int64, questions []session.Question, reply func([]session.Answer) error) error {
	if w.live == nil || w.live.AskQuestions == nil || len(questions) == 0 || id == "" {
		return reply(nil)
	}
	ask := w.live.AskQuestions
	s := w.stream
	if s == nil {
		return reply(ask(context.Background(), questions))
	}
	var ctx context.Context
	var cancel context.CancelFunc
	if timeout > 0 {
		ctx, cancel = context.WithTimeout(s.ctx, time.Duration(timeout)*time.Millisecond)
	} else {
		ctx, cancel = context.WithCancel(s.ctx)
	}
	s.queue = append(s.queue, &dialog{
		id: id, cancel: cancel, reply: reply, answers: make(chan []session.Answer, 1),
		ask: func() []session.Answer { return ask(ctx, questions) },
	})
	if len(s.queue) == 1 {
		s.start()
	}
	return nil
}

func (s *stream) start() {
	if len(s.queue) > 0 {
		d := s.queue[0]
		go func() { d.answers <- d.ask() }()
	}
}

func (w wire) withdraw(id string) {
	s := w.stream
	if s == nil {
		return
	}
	for i, d := range s.queue {
		if d.id == id {
			d.cancel()
			s.queue = append(s.queue[:i], s.queue[i+1:]...)
			if i == 0 {
				<-d.answers
				s.start()
			}
			return
		}
	}
}

func (w *wire) endTurn() {
	w.live, w.steer = nil, nil
	w.stream.cancelDialogs()
}

func (s *stream) cancelDialogs() {
	if s != nil && len(s.queue) > 0 {
		for _, d := range s.queue {
			d.cancel()
		}
		<-s.queue[0].answers
		s.queue = nil
	}
}

func (s *stream) close() {
	s.cancelDialogs()
	if s.read != nil {
		close(s.read)
	}
}
