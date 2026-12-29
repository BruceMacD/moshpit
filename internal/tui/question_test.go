package tui

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"moshpit/internal/session"
)

func showQuestions(m *model, id int, qs ...session.Question) {
	c := session.Chat(*m.chat())
	c.Question, c.Messages = nil, nil
	if len(qs) != 0 {
		c.Question = &session.QuestionSet{ID: id, Questions: qs}
	}
	updated, _ := m.Update(session.Event{Kind: session.Changed, Chat: &c})
	*m = updated.(model)
}

func TestAnswerQuestions(t *testing.T) {
	m := testModel()
	m.openSelectedChat()
	qs := []session.Question{
		{Header: "Storage", Text: "Where should the data live?", Options: []session.Option{{Label: "PostgreSQL", Description: "Use the shared instance."}, {Label: "SQLite"}}, AllowOther: true},
		{Text: "Which clients?", Options: []session.Option{{Label: "Web"}, {Label: "iOS"}, {Label: "Android"}}, Multiple: true, AllowOther: true},
		{Text: "Project name?", Prefill: "project"},
	}
	showQuestions(&m, 42, qs...)
	view := func() string { return strings.Join(plainRows(m), "\n") }
	if m.View().Cursor != nil || !strings.Contains(view(), "Question 1/3 · Storage") || !strings.Contains(view(), "Use the shared instance.") {
		t.Fatal(view())
	}
	press(&m, "down")
	press(&m, "enter")
	press(&m, "enter")
	if !strings.Contains(view(), "choose an option") || len(m.outbox) > 0 {
		t.Fatal("missing selection should block submission")
	}
	press(&m, "3")
	press(&m, "up")
	press(&m, "space")
	press(&m, "shift+tab")
	if !strings.Contains(view(), "●  SQLite") {
		t.Fatal("lost previous page")
	}
	press(&m, "enter")
	press(&m, "tab")
	press(&m, "down")
	press(&m, "up")
	press(&m, "tab")
	showQuestions(&m, 42, qs...) // An unrelated metadata update must not reset the answers.
	if !strings.Contains(view(), "✓  iOS") || !strings.Contains(view(), "✓  Android") {
		t.Fatal(view())
	}
	press(&m, "enter")
	if m.View().Cursor == nil || !strings.Contains(view(), "project") {
		t.Fatal("editor did not show the prefill")
	}
	press(&m, "ctrl+u")
	updated, _ := m.Update(tea.PasteMsg{Content: "local 🪴"})
	m = updated.(model)
	press(&m, "shift+enter")
	press(&m, "a")
	press(&m, "enter")
	press(&m, "enter")
	want := []session.Answer{{Selected: []int{1}}, {Selected: []int{1, 2}}, {Text: "local 🪴\na"}}
	var count int
	for _, cmd := range m.outbox {
		if cmd.Kind == session.Respond {
			count++
			if cmd.ID != 1 || cmd.RunID != 1 || cmd.QuestionID != 42 || !reflect.DeepEqual(cmd.Answers, want) {
				t.Fatalf("unexpected reply %+v", cmd)
			}
		} else if cmd.Kind != session.Preferences || cmd.Draft != nil {
			t.Fatalf("answers escaped to the composer: %+v", cmd)
		}
	}
	if count != 1 || m.chat().Draft != "" {
		t.Fatalf("got %d replies and draft %q", count, m.chat().Draft)
	}
	showQuestions(&m, 0)
	if m.activeQuestion() != nil || m.View().Cursor == nil || len(m.questions) != 0 {
		t.Fatal("question survived the server's acknowledgement")
	}
}

func TestQuestionDoesNotReplaceDraft(t *testing.T) {
	m := testModel()
	m.openSelectedChat()
	m.chat().insert("draft")
	q := session.Question{Text: "Target?", Options: []session.Option{{Label: "Dev"}, {Label: "Staging"}}, AllowOther: true}
	showQuestions(&m, 3, q)
	if m.activeQuestion() != nil || !strings.Contains(strings.Join(plainRows(m), "\n"), "Ctrl+O Answer") {
		t.Fatal("question interrupted the live draft")
	}
	press(&m, "!")
	press(&m, "ctrl+o")
	press(&m, "3")
	press(&m, "x")
	press(&m, "ctrl+o")
	if d := m.activeQuestion(); d == nil || d.answer(0).Text != "x" || m.chat().Draft != "draft!" || sent(m, session.Cancel, 1) || sent(m, session.Respond, 1) {
		t.Fatal("Ctrl+O should leave an open question and the saved draft alone")
	}
	showQuestions(&m, 0) // Another terminal answered.
	if m.chat().Draft != "draft!" || m.activeQuestion() != nil || m.View().Cursor == nil {
		t.Fatal("remote decision damaged the draft")
	}
	showQuestions(&m, 4, q)
	press(&m, "ctrl+o")
	press(&m, "ctrl+n")
	cmd := m.outbox[len(m.outbox)-1]
	if cmd.Kind != session.Respond || cmd.QuestionID != 4 || len(cmd.Answers) != 0 {
		t.Fatalf("skip sent an answer: %+v", cmd)
	}
}

