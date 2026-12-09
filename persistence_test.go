package main

import (
	"context"
	"testing"
)

type fakeHarness struct{}

func (fakeHarness) run(context.Context, harnessRequest, func(harnessEvent)) error { return nil }
func (fakeHarness) cancel(int)                                                    {}

func TestPersistentModelRetainsNewClaudeSession(t *testing.T) {
	ctx := context.Background()
	s := openTestStore(t)
	persistent, err := newPersistentModel(ctx, "/repo", s)
	if err != nil {
		t.Fatal(err)
	}
	persistent.model.harness = fakeHarness{}
	persistent.model.focus = focusComposer
	for _, r := range "/new" {
		updated, _ := persistent.Update(keyPress(string(r)))
		persistent = updated.(persistentModel)
	}
	updated, _ := persistent.Update(keyPress("enter"))
	persistent = updated.(persistentModel)
	for range 4 {
		updated, _ = persistent.Update(keyPress("tab"))
		persistent = updated.(persistentModel)
	}
	updated, _ = persistent.Update(keyPress("enter"))
	persistent = updated.(persistentModel)
	if len(persistent.chats) != 5 {
		t.Fatalf("created %d chats", len(persistent.chats))
	}
	updated, _ = persistent.Update(keyPress("i"))
	persistent = updated.(persistentModel)
	for _, r := range "hello" {
		updated, _ := persistent.Update(keyPress(string(r)))
		persistent = updated.(persistentModel)
	}
	updated, _ = persistent.Update(keyPress("enter"))
	persistent = updated.(persistentModel)
	if persistent.saveErr != nil {
		t.Fatal(persistent.saveErr)
	}
	var title string
	if err := s.db.QueryRow(`SELECT title FROM chats WHERE id = 5`).Scan(&title); err != nil {
		t.Fatal("new chat was not saved before run: ", err)
	}
	updated, _ = persistent.Update(agentEventMsg{runID: persistent.chat().runID, event: harnessEvent{kind: "session", sessionID: "claude-resume"}})
	persistent = updated.(persistentModel)
	updated, _ = persistent.Update(agentEventMsg{runID: persistent.chat().runID, event: harnessEvent{kind: "text", text: "OK"}})
	persistent = updated.(persistentModel)
	updated, _ = persistent.Update(agentFinishedMsg{runID: persistent.chat().runID})
	persistent = updated.(persistentModel)
	if persistent.saveErr != nil {
		t.Fatal(persistent.saveErr)
	}
	if err := persistent.Close(); err != nil {
		t.Fatal(err)
	}
	var sessionID, status string
	if err := s.db.QueryRow(`SELECT session_id, status FROM chats WHERE id = 5`).Scan(&sessionID, &status); err != nil {
		t.Fatal(err)
	}
	if sessionID != "claude-resume" || status != "done" {
		t.Fatalf("saved session ID %q, status %q", sessionID, status)
	}
}
