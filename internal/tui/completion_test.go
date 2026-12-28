package tui

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"moshpit/internal/session"
)

func TestSlashCompletion(t *testing.T) {
	m := testModel()
	m.selected = 1
	m.openSelectedChat()
	c := m.chat()
	press(&m, "/")
	if m.completion == nil || sent(m, session.ListSkills, c.ID) {
		t.Fatal("expected a local command menu")
	}
	l := m.completionLayout()
	rows := plainRows(m)
	commands := []string{"› /new", "/copy", "/chats", "/model", "/approval", "/fast", "/usage", "/loop", "/stop", "/exit", "/quit-all", "/1"}
	if l.rows != len(commands) || !strings.Contains(rows[l.y], "Start a new session") {
		t.Fatalf("unexpected command menu:\n%s", strings.Join(rows, "\n"))
	}
	for i, command := range commands {
		if !strings.Contains(rows[l.y+i], command) {
			t.Errorf("expected %s in %q", command, rows[l.y+i])
		}
	}
	press(&m, "down")
	if !strings.Contains(plainRows(m)[l.y+1], "› /copy") {
		t.Fatal("Down did not move the selection")
	}
	press(&m, "n")
	if m.completionLayout().rows != 1 || !strings.Contains(plainRows(m)[m.completionLayout().y], "› /new") {
		t.Fatal("typing should narrow the results and reset the selection")
	}
	press(&m, "tab")
	if m.completion != nil || m.focus != focusComposer || m.form.open || c.Draft != "/new" || c.Cursor != len(c.Draft) {
		t.Fatalf("Tab should complete the draft: %q at %d", c.Draft, c.Cursor)
	}
	if last := m.outbox[len(m.outbox)-1]; last.Draft == nil || last.Draft.Text != "/new" {
		t.Fatal("completion did not save the new draft")
	}
	if footer := plainRows(m)[m.statusY()]; !strings.Contains(footer, "Enter Run /new") {
		t.Fatalf("expected a hint to run the completed command, got %q", footer)
	}
	press(&m, "enter")
	if !m.form.open || c.Draft != "" || sent(m, session.Prompt, c.ID) {
		t.Fatal("Enter should run the completed command locally")
	}
}

func TestSlashCompletionDoesNotRunSelection(t *testing.T) {
	m := testModel()
	m.chats[0].PinNumber = 0 // /quit-all is last when there are no pin shortcuts.
	m.openSelectedChat()
	c := m.chat()
	press(&m, "/")
	press(&m, "shift+tab")
	press(&m, "enter")
	if c.Draft != "/quit-all" || m.completion != nil || sent(m, session.QuitAll, 0) || sent(m, session.SetApprovalMode, c.ID) {
		t.Fatal("choosing /quit-all should only insert it")
	}
	press(&m, "enter")
	if !sent(m, session.QuitAll, 0) || c.Draft != "" {
		t.Fatal("Enter on the full command should request shutdown")
	}
}

func TestSlashExitDetachesOnlyThisUI(t *testing.T) {
	m := testModel()
	m.openSelectedChat()
	c := m.chat()
	pasteDraft(&m, "/ex")
	if cmd := press(&m, "enter"); cmd != nil || c.Draft != "/exit" {
		t.Fatal("choosing /exit should only fill the draft")
	}
	m.outbox = nil
	if cmd := press(&m, "enter"); cmd == nil || cmd() != tea.Quit() {
		t.Fatal("/exit should quit this UI")
	}
	if c.Status != "working" || c.Draft != "" || len(m.outbox) != 1 || m.outbox[0].Kind != session.Preferences ||
		m.outbox[0].ID != c.ID || m.outbox[0].Draft == nil || m.outbox[0].Draft.Text != "" {
		t.Fatalf("only the cleared draft should go to the server: %+v", m.outbox)
	}
}

