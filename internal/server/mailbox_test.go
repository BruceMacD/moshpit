package server

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"moshpit/internal/harness"
	"moshpit/internal/ipc"
	"moshpit/internal/session"
	"moshpit/internal/store"
)

func TestMailboxOrderAndSteeringAcrossDetach(t *testing.T) {
	dir := t.TempDir()
	requests := make(chan harness.Request, 6)
	release := make(chan struct{})
	s := start(t, dir, testRunner(func(ctx context.Context, req harness.Request, emit func(harness.Event)) error {
		requests <- req
		if req.Prompt == "first" {
			emit(harness.Event{Kind: "session", SessionID: "thread"})
			select {
			case input := <-req.Steer:
				if input.Text != "direction" {
					t.Error(input.Text)
				}
				emit(harness.Event{Kind: "steered"})
			case <-ctx.Done():
				return ctx.Err()
			}
			select {
			case <-release:
			case <-ctx.Done():
				return ctx.Err()
			}
		}
		emit(harness.Event{Kind: "text", Text: "answer " + req.Prompt})
		return nil
	}))
	ui := s.attach(t, dir)
	c := ui.create(session.Codex)
	ui.send(prompt(c, "first"))
	nextRequest(t, requests)
	c = ui.awaitChat(c.ID, "working")
	second := prompt(c, "second")
	second.Images = []session.Image{{MimeType: "image/png", Data: []byte("screenshot")}}
	ui.send(second)
	ui.send(prompt(c, "third"))
	ui.send(prompt(c, "drop"))
	for c.Mailbox == nil || c.Mailbox.Count != 3 {
		c = ui.awaitChat(c.ID, "working")
	}
	if c.Mailbox.Preview != "drop" || c.Mailbox.Items != nil {
		t.Fatal(c.Mailbox)
	}
	ui.send(session.Command{Kind: session.Unqueue, ID: c.ID, QueuedID: c.Mailbox.LastID})
	if got := ui.awaitChat(c.ID, "working"); got.Mailbox.Count != 2 || got.Mailbox.Preview != "third" {
		t.Fatal(got)
	}
	steer := prompt(c, "direction")
	steer.Kind = session.Steer
	ui.send(steer)
	for {
		update := ui.awaitChat(c.ID, "working")
		if update.RunID != c.RunID {
			t.Fatal("steering started another run")
		}
		if len(update.Messages) > 0 && update.Messages[0].Text == "direction" {
			break
		}
	}
	ui.send(session.Command{Kind: session.Preferences, ID: c.ID, Draft: &session.Draft{Text: "later", Cursor: 5}})
	ui.send(session.Command{Kind: session.Pin, ID: c.ID, Enabled: true})
	ui.expect(session.Changed)
	ui.Close()
	state := s.attach(t, dir)
	if got := state.state.Chats[0]; got.Mailbox.Count != 2 || got.Draft != "later" || got.Steering || got.Unread {
		t.Fatal(got)
	}
	state.Close()
	close(release)
	for _, want := range []string{"second", "third"} {
		req := nextRequest(t, requests)
		if req.SessionID != "thread" || req.Prompt != want {
			t.Fatalf("got %q in %q", req.Prompt, req.SessionID)
		}
		if want == "second" && (len(req.Images) != 1 || string(req.Images[0].Data) != "screenshot") {
			t.Fatal("lost queued image")
		}
	}
	ui = s.attach(t, dir)
	if ui.state.Chats[0].Status != "done" {
		ui.awaitChat(c.ID, "done")
	}
	final := s.attach(t, dir).state.Chats[0]
	if !final.Unread || final.Mailbox != nil || final.Draft != "later" || final.Cursor != 5 || len(requests) != 0 {
		t.Fatal(final)
	}
	var texts []string
	for _, m := range final.Messages {
		texts = append(texts, m.Text)
	}
	if !slices.Equal(texts, []string{"first", "direction", "answer first", "second", "answer second", "third", "answer third"}) {
		t.Fatal(texts)
	}
}

func TestUnconfirmedSteeringRestoresDraft(t *testing.T) {
	for _, outcome := range []string{"rejected", "ended"} {
		t.Run(outcome, func(t *testing.T) {
			dir := t.TempDir()
			s := start(t, dir, testRunner(func(ctx context.Context, req harness.Request, emit func(harness.Event)) error {
				if req.Prompt != "original" {
					t.Errorf("unexpected extra turn: %q", req.Prompt)
					return nil
				}
				select {
				case <-req.Steer:
					if outcome == "rejected" {
						emit(harness.Event{Kind: "steer_error", Text: "too late"})
					}
				case <-ctx.Done():
					return ctx.Err()
				}
				emit(harness.Event{Kind: "text", Text: "original answer"})
				return nil
			}))
			ui := s.attach(t, dir)
			c := ui.create(session.Codex)
			ui.send(prompt(c, "original"))
			c = ui.awaitChat(c.ID, "working")
			cmd := prompt(c, "change direction")
			cmd.Kind = session.Steer
			cmd.Draft = &session.Draft{Text: cmd.Text, Cursor: 6}
			ui.send(cmd)
			var failed bool
			for {
				var e session.Event
				if err := ui.in.Decode(&e); err != nil {
					t.Fatal(err)
				}
				if e.Kind == session.Failure {
					if e.Failed == nil || e.Failed.Kind != session.Steer || !strings.Contains(e.Notice, "unconfirmed") {
						t.Fatal(e)
					}
					failed = true
				}
				if e.Chat != nil && e.Chat.Status == "done" {
					break
				}
			}
			got := s.attach(t, dir).state.Chats[0]
			if !failed || got.Draft != cmd.Text || got.Cursor != 6 || got.RunID != c.RunID || got.Steering || got.Mailbox != nil ||
				len(got.Messages) != 2 || got.Messages[1].Text != "original answer" {
				t.Fatalf("failed=%t, chat=%+v", failed, got)
			}
		})
	}
}

