package server

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"moshpit/internal/harness"
	"moshpit/internal/session"
)

type titleRunner struct {
	testRunner
	title func(context.Context, string, string) string
}

func (r titleRunner) Title(ctx context.Context, _ int, provider, prompt string) string {
	return r.title(ctx, provider, prompt)
}

func TestTitleOutlivesFirstReply(t *testing.T) {
	const first = "Can you help me with this?\nReverse a linked list in Python."
	const title = "Reverse Python linked list"
	var calls atomic.Int32
	release := make(chan struct{})
	runner := titleRunner{
		testRunner: func(_ context.Context, _ harness.Request, emit func(harness.Event)) error {
			emit(harness.Event{Kind: "text", Text: "Done"})
			return nil
		},
		title: func(ctx context.Context, _, prompt string) string {
			calls.Add(1)
			if prompt != first {
				t.Errorf("title prompt = %q", prompt)
			}
			select {
			case <-release:
				return title
			case <-ctx.Done():
				return ""
			}
		},
	}
	dir := t.TempDir()
	s := start(t, dir, runner)
	c := s.attach(t, dir)
	chat := c.create(session.Claude)
	for _, text := range []string{first, "Now use recursion"} {
		c.send(prompt(chat, text))
		for {
			chat = c.expect(session.Changed).Chat
			if chat.Title != "Can you help me with this?" {
				t.Fatalf("lost provisional title: %q", chat.Title)
			}
			if chat.Status == "done" {
				break
			}
		}
	}
	other := s.attach(t, dir)
	close(release)
	for _, client := range []*terminal{c, other} {
		update := client.expect(session.Changed).Chat
		if update.ID != chat.ID || update.Title != title || len(update.Messages) != 0 || update.RunID != chat.RunID {
			t.Fatalf("bad metadata update: %+v", update)
		}
	}
	c.send(session.Command{Kind: session.QuitAll})
	s.wait(t)
	if calls.Load() != 1 {
		t.Fatalf("got %d title calls for one chat", calls.Load())
	}
	restored := start(t, dir, runner).attach(t, dir).state.Chats[0]
	if restored.Title != title || len(restored.Messages) != 4 || restored.Messages[0].Text != first {
		t.Fatalf("wrong restored chat: %+v", restored)
	}
}

func TestFailedTitleUsesFirstSevenWords(t *testing.T) {
	dir := t.TempDir()
	s := start(t, dir, testRunner(func(_ context.Context, _ harness.Request, emit func(harness.Event)) error {
		emit(harness.Event{Kind: "text", Text: "OK"})
		return nil
	}))
	c := s.attach(t, dir)
	c.send(prompt(c.create(session.Codex), "Please   help me fix this bug in the API\nMore here"))
	for {
		chat := c.expect(session.Changed).Chat
		if chat.Status == "done" && chat.Title == "Please help me fix this bug in" {
			return
		}
	}
}

func TestDeleteStopsTitleDuringStream(t *testing.T) {
	started, stopped := make(chan struct{}), make(chan struct{})
	dir := t.TempDir()
	s := start(t, dir, titleRunner{
		testRunner: func(ctx context.Context, _ harness.Request, emit func(harness.Event)) error {
			emit(harness.Event{Kind: "provider", Text: "custom"})
			emit(harness.Event{Kind: "text", Text: "Working"})
			<-ctx.Done()
			return ctx.Err()
		},
		title: func(ctx context.Context, provider, _ string) string {
			if provider != "custom" {
				t.Errorf("default Pi chat used provider %q, want custom", provider)
			}
			close(started)
			<-ctx.Done()
			close(stopped)
			return "Late title"
		},
	})
	c := s.attach(t, dir)
	c.send(prompt(c.create(session.Pi), "Delete me"))
	chat := c.expect(session.Changed).Chat
	c.expect(session.Changed)
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("title didn't start during reply")
	}
	c.send(session.Command{Kind: session.Delete, ID: chat.ID, RunID: chat.RunID})
	c.expect(session.Deleted)
	select {
	case <-stopped:
	case <-time.After(2 * time.Second):
		t.Fatal("title outlived deleted chat")
	}
	if len(s.attach(t, dir).state.Chats) != 0 {
		t.Fatal("title restored deleted chat")
	}
}