func TestSlashCompletionClickAndDismiss(t *testing.T) {
	t.Setenv("TERM_PROGRAM", "rex")
	m := resized(testModel(), 32, 12)
	m.openSelectedChat()
	c := m.chat()
	pasteDraft(&m, "/cop")
	press(&m, "esc")
	if m.completion != nil || c.Draft != "/cop" || sent(m, session.Cancel, c.ID) {
		t.Fatal("Esc should only dismiss the command menu during a run")
	}
	press(&m, "backspace")
	l := m.completionLayout()
	if l.rows != 1 || l.contains(l.x, m.composerInputY()) || !strings.Contains(plainRows(m)[l.y], "› /copy") {
		t.Fatalf("unexpected narrow menu: %+v", l)
	}
	for _, row := range plainRows(m) {
		if ansi.StringWidth(row) != m.width {
			t.Fatalf("menu overflowed: %q", row)
		}
	}
	click(&m, l.x+3, l.y)
	if c.Draft != "/copy" || m.copyFeedback != nil || m.completion != nil {
		t.Fatal("clicking should only insert /copy")
	}
	if got := terminalWrite(press(&m, "enter")); got != tea.SetClipboard(c.Messages[len(c.Messages)-1].Text)() {
		t.Fatal("completed /copy did not copy the latest reply")
	}
}

func TestSlashCompletionLeavesPromptsAlone(t *testing.T) {
	for _, draft := range []string{"see /new", "see\n/co", "/tmp/example.png", "/new/path", "/copy example", "/unknown", "/loop/path", "/loopback 5m", "/approval/file", "see /approval ask", "/1/logs", "/1 note", "/1abc", "use /1"} {
		m := testModel()
		m.selected = 1
		m.openSelectedChat()
		for _, r := range draft {
			if r == '\n' {
				press(&m, "shift+enter")
			} else {
				press(&m, string(r))
			}
		}
		if m.completion != nil {
			t.Fatalf("unexpected menu for %q", draft)
		}
		press(&m, "enter")
		if req := m.outbox[len(m.outbox)-1]; req.Kind != session.Prompt || req.Text != draft {
			t.Fatalf("unexpected handling of %q: %+v", draft, req)
		}
	}
}

func TestSlashCompletionIgnoresLateSkillLookup(t *testing.T) {
	m := testModel()
	m.openSelectedChat()
	press(&m, "$")
	press(&m, "backspace")
	press(&m, "/")
	m.apply(skillResults(m.chat().ID))
	m.apply(session.Event{Kind: session.Failure, Failed: &session.Command{Kind: session.ListSkills, ID: m.chat().ID}})
	press(&m, "tab")
	if m.chat().Draft != "/new" || m.notice != "" {
		t.Fatal("a stale skill response altered command completion")
	}
}

func TestHarnessSlashCompletion(t *testing.T) {
	m := testModel()
	m.selected = 1
	m.openSelectedChat()
	c := m.chat()
	press(&m, "/")
	press(&m, "down")
	if !sent(m, session.ListCommands, c.ID) {
		t.Fatal("expected command discovery for the active chat")
	}
	m.outbox = nil
	m.apply(session.Event{Kind: session.Commands, ID: c.ID, Commands: []session.SlashCommand{
		{Name: "loop", Description: "Repeat a prompt"},
		{Name: "compact", Description: "Summarize history"},
		{Name: "model", Description: "Shadow local command"},
		{Name: "fast", Description: "Shadow Fast mode"},
		{Name: "approval", Description: "Shadow approval mode"},
		{Name: "new"},
	}})
	s := m.completion
	if s == nil || s.localCount != len(slashCommands)+1 || len(s.matches) != s.localCount+1 ||
		s.matches[s.selected].value != "/copy" || s.matches[s.localCount-1].value != "/1" || s.matches[s.localCount].value != "/compact" {
		t.Fatalf("expected local choices followed by /compact, got %+v", s)
	}
	press(&m, "c")
	press(&m, "o")
	press(&m, "m")
	l := m.completionLayout()
	row := plainRows(m)[l.y]
	if l.rows != 1 || !strings.Contains(row, "› /compact") || !strings.Contains(row, "✳") || !strings.Contains(row, "Summarize history") {
		t.Fatalf("unexpected Claude menu: %q", row)
	}
	press(&m, "enter")
	if c.Draft != "/compact" || m.completion != nil || sent(m, session.Prompt, c.ID) || sent(m, session.ListCommands, c.ID) {
		t.Fatalf("expected insertion only, draft %q, outbox %+v", c.Draft, m.outbox)
	}
	pasteDraft(&m, " keep CI details")
	press(&m, "enter")
	if req := m.outbox[len(m.outbox)-1]; req.Kind != session.Prompt || req.Text != "/compact keep CI details" {
		t.Fatalf("harness prompt changed: %+v", req)
	}
}

