package server

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"moshpit/internal/harness"
	"moshpit/internal/ipc"
	"moshpit/internal/session"
	"moshpit/internal/store"
)

type testRunner func(context.Context, harness.Request, func(harness.Event)) error

func (r testRunner) Run(ctx context.Context, req harness.Request, emit func(harness.Event)) error {
	return r(ctx, req, emit)
}

func (testRunner) Title(context.Context, int, string, string) string { return "" }

type instance struct {
	addr string
	path string
	done chan error
}

func start(t *testing.T, dir string, runner harness.Runner) instance {
	t.Helper()
	ln, err := ipc.Listen(dir)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "pit.db")
	db, err := store.Open(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() {
		err := Serve(ctx, ln, db, runner)
		done <- errors.Join(err, db.Close())
		close(done)
	}()
	s := instance{ln.Addr().String(), path, done}
	t.Cleanup(func() { cancel(); s.wait(t) })
	return s
}

func (s instance) wait(t *testing.T) {
	t.Helper()
	select {
	case err := <-s.done:
		if err != nil {
			t.Error(err)
		}
	case <-time.After(4 * time.Second):
		t.Fatal("server failed to stop")
	}
}

type terminal struct {
	net.Conn
	in        *json.Decoder
	out       *json.Encoder
	state     *session.State
	installed [session.AgentCount]bool
	t         *testing.T
}

func (s instance) attach(t *testing.T, path string) *terminal {
	c, _ := s.connectUI(t, path, false)
	return c
}