func TestEscSkipsQuestionWithoutCancellingRun(t *testing.T) {
	for _, multiple := range []bool{false, true} {
		m := testModel()
		m.openSelectedChat()
		m.chat().insert("follow-up")
		qs := []session.Question{{Text: "Project name?"}}
		if multiple {
			qs = append(qs, session.Question{Text: "Branch?"})
		}
		showQuestions(&m, 8, qs...)
		press(&m, "ctrl+o")
		press(&m, "a")
		if multiple {
			press(&m, "enter")
		}
		press(&m, "esc")
		press(&m, "esc")
		press(&m, "enter")
		if len(m.outbox) != 1 || m.chat().Draft != "follow-up" {
			t.Fatalf("skip should only dismiss the pending question: %+v", m.outbox)
		}
		cmd := m.outbox[0]
		if cmd.Kind != session.Respond || cmd.ID != 1 || cmd.RunID != 1 || cmd.QuestionID != 8 || len(cmd.Answers) != 0 {
			t.Fatalf("expected a skip with no partial answers: %+v", cmd)
		}
		showQuestions(&m, 0)
		position(t, m, "follow-up")
	}
}

func TestQuestionGrowsToFitContent(t *testing.T) {
	for _, size := range [][2]int{{120, 38}, {38, 30}, {32, 10}} {
		m := resized(testModel(), size[0], size[1])
		m.openSelectedChat()
		m.chat().Messages = []session.Message{{Role: "agent", Text: strings.Repeat("History\n", 30) + "Latest reply"}}
		q := session.Question{Text: "Which region?", AllowOther: true}
		if m.height > 10 {
			for i := range 7 {
				q.Options = append(q.Options, session.Option{Label: fmt.Sprintf("Region %d", i+1), Description: "A nearby data center."})
			}
		}
		showQuestions(&m, 9, q)
		d := m.activeQuestion()
		if len(q.Options) > 0 {
			position(t, m, "Region 7")
			position(t, m, "Other…")
			press(&m, "8")
		}
		press(&m, "x")
		l := m.questionLayout(d)
		if l.last != 0 || l.height != len(l.rows) || l.top < m.transcriptTop()+2 || m.View().Cursor == nil {
			t.Fatalf("question did not fit at %v:\n%s", size, strings.Join(plainRows(m), "\n"))
		}
		position(t, m, "Latest reply")
		position(t, m, "Which region?")
		hint := plainRows(m)[m.statusY()]
		if !strings.Contains(hint, "Esc Skip") || strings.Contains(hint, "Enter Send") != (size[0] >= narrowWidth) || m.narrow() && strings.Contains(hint, "Tab Chats") {
			t.Fatalf("unexpected question shortcuts at %v: %s", size, hint)
		}
		press(&m, "enter")
		if len(m.outbox) != 1 || m.outbox[0].Kind != session.Respond || !reflect.DeepEqual(m.outbox[0].Answers, []session.Answer{{Text: "x"}}) {
			t.Fatalf("Enter should send the answer: %+v", m.outbox)
		}
	}
}

func TestQuestionReplacesOnlyComposer(t *testing.T) {
	for _, size := range [][2]int{{120, 38}, {38, 25}, {32, 10}} {
		m := resized(testModel(), size[0], size[1])
		m.openSelectedChat()
		m.chat().Messages = []session.Message{{Role: "agent", Text: "The tests pass."}}
		_, before := position(t, m, "The tests pass.")
		showQuestions(&m, 7, session.Question{Text: "Which branch?"})
		_, reply := position(t, m, "The tests pass.")
		_, prompt := position(t, m, "Which branch?")
		x, input := position(t, m, "Type your answer…")
		cursor := m.View().Cursor
		if before != reply || reply >= prompt || prompt >= input || cursor == nil || cursor.X != x || cursor.Y != input ||
			strings.Contains(strings.Join(plainRows(m), "\n"), "Message…") {
			t.Fatalf("expected one inline editor below the reply at %v:\n%s", size, strings.Join(plainRows(m), "\n"))
		}
		press(&m, "x")
		l := m.questionLayout(m.activeQuestion())
		press(&m, "shift+tab")
		if d := m.activeQuestion(); d == nil || d.answer(0).Text != "x" || m.chat().Draft != "" || l.back.width != 0 {
			t.Fatal("the first question should have no back or hide action")
		}
		showQuestions(&m, 0)
		position(t, m, "Message…")
	}
}

