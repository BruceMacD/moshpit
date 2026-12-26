package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"moshpit/internal/session"
)

func drag(m *model, x, y, toX, toY int) {
	mouseDown(m, x, y)
	updated, _ := m.Update(tea.MouseMotionMsg{X: toX, Y: toY, Button: tea.MouseLeft})
	updated, _ = updated.Update(tea.MouseReleaseMsg{X: toX, Y: toY, Button: tea.MouseLeft})
	*m = updated.(model)
}

func position(t *testing.T, m model, text string) (int, int) {
	t.Helper()
	for y, row := range plainRows(m) {
		if prefix, _, ok := strings.Cut(row, text); ok {
			return ansi.StringWidth(prefix), y
		}
	}
	t.Fatalf("could not find %q", text)
	return 0, 0
}

func TestComposerDragCopyAndEscape(t *testing.T) {
	t.Setenv("SSH_TTY", "/dev/pts/1")
	m := testModel()
	m.focus = focusComposer
	const draft = "A界e\u0301🙂Z"
	m.chat().insert(draft)
	x, y := m.composerInputX(), m.composerInputY()
	// Drag backwards from the first half of the emoji to the second half of 界.
	drag(&m, x+4, y, x+2, y)
	if m.View().Cursor != nil || !strings.Contains(plainRows(m)[m.statusY()], "Ctrl+C Copy") {
		t.Fatal("the selection should hide the caret and show how to copy")
	}
	c := m.renderCanvas()
	m.selection.draw(c)
	for col := range 7 {
		highlight := c.theme.styles[c.rows[y][x+col].style].key.role == "textSelection"
		if highlight != (col >= 1 && col <= 5) {
			t.Fatalf("unexpected highlight at column %d", col)
		}
	}
	updated, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyLeftCtrl})
	m = updated.(model)
	if terminalWrite(press(&m, "ctrl+c")) != tea.SetClipboard("界e\u0301🙂")() {
		t.Fatal("Ctrl+C did not copy complete graphemes")
	}
	if m.selection.active() || m.chat().Draft != draft || m.chat().Cursor != len(draft) || len(m.outbox) != 0 {
		t.Fatal("copy modified the draft or sent a command")
	}
	drag(&m, x, y, x+1, y)
	press(&m, "esc")
	if m.selection.active() || m.View().Cursor == nil || sent(m, session.Cancel, m.chat().ID) {
		t.Fatal("Esc should clear just the selection during an active run")
	}
	press(&m, "esc")
	if !sent(m, session.Cancel, m.chat().ID) {
		t.Fatal("Esc should resume cancelling runs once the selection is cleared")
	}
}

func TestCommandCopyInRex(t *testing.T) {
	t.Setenv("TERM_PROGRAM", "rex")
	t.Setenv("SSH_TTY", "")
	t.Setenv("SSH_CONNECTION", "")
	m := testModel()
	m.focus = focusComposer
	const draft = "copy this text"
	m.chat().insert(draft)
	x, y := m.composerInputX(), m.composerInputY()
	for _, key := range []tea.KeyPressMsg{
		{Code: 'c', Mod: tea.ModSuper},
		{Code: 'c', Mod: tea.ModSuper, Text: "c"},
		{Code: 'c', Mod: tea.ModMeta},
	} {
		drag(&m, x+5, y, x+8, y)
		if !strings.Contains(plainRows(m)[m.statusY()], "Cmd+C") {
			t.Fatal("missing Command+C hint")
		}
		updated, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyLeftSuper})
		updated, cmd := updated.Update(key)
		m = updated.(model)
		if localClipboard() != nil || terminalWrite(cmd) != tea.SetClipboard("this")() {
			t.Fatalf("%s did not send the selection to the Rex client", key.Keystroke())
		}
		if m.selection.active() || m.chat().Draft != draft || m.chat().Cursor != len(draft) || len(m.outbox) != 0 {
			t.Fatal("copy edited the draft or sent a command")
		}
	}
}