func TestQueuedAndSteeredPeerReceipts(t *testing.T) {
	dir := t.TempDir()
	host := make(chan harness.Request, 1)
	release := make(chan struct{})
	s := start(t, dir, testRunner(func(ctx context.Context, req harness.Request, emit func(harness.Event)) error {
		switch {
		case req.Prompt == "host":
			host <- req
			<-ctx.Done()
			return ctx.Err()
		case strings.HasSuffix(req.Prompt, "first"):
			select {
			case input := <-req.Steer:
				if !strings.HasPrefix(input.Text, "[From Moshpit session ") || !strings.HasSuffix(input.Text, "redirect") {
					t.Error(input.Text)
				}
				emit(harness.Event{Kind: "steered"})
			case <-ctx.Done():
				return ctx.Err()
			}
			select {
			case <-release:
			case <-ctx.Done():
				return ctx.Err()
			}
		}
		emit(harness.Event{Kind: "text", Text: "reply " + req.Prompt})
		return nil
	}))
	ui := s.attach(t, dir)
	target := ui.create(session.Codex)
	ui.send(prompt(target, "initial"))
	ui.awaitChat(target.ID, "done")
	parent := ui.create(session.Pi)
	ui.send(prompt(parent, "host"))
	client := connectTools(t, nextRequest(t, host).MCP)
	send := func(text string) result {
		return invoke(t, client, "send_message", result{"session_id": target.ID, "text": text}, "")
	}
	first, second, third := send("first"), send("second"), send("third")
	if second["status"] != "queued" || third["queued"] != float64(2) {
		t.Fatal(second, third)
	}
	steer := result{"session_id": target.ID, "text": "redirect", "mode": "steer", "run_id": second["run_id"]}
	invoke(t, client, "send_message", steer, "no longer active")
	steer["run_id"] = first["run_id"]
	if got := invoke(t, client, "send_message", steer, ""); got["delivery"] != "steered" || got["run_id"] != first["run_id"] {
		t.Fatal(got)
	}
	// The runner never accepts this second correction. Timing out must
	// neither claim delivery nor enqueue another prompt.
	late := result{"session_id": target.ID, "text": "late", "mode": "steer", "run_id": first["run_id"], "timeout_secs": 1}
	if got := invoke(t, client, "send_message", late, ""); got["status"] != "timed_out" || got["delivery"] != "unconfirmed" || got["queued"] != float64(2) {
		t.Fatal(got)
	}
	close(release)
	for _, tc := range []struct {
		receipt result
		want    string
	}{{third, "third"}, {second, "second"}, {first, "first"}} {
		got := invoke(t, client, "wait_for_turn", result{"session_id": target.ID, "run_id": tc.receipt["run_id"]}, "")
		if got["status"] != "done" || got["reply"] != fmt.Sprintf("reply [From Moshpit session %d]\n\n%s", parent.ID, tc.want) {
			t.Fatal(got)
		}
	}
	invoke(t, client, "send_message", steer, "no longer active")
}

func TestRecoverQueuedTurnOnce(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "pit.db")
	db, err := store.Open(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	state := session.State{Projects: []session.Project{{Name: "test", Path: dir}}, Chats: []session.Chat{{
		ID: 1, Project: "test", ProjectPath: dir, Status: "working", RunID: 7, SessionID: "thread", Draft: "unsent",
		Messages: []session.Message{{Role: "user", Text: "interrupted"}},
		Receipts: []session.Receipt{{RunID: 7, SenderID: 3, Status: "working"}, {RunID: 8, SenderID: 3, Start: -1, Status: "queued"}},
		Mailbox:  session.NewMailbox([]session.QueuedPrompt{{RunID: 8, SenderID: 3, Text: "next"}}),
	}}}
	if err := db.Save(t.Context(), &state, 0); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	requests := make(chan harness.Request, 3)
	runner := testRunner(func(ctx context.Context, r harness.Request, emit func(harness.Event)) error {
		requests <- r
		emit(harness.Event{Kind: "text", Text: "ok"})
		return nil
	})
	s := start(t, dir, runner)
	req := nextRequest(t, requests)
	if req.Prompt != "[From Moshpit session 3]\n\nnext" || req.SessionID != "thread" {
		t.Fatal(req.Prompt)
	}
	ui := s.attach(t, dir)
	if ui.state.Chats[0].Status != "done" {
		ui.awaitChat(1, "done")
	}
	if err := ipc.Stop(dir); err != nil {
		t.Fatal(err)
	}
	s.wait(t)
	db, err = store.Open(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	state, err = db.Load(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	c := state.Chats[0]
	if c.Receipts[0].Status != "interrupted" || c.Receipts[1].Status != "done" || c.Receipts[1].Start != 1 || c.Mailbox != nil || c.Draft != "unsent" || c.RunID != 8 || len(requests) > 0 {
		t.Fatalf("incorrect recovery: %+v", c)
	}
}