func TestQuestionButtonShortcuts(t *testing.T) {
	q := session.Question{Text: "Which branch?", Options: []session.Option{{Label: "main"}, {Label: "staging"}}}
	for _, size := range [][2]int{{110, 34}, {38, 30}, {32, 10}, {24, 12}} {
		m := resized(testModel(), size[0], size[1])
		m.openSelectedChat()
		tap := func(label string) {
			t.Helper()
			l := m.questionLayout(m.activeQuestion())
			y := l.send.y + l.send.height/2
			rows := plainRows(m)
			before, _, ok := strings.Cut(rows[y], label)
			if !ok || strings.Contains(strings.Join(rows, "\n"), "Hide") {
				t.Fatalf("unexpected actions at %v, wanted %q in %q", size, label, rows[y])
			}
			click(&m, ansi.StringWidth(before), y)
		}
		showQuestions(&m, 1, q)
		tap("Enter Send")
		if len(m.outbox) != 1 || !reflect.DeepEqual(m.outbox[0].Answers, []session.Answer{{Selected: []int{0}}}) {
			t.Fatalf("tapping Enter did not submit at %v: %+v", size, m.outbox)
		}
		showQuestions(&m, 2, q, q)
		tap("Enter Next")
		tap("Back")
		tap("Enter Next")
		tap("Esc Skip")
		if len(m.outbox) != 2 || m.outbox[1].Kind != session.Respond || m.outbox[1].QuestionID != 2 || len(m.outbox[1].Answers) != 0 {
			t.Fatalf("tapping Esc did not skip at %v: %+v", size, m.outbox)
		}
	}
}

func TestQuestionReflowsWhenKeyboardCloses(t *testing.T) {
	m := resized(testModel(), 38, 12)
	m.openSelectedChat()
	m.chat().Messages = []session.Message{{Role: "agent", Text: "Latest reply"}}
	q := session.Question{Text: "Which approach?\n" + strings.Repeat("Consider this requirement.\n", 11) + "Explain why."}
	showQuestions(&m, 3, q)
	press(&m, "x")
	d := m.activeQuestion()
	if l := m.questionLayout(d); l.first == 0 || m.View().Cursor == nil {
		t.Fatal("the editor should scroll into view when the keyboard leaves too few rows")
	}
	m = resized(m, 38, 30)
	l := m.questionLayout(d)
	_, start := position(t, m, "Which approach?")
	_, end := position(t, m, "Explain why.")
	cursor := m.View().Cursor
	if l.first != 0 || l.last != 0 || start >= end || cursor == nil || cursor.Y <= end || d.answer(0).Text != "x" {
		t.Fatalf("expanded input lost part of the prompt or answer:\n%s", strings.Join(plainRows(m), "\n"))
	}
	position(t, m, "Latest reply")
}

func TestScrollConversationWhileAnswering(t *testing.T) {
	for _, size := range [][2]int{{100, 24}, {38, 30}, {32, 10}} {
		m := resized(testModel(), size[0], size[1])
		m.openSelectedChat()
		m.chat().Messages = []session.Message{{Role: "agent", Text: strings.Repeat("Earlier line\n", 40) + "Latest reply"}}
		q := session.Question{Text: "Where should I run the migration?"}
		for i := range 40 {
			q.Options = append(q.Options, session.Option{Label: fmt.Sprintf("Region %d", i+1)})
		}
		showQuestions(&m, 9, q)
		d := m.activeQuestion()
		l := m.questionLayout(d)
		x, y := position(t, m, "Latest reply")
		_, choice := position(t, m, "Region 1")
		if y >= l.top || choice <= y || l.top-m.transcriptTop() < 2 {
			t.Fatalf("question covered history at %v", size)
		}
		scroll := func(row int, button tea.MouseButton) {
			next, _ := m.Update(tea.MouseWheelMsg{X: x, Y: row, Button: button})
			m = next.(model)
		}
		scroll(y, tea.MouseWheelUp)
		if m.chat().Scroll == session.Latest || m.focus != focusComposer || m.questionLayout(d).first != 0 ||
			strings.Contains(strings.Join(plainRows(m), "\n"), "Latest reply") {
			t.Fatalf("scrolling the transcript moved the question at %v", size)
		}
		offset := m.scrollOffset()
		scroll(choice, tea.MouseWheelDown)
		if m.scrollOffset() != offset || m.questionLayout(d).first == 0 || m.questionLayout(d).top != l.top {
			t.Fatalf("scrolling choices moved the transcript at %v", size)
		}
		scroll(y, tea.MouseWheelDown)
		if m.chat().Scroll != session.Latest || m.questionLayout(d).first == 0 {
			t.Fatalf("could not return to the latest reply at %v", size)
		}
		position(t, m, "Latest reply")
	}
}

