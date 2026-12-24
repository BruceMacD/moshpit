package server

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"moshpit/internal/harness"
	"moshpit/internal/session"
)

func loopCommand(c *session.Chat, interval time.Duration) session.Command {
	cmd := prompt(c, "Check CI")
	cmd.Kind, cmd.Interval = session.StartLoop, interval
	return cmd
}

func TestLoopAfterDetach(t *testing.T) {
	dir := t.TempDir()
	runs := make(chan harness.Request, 3)
	s := start(t, dir, testRunner(func(ctx context.Context, req harness.Request, emit func(harness.Event)) error {
		if req.Agent == session.Codex {
			emit(harness.Event{Kind: "text", Text: "Investigated"})
			return nil
		}
		runs <- req
		if req.SessionID == "" {
			emit(harness.Event{Kind: "session", SessionID: "resumable"})
			return nil
		}
		<-ctx.Done()
		return ctx.Err()
	}))
	next := func() harness.Request {
		t.Helper()
		select {
		case req := <-runs:
			return req
		case <-time.After(3 * time.Second):
			t.Fatal("missing scheduled request")
			return harness.Request{}
		}
	}
	ui := s.attach(t, dir)
	target := ui.create(session.Codex)
	ui.send(prompt(target, "Investigate"))
	for target.Status != "done" {
		target = ui.expect(session.Changed).Chat
	}
	c := ui.create(session.Claude)
	cmd := loopCommand(c, time.Second)
	cmd.Images = []session.Image{{MimeType: "image/png", Data: []byte("image")}}
	ui.send(cmd)
	c = ui.expect(session.Changed).Chat
	if c.Status != "working" || c.Loop == nil || c.Loop.ID != c.RunID || c.Loop.Interval != time.Second {
		t.Fatalf("first turn missing loop metadata: %+v", c)
	}
	first := next()
	for c.Status != "done" {
		c = ui.expect(session.Changed).Chat
	}
	ui.send(session.Command{Kind: session.Preferences, ID: c.ID, Draft: &session.Draft{Text: "unsent"}})
	ui.send(session.Command{Kind: session.SetModel, Agent: c.Agent, ID: c.ID, Model: "Sonnet"})
	ui.expect(session.Changed)
	ui.Close()

	second := next()
	if second.Prompt != cmd.Text || second.SessionID != "resumable" || second.Model != "Sonnet" ||
		len(second.Images) != 1 || string(second.Images[0].Data) != "image" || second.Suggest != nil ||
		second.MCP == nil || second.MCP.Token == first.MCP.Token {
		t.Fatalf("unexpected repeat: %+v", second)
	}
	// The repeated turn can delegate to another harness with its own grant.
	tools := connectTools(t, second.MCP)
	delegated := invoke(t, tools, "send_message", result{"session_id": target.ID, "text": "Investigate failure", "wait": true}, "")
	if delegated["reply"] != "Investigated" {
		t.Fatalf("delegation failed: %v", delegated)
	}
	select {
	case <-runs:
		t.Fatal("overlapping check")
	case <-time.After(1100 * time.Millisecond):
	}
	ui = s.attach(t, dir)
	active := ui.state.Chats[1]
	if active.Status != "working" || active.Draft != "unsent" || active.RunID == c.RunID ||
		active.Loop == nil || *active.Loop != *c.Loop || len(active.Messages) != 2 {
		t.Fatalf("bad reattached loop: %+v", active)
	}
	// A stop issued from the first iteration must also catch its successor.
	ui.send(session.Command{Kind: session.Cancel, ID: c.ID, RunID: c.RunID, LoopID: c.Loop.ID})
	if stopped := ui.expect(session.Changed).Chat; stopped.Loop != nil {
		t.Fatal("loop still scheduled")
	}
	if stopped := ui.expect(session.Changed).Chat; stopped.Status != "cancelled" || stopped.Loop != nil {
		t.Fatalf("active check was not cancelled: %+v", stopped)
	}
}

func TestLoopStopBetweenRunsAndRestart(t *testing.T) {
	dir := t.TempDir()
	s := start(t, dir, testRunner(func(context.Context, harness.Request, func(harness.Event)) error { return nil }))
	ui := s.attach(t, dir)
	c := ui.create(session.Pi)
	ui.send(loopCommand(c, 0))
	ui.expect(session.Failure)
	startCheck := func() {
		t.Helper()
		ui.send(loopCommand(c, time.Hour))
		ui.expect(session.Changed)
		c = ui.expect(session.Changed).Chat
		if c.Status != "done" || c.Loop == nil {
			t.Fatalf("expected idle loop: %+v", c)
		}
	}
	startCheck()
	ui.send(loopCommand(c, time.Minute))
	if failure := ui.expect(session.Failure); !strings.Contains(failure.Notice, "/stop") {
		t.Fatal(failure.Notice)
	}
	stop := session.Command{Kind: session.Cancel, ID: c.ID, RunID: c.RunID, LoopID: c.Loop.ID}
	ui.send(stop)
	c = ui.expect(session.Changed).Chat
	if c.Loop != nil || c.Status != "done" || !c.Unread {
		t.Fatalf("idle stop altered previous result: %+v", c)
	}
	startCheck()
	ui.send(stop)
	ui.expect(session.Failure)
	if got := s.attach(t, dir).state.Chats[0]; got.Loop == nil || got.Loop.ID != c.RunID {
		t.Fatal("stale stop affected a replacement loop")
	}
	ui.send(session.Command{Kind: session.QuitAll})
	s.wait(t)
	if got := start(t, dir, nil).attach(t, dir).state.Chats[0]; got.Loop != nil || len(got.Messages) != 2 {
		t.Fatalf("restart should keep only the transcript: %+v", got)
	}
}

func TestLoopStopsOnRunError(t *testing.T) {
	dir := t.TempDir()
	s := start(t, dir, testRunner(func(context.Context, harness.Request, func(harness.Event)) error {
		return errors.New("unavailable")
	}))
	ui := s.attach(t, dir)
	ui.send(loopCommand(ui.create(session.Codex), time.Minute))
	ui.expect(session.Changed)
	if c := ui.expect(session.Changed).Chat; c.Loop != nil || c.Status != "error" || !strings.Contains(c.Messages[0].Text, "Loop stopped") {
		t.Fatalf("failed loop: %+v", c)
	}
}
