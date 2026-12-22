package server

import (
	"context"
	"testing"
	"time"

	"moshpit/internal/harness"
	"moshpit/internal/session"
)

func TestSuggestionDoesNotBlockTheNextTurn(t *testing.T) {
	dir := t.TempDir()
	stopped := make(chan struct{})
	s := start(t, dir, testRunner(func(ctx context.Context, req harness.Request, emit func(harness.Event)) error {
		emit(harness.Event{Kind: "text", Text: "Done"})
		req.Suggest(func() string {
			if req.Prompt == "first" {
				<-ctx.Done()
				close(stopped)
				return "Stale prediction"
			}
			return "Run the tests"
		})
		return ctx.Err()
	}))
	ui := s.attach(t, dir)
	chat := ui.create(session.Claude)
	for _, text := range []string{"first", "second"} {
		ui.send(prompt(chat, text))
		for {
			chat = ui.expect(session.Changed).Chat
			if chat.Suggestion != "" {
				t.Fatalf("prediction leaked between turns: %q", chat.Suggestion)
			}
			if chat.Status == "done" {
				break
			}
		}
	}
	select {
	case <-stopped:
	case <-time.After(2 * time.Second):
		t.Fatal("the prior prediction was not cancelled")
	}
	update := ui.expect(session.Changed)
	if update.Chat.RunID != chat.RunID || update.Chat.Suggestion != "Run the tests" || update.Notice != "" || len(update.Chat.Messages) != 0 {
		t.Fatalf("prediction should be metadata for the correct turn: %+v", update.Chat)
	}
	if c := s.attach(t, dir).state.Chats[0]; c.Suggestion != "Run the tests" || c.Draft != "" || len(c.Messages) != 4 {
		t.Fatalf("incorrect live snapshot: %+v", c)
	}
	ui.send(session.Command{Kind: session.QuitAll})
	s.wait(t)
	if c := start(t, dir, nil).attach(t, dir).state.Chats[0]; c.Suggestion != "" || c.Draft != "" || len(c.Messages) != 4 {
		t.Fatalf("unexpected stored suggestion: %+v", c)
	}
}

func TestDeleteDuringPrediction(t *testing.T) {
	dir := t.TempDir()
	started, stopped := make(chan struct{}), make(chan struct{})
	s := start(t, dir, testRunner(func(ctx context.Context, req harness.Request, emit func(harness.Event)) error {
		emit(harness.Event{Kind: "text", Text: "Done"})
		req.Suggest(func() string {
			close(started)
			<-ctx.Done()
			close(stopped)
			return "Late prediction"
		})
		return ctx.Err()
	}))
	ui := s.attach(t, dir)
	chat := ui.create(session.Claude)
	ui.send(prompt(chat, "hello"))
	for chat.Status != "done" {
		chat = ui.expect(session.Changed).Chat
	}
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("prediction did not start")
	}
	ui.send(session.Command{Kind: session.Delete, ID: chat.ID, RunID: chat.RunID})
	ui.expect(session.Deleted)
	select {
	case <-stopped:
	case <-time.After(2 * time.Second):
		t.Fatal("deleted chat kept predicting")
	}
}