func TestComposerSelectionEdits(t *testing.T) {
	for _, tc := range []struct {
		key    string
		want   string
		cursor int
	}{
		{"backspace", "ab!", 2}, {"delete", "ab!", 2},
		{"z", "abz!", 3}, {"paste", "abΩ!", 4},
		{"left", "ab界xy!", 2}, {"right", "ab界xy!", 7},
	} {
		t.Run(tc.key, func(t *testing.T) {
			m := testModel()
			m.chat().insert("ab界xy!")
			x, y := m.composerInputX(), m.composerInputY()
			drag(&m, x+3, y, x+5, y)
			if tc.key == "paste" {
				updated, _ := m.Update(tea.PasteMsg{Content: "Ω"})
				m = updated.(model)
			} else {
				press(&m, tc.key)
			}
			if m.focus != focusComposer || m.chat().Draft != tc.want || m.chat().Cursor != tc.cursor || m.selection.active() {
				t.Errorf("got %q at byte %d, focus %v", m.chat().Draft, m.chat().Cursor, m.focus)
			}
		})
	}
}

func TestComposerMultilineMouseEditing(t *testing.T) {
	m := testModel()
	m.openSelectedChat()
	m.chat().insert("abc\n界xy\nend")
	x, y := m.composerInputX(), m.composerInputY()
	click(&m, x+2, y+1)
	if m.chat().Cursor != len("abc\n界") {
		t.Fatalf("click put cursor at byte %d", m.chat().Cursor)
	}
	drag(&m, x+2, y+1, x+1, y)
	press(&m, "shift+enter")
	if m.chat().Draft != "a\ny\nend" || m.chat().Cursor != len("a\n") {
		t.Fatalf("replacing selection left %q at %d", m.chat().Draft, m.chat().Cursor)
	}
}

func TestComposerSelectionAcrossSoftWrap(t *testing.T) {
	t.Setenv("TERM_PROGRAM", "rex")
	m := resized(testModel(), 24, 24)
	m.focus = focusComposer
	m.chat().Messages = nil
	prefix := strings.Repeat("界", 20)
	m.chat().insert(prefix + "alpha beta")
	x, y := position(t, m, "alpha")
	end, bottom := position(t, m, "beta")
	if bottom != y+1 || end != m.composerInputX() {
		t.Fatal("expected beta to wrap to the start of the next row")
	}
	drag(&m, x, y, end+3, bottom)
	if got := terminalWrite(press(&m, "ctrl+c")); got != tea.SetClipboard("alpha beta")() {
		t.Fatal("copy should preserve the space at the visual break")
	}
	drag(&m, x+5, y, end+3, bottom)
	press(&m, "backspace")
	if m.chat().Draft != prefix+"alpha" {
		t.Fatalf("wrapped draft became %q", m.chat().Draft)
	}
	x, y = position(t, m, "alpha")
	click(&m, x+2, y)
	press(&m, "!")
	if m.chat().Draft != prefix+"al!pha" {
		t.Fatalf("click placed the caret at the wrong byte in %q", m.chat().Draft)
	}
}

func TestTranscriptDragStaysInPaneWhileStreaming(t *testing.T) {
	t.Setenv("SSH_TTY", "/dev/pts/1")
	m := testModel()
	m.chat().Messages = []session.Message{{Role: "agent", Text: "First **line**\n\nSecond line"}}
	x, y := position(t, m, "First line")
	end, bottom := position(t, m, "Second line")
	drag(&m, x+6, y, end+5, bottom)
	updated, _ := m.Update(session.Event{Kind: session.Changed, Chat: &session.Chat{
		ID: m.chat().ID, Title: m.chat().Title, Status: "working",
		Messages: []session.Message{{Role: "agent", Text: strings.Repeat("\nmore", 60)}},
	}})
	m = updated.(model)
	if !strings.Contains(plainRows(m)[y], "First line") {
		t.Fatal("the selected text moved during streaming")
	}
	if terminalWrite(press(&m, "ctrl+c")) != tea.SetClipboard("line\n\nSecond")() || m.focus != focusSidebar {
		t.Fatal("drag copied borders, padding or changed text, or triggered a click")
	}
}

