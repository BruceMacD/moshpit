package server

import (
	"testing"

	"moshpit/internal/harness"
	"moshpit/internal/ipc"
	"moshpit/internal/session"
)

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
