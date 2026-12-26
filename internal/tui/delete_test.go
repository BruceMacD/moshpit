package tui

import (
	"moshpit/internal/session"
	"strings"
	"testing"
)

func TestLeaveEmptyComposer(t *testing.T) {
	m := testModel()
	m.selected = 1
	press(&m, "n")
	pressStart(&m)
	acceptCreation(t, &m, session.Pi, "test/model", "/repo")
	if len(m.visibleChats()) != 4 || m.View().Cursor == nil {
		t.Fatal("blank composer should be editable but absent from history")
	}
	press(&m, "x")
	if visible := m.visibleChats(); len(visible) != 5 || visible[2] != m.selected {
		t.Fatalf("new draft should lead recent chats below unread and running chats: %v", visible)
	}
	press(&m, "backspace")
	press(&m, "esc")
	if m.focus != focusComposer || sent(m, session.Discard, 99) {
		t.Fatal("Esc should leave the blank composer open")
	}
	press(&m, "tab")
	if !sent(m, session.Discard, 99) || sent(m, session.Delete, 99) {
		t.Fatal("navigation should discard only a private blank composer")
	}
	m.apply(session.Event{Kind: session.Deleted, ID: 99, Self: true})
	if m.chat().ID != 2 || m.focus != focusSidebar || m.notice != "" {
		t.Fatal("did not return to previous chat")
	}

	m = resized(welcome("/repo"), 80, 24)
	pressStart(&m)
	acceptCreation(t, &m, session.Codex, "gpt-test", "/repo")
	press(&m, "tab")
	if !sent(m, session.Discard, 99) {
		t.Fatal("Tab left an empty chat in history")
	}
	m.apply(session.Event{Kind: session.Deleted, ID: 99, Self: true})
	if !m.form.open || len(m.chats) != 0 {
		t.Fatal("expected welcome after leaving the only blank chat")
	}
}

func TestDeleteChatConfirmation(t *testing.T) {
	m := testModel()
	m.focus = focusComposer
	press(&m, "d")
	if m.showDelete || m.chat().Draft != "d" {
		t.Fatal("d should type in the composer")
	}
	press(&m, "tab")
	press(&m, "d")
	screen := strings.Join(plainRows(m), "\n")
	for _, want := range []string{"Stop run and delete chat?", m.chat().Title, "y Delete", "Esc Cancel"} {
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
	if m.showDelete || m.chat().Draft != "d" || len(m.chats) != 4 {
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
	// Deleting the bottom pin should select the unread chat at the top of Recent.
	m.chats[2].PinNumber = 2
	press(&m, "down")
	press(&m, "d")
	press(&m, "y")
	if !sent(m, session.Delete, 3) || len(m.chats) != 4 {
		t.Fatal("deletion must await confirmation from the server")
	}
	m.apply(session.Event{Kind: session.Deleted, ID: 3})
	if m.chat().ID != 2 || len(m.chats) != 3 || m.showDelete {
		t.Fatal("did not select the next visible chat")
	}
}