func TestInlineAnswerPreservesSlashDraft(t *testing.T) {
	m := testModel()
	m.openSelectedChat()
	m.chat().insert("/new")
	showQuestions(&m, 7, session.Question{Text: "Project name?"})
	press(&m, "ctrl+o")
	press(&m, "a")
	press(&m, "enter")
	if m.form.open || !sent(m, session.Respond, 1) {
		t.Fatal("submitting an answer executed the hidden slash command")
	}
	showQuestions(&m, 0)
	if m.chat().Draft != "/new" || m.View().Cursor == nil {
		t.Fatal("the draft did not return after submission")
	}
}

func TestCopyTranscriptWhileAnswering(t *testing.T) {
	t.Setenv("TERM_PROGRAM", "rex")
	m := resized(testModel(), 34, 22)
	m.openSelectedChat()
	const reply = "The audit found one missing index."
	m.chat().Messages = []session.Message{{Role: "agent", Text: reply}}
	showQuestions(&m, 7, session.Question{Text: "Add it?"})
	x, y := position(t, m, "The audit")
	lastX, lastY := position(t, m, "index.")
	drag(&m, x, y, lastX+5, lastY)
	if m.selection.text() != reply || lastY == y {
		t.Fatalf("lost wrapped reply above the question: %q", m.selection.text())
	}
	press(&m, "esc")
	m.chat().Messages = []session.Message{{Role: "agent", Text: "```\nfirst\n```\n" + strings.Repeat("More text\n", 10) + "```\nsecond\n```"}}
	m.chat().Scroll = 0
	if got := terminalWrite(press(&m, "ctrl+k")); got != tea.SetClipboard("first")() {
		t.Fatalf("copied content below the visible conversation: %v", got)
	}
	if !strings.Contains(plainRows(m)[m.statusY()], "clipboard") || m.activeQuestion() == nil {
		t.Fatal("copying should give feedback and keep the question open")
	}
}

func TestMobileQuestion(t *testing.T) {
	m := resized(testModel(), 36, 16)
	m.openSelectedChat()
	q := session.Question{Text: "Which region?\x1b[2J", Multiple: true}
	for i := range 12 {
		q.Options = append(q.Options, session.Option{Label: fmt.Sprintf("Region %d", i+1)})
	}
	showQuestions(&m, 9, q)
	if !strings.Contains(strings.Join(plainRows(m), "\n"), "Which region?\\x1b[2J") {
		t.Fatal("control codes should be literal")
	}
	for _, size := range [][2]int{{38, 29}, {26, 12}, {32, 10}, {80, 17}, {36, 16}} {
		m = resized(m, size[0], size[1])
		rows := plainRows(m)
		for _, row := range rows {
			if ansi.StringWidth(row) != m.width {
				t.Fatalf("wrong width %q", row)
			}
		}
		if !strings.Contains(strings.Join(rows, "\n"), "Send") {
			t.Fatalf("missing submit on %v", size)
		}
	}
	click(&m, 4, 1)
	if m.focus != focusSidebar || !strings.Contains(strings.Join(plainRows(m), "\n"), "?") || sent(m, session.Respond, 1) {
		t.Fatal("return to chats should leave the question pending")
	}
	press(&m, "enter")
	d := m.activeQuestion()
	l := m.questionLayout(d)
	updated, _ := m.Update(tea.MouseWheelMsg{Button: tea.MouseWheelDown, X: l.x + 2, Y: l.y})
	m = updated.(model)
	l = m.questionLayout(d)
	if l.first == 0 {
		t.Fatal("wheel didn't scroll options")
	}
	row := l.rows[l.first+1]
	click(&m, l.x+3, l.y+1)
	if d.scroll != l.first || row.option < 1 || !reflect.DeepEqual(d.answer(0).Selected, []int{row.option - 1}) {
		t.Fatal("tap did not toggle the visible row in place")
	}
	click(&m, l.send.x+1, l.send.y)
	if !sent(m, session.Respond, 1) {
		t.Fatal("mobile submit did not respond")
	}
}

func TestQuestionChangesBetweenPressAndRelease(t *testing.T) {
	m := testModel()
	m.openSelectedChat()
	q := session.Question{Text: "Region?", Options: []session.Option{{Label: "Europe"}, {Label: "Japan"}}}
	showQuestions(&m, 1, q)
	target := m.questionLayout(m.activeQuestion()).send
	mouse := tea.Mouse{X: target.x + 1, Y: target.y, Button: tea.MouseLeft}
	m.mouseDown(mouse)
	showQuestions(&m, 2, q)
	m.mouseUp(mouse)
	if sent(m, session.Respond, 1) || m.activeQuestion().ID != 2 {
		t.Fatal("a stale click answered the next question")
	}
}