func TestSlashLoop(t *testing.T) {
	m := testModel()
	m.selected = 1
	m.openSelectedChat()
	c := m.chat()
	pasteDraft(&m, "/lo")
	press(&m, "tab")
	if c.Draft != "/loop" || !strings.Contains(plainRows(m)[m.statusY()], "/loop 5m") {
		t.Fatal("completing /loop should show its syntax")
	}
	pasteDraft(&m, " 5m Check CI.\n  Delegate if needed.")
	draft := c.Draft
	m.outbox = nil
	press(&m, "enter")
	if len(m.outbox) != 1 || c.Draft != "" {
		t.Fatalf("expected a single submission, got %+v", m.outbox)
	}
	cmd := m.outbox[0]
	if cmd.Kind != session.StartLoop || cmd.ID != c.ID || cmd.Interval != 5*time.Minute || cmd.Text != "Check CI.\n  Delegate if needed." {
		t.Fatalf("unexpected schedule: %+v", cmd)
	}
	m.apply(session.Event{Kind: session.Failure, Failed: &cmd, Notice: "chat changed"})
	if c.Draft != draft || c.Cursor != len(draft) {
		t.Fatalf("lost loop draft after rejection: %q", c.Draft)
	}
	press(&m, "enter")
	pasteDraft(&m, " More context")
	m.apply(session.Event{Kind: session.Failure, Failed: &cmd, Notice: "chat changed"})
	if c.Draft != draft+" More context" || c.Cursor != len(c.Draft) {
		t.Fatalf("lost command or subsequent typing: %q", c.Draft)
	}
}

func TestInvalidLoopStaysInComposer(t *testing.T) {
	for _, draft := range []string{"/loop", "/loop 5m", "/loop 5m   ", "/loop check CI", "/loop 0s run", "/loop -1h run", "/loop 50ms run"} {
		m := testModel()
		m.selected = 1
		m.openSelectedChat()
		pasteDraft(&m, draft)
		m.outbox = nil
		press(&m, "enter")
		if m.chat().Draft != draft || len(m.outbox) != 0 || !strings.Contains(m.notice, "/loop") {
			t.Fatalf("invalid command %q: draft %q, requests %+v, notice %q", draft, m.chat().Draft, m.outbox, m.notice)
		}
	}
}

func TestStopLoop(t *testing.T) {
	for _, status := range []string{"working", "done"} {
		m := testModel()
		m.openSelectedChat()
		c := m.chat()
		c.Status, c.RunID = status, 47
		c.Loop = &session.Loop{ID: 42, Interval: time.Minute}
		pasteDraft(&m, "/stop")
		m.outbox = nil
		press(&m, "enter")
		if len(m.outbox) != 2 || m.outbox[0].Kind != session.Cancel || m.outbox[0].ID != c.ID ||
			m.outbox[0].RunID != 47 || m.outbox[0].LoopID != 42 || c.Draft != "" {
			t.Fatalf("failed to stop %s loop: %+v", status, m.outbox)
		}
	}
}

