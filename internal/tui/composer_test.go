package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"moshpit/internal/session"
)

func TestComposerGrowsToFillPane(t *testing.T) {
	m := resized(testModel(), 24, 18)
	m.openSelectedChat()
	height := m.paneBottom() - transcriptTop + 1
	width := m.composerWidth()
	pasteDraft(&m, strings.Repeat("a", width-1))
	for n := 1; n <= height; n++ {
		if n > 1 {
			pasteDraft(&m, strings.Repeat("b", width))
		}
		layout := m.composerLayout()
		if len(layout.rows) != n || layout.rows[0].start != 0 || layout.cursorY != layout.y+n-1 {
			t.Fatalf("lost part of a %d-row draft: %+v", n, layout)
		}
	}
	if m.composerInputY() != transcriptTop || m.View().Cursor.Y != m.paneBottom() {
		t.Fatal("draft should occupy the whole pane before any text scrolls off")
	}
	press(&m, "x")
	if l := m.composerLayout(); len(l.rows) != height || l.rows[0].start != width || l.cursorY != m.paneBottom() {
		t.Fatalf("adding one row should scroll exactly one row: %+v", l)
	}
	press(&m, "backspace")
	if l := m.composerLayout(); l.rows[0].start != 0 || l.cursorY != m.paneBottom() {
		t.Fatalf("removing the last row should reveal the first: %+v", l)
	}
}

func TestScrollBackThroughDraft(t *testing.T) {
	m := resized(testModel(), 32, 16)
	m.openSelectedChat()
	height := m.paneBottom() - transcriptTop + 1
	m.chat().insert("first\n" + strings.Repeat("middle\n", height) + "last")
	x := m.composerInputX()
	next, _ := m.Update(tea.MouseWheelMsg{X: x, Y: m.paneBottom(), Button: tea.MouseWheelUp})
	m = next.(model)
	if got := strings.TrimSpace(plainRows(m)[transcriptTop]); got != "first" {
		t.Fatalf("wheel skipped the start of the draft: %q", got)
	}
	click(&m, x+2, transcriptTop)
	press(&m, "!")
	if !strings.HasPrefix(m.chat().Draft, "fi!rst\n") || m.View().Cursor.Y != transcriptTop {
		t.Fatal("editing the first line jumped to the end of the draft")
	}
	press(&m, "ctrl+e")
	if got := strings.TrimSpace(plainRows(m)[m.paneBottom()]); got != "last" {
		t.Fatalf("could not return to the end of the draft: %q", got)
	}
}

func TestLongDraftLeavesRoomForControls(t *testing.T) {
	m := resized(approvalModel(), 44, 18)
	m.chat().insert(strings.Repeat("\nmore", 24))
	screen := strings.Join(plainRows(m), "\n")
	if !strings.Contains(screen, "Run this command?") || !strings.Contains(screen, "View all") || m.View().Cursor == nil {
		t.Fatalf("long draft hid the approval or cursor:\n%s", screen)
	}
	m.chat().Approval = nil
	press(&m, " ")
	press(&m, "$")
	m.apply(skillResults(m.chat().ID))
	menu := m.completionLayout()
	if menu.rows == 0 || menu.y < transcriptTop || menu.y+menu.rows > m.View().Cursor.Y ||
		!strings.Contains(plainRows(m)[menu.y], "$code-review") {
		t.Fatalf("skill menu missing or covering cursor: %+v", menu)
	}
}

func TestComposerSoftWrap(t *testing.T) {
	m := resized(testModel(), 24, 24) // 16 input cells
	m.selected = 1
	m.openSelectedChat()
	check := func(column, row int, want ...string) {
		t.Helper()
		x, y := m.composerInputX(), m.composerInputY()
		cursor := m.View().Cursor
		if cursor == nil || cursor.X != x+column || cursor.Y != y+row {
			t.Fatalf("expected caret at (%d,%d), got %+v", x+column, y+row, cursor)
		}
		screen := plainRows(m)
		if m.composerHeight() != len(want) {
			t.Fatalf("wrong composer height for %q: %d", m.chat().Draft, m.composerHeight())
		}
		for i, text := range want {
			if strings.TrimSpace(screen[y+i]) != text {
				t.Fatalf("row %d = %q, want %q", i, screen[y+i], text)
			}
		}
	}
	pasteDraft(&m, "alpha beta gamm")
	press(&m, "a")
	check(0, 1, "alpha beta gamma", "")
	press(&m, "!")
	check(6, 1, "alpha beta", "gamma!")
	press(&m, "up")
	check(6, 0, "alpha beta", "gamma!")
	press(&m, "down")
	press(&m, "shift+enter")
	pasteDraft(&m, "next")
	check(4, 2, "alpha beta", "gamma!", "next")
	m = resized(m, 44, 24)
	check(4, 1, "alpha beta gamma!", "next")
	m = resized(m, 24, 24)
	press(&m, "enter")
	if cmd := m.outbox[len(m.outbox)-1]; cmd.Kind != session.Prompt || cmd.Text != "alpha beta gamma!\nnext" {
		t.Fatalf("soft wrapping altered the prompt: %+v", cmd)
	}
}

func TestComposerWrapWideGraphemesAndLongTokens(t *testing.T) {
	m := resized(testModel(), 24, 12)
	m.openSelectedChat()
	prefix := strings.Repeat("x", 14) + "e\u0301"
	m.chat().insert(prefix + "界abc")
	layout := m.composerLayout()
	if len(layout.rows) != 2 || layout.rows[0].text != prefix || layout.rows[1].text != "界abc" ||
		layout.cursorX != layout.x+5 || layout.cursorY != layout.y+1 {
		t.Fatalf("split a wide or combining character: %+v", layout)
	}
	click(&m, layout.x+2, layout.y+1)
	if m.chat().Cursor != len(prefix+"界") {
		t.Fatal("click missed the wrapped character")
	}
	press(&m, "left")
	if cursor := m.View().Cursor; cursor == nil || cursor.X != layout.x || cursor.Y != layout.y+1 {
		t.Fatalf("expected caret before the wrapped character, got %+v", cursor)
	}
	press(&m, "right")
	press(&m, "backspace")
	if m.chat().Draft != prefix+"abc" {
		t.Fatalf("backspace inserted or deleted a visual break: %q", m.chat().Draft)
	}
	press(&m, "ctrl+u")
	pasteDraft(&m, strings.Repeat("a", 16*12)+"end")
	for i := 12; i >= 0; i-- {
		if cursor := m.View().Cursor; cursor == nil || cursor.X != m.composerInputX()+3 ||
			cursor.Y < transcriptTop || cursor.Y > m.paneBottom() || m.chat().Cursor != 16*i+3 {
			t.Fatalf("cursor lost on wrapped row %d: %+v, byte %d", i, cursor, m.chat().Cursor)
		}
		press(&m, "up")
	}
}

func TestComposerWrapAttachment(t *testing.T) {
	m := resized(testModel(), 24, 24)
	m.openSelectedChat()
	c := m.chat()
	c.insert("Look at ")
	c.attach(session.Attachment{Text: "pasted contents"})
	layout := m.composerLayout()
	if len(layout.rows) != 2 || layout.rows[1].text != "[Text #1]" || len(m.attachmentSpans(layout.rows[1])) != 1 {
		t.Fatalf("attachment marker split or lost highlighting: %+v", layout)
	}
	press(&m, "backspace")
	if c.Draft != "Look at " || c.Attachments != nil || m.composerHeight() != 1 {
		t.Fatalf("bad draft after removing marker: %q", c.Draft)
	}
}
