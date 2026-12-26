package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"moshpit/internal/session"
)

func skillResults(id int) session.Event {
	return session.Event{Kind: session.Skills, ID: id, Skills: []session.Skill{
		{Name: "code-review", Description: "Review code"},
		{Name: "docs", Description: "Edit docs"},
		{Name: "review", Description: "Review changes"},
	}}
}

func TestSkillCompletion(t *testing.T) {
	m := testModel()
	m.selected = 1
	m.openSelectedChat()
	c := m.chat()
	c.insert("界 use ")
	press(&m, "$")
	press(&m, "r")
	press(&m, "e")
	requests := 0
	for _, req := range m.outbox {
		if req.Kind == session.ListSkills && req.ID == c.ID {
			requests++
		}
	}
	if requests != 1 {
		t.Fatalf("expected one skill lookup, got %d", requests)
	}
	m.apply(skillResults(c.ID))
	l := m.completionLayout()
	rows := plainRows(m)
	if l.rows != 2 || !strings.Contains(rows[l.y], "› $review") || !strings.Contains(rows[l.y], "Review changes") ||
		!strings.Contains(rows[l.y+1], "$code-review") {
		t.Fatalf("wrong filtered results:\n%s", strings.Join(rows, "\n"))
	}
	press(&m, "down")
	press(&m, "enter")
	if c.Draft != "界 use $code-review " || c.Cursor != len(c.Draft) || m.completion != nil ||
		m.focus != focusComposer || sent(m, session.Prompt, c.ID) {
		t.Fatalf("completion should only edit the draft: %q, cursor %d", c.Draft, c.Cursor)
	}
	if req := m.outbox[len(m.outbox)-1]; req.Draft == nil || req.Draft.Text != c.Draft || req.Draft.Cursor != c.Cursor {
		t.Fatalf("missing draft update: %+v", req)
	}
	press(&m, "enter")
	if req := m.outbox[len(m.outbox)-1]; req.Kind != session.Prompt || req.Text != "界 use $code-review " {
		t.Fatalf("wrong prompt: %+v", req)
	}
}

func TestSkillCompletionWithinDraft(t *testing.T) {
	m := testModel()
	m.openSelectedChat()
	c := m.chat()
	c.insert("Use $review, then $doXX again")
	c.Cursor = strings.Index(c.Draft, "XX") + 1
	press(&m, "left")
	m.apply(skillResults(c.ID))
	press(&m, "tab")
	if c.Draft != "Use $review, then $docs again" || c.Cursor != strings.Index(c.Draft, "again") || m.focus != focusComposer {
		t.Fatalf("mid-draft edit: %q, cursor %d", c.Draft, c.Cursor)
	}
	press(&m, "$")
	m.apply(skillResults(c.ID))
	press(&m, "esc")
	if m.focus != focusComposer || m.completion != nil || sent(m, session.Cancel, c.ID) {
		t.Fatal("Esc should dismiss suggestions without cancelling the run")
	}
	press(&m, "esc")
	if !sent(m, session.Cancel, c.ID) {
		t.Fatal("Esc after dismissal should cancel the run")
	}
}

func TestSkillMenuWithMultilineDraft(t *testing.T) {
	m := testModel()
	m.selected = 1
	m.openSelectedChat()
	m.chat().insert("first\nsecond\n")
	press(&m, "$")
	m.apply(skillResults(m.chat().ID))
	if menu := m.completionLayout(); menu.y < m.composerInputY()+4 || menu.rows == 0 {
		t.Fatalf("expected skill results below the draft, got %+v", menu)
	}
	press(&m, "shift+enter")
	if m.completion != nil || m.chat().Draft != "first\nsecond\n$\n" || sent(m, session.Prompt, m.chat().ID) {
		t.Fatalf("Shift+Enter with skills open left %q, menu %+v", m.chat().Draft, m.completion)
	}
}

func TestSkillClickAndLateResults(t *testing.T) {
	for _, size := range [][2]int{{32, 12}, {82, 18}, {120, 36}} {
		m := resized(testModel(), size[0], size[1])
		m.openSelectedChat()
		updated, _ := m.Update(tea.PasteMsg{Content: "Try $"})
		m = updated.(model)
		m.apply(skillResults(m.chat().ID + 1))
		if !m.completion.loading {
			t.Fatal("accepted another chat's skill catalog")
		}
		m.apply(skillResults(m.chat().ID))
		l := m.completionLayout()
		if l.rows < 1 || l.x < m.conversationX() || l.y < m.transcriptTop() || l.y+l.rows > m.paneBottom()+1 ||
			l.contains(l.x, m.composerInputY()) || m.View().Cursor == nil {
			t.Fatalf("invalid menu bounds at %v: %+v", size, l)
		}
		for _, row := range plainRows(m) {
			if ansi.StringWidth(row) != m.width {
				t.Fatalf("width at %v: %q", size, row)
			}
		}
		click(&m, l.x+2, l.y)
		if m.chat().Draft != "Try $code-review " || m.completion != nil {
			t.Fatalf("click at %v: %q", size, m.chat().Draft)
		}
		press(&m, "$")
		press(&m, "esc")
		m.apply(skillResults(m.chat().ID))
		if m.completion != nil {
			t.Fatal("late results reopened a dismissed menu")
		}
	}
}

func TestNoMatchingSkill(t *testing.T) {
	m := testModel()
	m.selected = 1
	m.openSelectedChat()
	press(&m, "$")
	m.apply(skillResults(m.chat().ID))
	press(&m, "x")
	press(&m, "enter")
	if req := m.outbox[len(m.outbox)-1]; req.Kind != session.Prompt || req.Text != "$x" {
		t.Fatalf("unmatched dollar text should send normally: %+v", req)
	}
}

func TestSkillCompletionWhileLoading(t *testing.T) {
	m := testModel()
	m.openSelectedChat()
	press(&m, "$")
	press(&m, "d")
	press(&m, "tab")
	updated, _ := m.Update(skillResults(m.chat().ID))
	m = updated.(model)
	if m.chat().Draft != "$docs " || m.completion != nil || m.focus != focusComposer {
		t.Fatalf("Tab before lookup finished: %q", m.chat().Draft)
	}
	press(&m, "$")
	press(&m, "tab")
	press(&m, "r")
	m.apply(skillResults(m.chat().ID))
	if m.chat().Draft != "$docs $r" || !strings.Contains(plainRows(m)[m.statusY()], "1/2") {
		t.Fatal("typing should cancel pending insertion and show filtered results")
	}
}