func (s instance) connectUI(t *testing.T, path string, watch bool) (*terminal, session.Event) {
	t.Helper()
	conn, err := net.Dial("unix", s.addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	conn.SetDeadline(time.Now().Add(5 * time.Second))
	c := &terminal{Conn: conn, in: json.NewDecoder(conn), out: json.NewEncoder(conn), t: t}
	c.send(session.Command{Kind: session.Attach, Path: path, WatchUpdates: watch})
	snapshot := c.expect(session.Snapshot)
	c.state, c.installed = snapshot.State, snapshot.Installed
	return c, snapshot
}

func TestAttachRefreshesHarnesses(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("PATH", dir)
	s := start(t, dir, testRunner(nil))
	if s.attach(t, dir).installed[session.OpenCode] {
		t.Fatal("unexpected OpenCode installation")
	}
	path := filepath.Join(dir, "opencode")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"), 0755); err != nil {
		t.Fatal(err)
	}
	if !s.attach(t, dir).installed[session.OpenCode] {
		t.Fatal("new client missed the OpenCode installation")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if s.attach(t, dir).installed[session.OpenCode] {
		t.Fatal("new client still saw OpenCode after removal")
	}
}

func (c *terminal) send(cmd session.Command) {
	c.t.Helper()
	if err := c.out.Encode(cmd); err != nil {
		c.t.Fatal(err)
	}
}
func (c *terminal) expect(kind string) session.Event {
	c.t.Helper()
	var e session.Event
	if err := c.in.Decode(&e); err != nil {
		c.t.Fatalf("waiting for %s: %v", kind, err)
	}
	if e.Kind != kind {
		c.t.Fatalf("expected %s, got %+v", kind, e)
	}
	return e
}
func (c *terminal) create(agent int) *session.Chat {
	c.t.Helper()
	c.send(session.Command{Kind: session.Create, Path: c.state.Projects[0].Path, Agent: agent, Model: session.DefaultModel})
	return c.expect(session.Created).Chat
}
func prompt(c *session.Chat, text string) session.Command {
	return session.Command{Kind: session.Prompt, ID: c.ID, RunID: c.RunID, Agent: c.Agent, Model: c.Model, Text: text}
}

func TestParallelRunSteps(t *testing.T) {
	s := server{runs: map[int]*run{1: {}}, checkpoint: time.NewTimer(time.Hour)}
	defer s.checkpoint.Stop()
	c := session.Chat{RunID: 1, Status: "working"}
	for _, tc := range []struct {
		event harness.Event
		want  string
	}{
		{harness.Event{Kind: "thinking"}, "Thinking"},
		{harness.Event{Kind: "tool", ToolID: "a", Text: "Read /repo/auth.go"}, "Reading auth.go"},
		{harness.Event{Kind: "tool", ToolID: "b", Text: "Run go test", Step: "Checking\n  auth tests"}, "Checking auth tests"},
		{harness.Event{Kind: "tool", ToolID: "c", Text: "Edit auth_test.go"}, "Editing auth_test.go"},
		{harness.Event{Kind: "result", ToolID: "a", Text: "source"}, "Editing auth_test.go"},
		{harness.Event{Kind: "result", ToolID: "c"}, "Checking auth tests"},
		{harness.Event{Kind: "result", ToolID: "b"}, "Generating"},
		{harness.Event{Kind: "text", Text: "Done"}, "Writing reply"},
	} {
		s.apply(&c, []harness.Event{tc.event})
		if c.RunStep != tc.want {
			t.Fatalf("after %+v: step %q, want %q", tc.event, c.RunStep, tc.want)
		}
	}
	if len(c.Messages) != 5 || c.Messages[1].Text != "Run go test" {
		t.Fatalf("live steps changed the transcript: %+v", c.Messages)
	}
}

func TestNewSessionsNeedNoApprovals(t *testing.T) {
	dir := t.TempDir()
	s := start(t, dir, testRunner(func(ctx context.Context, req harness.Request, emit func(harness.Event)) error {
		if req.ApprovalMode != session.NoApprovals || !req.Approve(session.Approval{Text: "Edit file"}) {
			return errors.New("expected a one-time approval")
		}
		return nil
	}))
	ui := s.attach(t, dir)
	for i, agent := range session.Agents {
		c := ui.create(i)
		if c.ApprovalMode != session.NoApprovals {
			t.Fatalf("%s new chat mode = %v", agent.Name, c.ApprovalMode)
		}
		ui.send(prompt(c, "first"))
		if run := ui.expect(session.Changed).Chat; run.RunApprovalMode != session.NoApprovals {
			t.Fatalf("%s first turn mode = %v", agent.Name, run.RunApprovalMode)
		}
		if done := ui.expect(session.Changed).Chat; done.Approval != nil || done.Status != "done" {
			t.Fatalf("%s should finish without a manual decision: %+v", agent.Name, done)
		}
	}
}

func TestAutoReviewFollowsChatAndKeepsPendingApproval(t *testing.T) {
	dir := t.TempDir()
	runs := make(chan session.ApprovalMode, 2)
	s := start(t, dir, testRunner(func(ctx context.Context, req harness.Request, emit func(harness.Event)) error {
		runs <- req.ApprovalMode
		if req.Prompt == "first" {
			req.Approve(session.Approval{Text: "Edit file"})
		}
		return nil
	}))
	a := s.attach(t, dir)
	c := a.create(session.Codex)
	if c.ApprovalMode != session.NoApprovals || !c.Empty() {
		t.Fatal("new Codex chats should start in No approvals with an empty composer")
	}
	a.send(session.Command{Kind: session.SetApprovalMode, ID: c.ID, ApprovalMode: session.AutoReview})
	c = a.expect(session.Changed).Chat
	b := s.attach(t, dir)
	if len(b.state.Chats) != 0 {
		t.Fatal("the empty composer was shared with another terminal")
	}
	a.send(prompt(c, "first"))
	working := a.expect(session.Changed).Chat
	if working.RunApprovalMode != session.AutoReview || b.expect(session.Created).Chat.ApprovalMode != session.AutoReview {
		t.Fatal("Auto mode was lost when the chat entered history")
	}
	pending := a.expect(session.Changed).Chat
	if pending.Approval == nil || b.expect(session.Changed).Chat.Approval == nil {
		t.Fatal("a request from the harness still needs a decision in Auto")
	}
	b.send(session.Command{Kind: session.SetApprovalMode, ID: c.ID, ApprovalMode: session.NoApprovals})
	for _, client := range []*terminal{a, b} {
		changed := client.expect(session.Changed).Chat
		if changed.ApprovalMode != session.NoApprovals || changed.RunApprovalMode != session.AutoReview || changed.Approval == nil || changed.Approval.ID != pending.Approval.ID {
			t.Fatalf("changing next turn's mode affected the active turn: %+v", changed)
		}
	}
	a.send(session.Command{Kind: session.Decide, ID: c.ID, RunID: working.RunID, ApprovalID: pending.Approval.ID})
	a.expect(session.Changed)
	done := a.expect(session.Changed).Chat
	if done.Status != "done" || done.RunApprovalMode != session.Ask || done.ApprovalMode != session.NoApprovals {
		t.Fatalf("wrong approval mode at completion: %+v", done)
	}
	a.send(prompt(done, "second"))
	a.expect(session.Changed)
	a.expect(session.Changed)
	if first, second := <-runs, <-runs; first != session.AutoReview || second != session.NoApprovals {
		t.Fatal("expected Auto on the first turn and No approvals on the second")
	}
	pi := a.create(session.Pi)
	if pi.ApprovalMode != session.NoApprovals {
		t.Fatal("Pi should start in No approvals")
	}
	a.send(session.Command{Kind: session.SetApprovalMode, ID: pi.ID, ApprovalMode: session.AutoReview})
	a.expect(session.Failure)
	a.send(session.Command{Kind: session.SetApprovalMode, ID: pi.ID, ApprovalMode: 99})
	a.expect(session.Failure)
}

func TestModelChangeFollowsChatAcrossTurns(t *testing.T) {
	dir := t.TempDir()
	requests := make(chan harness.Request, 2)
	runner := testRunner(func(ctx context.Context, req harness.Request, emit func(harness.Event)) error {
		requests <- req
		if req.Prompt == "first" {
			emit(harness.Event{Kind: "session", SessionID: "resume-id"})
			<-ctx.Done()
			return ctx.Err()
		}
		return nil
	})
	s := start(t, dir, runner)
	a := s.attach(t, dir)
	a.send(session.Command{Kind: session.Create, Agent: session.Codex, Path: dir, Model: "original", Speed: session.Fast})
	c := a.expect(session.Created).Chat
	set := session.Command{Kind: session.SetModel, ID: c.ID, Agent: c.Agent, Model: "first-model"}
	a.send(set)
	c = a.expect(session.Changed).Chat
	if c.Model != set.Model || !c.Empty() {
		t.Fatalf("model change should keep a blank composer private: %+v", c)
	}
	b := s.attach(t, dir)
	if len(b.state.Chats) != 0 {
		t.Fatal("empty chat was shared")
	}
	a.send(prompt(c, "first"))
	working := a.expect(session.Changed).Chat
	b.expect(session.Created)
	a.expect(session.Changed)
	b.expect(session.Changed)
	set.Model = "second-model"
	set.Speed = session.Standard
	b.send(set)
	for _, client := range []*terminal{a, b} {
		changed := client.expect(session.Changed).Chat
		if changed.Model != set.Model || changed.SessionID != "resume-id" || changed.Status != "working" || changed.RunID != working.RunID || len(changed.Messages) != 0 {
			t.Fatalf("changing the model disturbed the running chat: %+v", changed)
		}
	}
	a.send(session.Command{Kind: session.Cancel, ID: c.ID, RunID: working.RunID})
	if stopped := a.expect(session.Changed).Chat; stopped.Status != "cancelled" || stopped.Model != set.Model {
		t.Fatalf("cancellation lost the new model: %+v", stopped)
	}
	a.send(session.Command{Kind: session.QuitAll})
	a.expect(session.Stopped)
	s.wait(t)

	s = start(t, dir, runner)
	a = s.attach(t, dir)
	saved := a.state.Chats[0]
	if saved.Model != set.Model || saved.SessionID != "resume-id" || saved.ID != c.ID {
		t.Fatalf("model or session lost on restart: %+v", saved)
	}
	a.send(prompt(&saved, "second"))
	a.expect(session.Changed)
	a.expect(session.Changed)
	first, second := <-requests, <-requests
	if first.Model != "first-model" || second.Model != "second-model" || second.SessionID != "resume-id" {
		t.Fatalf("unexpected run models %q and %q, resume ID %q", first.Model, second.Model, second.SessionID)
	}
	if first.Speed != session.Fast || second.Speed != session.Standard {
		t.Fatalf("unexpected speeds: %q then %q", first.Speed, second.Speed)
	}
}

func TestRememberFastPerHarness(t *testing.T) {
	dir := t.TempDir()
	s := start(t, dir, testRunner(nil))
	a, b := s.attach(t, dir), s.attach(t, dir)
	check := func(codex, claude bool) {
		t.Helper()
		want := [session.AgentCount]bool{session.Codex: codex, session.Claude: claude}
		for _, client := range []*terminal{a, b} {
			if got := client.expect(session.FastDefaults).FastDefaults; got != want {
				t.Fatalf("got Fast defaults %v, want %v", got, want)
			}
		}
	}
	a.send(session.Command{Kind: session.Create, Path: dir, Agent: session.Codex, Model: "gpt", Speed: session.Fast, RememberSpeed: true})
	check(true, false)
	c := a.expect(session.Created).Chat
	b.send(session.Command{Kind: session.Create, Path: dir, Agent: session.Claude, Model: "opus", Speed: session.Fast, RememberSpeed: true})
	check(true, true)
	b.expect(session.Created)
	a.send(session.Command{Kind: session.ToggleFast, ID: c.ID, Model: c.Model, RememberSpeed: true})
	check(false, true)
	if changed := a.expect(session.Changed).Chat; changed.Speed != session.Standard {
		t.Fatal("turning off the Codex default did not update the chat")
	}
	// A forced fallback for an incompatible model isn't an opt-out.
	b.send(session.Command{Kind: session.Create, Path: dir, Agent: session.Claude, Model: "slow", Speed: session.Standard})
	b.expect(session.Deleted)
	b.expect(session.Created)
	a.send(session.Command{Kind: session.QuitAll})
	a.expect(session.Stopped)
	s.wait(t)
	s = start(t, dir, testRunner(nil))
	a, b = s.attach(t, dir), s.attach(t, dir)
	if len(a.state.Chats) != 0 || a.state.FastDefaults != [session.AgentCount]bool{session.Claude: true} {
		t.Fatalf("blank composers should save only the Fast choice: %+v", a.state)
	}
	// Unchecking the last enabled harness must also reach other terminals.
	a.send(session.Command{Kind: session.Create, Path: dir, Agent: session.Claude, Model: "opus", Speed: session.Standard, RememberSpeed: true})
	check(false, false)
	a.expect(session.Created)
}

func TestToggleFastFollowsChatAcrossTurns(t *testing.T) {
	dir := t.TempDir()
	requests := make(chan harness.Request, 2)
	finish := make(chan struct{})
	runner := testRunner(func(ctx context.Context, req harness.Request, emit func(harness.Event)) error {
		requests <- req
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-finish:
			return nil
		}
	})
	s := start(t, dir, runner)
	a := s.attach(t, dir)
	a.send(session.Command{Kind: session.Create, Agent: session.Claude, Path: dir, Model: "Opus", Thinking: "high"})
	c := a.expect(session.Created).Chat
	toggle := session.Command{Kind: session.ToggleFast, ID: c.ID, Model: c.Model}
	a.send(toggle)
	if changed := a.expect(session.Changed).Chat; changed.Speed != session.Fast || !changed.Empty() {
		t.Fatalf("unexpected blank chat after /fast: %+v", changed)
	}
	b := s.attach(t, dir)
	if len(b.state.Chats) != 0 {
		t.Fatal("/fast shared a blank composer")
	}
	a.send(prompt(c, "first"))
	working := a.expect(session.Changed).Chat
	b.expect(session.Created)
	a.send(prompt(working, "second"))
	a.expect(session.Changed)
	b.expect(session.Changed)
	b.send(toggle)
	for _, client := range []*terminal{a, b} {
		changed := client.expect(session.Changed).Chat
		if changed.Speed != session.Standard || changed.RunID != working.RunID || changed.Status != "working" ||
			changed.Model != c.Model || changed.Thinking != c.Thinking || changed.Mailbox == nil || changed.Mailbox.Count != 1 || len(changed.Messages) != 0 {
			t.Fatalf("/fast disturbed the run or queue: %+v", changed)
		}
	}
	close(finish)
	for {
		changed := a.expect(session.Changed).Chat
		if changed.RunID != working.RunID && changed.Status == "done" {
			break
		}
	}
	first, second := <-requests, <-requests
	if first.Speed != session.Fast || second.Speed != session.Standard || second.Prompt != "second" {
		t.Fatalf("got speeds %q then %q with %q", first.Speed, second.Speed, second.Prompt)
	}
	a.send(session.Command{Kind: session.QuitAll})
	a.expect(session.Stopped)
	s.wait(t)
	s = start(t, dir, runner)
	if saved := s.attach(t, dir).state.Chats[0]; saved.ID != c.ID || saved.Speed != session.Standard {
		t.Fatalf("lost speed on restart: %+v", saved)
	}
}

