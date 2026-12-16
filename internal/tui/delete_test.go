package tui

import (
	"pit/internal/session"
	"strings"
	"testing"
)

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
	// Sidebar order is 1, 3, 2, 4. Deleting 3 should select 2.
	m.chats[2].Pinned = true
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
