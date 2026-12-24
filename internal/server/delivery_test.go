package server

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"moshpit/internal/harness"
	"moshpit/internal/ipc"
	"moshpit/internal/session"
	"moshpit/internal/store"
)

func (c *terminal) awaitChat(id int, status string) *session.Chat {
	c.t.Helper()
	for {
		var e session.Event
		if err := c.in.Decode(&e); err != nil {
			c.t.Fatalf("waiting for chat %d to be %s: %v", id, status, err)
		}
		if e.Kind == session.Failure || e.Kind == session.Stopped {
			c.t.Fatalf("unexpected %s: %s", e.Kind, e.Notice)
		}
		if e.Chat != nil && e.Chat.ID == id && e.Chat.Status == status {
			return e.Chat
		}
	}
}

func nextRequest(t *testing.T, requests <-chan harness.Request) harness.Request {
	t.Helper()
	select {
	case req := <-requests:
		return req
	case <-time.After(3 * time.Second):
		t.Fatal("missing harness request")
		return harness.Request{}
	}
}

func TestDeliveryAfterDetach(t *testing.T) {
	dir := t.TempDir()
	requests := make(chan harness.Request, 4)
	finishParent, finishChild := make(chan struct{}), make(chan struct{})
	requestApproval := make(chan struct{})
	s := start(t, dir, testRunner(func(ctx context.Context, req harness.Request, emit func(harness.Event)) error {
		switch {
		case req.Prompt == "delegate":
			emit(harness.Event{Kind: "session", SessionID: "parent-thread"})
			requests <- req
			select {
			case <-finishParent:
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		case strings.HasSuffix(req.Prompt, "audit"):
			select {
			case <-requestApproval:
			case <-ctx.Done():
				return ctx.Err()
			}
			if !req.Approve(session.Approval{Text: "Read the test suite"}) {
				return errors.New("approval declined")
			}
			select {
			case <-finishChild:
			case <-ctx.Done():
				return ctx.Err()
			}
			emit(harness.Event{Kind: "thinking", Text: "private reasoning"})
			emit(harness.Event{Kind: "text", Text: "partial answer"})
			emit(harness.Event{Kind: "tool", Text: "private tool"})
			emit(harness.Event{Kind: "text", Text: "two missing tests"})
		default:
			requests <- req
			emit(harness.Event{Kind: "text", Text: "added both tests"})
		}
		return nil
	}))
	ui := s.attach(t, dir)
	parent := ui.create(session.Pi)
	ui.send(prompt(parent, "delegate"))
	initial := nextRequest(t, requests)
	client := connectTools(t, initial.MCP)
	child := invoke(t, client, "create_session", result{"prompt": "audit", "wait": true, "timeout_secs": 1}, "")
	if child["status"] != "timed_out" {
		t.Fatal(child)
	}
	close(requestApproval)
	receipt := result{"session_id": child["session_id"], "run_id": child["run_id"]}
	if got := invoke(t, client, "wait_for_turn", receipt, ""); got["status"] != "awaiting_approval" {
		t.Fatal(got)
	}
	ui.send(session.Command{Kind: session.Preferences, ID: parent.ID, Draft: &session.Draft{Text: "private draft", Cursor: 3}, Scroll: 7})
	ui.send(session.Command{Kind: session.SetModel, ID: parent.ID, Agent: session.Pi, Model: "new-model"})
	for ui.awaitChat(parent.ID, "working").Model != "new-model" {
	}
	close(finishParent)
	ui.awaitChat(parent.ID, "waiting")
	pending := s.attach(t, dir)
	target := pending.state.Chats[1]
	if target.Approval == nil || len(requests) > 0 {
		t.Fatal("parent resumed before the user answered the child's approval")
	}
	pending.Close()
	ui.send(session.Command{Kind: session.Decide, ID: target.ID, RunID: target.RunID, ApprovalID: target.Approval.ID, Enabled: true})
	ui.awaitChat(target.ID, "working")
	ui.Close()
	close(finishChild)

	req := nextRequest(t, requests)
	if req.Model != "new-model" || req.SessionID != "parent-thread" || req.Directory != dir ||
		req.MCP == nil || req.MCP.Token == initial.MCP.Token || req.Suggest != nil {
		t.Fatalf("wrong continuation: %+v", req)
	}
	label := fmt.Sprintf("session %.0f, run %.0f, done", child["session_id"], child["run_id"])
	if !strings.Contains(req.Prompt, label) || !strings.Contains(req.Prompt, "two missing tests") ||
		strings.Contains(req.Prompt, "private") || strings.Contains(req.Prompt, "partial") {
		t.Fatalf("unexpected child result: %q", req.Prompt)
	}
	ui = s.attach(t, dir)
	if ui.state.Chats[0].Status != "done" {
		ui.awaitChat(parent.ID, "done")
	}
	state := s.attach(t, dir).state
	got := state.Chats[0]
	if got.Draft != "private draft" || got.Cursor != 3 || got.Scroll != 7 || state.SelectedID != parent.ID ||
		len(got.Messages) != 3 || got.Messages[1].Text != req.Prompt || got.Messages[2].Text != "added both tests" ||
		state.LastRunID != 3 || !got.Unread {
		t.Fatalf("unexpected parent after delivery: %+v", got)
	}
}

func TestDeliveryBatchesUncollectedResults(t *testing.T) {
	dir := t.TempDir()
	requests := make(chan harness.Request, 5)
	release := make(chan struct{})
	s := start(t, dir, testRunner(func(ctx context.Context, req harness.Request, emit func(harness.Event)) error {
		switch {
		case req.Prompt == "parent":
			requests <- req
			select {
			case <-release:
			case <-ctx.Done():
				return ctx.Err()
			}
		case strings.HasPrefix(req.Prompt, "[From Moshpit"):
			if strings.HasSuffix(req.Prompt, "failed") {
				return errors.New("fixture error")
			}
			_, task, _ := strings.Cut(req.Prompt, "\n\n")
			emit(harness.Event{Kind: "text", Text: task + " reply"})
		default:
			requests <- req
		}
		return nil
	}))
	ui := s.attach(t, dir)
	parent := ui.create(session.Pi)
	ui.send(prompt(parent, "parent"))
	client := connectTools(t, nextRequest(t, requests).MCP)
	create := func(task string, wait bool) result {
		t.Helper()
		return invoke(t, client, "create_session", result{"prompt": task, "wait": wait}, "")
	}
	if got := create("inline", true); got["reply"] != "inline reply" {
		t.Fatal(got)
	}
	waited := create("collected", false)
	for range 2 {
		r := invoke(t, client, "wait_for_turn", result{"session_id": waited["session_id"], "run_id": waited["run_id"]}, "")
		if r["reply"] != "collected reply" {
			t.Fatal(r)
		}
	}
	first := create("first", false)
	ui.awaitChat(int(first["session_id"].(float64)), "done")
	// A later peer prompt to this same child must neither replace nor
	// duplicate its delegated result.
	invoke(t, client, "send_message", result{"session_id": first["session_id"], "text": "peer"}, "")
	ui.awaitChat(int(first["session_id"].(float64)), "done")
	other := create("failed", false)
	ui.awaitChat(int(other["session_id"].(float64)), "error")
	if len(requests) != 0 {
		t.Fatal("resumed a busy parent")
	}
	close(release)
	req := nextRequest(t, requests)
	ui.awaitChat(parent.ID, "done")
	if strings.Count(req.Prompt, "first reply") != 1 || !strings.Contains(req.Prompt, "fixture error") ||
		strings.Contains(req.Prompt, "inline") || strings.Contains(req.Prompt, "collected") || strings.Contains(req.Prompt, "peer") {
		t.Fatalf("wrong batch %q", req.Prompt)
	}
	state := s.attach(t, dir).state
	if len(state.Chats[0].Messages) != 2 || state.LastRunID != 7 || len(requests) != 0 {
		t.Fatalf("duplicate delivery: %+v", state.Chats[0])
	}
}

func TestCancelParentDisarmsDelivery(t *testing.T) {
	for _, action := range []string{"cancel run", "cancel wait", "delete child", "delete parent"} {
		t.Run(action, func(t *testing.T) {
			dir := t.TempDir()
			started := make(chan harness.Request, 3)
			releaseParent, releaseChild := make(chan struct{}), make(chan struct{})
			s := start(t, dir, testRunner(func(ctx context.Context, req harness.Request, emit func(harness.Event)) error {
				release := releaseChild
				if req.Prompt == "delegate" {
					started <- req
					release = releaseParent
				} else if !strings.HasSuffix(req.Prompt, "task") {
					t.Errorf("unexpected continuation: %s", req.Prompt)
					return nil
				}
				select {
				case <-release:
					return nil
				case <-ctx.Done():
					return ctx.Err()
				}
			}))
			ui := s.attach(t, dir)
			parent := ui.create(session.Pi)
			ui.send(prompt(parent, "delegate"))
			client := connectTools(t, nextRequest(t, started).MCP)
			child := invoke(t, client, "create_session", result{"prompt": "task"}, "")
			status := "working"
			if action != "cancel run" {
				status = "waiting"
				close(releaseParent)
			}
			active := ui.awaitChat(parent.ID, status)
			childID := int(child["session_id"].(float64))
			switch action {
			case "delete child":
				ui.send(session.Command{Kind: session.Delete, ID: childID, RunID: int(child["run_id"].(float64))})
				ui.expect(session.Deleted)
				ui.awaitChat(parent.ID, "done")
			case "delete parent":
				ui.send(session.Command{Kind: session.Delete, ID: parent.ID, RunID: active.RunID})
				ui.expect(session.Deleted)
			default:
				ui.send(session.Command{Kind: session.Cancel, ID: parent.ID, RunID: active.RunID})
				ui.awaitChat(parent.ID, "cancelled")
			}
			close(releaseChild)
			if action != "delete child" {
				ui.awaitChat(childID, "done")
			}
			state := s.attach(t, dir).state
			if state.LastRunID != 2 || state.Chats[0].Status == "waiting" {
				t.Fatalf("unexpected state after %s: %+v", action, state)
			}
		})
	}
}

func TestRecoverPendingDeliveryOnce(t *testing.T) {
	dir := t.TempDir()
	db, err := store.Open(t.Context(), filepath.Join(dir, "pit.db"))
	if err != nil {
		t.Fatal(err)
	}
	// Simulate a crash after the child's reply committed, while the
	// parent was busy. A second child was still working at the crash.
	state := session.State{Projects: []session.Project{{Name: "project", Path: dir}}, Chats: []session.Chat{
		{ID: 1, RunID: 1, Status: "working", Messages: []session.Message{{Role: "user", Text: "parent"}}},
		{ID: 2, ParentID: 1, RunID: 3, Status: "done", Messages: []session.Message{
			{Role: "user", Text: "task"}, {Role: "agent", Text: "original result"}, {Role: "user", Text: "follow-up"}, {Role: "agent", Text: "later reply"}},
			Receipts: []session.Receipt{{RunID: 2, SenderID: 1, End: 2, Status: "done", PendingDelivery: true}, {RunID: 3, SenderID: 1, Start: 2, End: 4, Status: "done"}}},
		{ID: 3, ParentID: 1, RunID: 4, Status: "working", Messages: []session.Message{{Role: "user", Text: "slow"}},
			Receipts: []session.Receipt{{RunID: 4, SenderID: 1, Status: "working", PendingDelivery: true}}},
	}}
	for i := range state.Chats {
		state.Chats[i].Project, state.Chats[i].ProjectPath = "project", dir
	}
	if err := db.Save(t.Context(), &state, 0); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	requests := make(chan harness.Request, 3)
	runner := testRunner(func(ctx context.Context, req harness.Request, emit func(harness.Event)) error {
		requests <- req
		return nil
	})
	s := start(t, dir, runner)
	req := nextRequest(t, requests)
	if !strings.Contains(req.Prompt, "original result") || !strings.Contains(req.Prompt, "interrupted") || strings.Contains(req.Prompt, "later reply") {
		t.Fatalf("recovery returned wrong reply: %q", req.Prompt)
	}
	ui := s.attach(t, dir)
	if ui.state.Chats[0].Status != "done" {
		ui.awaitChat(1, "done")
	}
	if err := ipc.Stop(dir); err != nil {
		t.Fatal(err)
	}
	s.wait(t)
	restored := start(t, dir, runner).attach(t, dir).state
	if restored.LastRunID != 5 || len(restored.Chats[0].Messages) != 2 || len(requests) != 0 {
		t.Fatalf("redelivered after restart: %+v", restored)
	}
}