func TestToggleFastRejectsWrongHarnessOrModel(t *testing.T) {
	dir := t.TempDir()
	s := start(t, dir, testRunner(nil))
	a := s.attach(t, dir)
	c := a.create(session.Pi)
	a.send(session.Command{Kind: session.ToggleFast, ID: c.ID, Model: c.Model})
	a.expect(session.Failure)
	a.send(session.Command{Kind: session.Discard, ID: c.ID})
	a.expect(session.Deleted)
	c = a.create(session.Codex)
	a.send(session.Command{Kind: session.ToggleFast, ID: c.ID, Model: "previous"})
	a.expect(session.Failure)
}

func TestDetachApprovalResumeAndShutdown(t *testing.T) {
	dir := t.TempDir()
	requests := make(chan harness.Request, 2)
	started := make(chan struct{})
	runner := testRunner(func(ctx context.Context, r harness.Request, emit func(harness.Event)) error {
		requests <- r
		if r.SessionID != "" {
			close(started)
			<-ctx.Done()
			return ctx.Err()
		}
		emit(harness.Event{Kind: "session", SessionID: "claude-resume"})
		emit(harness.Event{Kind: "text", Text: "Hello"})
		if !r.Approve(session.Approval{Title: "Allow Edit?", Reason: "Fix a typo", Text: "Edit file"}) {
			return errors.New("declined")
		}
		emit(harness.Event{Kind: "text", Text: " world"})
		return nil
	})
	s := start(t, dir, runner)
	a := s.attach(t, dir)
	if len(a.state.Chats) != 0 {
		t.Fatal("welcome must not create a session")
	}
	a.send(session.Command{Kind: session.Create, Path: dir, Agent: session.Claude, Model: "Sonnet", Thinking: "off"})
	a.expect(session.Failure)
	a.send(session.Command{Kind: session.Create, Path: dir, Agent: session.Pi, Model: "test", Speed: session.Fast})
	a.expect(session.Failure)
	a.send(session.Command{Kind: session.Create, Path: dir, Agent: session.Codex, Model: "test", Speed: "unknown"})
	a.expect(session.Failure)
	a.send(session.Command{Kind: session.Create, Path: dir, Agent: session.Claude, Model: "Opus", Thinking: "high", Speed: session.Fast})
	chat := a.expect(session.Created).Chat
	if chat.ApprovalMode != session.NoApprovals {
		t.Fatal("new Claude chats should start in No approvals")
	}
	a.send(session.Command{Kind: session.SetApprovalMode, ID: chat.ID, ApprovalMode: session.Ask})
	if changed := a.expect(session.Changed).Chat; changed.ApprovalMode != session.Ask || !changed.Empty() {
		t.Fatal("switching to Ask should keep an empty composer private")
	}
	a.send(prompt(chat, "hello"))
	working := a.expect(session.Changed).Chat
	if working.Status != "working" || working.Title != "hello" || working.RunStartedAt.IsZero() {
		t.Fatalf("prompt not accepted: %+v", working)
	}
	if !working.LastUsedAt.Equal(working.RunStartedAt) {
		t.Fatal("accepted prompt did not advance last use")
	}
	pending := a.expect(session.Changed).Chat
	if pending.Approval == nil || pending.SessionID != "claude-resume" {
		t.Fatalf("missing approval: %+v", pending)
	}
	// The native resume link and prompt are durable before completion.
	db, err := sql.Open("sqlite", s.path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var count int
	if err := db.QueryRow(`SELECT count(*) FROM messages JOIN chats ON chats.id=chat_id WHERE session_id='claude-resume' AND text='hello' AND status='working'`).Scan(&count); err != nil || count != 1 {
		t.Fatalf("saved prompt count=%d: %v", count, err)
	}
	a.send(session.Command{Kind: session.Preferences, ID: chat.ID, Draft: &session.Draft{Text: "follow up", Cursor: 9}, SidebarWidth: 42})
	a.send(session.Command{Kind: session.Pin, ID: chat.ID, Enabled: true})
	a.expect(session.Changed)
	a.Close()
	b := s.attach(t, "/other")
	got := b.state.Chats[0]
	if got.Status != "working" || got.Approval == nil || *got.Approval != *pending.Approval || got.Approval.Reason != "Fix a typo" || got.Messages[1].Text != "Hello" || got.Draft != "follow up" || b.state.SidebarWidth != 42 || got.PinNumber != 1 {
		t.Fatalf("lost live state: %+v", got)
	}
	if !got.RunStartedAt.Equal(working.RunStartedAt) || got.RunStep != "Writing reply" {
		t.Fatalf("reattaching during approval lost run activity: %+v", got)
	}
	steer := prompt(&got, "redirect")
	steer.Kind = session.Steer
	b.send(steer)
	if e := b.expect(session.Failure); !strings.Contains(e.Notice, "approval") {
		t.Fatal(e.Notice)
	}
	decision := session.Command{Kind: session.Decide, ID: got.ID, RunID: got.RunID, ApprovalID: got.Approval.ID, Enabled: true}
	b.send(decision)
	b.expect(session.Changed)
	if delta := b.expect(session.Changed).Chat.Messages; len(delta) != 1 || delta[0].Text != " world" {
		t.Fatalf("wrong delta: %+v", delta)
	}
	finished := b.expect(session.Changed).Chat
	if !finished.LastUsedAt.Equal(working.RunStartedAt) {
		t.Fatal("a reply or draft edit changed the last prompt time")
	}
	if finished.Status != "done" || !finished.Unread || finished.Approval != nil || !finished.RunStartedAt.IsZero() || finished.RunStep != "" {
		t.Fatalf("not complete: %+v", finished)
	}
	b.send(decision)
	b.expect(session.Failure)
	b.send(session.Command{Kind: session.QuitAll})
	b.expect(session.Stopped)
	s.wait(t)
	s = start(t, dir, runner)
	c := s.attach(t, dir)
	d := s.attach(t, dir)
	resumed := c.state.Chats[0]
	if len(resumed.Messages) != 4 || resumed.Messages[2].Text != "Allowed once." || resumed.SessionID != "claude-resume" || resumed.Draft != "follow up" {
		t.Fatalf("restart: %+v", resumed)
	}
	c.send(prompt(&resumed, "follow up"))
	c.expect(session.Changed)
	d.expect(session.Changed)
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("resume not started")
	}
	first, second := <-requests, <-requests
	if first.ApprovalMode != session.Ask || second.ApprovalMode != session.Ask || resumed.ApprovalMode != session.Ask {
		t.Fatal("the first turn and resumed chat should honor the user's Ask setting")
	}
	if first.Thinking != "high" || second.Thinking != "high" {
		t.Fatalf("thinking level lost across restart: %q then %q", first.Thinking, second.Thinking)
	}
	if first.Speed != session.Fast || resumed.Speed != session.Fast || second.Speed != session.Fast {
		t.Fatalf("fast mode lost across restart: %q, %q, %q", first.Speed, resumed.Speed, second.Speed)
	}
	if first.Directory != dir || second.SessionID != "claude-resume" || second.Prompt != "follow up" {
		t.Fatalf("bad resume %+v", second)
	}
	d.send(session.Command{Kind: session.QuitAll})
	c.expect(session.Stopped)
	d.expect(session.Stopped)
	s.wait(t)
	s = start(t, dir, runner)
	if status := s.attach(t, dir).state.Chats[0].Status; status != "cancelled" {
		t.Fatalf("shutdown left status %s", status)
	}
}

