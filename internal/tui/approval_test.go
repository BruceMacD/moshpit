package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"moshpit/internal/session"
)

func approvalModel() model {
	m := testModel()
	m.openSelectedChat()
	c := m.chat()
	c.insert("draft")
	c.Approval = &session.Approval{
		ID: 42, Title: "Run this command?", Reason: "Check the launch sequence?", Context: "In /tmp/demo",
		Text: "python3 - <<'PY'\n" + strings.Repeat("    print(42)\n", 60) + "print('last line')\nPY", IsCommand: true,
	}
	return m
}

func TestApprovalPreviewAndReview(t *testing.T) {
	m := approvalModel()
	c := m.chat()
	view := func() string { return strings.Join(plainRows(m), "\n") }
	screen := view()
	for _, want := range []string{"Run this command?", "Check the launch sequence?", "In /tmp/demo", "$ python3 - <<'PY'", "Ctrl+O View all", "Ctrl+Y Allow once", "Ctrl+N Deny", "draft"} {
		if !strings.Contains(screen, want) {
			t.Fatalf("missing %q in:\n%s", want, screen)
		}
	}
	if strings.Contains(screen, "last line") || strings.Count(screen, "print(42)") > 4 || m.View().Cursor == nil {
		t.Fatal("approval did not leave room for the conversation and composer")
	}
	press(&m, "ctrl+o")
	if m.View().Cursor != nil || !strings.Contains(view(), "Esc Back") || !strings.Contains(view(), "    print(42)") {
		t.Fatal("review did not start with the indented command")
	}
	press(&m, "enter")
	updated, _ := m.Update(tea.MouseWheelMsg{Button: tea.MouseWheelDown})
	m = updated.(model)
	if m.review == nil || m.review.scroll == 0 {
		t.Fatal("wheel didn't scroll approval")
	}
	updated, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnd})
	m = updated.(model)
	if !strings.Contains(view(), "last line") {
		t.Fatal("cannot reach end of approval")
	}
	press(&m, "esc")
	if c.Draft != "draft" || m.review != nil || c.Scroll != session.Latest || len(m.outbox) != 0 {
		t.Fatalf("review changed draft, scroll or run: %+v", m.outbox)
	}
	press(&m, "ctrl+o")
	press(&m, "ctrl+y")
	if len(m.outbox) != 1 || m.outbox[0].Kind != session.Decide || m.outbox[0].ApprovalID != 42 || !m.outbox[0].Enabled || m.review != nil {
		t.Fatalf("wrong decision %+v", m.outbox)
	}
}

func TestApprovalNarrowAndRemoteDecision(t *testing.T) {
	m := resized(approvalModel(), 32, 16)
	press(&m, "ctrl+o")
	for _, size := range [][2]int{{32, 16}, {24, 12}, {105, 32}} {
		m = resized(m, size[0], size[1])
		for _, row := range plainRows(m) {
			if ansi.StringWidth(row) != m.width {
				t.Fatalf("bad width in %q", row)
			}
		}
	}
	c := session.Chat(*m.chat())
	c.Approval = nil
	c.Messages = nil
	updated, _ := m.Update(session.Event{Kind: session.Changed, Chat: &c})
	m = updated.(model)
	if m.review != nil || m.View().Cursor == nil || m.chat().Draft != "draft" {
		t.Fatal("review survived another client's decision")
	}
}

func TestNarrowApprovalHeaderReturnsToChats(t *testing.T) {
	m := resized(approvalModel(), 32, 16)
	press(&m, "ctrl+o")
	if m.review == nil || !strings.Contains(plainRows(m)[5], "Run this command?") {
		t.Fatal("approval text should start below the header")
	}
	click(&m, 6, 1)
	if m.review != nil || m.focus != focusSidebar || m.chat().Draft != "draft" || m.chat().Approval == nil || len(m.outbox) != 0 {
		t.Fatal("All chats should leave the approval pending and the draft intact")
	}
}

func TestApprovalControlCharacters(t *testing.T) {
	m := approvalModel()
	m.chat().Approval.Text = "echo first\x1b[2J\necho second\rend"
	screen := strings.Join(plainRows(m), "\n")
	if !strings.Contains(screen, "echo first\\x1b[2J") || !strings.Contains(screen, "echo second\\rend") {
		t.Fatal("command bytes hidden or executed as display controls")
	}
}
