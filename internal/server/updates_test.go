package server

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"moshpit/internal/harness"
	"moshpit/internal/ipc"
	"moshpit/internal/session"
)

// Exercise real IPC, persistence, discovery and updates without a network or
// access to any of the developer's executables.
func updateHome(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("PATH", dir)
	err := os.WriteFile(filepath.Join(dir, "hermes"), []byte(`#!/bin/sh
case "$*" in
 "--version") echo "Hermes Agent v1.0.0";;
 "update --check")
  echo checked >> "$HOME/checks"
  if [ -e "$HOME/installed" ]; then echo "Already up to date."; else echo "Selected release available: stable v1.0.1"; fi;;
 "update --yes") echo installed >> "$HOME/installed";;
 *) exit 1;;
esac
`), 0755)
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

func (c *terminal) updateEvent(want session.UpdateStatus) session.HarnessUpdate {
	c.t.Helper()
	e := c.expect(session.Updates)
	if e.Updates == nil || e.Updates[session.Hermes].Status != want {
		c.t.Fatalf("want status %q, got %+v", want, e.Updates)
	}
	return e.Updates[session.Hermes]
}

func TestManualHarnessUpdateWaitsForTurns(t *testing.T) {
	dir := updateHome(t)
	finish := make(chan struct{})
	s := start(t, dir, testRunner(func(ctx context.Context, _ harness.Request, _ func(harness.Event)) error {
		select {
		case <-finish:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}))
	c, initial := s.connectUI(t, dir, true)
	if initial.Updates == nil || initial.Updates[session.Hermes].Status != session.Checking {
		t.Fatal("snapshot did not include the in-flight check")
	}
	row := c.updateEvent(session.Available)
	if row.Policy != session.Notify || row.Latest != "1.0.1" {
		t.Fatal(row)
	}
	_, second := s.connectUI(t, dir, true)
	if second.Updates == nil || second.Updates[session.Hermes] != row {
		t.Fatal("second terminal missed the cached result")
	}
	if data, err := os.ReadFile(filepath.Join(dir, "checks")); err != nil || string(data) != "checked\n" {
		t.Fatal("rechecked on reconnect")
	}
	c.send(session.Command{Kind: session.ApplyUpdate, Agent: session.Hermes, Text: "other"})
	c.expect(session.Failure)
	chat := c.create(session.Hermes)
	c.send(prompt(chat, "hold"))
	c.awaitChat(chat.ID, "working")
	apply := session.Command{Kind: session.ApplyUpdate, Agent: session.Hermes, Text: row.Latest}
	c.send(apply)
	c.updateEvent(session.WaitingForIdle)
	c.send(session.Command{Kind: session.CancelUpdate, Agent: session.Hermes})
	c.updateEvent(session.Available)
	c.send(apply)
	c.updateEvent(session.WaitingForIdle)
	if _, err := os.Stat(filepath.Join(dir, "installed")); !os.IsNotExist(err) {
		t.Fatal("installed during turn")
	}
	close(finish)
	c.awaitChat(chat.ID, "done")
	c.updateEvent(session.Installing)
	c.updateEvent(session.Updated)
	if data, err := os.ReadFile(filepath.Join(dir, "installed")); err != nil || string(data) != "installed\n" {
		t.Fatal(string(data), err)
	}
}

func TestAutomaticHarnessUpdatePolicyAcrossRestarts(t *testing.T) {
	dir := updateHome(t)
	s := start(t, dir, harness.Local{})
	c, _ := s.connectUI(t, dir, true)
	c.updateEvent(session.Available)
	c.send(session.Command{Kind: session.SetUpdatePolicy, Agent: session.Hermes, UpdatePolicy: "unrecognized"})
	c.expect(session.Failure)
	c.send(session.Command{Kind: session.SetUpdatePolicy, Agent: session.Hermes, UpdatePolicy: session.UpdatesOff})
	if row := c.updateEvent(""); row.Policy != session.UpdatesOff {
		t.Fatal(row)
	}
	if err := ipc.Stop(dir); err != nil {
		t.Fatal(err)
	}
	s.wait(t)
	s = start(t, dir, harness.Local{})
	c, initial := s.connectUI(t, dir, true)
	if row := initial.Updates[session.Hermes]; row.Policy != session.UpdatesOff || row.Status != "" {
		t.Fatal(row)
	}
	c.send(session.Command{Kind: session.CheckUpdates})
	c.updateEvent("")
	if data, err := os.ReadFile(filepath.Join(dir, "checks")); err != nil || strings.Count(string(data), "checked") != 1 {
		t.Fatal("ran check when off", string(data), err)
	}
	c.send(session.Command{Kind: session.SetUpdatePolicy, Agent: session.Hermes, UpdatePolicy: session.AutoWhenIdle})
	c.updateEvent(session.Checking)
	c.updateEvent(session.Installing)
	if row := c.updateEvent(session.Updated); row.Policy != session.AutoWhenIdle {
		t.Fatal(row)
	}
	if err := ipc.Stop(dir); err != nil {
		t.Fatal(err)
	}
	s.wait(t)
	s = start(t, dir, harness.Local{})
	c, snap := s.connectUI(t, dir, true)
	row := snap.Updates[session.Hermes]
	if row.Status == session.Checking {
		row = c.updateEvent(session.Current)
	}
	if row.Status != session.Current || row.Policy != session.AutoWhenIdle {
		t.Fatal(row)
	}
}

type blockedUpdater struct {
	started chan int
	finish  chan struct{}
}

func (u blockedUpdater) Check(context.Context, int) (session.HarnessUpdate, error) {
	return session.HarnessUpdate{Status: session.Available, Latest: "2.0.0", Command: "test"}, nil
}

func (u blockedUpdater) Apply(ctx context.Context, agent int, _ session.HarnessUpdate) (session.HarnessUpdate, error) {
	u.started <- agent
	select {
	case <-u.finish:
		return session.HarnessUpdate{Status: session.Updated}, nil
	case <-ctx.Done():
		return session.HarnessUpdate{}, ctx.Err()
	}
}

func TestUpdateSerializesInstallersAndGatesNewUsers(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	s := &server{ctx: ctx, jobs: make(chan func(), 8)}
	defer func() { cancel(); s.workers.Wait() }()
	u := blockedUpdater{started: make(chan int, 2), finish: make(chan struct{}, 2)}
	s.updates.backend = u
	for _, a := range []int{session.Pi, session.Codex} {
		s.updates.rows[a].Status = session.WaitingForIdle
	}
	s.startReadyUpdate()
	if got := <-u.started; got != session.Codex {
		t.Fatal(got)
	}
	s.startReadyUpdate()
	if s.updates.rows[session.Pi].Status != session.WaitingForIdle {
		t.Fatal("concurrent package managers")
	}
	lease := s.reserveHarness(session.Codex)
	waitCtx, stop := context.WithCancel(ctx)
	stop()
	if lease.installing == nil || lease.wait(waitCtx) != context.Canceled {
		t.Fatal("turn did not wait or respect cancellation")
	}
	other := s.reserveHarness(session.Claude)
	if other.installing != nil {
		t.Fatal("blocked a different harness")
	}
	for _, a := range []int{session.Codex, session.Pi} {
		u.finish <- struct{}{}
		select {
		case job := <-s.jobs:
			job()
		case <-time.After(2 * time.Second):
			t.Fatal("update stalled")
		}
		if s.updates.rows[a].Status != session.Updated {
			t.Fatal("update did not finish")
		}
	}
	if got := <-u.started; got != session.Pi {
		t.Fatal(got)
	}
	if lease.wait(ctx) != nil {
		t.Fatal("new turn remained blocked")
	}
	lease.release()
	other.release()
}