func TestConcurrentStreamsAndApprovals(t *testing.T) {
	dir := t.TempDir()
	s := start(t, dir, testRunner(func(ctx context.Context, r harness.Request, emit func(harness.Event)) error {
		emit(harness.Event{Kind: "session", SessionID: fmt.Sprint(r.Agent)})
		if !r.Approve(session.Approval{Text: "Edit " + r.Prompt}) {
			return ctx.Err()
		}
		for range 300 {
			emit(harness.Event{Kind: "text", Text: "x"})
		}
		return nil
	}))
	c := s.attach(t, dir)
	var pending [session.AgentCount]*session.Chat
	for i := range session.Agents {
		chat := c.create(i)
		c.send(session.Command{Kind: session.SetApprovalMode, ID: chat.ID, ApprovalMode: session.Ask})
		c.expect(session.Changed)
		c.send(prompt(chat, session.Agents[i].Name))
		c.expect(session.Changed)
		pending[i] = c.expect(session.Changed).Chat
	}
	for i, chat := range pending {
		if chat.Approval == nil {
			t.Fatal("missing approval")
		}
		cmd := session.Command{Kind: session.Decide, ID: chat.ID, RunID: chat.RunID, ApprovalID: chat.Approval.ID, Enabled: i == session.Pi}
		if i == session.Codex {
			cmd.Kind = session.Cancel
		}
		c.send(cmd)
	}
	for done := 0; done < session.AgentCount; {
		e := c.expect(session.Changed)
		if e.Chat.Status != "working" {
			done++
		}
	}
	for i, got := range s.attach(t, dir).state.Chats {
		if got.Approval != nil || got.SessionID != fmt.Sprint(i) {
			t.Fatalf("wrong run %+v", got)
		}
		last := got.Messages[len(got.Messages)-1].Text
		switch i {
		case session.Claude:
			if got.Status != "done" || last != "Request declined." {
				t.Fatal(got)
			}
		case session.Codex:
			if got.Status != "cancelled" {
				t.Fatal(got)
			}
		case session.Pi:
			if last != strings.Repeat("x", 300) {
				t.Fatal("lost streamed output")
			}
		}
	}
}

