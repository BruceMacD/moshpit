package server

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"moshpit/internal/harness"
	"moshpit/internal/ipc"
	"moshpit/internal/session"
	"moshpit/internal/store"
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

func TestInstallDoesNotCancelQueuedWork(t *testing.T) {
	dir := t.TempDir()
	requests := make(chan harness.Request, 2)
	release := make(chan struct{})
	s := start(t, dir, testRunner(func(ctx context.Context, req harness.Request, emit func(harness.Event)) error {
		requests <- req
		if req.Prompt != "first" {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-release:
			return nil
		}
	}))
	ui := s.attach(t, dir)
	c := ui.create(session.Pi)
	ui.send(prompt(c, "first"))
	c = ui.awaitChat(c.ID, "working")
	nextRequest(t, requests)
	ui.send(prompt(c, "second"))
	for c.Mailbox == nil {
		c = ui.awaitChat(c.ID, "working")
	}
	// A prompt may arrive between inspection and shutdown.
	ui.send(session.Command{Kind: session.QuitAll, IfIdle: true})
	ui.expect(session.Busy)
	close(release)
	if got := nextRequest(t, requests).Prompt; got != "second" {
		t.Fatal(got)
	}
	ui.awaitChat(c.ID, "done")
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
	pin(a, third, 2) // Repeating a pin request keeps its current position.
	fourth := create("fourth")
	pin(a, fourth, 3)
	if chats := s.attach(t, project).state.Chats; chats[0].PinNumber != 1 || chats[1].PinNumber != 0 ||
		chats[2].PinNumber != 2 || chats[3].PinNumber != 3 {
		t.Fatalf("unpinning should close the gap and append new pins: %+v", chats)
	}
	a.send(session.Command{Kind: session.Delete, ID: first})
	a.expect(session.Deleted)
	b.expect(session.Deleted)

	if err := ipc.Stop(dir); err != nil {
		t.Fatal(err)
	}
	s.wait(t)
	reopened := start(t, dir, testRunner(nil)).attach(t, project)
	chats := reopened.state.Chats
	if len(chats) != 3 || chats[0].PinNumber != 0 || chats[1].PinNumber != 1 || chats[2].PinNumber != 2 {
		t.Fatalf("deleting a pin should keep consecutive shortcuts across restarts: %+v", chats)
	}
	reopened.send(session.Command{Kind: session.Pin, ID: second, Enabled: true})
	if c := reopened.expect(session.Changed).Chat; c.ID != second || c.PinNumber != 3 {
		t.Fatalf("did not append the new pin: %+v", c)
	}
}

func TestRestoreSparsePins(t *testing.T) {
	dir := t.TempDir()
	db, err := store.Open(t.Context(), filepath.Join(dir, "pit.db"))
	if err != nil {
		t.Fatal(err)
	}
	state := session.State{Projects: []session.Project{{Name: "project", Path: dir}}}
	for i, n := range []int{7, 0, 4, 12} {
		state.Chats = append(state.Chats, session.Chat{ID: i + 1, Project: "project", ProjectPath: dir, PinNumber: n, Draft: "saved"})
	}
	if err := db.Save(t.Context(), &state, 0); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	ui := start(t, dir, testRunner(nil)).attach(t, dir)
	for i, want := range []int{2, 0, 1, 3} {
		if got := ui.state.Chats[i]; got.ID != i+1 || got.PinNumber != want {
			t.Fatalf("chat %d should have pin %d, got %+v", i+1, want, got)
		}
	}
	ui.send(session.Command{Kind: session.Pin, ID: 2, Enabled: true})
	if got := ui.expect(session.Changed).Chat.PinNumber; got != 4 {
		t.Fatalf("new pin should follow the restored pins, got /%d", got)
	}
}