func TestPendingSlashCompletion(t *testing.T) {
	m := testModel()
	m.selected = 2
	m.openSelectedChat()
	c := m.chat()
	press(&m, "/")
	m.outbox = nil
	pasteDraft(&m, "skill:r")
	if sent(m, session.ListCommands, c.ID) || !strings.Contains(plainRows(m)[m.statusY()], "Loading Pi") {
		t.Fatal("expected to reuse the pending Pi request")
	}
	press(&m, "tab")
	m.apply(skillResults(c.ID))
	m.apply(session.Event{Kind: session.Commands, ID: c.ID, Commands: []session.SlashCommand{
		{Name: "skill:review"}, {Name: "skill:review-pr"},
	}})
	if c.Draft != "/skill:review" || m.completion != nil || sent(m, session.Prompt, c.ID) {
		t.Fatalf("Tab should only insert the matching command, got %q", c.Draft)
	}
	press(&m, "backspace")
	press(&m, "w")
	if m.completion != nil {
		t.Fatal("a complete command should not be replaced by a longer one")
	}
	press(&m, "enter")
	if req := m.outbox[len(m.outbox)-1]; req.Kind != session.Prompt || req.Text != "/skill:review" {
		t.Fatalf("expected exact command to reach Pi, got %+v", req)
	}
}

func TestLateSlashCompletion(t *testing.T) {
	m := testModel()
	m.selected = 1
	m.openSelectedChat()
	c := m.chat()
	press(&m, "/")
	press(&m, "esc")
	m.apply(session.Event{Kind: session.Commands, ID: c.ID, Commands: []session.SlashCommand{{Name: "review"}}})
	if m.completion != nil || c.Draft != "/" {
		t.Fatal("discovery reopened a dismissed menu")
	}
	press(&m, "r")
	if m.completion == nil || m.completion.matches[0].value != "/review" {
		t.Fatal("expected cached commands on the next edit")
	}
	press(&m, "esc")
	press(&m, "tab")
	m.selected = 2
	m.openSelectedChat()
	press(&m, "/")
	m.apply(session.Event{Kind: session.Failure, Failed: &session.Command{Kind: session.ListCommands, ID: m.chat().ID}, Notice: "unknown command"})
	if m.completion == nil || len(m.completion.matches) != len(m.chat().localCommands())+1 || m.notice != "" {
		t.Fatal("a failed lookup should leave only local commands in the new chat")
	}
}

func TestSlashStop(t *testing.T) {
	m := testModel()
	m.openSelectedChat()
	c := m.chat()
	pasteDraft(&m, "/st")
	press(&m, "tab")
	if c.Draft != "/stop" || sent(m, session.Cancel, c.ID) {
		t.Fatal("completing /stop should not cancel a run")
	}
	m.outbox = nil
	press(&m, "enter")
	if len(m.outbox) != 2 || m.outbox[0].Kind != session.Cancel || m.outbox[0].ID != c.ID || m.outbox[0].RunID != c.RunID ||
		m.outbox[1].Draft == nil || m.outbox[1].Draft.Text != "" || m.focus != focusComposer {
		t.Fatalf("expected cancellation of this run and a cleared draft, got %+v", m.outbox)
	}
	m.selected = 1
	m.openSelectedChat()
	pasteDraft(&m, "/stop")
	m.outbox = nil
	press(&m, "enter")
	if len(m.outbox) != 1 || m.outbox[0].Kind != session.Preferences || !strings.Contains(plainRows(m)[m.statusY()], "No active run") {
		t.Fatalf("an idle chat should only report there is no active run: %+v", m.outbox)
	}
}

func TestSlashChats(t *testing.T) {
	m := resized(testModel(), 38, 16)
	m.openSelectedChat()
	c := m.chat()
	pasteDraft(&m, "/c")
	if len(m.completion.matches) != 2 {
		t.Fatal("expected /copy and /chats")
	}
	press(&m, "down")
	press(&m, "tab")
	press(&m, "enter")
	if m.focus != focusSidebar || !m.showSidebar() || m.chat().ID != c.ID || c.Draft != "" || sent(m, session.Cancel, c.ID) || sent(m, session.Prompt, c.ID) {
		t.Fatal("/chats should return to the chat list and leave the generation alone")
	}
	press(&m, "down")
	if m.chat().ID == c.ID {
		t.Fatal("the list did not receive the next key")
	}
}