func TestDeleteActiveChatOnlyCancelsAfterCommit(t *testing.T) {
	var stopped atomic.Bool
	dir := t.TempDir()
	s := start(t, dir, testRunner(func(ctx context.Context, r harness.Request, emit func(harness.Event)) error {
		emit(harness.Event{Kind: "text", Text: "running"})
		<-ctx.Done()
		stopped.Store(true)
		emit(harness.Event{Kind: "text", Text: "late"})
		return ctx.Err()
	}))
	c := s.attach(t, dir)
	chat := c.create(session.Claude)
	c.send(prompt(chat, "Delete me"))
	active := c.expect(session.Changed).Chat
	c.expect(session.Changed)
	db, err := sql.Open("sqlite", s.path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec(`CREATE TRIGGER fail BEFORE DELETE ON chats BEGIN SELECT RAISE(ABORT, 'busy'); END`); err != nil {
		t.Fatal(err)
	}
	cmd := session.Command{Kind: session.Delete, ID: active.ID, RunID: active.RunID}
	c.send(cmd)
	if e := c.expect(session.Failure); !strings.Contains(e.Notice, "busy") || stopped.Load() {
		t.Fatalf("rollback: %+v", e)
	}
	if _, err = db.Exec(`DROP TRIGGER fail`); err != nil {
		t.Fatal(err)
	}
	c.send(cmd)
	c.expect(session.Deleted)
	var count int
	if err := db.QueryRow(`SELECT (SELECT count(*) FROM chats)+(SELECT count(*) FROM messages)+(SELECT count(*) FROM app_state WHERE key='selected_chat')`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("deletion not durable: %d %v", count, err)
	}
	c.send(session.Command{Kind: session.QuitAll})
	s.wait(t)
	if !stopped.Load() {
		t.Fatal("agent not cancelled")
	}
	s = start(t, dir, harness.Local{})
	c = s.attach(t, dir)
	if len(c.state.Chats) != 0 || c.create(session.Claude).ID != 2 {
		t.Fatal("chat restored or ID reused")
	}
}

func TestEmptyChatsArePrivateUntilUsed(t *testing.T) {
	dir := t.TempDir()
	s := start(t, dir, testRunner(func(context.Context, harness.Request, func(harness.Event)) error { return nil }))
	owner := s.attach(t, dir)
	observer := s.attach(t, dir)
	owner.send(session.Command{Kind: session.Create, Path: dir, Agent: session.Pi, Model: "my-model"})
	blank := owner.expect(session.Created).Chat
	owner.send(session.Command{Kind: session.Preferences, ID: blank.ID, Draft: &session.Draft{Text: "  "}})
	if len(s.attach(t, dir).state.Chats) != 0 {
		t.Fatal("other terminals restored a blank session")
	}
	owner.send(prompt(blank, "first prompt\nextra details"))
	owner.send(session.Command{Kind: session.Discard, ID: blank.ID})
	if got := observer.expect(session.Created).Chat; got.Title != "first prompt" || got.Model != "my-model" || len(got.Messages) != 1 {
		t.Fatalf("observer saw an empty or incomplete session: %+v", got)
	}
	owner.expect(session.Changed)
	if got := owner.expect(session.Changed).Chat; got.Status != "done" {
		t.Fatal("discard cancelled an accepted prompt")
	}
	owner.create(session.Claude)
	owner.Close()
	reconnected := s.attach(t, dir)
	if got := reconnected.state.Chats; len(got) != 1 || got[0].ID != blank.ID || len(got[0].Messages) != 1 {
		t.Fatalf("unexpected history on reconnect: %+v", got)
	}
}

func TestClearingOnlyDraftWithdrawsChat(t *testing.T) {
	dir := t.TempDir()
	s := start(t, dir, harness.Local{})
	c := s.attach(t, dir)
	other := s.attach(t, dir)
	blank := c.create(session.Codex)
	started := time.Now().UTC().Add(-time.Minute)
	draft := func(text string) {
		c.send(session.Command{Kind: session.Preferences, ID: blank.ID, Draft: &session.Draft{Text: text, Cursor: len(text), StartedAt: started}})
	}
	draft("uns")
	first := other.expect(session.Created).Chat
	if first.Draft != "uns" || first.Title != "uns" || !first.LastUsedAt.Equal(started) {
		t.Fatal("initial draft not shared")
	}
	started = time.Time{}
	draft("unsent")
	if got := other.expect(session.Changed).Chat; got.Title != "unsent" || got.Draft != "" || !got.LastUsedAt.Equal(first.LastUsedAt) {
		t.Fatalf("expected a title update without replacing the observer's draft: %+v", got)
	}
	c.send(session.Command{Kind: session.QuitAll})
	s.wait(t)
	s = start(t, dir, harness.Local{})
	c = s.attach(t, dir)
	if len(c.state.Chats) != 1 || c.state.Chats[0].Draft != "unsent" || c.state.Chats[0].Title != "unsent" {
		t.Fatal("draft not restored")
	}
	if got := c.state.Chats[0].LastUsedAt; !got.Equal(first.LastUsedAt) {
		t.Fatalf("restoring the draft moved its timestamp from %v to %v", first.LastUsedAt, got)
	}
	other = s.attach(t, dir)
	draft("")
	other.expect(session.Deleted)
	c.send(session.Command{Kind: session.Discard, ID: blank.ID})
	c.expect(session.Deleted)
	c.send(session.Command{Kind: session.QuitAll})
	s.wait(t)
	s = start(t, dir, harness.Local{})
	c = s.attach(t, dir)
	if len(c.state.Chats) != 0 || c.state.SelectedID != 0 || c.create(session.Pi).ID <= blank.ID {
		t.Fatalf("blank session or stale selection restored: %+v", c.state)
	}
}

func TestWorktree(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	for _, key := range []string{"CLAUDE_CONFIG_DIR", "CODEX_HOME", "PI_CODING_AGENT_DIR", "OMP_AGENT_DIR"} {
		t.Setenv(key, "")
	}
	dir := filepath.Join(t.TempDir(), "project")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	s := start(t, t.TempDir(), harness.Local{})
	c := s.attach(t, dir)
	cmd := session.Command{Kind: session.Create, Path: dir, Model: session.DefaultModel, Worktree: true}
	c.send(cmd)
	if e := c.expect(session.Failure); !strings.Contains(e.Notice, "Worktree") || len(s.attach(t, dir).state.Chats) != 0 {
		t.Fatalf("failed worktree created chat: %+v", e)
	}
	initTestRepo(t, dir)
	c.send(cmd)
	created := c.expect(session.Created).Chat
	checkWorktreePath(t, dir, created.Worktree)
	if branch := testGit(t, created.Worktree, "branch", "--show-current"); branch != "moshpit/"+filepath.Base(created.Worktree) {
		t.Fatalf("branch %q does not match worktree %q", branch, created.Worktree)
	}
	skill := filepath.Join(created.Worktree, ".omp", "skills", "local")
	if err := os.MkdirAll(skill, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(skill, "SKILL.md"), []byte("---\ndescription: Worktree only\n---\n"), 0600); err != nil {
		t.Fatal(err)
	}
	c.send(session.Command{Kind: session.ListSkills, ID: created.ID})
	event := c.expect(session.Skills)
	if event.ID != created.ID || !slices.Equal(event.Skills, []session.Skill{{Name: "local", Description: "Worktree only"}}) {
		t.Fatalf("expected only the worktree's skill metadata: %+v", event)
	}
}

func TestAgentFinishPreservesFailure(t *testing.T) {
	dir := t.TempDir()
	s := start(t, dir, testRunner(func(context.Context, harness.Request, func(harness.Event)) error {
		return errors.New("authentication required")
	}))
	c := s.attach(t, dir)
	c.send(prompt(c.create(session.Claude), "check"))
	c.expect(session.Changed)
	failed := c.expect(session.Changed).Chat
	if failed.Status != "error" || !strings.Contains(failed.Messages[0].Text, "authentication required") {
		t.Fatalf("missing failure: %+v", failed)
	}
}

func TestDraftAttachmentsAcrossRestartAndSend(t *testing.T) {
	dir := t.TempDir()
	runs := make(chan harness.Request, 1)
	runner := testRunner(func(_ context.Context, r harness.Request, _ func(harness.Event)) error {
		runs <- r
		return nil
	})
	s := start(t, dir, runner)
	c := s.attach(t, dir)
	chat := c.create(session.Codex)
	const draft = "[Image #1] [Text #2]"
	items := []session.Attachment{
		{ID: 1, Path: "/tmp/shot.png", Width: 7, Height: 8, Digest: "digest"},
		{ID: 2, Start: len("[Image #1] "), Text: strings.Repeat("example\n", 20)},
	}
	c.send(session.Command{Kind: session.Preferences, ID: chat.ID, Draft: &session.Draft{
		Text: draft, Cursor: len(draft), Attachments: &session.Attachments{Items: items},
	}})
	c.send(session.Command{Kind: session.Preferences, ID: chat.ID, Draft: &session.Draft{
		Text: draft + "!", Cursor: len(draft) + 1, ReuseAttachments: true,
	}})
	c.send(session.Command{Kind: session.QuitAll})
	c.expect(session.Stopped)
	s.wait(t)
	s = start(t, dir, runner)
	c = s.attach(t, dir)
	if len(c.state.Chats) != 1 || c.state.Chats[0].Draft != draft+"!" || !slices.Equal(c.state.Chats[0].Attachments.List(), items) {
		t.Fatalf("lost attachment draft: %+v", c.state.Chats)
	}
	cmd := prompt(&c.state.Chats[0], "[Image #1] "+items[1].Text)
	cmd.Draft = &session.Draft{Text: draft, Attachments: c.state.Chats[0].Attachments}
	cmd.Images = []session.Image{{MimeType: "image/png", Data: []byte("fixture")}}
	c.send(cmd)
	changed := c.expect(session.Changed).Chat
	if len(changed.Messages) != 1 || changed.Attachments != nil || changed.Draft != "" {
		t.Fatal("unexpected attachment metadata in the transcript")
	}
	c.expect(session.Changed)
	req := <-runs
	if len(req.Images) != 1 || string(req.Images[0].Data) != "fixture" || req.Images[0].MimeType != "image/png" || req.Prompt != cmd.Text {
		t.Fatalf("incorrect harness request: %+v", req)
	}
	c.send(session.Command{Kind: session.QuitAll})
	c.expect(session.Stopped)
	s.wait(t)
	s = start(t, dir, runner)
	if got := s.attach(t, dir).state.Chats[0]; got.Draft != "" || got.Attachments != nil {
		t.Fatal("sent attachments came back as a draft")
	}
}
