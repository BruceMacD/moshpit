package server

import (
	"context"
	"os"
	"testing"

	"moshpit/internal/harness"
	"moshpit/internal/ipc"
	"moshpit/internal/session"
)

func TestOpenReportsAgentsWithoutAttaching(t *testing.T) {
	dir, project := t.TempDir(), t.TempDir()
	s := start(t, dir, testRunner(func(ctx context.Context, req harness.Request, emit func(harness.Event)) error {
		<-ctx.Done()
		return ctx.Err()
	}))
	check := func(active int) {
		t.Helper()
		info, err := ipc.Open(dir)
		if err != nil || info.PID != os.Getpid() || info.ActiveAgents != active {
			t.Fatalf("open with %d active agents: %+v, %v", active, info, err)
		}
	}
	check(0)
	ui := s.attach(t, project)
	if len(ui.state.Projects) != 1 || ui.state.Projects[0].Path != project {
		t.Fatalf("open registered a project: %+v", ui.state.Projects)
	}
	chat := ui.create(session.Pi)
	ui.send(prompt(chat, "hold"))
	ui.awaitChat(chat.ID, "working")
	check(1)
	if err := ipc.Stop(dir); err != nil {
		t.Fatal(err)
	}
	ui.expect(session.Stopped)
	s.wait(t)
	restored := start(t, dir, harness.Local{}).attach(t, project).state
	if len(restored.Chats) != 1 || restored.Chats[0].Status != "cancelled" {
		t.Fatalf("shutdown did not checkpoint cancellation: %+v", restored.Chats)
	}
}

func TestStopForRestart(t *testing.T) {
	dir, project := t.TempDir(), t.TempDir()
	if err := ipc.Stop(dir); err != nil {
		t.Fatalf("stop with no server: %v", err)
	}
	s := start(t, dir, harness.Local{})
	c := s.attach(t, project)
	c.send(session.Command{Kind: session.Create, Path: project})
	id := c.expect(session.Created).Chat.ID
	c.send(session.Command{Kind: session.Preferences, ID: id, Draft: &session.Draft{Text: "draft"}})
	// Ensure the draft has arrived before requesting shutdown on another connection.
	c.send(session.Command{Kind: session.Pin, ID: id, Enabled: true})
	c.expect(session.Changed)

	if err := ipc.Stop(dir); err != nil {
		t.Fatal(err)
	}
	// A replacement can bind immediately, before the old process exits.
	next := start(t, dir, harness.Local{})
	c.expect(session.Stopped)
	s.wait(t)
	state := next.attach(t, project).state
	if len(state.Projects) != 1 || len(state.Chats) != 1 || state.Chats[0].Draft != "draft" {
		t.Fatalf("workspace changed during restart: %+v", state)
	}
}

func TestPinNumbersSharedAndRestored(t *testing.T) {
	dir, project := t.TempDir(), t.TempDir()
	s := start(t, dir, testRunner(nil))
	a, b := s.attach(t, project), s.attach(t, project)
	create := func(title string) int {
		t.Helper()
		id := a.create(session.Pi).ID
		a.send(session.Command{Kind: session.Preferences, ID: id, Draft: &session.Draft{Text: title}})
		if b.expect(session.Created).Chat.ID != id {
			t.Fatal("missing shared draft")
		}
		return id
	}
	pin := func(from *terminal, id, want int) {
		t.Helper()
		from.send(session.Command{Kind: session.Pin, ID: id, Enabled: want != 0})
		for _, ui := range []*terminal{a, b} {
			c := ui.expect(session.Changed).Chat
			if c.ID != id || c.PinNumber != want {
				t.Fatalf("wanted pin %d for chat %d, got %+v", want, id, c)
			}
		}
	}
	first, second, third := create("first"), create("second"), create("third")
	pin(a, second, 1)
	pin(b, first, 2)
	pin(a, third, 3)
	pin(b, second, 0)
	pin(a, third, 3) // A repeat request must not take the free number.
	fourth := create("fourth")
	pin(a, fourth, 1)
	a.send(session.Command{Kind: session.Delete, ID: first})
	a.expect(session.Deleted)
	b.expect(session.Deleted)

	if err := ipc.Stop(dir); err != nil {
		t.Fatal(err)
	}
	s.wait(t)
	reopened := start(t, dir, testRunner(nil)).attach(t, project)
	chats := reopened.state.Chats
	if len(chats) != 3 || chats[0].PinNumber != 0 || chats[1].PinNumber != 3 || chats[2].PinNumber != 1 {
		t.Fatalf("restart renumbered pins: %+v", chats)
	}
	reopened.send(session.Command{Kind: session.Pin, ID: second, Enabled: true})
	if c := reopened.expect(session.Changed).Chat; c.ID != second || c.PinNumber != 2 {
		t.Fatalf("did not reuse deleted pin: %+v", c)
	}
}
