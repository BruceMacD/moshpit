package main

import (
	"context"
	"strings"
	"testing"
)

func TestDeleteChatConfirmation(t *testing.T) {
	m := testModel()
	m.focus = focusComposer
	press(&m, "d")
	if m.showDelete || m.chat().draft != "d" {
		t.Fatal("d should type in the composer")
	}
	press(&m, "tab")
	press(&m, "d")
	screen := strings.Join(plainRows(m), "\n")
	for _, want := range []string{"Stop run and delete chat?", m.chat().title, "y Delete", "Esc Cancel"} {
		if !strings.Contains(screen, want) {
			t.Fatalf("missing %q\n%s", want, screen)
		}
	}
	press(&m, "down")
	press(&m, "enter")
	if !m.showDelete || m.selected != 0 || len(m.chats) != 4 {
		t.Fatal("confirmation should lock selection and require an explicit y")
	}
	press(&m, "esc")
	if m.showDelete || m.chat().draft != "d" || len(m.chats) != 4 {
		t.Fatal("cancel lost the draft")
	}
	m = resized(m, 32, 14)
	press(&m, "delete")
	if !strings.Contains(strings.Join(plainRows(m), "\n"), "y Delete") {
		t.Fatal("missing confirmation on a narrow screen")
	}
	click(&m, 0, 0)
	if m.showDelete || len(m.chats) != 4 {
		t.Fatal("clicking outside should cancel")
	}
	// Sidebar order is 1, 3, 2, 4. Deleting 3 should select 2.
	m.chats[2].pinned = true
	press(&m, "down")
	press(&m, "d")
	press(&m, "y")
	if m.chat().id != 2 || len(m.chats) != 3 || m.showDelete {
		t.Fatal("did not select the next visible chat")
	}
}

func TestDeleteChatPersistsAcrossRestart(t *testing.T) {
	s := openTestStore(t)
	load := func() persistentModel {
		m, err := newPersistentModel(t.Context(), "/repo", s)
		if err != nil {
			t.Fatal(err)
		}
		return m
	}
	m := load()
	for _, draft := range []string{"keep", "remove"} {
		m.createChat()
		m.chat().insert(draft)
		m.chat().messages = []message{{"user", draft}}
	}
	if err := m.Close(); err != nil {
		t.Fatal(err)
	}
	for remaining := 1; remaining >= 0; remaining-- {
		m = load()
		for _, key := range []string{"d", "y"} {
			updated, _ := m.Update(keyPress(key))
			m = updated.(persistentModel)
		}
		if m.saveErr != nil {
			t.Fatal(m.saveErr)
		}
		// The deletion must be durable before the next save tick or shutdown.
		reopened := load()
		if len(reopened.chats) != remaining {
			t.Fatalf("reopened with %d chats, want %d", len(reopened.chats), remaining)
		}
		if remaining == 1 && (reopened.chat().draft != "keep" || reopened.chat().messages[0].text != "keep") {
			t.Fatal("wrong chat survived")
		}
		var messages, selected int
		if err := s.db.QueryRow(`SELECT (SELECT count(*) FROM messages),
			(SELECT count(*) FROM app_state WHERE key='selected_chat')`).Scan(&messages, &selected); err != nil {
			t.Fatal(err)
		}
		if messages != remaining || selected != remaining {
			t.Fatalf("found %d messages and %d selections after deletion", messages, selected)
		}
	}
	if !strings.Contains(strings.Join(plainRows(resized(m.model, 80, 24)), "\n"), "Welcome to Orchestra") {
		t.Fatal("deleting the last chat should show welcome")
	}
	m = load()
	m.createChat()
	if m.chat().id != 3 {
		t.Fatal("reused a deleted session number")
	}
}

func TestDeleteActiveChatOnlyCancelsAfterCommit(t *testing.T) {
	s := openTestStore(t)
	m, err := newPersistentModel(t.Context(), "/repo", s)
	if err != nil {
		t.Fatal(err)
	}
	m.createChat()
	m.createChat()
	m.focus = focusSidebar
	m.chat().status = "working"
	m.chat().runID = 7
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	events := make(chan harnessEvent)
	m.streams[7] = &agentStream{events: events, cancel: cancel}
	m.save()
	if _, err := s.db.Exec(`CREATE TRIGGER fail BEFORE DELETE ON chats BEGIN SELECT RAISE(ABORT, 'busy'); END`); err != nil {
		t.Fatal(err)
	}
	confirm := func() {
		for _, key := range []string{"d", "y"} {
			updated, _ := m.Update(keyPress(key))
			m = updated.(persistentModel)
		}
	}
	confirm()
	if m.saveErr == nil || len(m.chats) != 2 || m.chat().runID != 7 || ctx.Err() != nil || m.showDelete {
		t.Fatal("failed deletion should restore the selected chat and leave the agent running")
	}
	if _, err := s.db.Exec(`DROP TRIGGER fail`); err != nil {
		t.Fatal(err)
	}
	confirm()
	if m.saveErr != nil || len(m.chats) != 1 || ctx.Err() == nil {
		t.Fatal("expected the deleted run to stop")
	}
	close(events)
	updated, drain := m.model.Update(agentEventMsg{runID: 7, events: []harnessEvent{{kind: "text", text: "late"}}})
	if drain == nil {
		t.Fatal("lost the completion of the cancelled stream")
	}
	updated, _ = updated.Update(drain())
	m.model = updated.(model)
	if len(m.streams) != 0 || len(m.chat().messages) != 0 {
		t.Fatal("late events leaked into the remaining chat")
	}
}
