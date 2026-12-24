package tui

import (
	"strings"
	"testing"

	"moshpit/internal/session"

	"github.com/charmbracelet/x/ansi"
)

func TestGhostReply(t *testing.T) {
	m := testModel()
	m.openSelectedChat()
	c := m.chat()
	c.Status, c.Suggestion = "done", "Run the tests"
	rows := plainRows(m)
	if !strings.Contains(rows[m.composerInputY()], c.Suggestion) || !strings.Contains(rows[m.statusY()], "→ Accept") {
		t.Fatalf("missing inline suggestion or hint: %q", rows)
	}
	press(&m, "enter")
	if c.Draft != "" || c.Cursor != 0 || sent(m, session.Prompt, c.ID) {
		t.Fatal("Enter sent an unaccepted suggestion")
	}
	press(&m, "r")
	press(&m, "u")
	canvas := newCanvas(m.width, m.height, m.theme)
	m.composer(canvas)
	x, y := m.composerInputX(), m.composerInputY()
	if c.Draft != "ru" || canvas.inputX != x+2 || canvas.rows[y][x+2].text != "n" ||
		canvas.rows[y][x].style == canvas.rows[y][x+2].style {
		t.Fatal("typed prefix and ghost text should be distinct, with the cursor between them")
	}
	press(&m, "left")
	if m.replySuffix() != "" {
		t.Fatal("suggestion visible while editing the middle of a draft")
	}
	press(&m, "right")
	if c.Cursor != 2 || c.Draft != "ru" {
		t.Fatal("Right Arrow should move one character inside a draft")
	}
	press(&m, "right")
	if c.Draft != "run the tests" || c.Cursor != len(c.Draft) || sent(m, session.Prompt, c.ID) {
		t.Fatal("Right Arrow should complete the draft and preserve the user's casing")
	}
	if req := m.outbox[len(m.outbox)-1]; req.Draft == nil || req.Draft.Text != c.Draft {
		t.Fatal("accepted suggestion was not saved as a draft")
	}
	press(&m, "enter")
	if !sent(m, session.Prompt, c.ID) || m.replySuffix() != "" {
		t.Fatal("sending brought back the previous suggestion")
	}
}

func TestReplyVisibility(t *testing.T) {
	m := resized(testModel(), 24, 14)
	m.openSelectedChat()
	c := m.chat()
	c.Status, c.Suggestion = "done", "修复所有测试并重新运行完整的测试套件"
	row := plainRows(m)[m.composerInputY()]
	if ansi.StringWidth(row) != m.width || !strings.Contains(row, "修复") || !strings.Contains(row, "…") {
		t.Fatalf("wrong narrow preview: %q", row)
	}
	press(&m, "x")
	press(&m, "right")
	if m.replySuffix() != "" || c.Draft != "x" {
		t.Fatal("a different draft matched the suggestion")
	}
	press(&m, "backspace")
	press(&m, "tab")
	if m.focus != focusSidebar || c.Draft != "" || m.replySuffix() != "" {
		t.Fatal("Tab should leave the suggestion untouched and focus chats")
	}
	press(&m, "enter")
	press(&m, "esc")
	if m.focus != focusComposer || m.replySuffix() != "" || sent(m, session.Cancel, c.ID) {
		t.Fatal("Esc should only dismiss ghost text")
	}
	c.RunID++
	press(&m, "right")
	if c.Draft != c.Suggestion || c.Cursor != len(c.Draft) {
		t.Fatal("Right Arrow should fill the whole next suggestion")
	}
}

func TestLateReplyPreservesDraft(t *testing.T) {
	m := testModel()
	m.openSelectedChat()
	m.chat().insert("run ")
	next := session.Chat(*m.chat())
	next.Status, next.Messages, next.Suggestion = "done", nil, "Run tests"
	m.apply(session.Event{Kind: session.Changed, Chat: &next})
	if m.chat().Draft != "run " || m.replySuffix() != "tests" {
		t.Fatal("a delayed suggestion should match against the current draft")
	}
	m.completion = &completionMenu{loading: true}
	if m.replySuffix() != "" {
		t.Fatal("skill completion has priority over predictions")
	}
	m.completion = nil
	m.chat().Status = "working"
	if m.replySuffix() != "" {
		t.Fatal("a running turn cannot show a previous prediction")
	}
}