func TestSlashModel(t *testing.T) {
	m := testModel()
	m.openSelectedChat()
	c := m.chat()
	c.ProjectPath = "/git/website"
	m.models[c.Agent] = nil
	pasteDraft(&m, "/model")
	press(&m, "enter")
	if !m.dialogOpen() || m.form.open || m.form.chatID != c.ID || c.Draft != "" || m.selectedModel() != c.Model {
		t.Fatal("expected a model picker for the current chat")
	}
	if rows := strings.Join(plainRows(m), "\n"); !strings.Contains(rows, "gpt-test (current)") || !strings.Contains(rows, "Loading models") {
		t.Fatal("the current model should stay visible while discovery runs")
	}
	if req := m.outbox[len(m.outbox)-2]; req.Kind != session.Discover || req.Agent != c.Agent || req.Path != c.ProjectPath {
		t.Fatalf("wrong catalog request: %+v", req)
	}
	pasteDraft(&m, "other")
	m.apply(session.Event{Kind: session.Catalog, Agent: c.Agent, Models: []string{"gpt-first", "gpt-other", c.Model}})
	if m.choiceCount() != 1 || !strings.Contains(strings.Join(plainRows(m), "\n"), "› gpt-other") || c.Draft != "" {
		t.Fatal("the picker should filter incoming models using the pasted query")
	}
	press(&m, "enter")
	if req := m.outbox[len(m.outbox)-1]; req.Kind != session.SetModel || req.ID != c.ID || req.Agent != c.Agent || req.Model != "gpt-other" {
		t.Fatalf("wrong model change: %+v", req)
	}
	if m.dialogOpen() || m.focus != focusComposer || sent(m, session.Prompt, c.ID) || sent(m, session.Cancel, c.ID) || sent(m, session.Create, 0) {
		t.Fatal("changing model interrupted the current chat")
	}
	updated := session.Chat(*c)
	updated.Model, updated.Messages, updated.Status = "gpt-other", nil, "done"
	m.apply(session.Event{Kind: session.Changed, Chat: &updated})
	if !strings.Contains(strings.Join(plainRows(m), "\n"), "Codex  /  gpt-other") {
		t.Fatal("the header should reflect the saved model")
	}
	press(&m, "x")
	press(&m, "enter")
	if req := m.outbox[len(m.outbox)-1]; req.Kind != session.Prompt || req.Model != "gpt-other" || req.ID != c.ID {
		t.Fatalf("next prompt did not use the selected model: %+v", req)
	}
}

func TestSlashModelDismissAndClick(t *testing.T) {
	m := resized(testModel(), 40, 14)
	m.selected = 2
	m.openSelectedChat()
	c := m.chat()
	m.models[c.Agent] = []string{"another/model", c.Model}
	pasteDraft(&m, "/model")
	press(&m, "enter")
	if m.form.choice != 1 {
		t.Fatal("current model should be preselected")
	}
	press(&m, "up")
	press(&m, "esc")
	if m.dialogOpen() || m.focus != focusComposer || sent(m, session.SetModel, c.ID) {
		t.Fatal("Esc should close the picker without sending a model change")
	}
	pasteDraft(&m, "/model")
	press(&m, "enter")
	l := m.pickerLayout()
	click(&m, l.x+4, l.y+2)
	if req := m.outbox[len(m.outbox)-1]; m.dialogOpen() || req.Kind != session.SetModel || req.Model != "another/model" {
		t.Fatalf("unexpected click result: %+v", req)
	}
	pasteDraft(&m, "/model")
	press(&m, "enter")
	m.apply(session.Event{Kind: session.Deleted, ID: c.ID})
	if m.dialogOpen() {
		t.Fatal("the picker must close when its chat disappears")
	}
}