func TestDragDoesNotActivateControls(t *testing.T) {
	m := testModel()
	m.focus = focusComposer
	x, y := position(t, m, "Normalize CLI")
	drag(&m, x, y, x+8, y)
	if m.selection.text() != "Normalize" || m.chat().ID != 1 || m.focus != focusComposer {
		t.Fatal("dragging on a sidebar title activated the chat")
	}
	press(&m, "esc")
	m.showHelp = true
	x, y = position(t, m, "Keyboard controls")
	drag(&m, x, y, x+7, y)
	if m.selection.text() != "Keyboard" || !m.showHelp {
		t.Fatal("could not select help text")
	}
	m = resized(m, 45, 24)
	if m.selection.active() {
		t.Fatal("selection survived a layout change")
	}
	m = resized(welcome("/repo"), 88, 30)
	t.Setenv("SSH_TTY", "/dev/pts/1")
	x, y = position(t, m, "Project")
	drag(&m, x, y, x+6, y)
	if m.form.picking || terminalWrite(press(&m, "ctrl+c")) != tea.SetClipboard("Project")() {
		t.Fatal("drag on first launch opened the picker or failed to copy")
	}
	if !strings.Contains(plainRows(m)[m.statusY()], "Sent to terminal clipboard") {
		t.Fatal("missing copy feedback on first launch")
	}
}

func TestDragSkillAndFooter(t *testing.T) {
	m := testModel()
	m.openSelectedChat()
	press(&m, "$")
	m.apply(skillResults(m.chat().ID))
	x, y := position(t, m, "$code-review")
	drag(&m, x, y, x+11, y)
	if m.selection.text() != "$code-review" || m.completion == nil || m.chat().Draft != "$" {
		t.Fatal("a drag inserted a skill or dismissed the menu")
	}
	press(&m, "esc")
	drag(&m, 2, m.statusY(), 4, m.statusY())
	if m.selection.text() != `\m/` || m.showNotifications {
		t.Fatal("a drag on the status bar opened notifications or copied the wrong text")
	}
	updated, _ := m.Update(tea.MouseWheelMsg{X: m.conversationX() + 1, Y: m.transcriptTop(), Button: tea.MouseWheelUp})
	if updated.(model).selection.active() {
		t.Fatal("scroll left a stale selection")
	}
}

func TestCopyWrappedMessage(t *testing.T) {
	t.Setenv("TERM_PROGRAM", "rex")
	for _, role := range []string{"agent", "user"} {
		t.Run(role, func(t *testing.T) {
			m := resized(testModel(), 28, 36)
			m.openSelectedChat()
			const source = "Yesterday\n\nFixed a **permissions issue** during deployment.\nReviewed retirement dates.\n\nToday\n\nCheck the canary."
			const want = "Yesterday\n\nFixed a permissions issue during deployment.\nReviewed retirement dates.\n\nToday\n\nCheck the canary."
			m.chat().Messages = []session.Message{{Role: role, Text: source}}
			x, y := position(t, m, "Yesterday")
			end, bottom := position(t, m, "canary.")
			drag(&m, x, y, end+6, bottom)
			if got := m.selection.text(); got != want {
				t.Fatalf("whole message = %q, want %q", got, want)
			}
			if terminalWrite(press(&m, "ctrl+c")) != tea.SetClipboard(want)() {
				t.Fatal("clipboard differs from selection")
			}
			x, y = position(t, m, "permissions")
			end, bottom = position(t, m, "issue")
			if bottom != y+1 {
				t.Fatalf("expected a visual break between permissions and issue, got rows %d and %d", y, bottom)
			}
			drag(&m, end+4, bottom, x, y)
			if got := m.selection.text(); got != "permissions issue" {
				t.Fatalf("partial selection = %q", got)
			}
		})
	}
}

func TestCopyPreservesWrapSeparators(t *testing.T) {
	m := resized(testModel(), 20, 32)
	m.openSelectedChat()
	const source = "- 界 multi   spaces here\n- abcdefghijklmnopqrstuvwxyz\n\n> Check the terminal output"
	m.chat().Messages = []session.Message{{Role: "agent", Text: source}}
	x, y := position(t, m, "- 界")
	end, bottom := position(t, m, "output")
	drag(&m, x, y, end+5, bottom)
	if got, want := m.selection.text(), strings.Replace(source, "> ", "│ ", 1); got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}
