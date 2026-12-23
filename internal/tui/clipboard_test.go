package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"moshpit/internal/session"
)

func TestCopyLatestReply(t *testing.T) {
	t.Setenv("TERM_PROGRAM", "rex")
	m := resized(testModel(), 32, 15)
	m.openSelectedChat()
	c := m.chat()
	const reply = "**Fixed** the permissions issue and preserved the original spacing.\n\n```go\n\tfmt.Println(\"界\")\n```\n"
	c.Messages = []session.Message{
		{Role: "agent", Text: strings.Repeat("Earlier message\n", 20)},
		{Role: "tool", Text: "Run tests"},
		{Role: "agent", Text: reply},
		{Role: "notice", Text: "Finished"},
		{Role: "user", Text: "Next question"},
		{Role: "thinking", Text: "Thinking"},
		{Role: "result", Text: "Tool output"},
		{Role: "agent", Text: "  \n"},
	}
	c.Scroll = 0
	c.insert("  /copy  ")
	if got := terminalWrite(press(&m, "enter")); got != tea.SetClipboard(reply)() {
		t.Fatalf("unexpected clipboard write %v", got)
	}
	if c.Draft != "" || c.Cursor != 0 || m.focus != focusComposer || c.Scroll != 0 || m.copyFeedback == nil || m.copyFeedback.success != "Copied reply" {
		t.Fatal("copy should clear the command and preserve focus and scroll")
	}
	if len(m.outbox) != 1 || m.outbox[0].Kind != session.Preferences || m.outbox[0].Draft == nil || m.outbox[0].Draft.Text != "" {
		t.Fatalf("expected only a cleared draft, got %+v", m.outbox)
	}
}

func TestCopyWithoutReply(t *testing.T) {
	m := testModel()
	m.selected = 1 // Only a user message, even though another chat has replies.
	m.openSelectedChat()
	m.chat().insert("/copy")
	press(&m, "enter")
	if !strings.Contains(plainRows(m)[m.statusY()], "No agent reply to copy") || m.chat().Draft != "" || sent(m, session.Prompt, m.chat().ID) {
		t.Fatal("missing reply should give feedback without submitting the command")
	}
	m.chat().insert("/copy example")
	press(&m, "enter")
	if !sent(m, session.Prompt, m.chat().ID) {
		t.Fatal("only the standalone /copy command should be intercepted")
	}
}
