package main

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

func testModel() model {
	m := newModel("/repo")
	m.harness = fakeHarness{}
	m.width, m.height = 120, 38
	return m
}

func press(m *model, key string) tea.Cmd {
	updated, cmd := m.Update(keyPress(key))
	*m = updated.(model)
	return cmd
}

func keyPress(key string) tea.KeyPressMsg {
	codes := map[string]rune{
		"enter": tea.KeyEnter, "tab": tea.KeyTab, "right": tea.KeyRight,
		"left": tea.KeyLeft, "up": tea.KeyUp, "down": tea.KeyDown,
		"backspace": tea.KeyBackspace, "delete": tea.KeyDelete,
		"esc": tea.KeyEscape, "space": tea.KeySpace,
	}
	if code, ok := codes[key]; ok {
		return tea.KeyPressMsg{Code: code}
	}
	if key == "ctrl+enter" {
		return tea.KeyPressMsg{Code: tea.KeyEnter, Mod: tea.ModCtrl}
	}
	if len(key) == 1 && key[0] >= ' ' {
		return tea.KeyPressMsg{Code: rune(key[0]), Text: key}
	}
	key = strings.TrimPrefix(key, "ctrl+")
	return tea.KeyPressMsg{Code: rune(key[0]), Mod: tea.ModCtrl}
}

func TestSidebarNewChatShortcut(t *testing.T) {
	m := testModel()
	press(&m, "n")
	if !m.form.open {
		t.Fatal("n in the sidebar did not open the new-chat form")
	}
	m.form.open = false
	m.focus = focusChat
	press(&m, "n")
	if !m.showNotifications || m.form.open {
		t.Fatal("n outside the sidebar did not preserve notifications")
	}
	m.showNotifications = false
	press(&m, "u")
	if !m.showNotifications {
		t.Fatal("u did not open notifications")
	}
}

func TestEnterOpensChatComposer(t *testing.T) {
	m := testModel()
	press(&m, "enter")
	if m.focus != focusComposer {
		t.Fatalf("Enter focus = %v, want composer", m.focus)
	}
	cursor := m.View().Cursor
	if cursor == nil {
		t.Fatal("Enter did not place the cursor in the composer")
	}
	if cursor.Y != m.composerScreenY()+1 || cursor.X != m.composerInputX() {
		t.Fatalf("composer cursor = (%d, %d), want (%d, %d)", cursor.X, cursor.Y, m.composerInputX(), m.composerScreenY()+1)
	}
	c := newCanvas(m.width, m.height)
	m.composer(c)
	if !c.hasInput || c.rows[c.inputY][c.inputX].text != "A" {
		t.Fatalf("cursor cell = (%d, %d), want A in Ask; cell = %+v", c.inputX, c.inputY, c.rows[c.inputY][c.inputX])
	}
	for _, r := range "hello" {
		press(&m, string(r))
	}
	if m.chat().draft != "hello" {
		t.Fatalf("draft after opening chat = %q", m.chat().draft)
	}
	press(&m, "esc")
	if m.focus != focusChat {
		t.Fatalf("Esc focus = %v, want conversation", m.focus)
	}
}

func TestSlashCommandCreatesSession(t *testing.T) {
	m := testModel()
	press(&m, "ctrl+n")
	if m.form.open {
		t.Fatal("Ctrl+N must not open the session form")
	}
	m.focus = focusComposer
	m.chat().insert("/new")
	press(&m, "enter")
	if !m.form.open {
		t.Fatal("/new did not open the session form")
	}
	for range 4 {
		press(&m, "tab")
	}
	press(&m, "enter")
	if m.form.open || len(m.chats) != 5 || m.chat().title != "New session 5" {
		t.Fatalf("session form did not create a chat: %+v", m.chat())
	}
}

func TestPinnedChatsAppearFirst(t *testing.T) {
	m := testModel()
	m.chats[0].pinned = false
	press(&m, "p")
	visible := m.visibleChats()
	if !m.chats[visible[0]].pinned || m.chat() != &m.chats[0] || m.sidebarRows()[0].chatIndex != 0 {
		t.Fatalf("pinned chat is not first: %v", visible)
	}
	press(&m, "p")
	if m.chat().pinned {
		t.Fatal("second p did not unpin chat")
	}
}

func TestSidebarSeparatesPinnedAndRecentSections(t *testing.T) {
	m := testModel()
	rows := m.sidebarRows()
	if len(rows) != 4 || rows[0].y != 7 || rows[1].y != 12 || rows[1].y-rows[0].y != 5 {
		t.Fatalf("unexpected section spacing: %+v", rows)
	}
	plain := ansi.Strip(m.View().Content)
	if !strings.Contains(plain, "PINNED") || !strings.Contains(plain, "RECENT") {
		t.Fatal("sidebar sections are not labeled")
	}
}

func TestSearchFiltersAndSelectsChats(t *testing.T) {
	m := testModel()
	press(&m, "/")
	for _, r := range "millisecond" {
		m.handleKey(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	if got := m.visibleChats(); len(got) != 2 {
		t.Fatalf("message search matched %v, want auth and rate-limit chats", got)
	}
	press(&m, "down")
	press(&m, "enter")
	if m.searchQuery != "" || m.focus != focusComposer || m.chat().title != "Fix the rate-limit window" {
		t.Fatalf("search did not open match: %q", m.chat().title)
	}
	press(&m, "tab")
	press(&m, "/")
	m.searchQuery = "not-a-session"
	m.ensureVisibleSelection()
	if len(m.visibleChats()) != 0 {
		t.Fatal("unexpected search matches")
	}
	press(&m, "esc")
	if m.focus != focusSidebar || m.searchQuery != "" {
		t.Fatal("escape did not restore search origin")
	}
}

func TestFavoritePairingCanBeAddedAndApplied(t *testing.T) {
	m := testModel()
	m.chat().agent, m.chat().model = 3, "Kimi K2.5"
	m.focus = focusComposer
	m.chat().insert("/fav")
	press(&m, "enter")
	if !m.isFavorite(3, "Kimi K2.5") {
		t.Fatal("/fav did not star current harness/model")
	}
	m.chat().agent, m.chat().model = 0, "Haiku 4.5"
	m.focus = focusChat
	press(&m, "f")
	if !m.showFavorites {
		t.Fatal("f did not open favorites")
	}
	for m.favorites[m.favoriteIndex].agent != 3 {
		press(&m, "down")
	}
	press(&m, "enter")
	if m.showFavorites || m.chat().agent != 3 || m.chat().model != "Kimi K2.5" {
		t.Fatalf("favorite was not applied: %+v", m.chat())
	}
}

func TestFavoriteCanBeAppliedInNewSessionForm(t *testing.T) {
	m := testModel()
	m.openForm()
	press(&m, "f")
	press(&m, "enter")
	if m.form.agent != 1 || agents[m.form.agent].models[m.form.model] != "GPT-5.2 Codex" {
		t.Fatalf("form did not use favorite: %+v", m.form)
	}
}

func TestMockRunNotifiesWhenAnotherChatFinishes(t *testing.T) {
	m := testModel()
	m.selected = 1
	m.chats[1].status, m.chats[1].unread = "ready", false
	m.focus = focusComposer
	m.chat().insert("Investigate the cache")
	command := press(&m, "enter")
	if command == nil || m.chat().status != "working" {
		t.Fatal("prompt did not start a working agent")
	}
	m.selected = 2
	updated, next := m.Update(activityTickMsg{runID: m.chats[1].runID, remaining: 0})
	m = updated.(model)
	if next != nil || m.chats[1].status != "done" || !m.chats[1].unread {
		t.Fatalf("completion did not notify: %+v", m.chats[1])
	}
	m.focus = focusChat
	m.handleKey(keyPress("n"))
	press(&m, "enter")
	if m.selected != 1 || m.chats[1].unread || m.showNotifications {
		t.Fatal("opening update did not mark it read")
	}
}

func TestWorkingRunCannotBeSubmittedTwice(t *testing.T) {
	m := testModel()
	m.focus = focusComposer
	m.chat().insert("prompt")
	m.chat().draft = "another prompt"
	command := m.send()
	if command != nil || m.chat().draft != "another prompt" || m.notice != "This agent is already working" {
		t.Fatal("working agent accepted a concurrent mock prompt")
	}
}

func TestNewFormCreatesPiSessionWithoutWorktree(t *testing.T) {
	m := testModel()
	m.openForm()
	for _, key := range []string{"right", "tab", "right", "right", "tab", "right", "tab", "space", "tab", "enter"} {
		press(&m, key)
	}
	if len(m.chats) != 5 {
		t.Fatalf("got %d chats, want 5", len(m.chats))
	}
	got := m.chat()
	if got.title != "New session 5" || got.project != "website" || got.projectPath != "~/git/website" {
		t.Errorf("wrong project session: %+v", got)
	}
	if got.agent != 2 || got.model != "GPT-5.2" {
		t.Errorf("wrong harness or model: %+v", got)
	}
	if got.worktree != "Current directory" || m.form.open {
		t.Errorf("wrong workspace state: %+v, form open %v", got, m.form.open)
	}
}

func TestDirectCreateStartsClaudeComposer(t *testing.T) {
	m := testModel()
	m.openForm()
	for range 4 {
		press(&m, "tab")
	}
	press(&m, "enter")
	if m.form.open || m.focus != focusComposer || len(m.chats) != 5 || m.chat().agent != 0 {
		t.Fatalf("form state = %+v, focus = %v, chat = %+v", m.form, m.focus, m.chat())
	}
	view := m.View()
	if view.Cursor == nil {
		t.Fatal("new chat did not place the terminal cursor in the composer")
	}
	for _, r := range "hello" {
		press(&m, string(r))
	}
	if m.chat().draft != "hello" {
		t.Fatalf("new Claude chat draft = %q", m.chat().draft)
	}
}

func TestDirectCreateUsesSelectedHarness(t *testing.T) {
	m := testModel()
	m.openForm()
	press(&m, "tab")
	press(&m, "left")
	press(&m, "ctrl+enter")
	if got := m.chat(); got.title != "New session 5" || got.agent != 3 || got.worktree != ".trees/session-5" {
		t.Fatalf("wrong directly created session: %+v", got)
	}
}

func TestSidebarBoundsAndResize(t *testing.T) {
	m := testModel()
	for range 10 {
		press(&m, "]")
	}
	if m.sidebarWidth != 54 {
		t.Errorf("expanded width = %d, want 54", m.sidebarWidth)
	}
	for range 20 {
		press(&m, "[")
	}
	if m.sidebarWidth != 23 {
		t.Errorf("minimum width = %d, want 23", m.sidebarWidth)
	}
	m.sidebarWidth = 120
	updated, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 38})
	m = updated.(model)
	if m.sidebarWidth != 84 {
		t.Errorf("resized width = %d, want 84", m.sidebarWidth)
	}
}

func TestComposerHasSingleStatusDividerAndClearInput(t *testing.T) {
	m := testModel()
	m.chats = m.chats[:1]
	m.chats[0].messages = nil
	m.chats[0].status = "ready"
	m.chats[0].agent = 0
	m.chats[0].model = "Sonnet 4.6"
	m.chats[0].worktree = ".trees/session-7"
	m.chats[0].branch = "orchestra/session-7"
	m.focus = focusComposer
	plain := ansi.Strip(m.View().Content)
	for _, want := range []string{"Claude", ".trees/", "Ask anything"} {
		if !strings.Contains(plain, want) {
			t.Errorf("composer view does not contain %q", want)
		}
	}
	for _, row := range strings.Split(plain, "\n") {
		if strings.Contains(row, "Ask anything") && strings.Contains(row, ".trees/") {
			t.Fatalf("worktree overlaps input: %q", row)
		}
	}
}

func TestComposerFollowsUserMessage(t *testing.T) {
	m := testModel()
	m.selected = 1
	m.chat().messages = []message{{role: "user", text: "Investigate the cache"}}
	m.chat().status = "working"
	m.focus = focusComposer
	cursor := m.View().Cursor
	if cursor == nil || cursor.Y != m.composerScreenY()+1 {
		t.Fatalf("composer cursor = %+v, want input row %d", cursor, m.composerScreenY()+1)
	}
	plain := ansi.Strip(m.View().Content)
	prompt := strings.Index(plain, "You  Investigate the cache")
	input := strings.Index(plain, "Ask anything")
	if prompt < 0 || input < 0 || input <= prompt {
		t.Fatal("composer does not follow the user message")
	}
}

func TestComposerAddsMockExchange(t *testing.T) {
	m := testModel()
	m.chats[0].status = "ready"
	m.focus = focusComposer
	m.chat().insert("Investigate the cache")
	press(&m, "enter")
	messages := m.chat().messages
	if got := messages[len(messages)-1]; got.role != "user" || got.text != "Investigate the cache" {
		t.Errorf("wrong prompt: %+v", got)
	}
	updated, _ := m.Update(activityTickMsg{runID: m.chat().runID, remaining: 0})
	m = updated.(model)
	messages = m.chat().messages
	if got := messages[len(messages)-1]; got.role != "agent" || !strings.Contains(got.text, "static preview") {
		t.Errorf("wrong mock response: %+v", got)
	}
}

func TestComposerAcceptsPastedSlashCommand(t *testing.T) {
	m := testModel()
	m.focus = focusComposer
	updated, _ := m.Update(tea.PasteMsg{Content: "/new"})
	m = updated.(model)
	if m.chat().draft != "/new" {
		t.Fatalf("pasted draft = %q", m.chat().draft)
	}
	press(&m, "enter")
	if !m.form.open {
		t.Fatal("pasted /new did not open the form")
	}
}

func TestComposerEditsUnicodeAtCursor(t *testing.T) {
	m := testModel()
	m.focus = focusComposer
	m.chat().insert("hé🙂")
	m.chat().cursor = 0
	press(&m, "right")
	press(&m, "right")
	press(&m, "!")
	if m.chat().draft != "hé!🙂" {
		t.Errorf("inserted draft = %q", m.chat().draft)
	}
	press(&m, "backspace")
	press(&m, "backspace")
	if m.chat().draft != "h🙂" || m.chat().cursor != 1 {
		t.Errorf("backspace left %q at byte %d", m.chat().draft, m.chat().cursor)
	}
	press(&m, "delete")
	if m.chat().draft != "h" {
		t.Errorf("delete left %q", m.chat().draft)
	}
}

func TestSlashNewOpensFormWithoutSending(t *testing.T) {
	m := testModel()
	m.focus = focusComposer
	m.chat().insert("/new")
	before := len(m.chat().messages)
	press(&m, "enter")
	if !m.form.open || m.chat().draft != "" || len(m.chat().messages) != before {
		t.Errorf("form open %v, draft %q, messages %d", m.form.open, m.chat().draft, len(m.chat().messages))
	}
}

func TestMouseSelectionAndSidebarDrag(t *testing.T) {
	m := testModel()
	updated, _ := m.Update(tea.MouseClickMsg{X: 5, Y: 12, Button: tea.MouseLeft})
	m = updated.(model)
	if m.selected != 1 || m.focus != focusSidebar || m.chats[1].unread {
		t.Errorf("selection = %d, focus = %v, unread = %v", m.selected, m.focus, m.chats[1].unread)
	}
	updated, _ = m.Update(tea.MouseClickMsg{X: 33, Y: 10, Button: tea.MouseLeft})
	m = updated.(model)
	updated, _ = m.Update(tea.MouseMotionMsg{X: 40, Y: 10, Button: tea.MouseLeft})
	m = updated.(model)
	if m.sidebarWidth != 41 || !m.draggingSidebar {
		t.Errorf("drag width = %d, dragging %v", m.sidebarWidth, m.draggingSidebar)
	}
	updated, _ = m.Update(tea.MouseReleaseMsg{X: 40, Y: 10, Button: tea.MouseLeft})
	m = updated.(model)
	if m.draggingSidebar {
		t.Error("mouse release did not stop dragging")
	}
}

func TestViewShowsActivityFeatures(t *testing.T) {
	m := testModel()
	m.chats[0].status = "done"
	m.chats[0].unread = true
	m.notice = "✓ Trace the auth regression finished"
	plain := ansi.Strip(m.View().Content)
	for _, want := range []string{"✺⌖Trace the auth regression", "✳ Fix the rate-limit window", "π Tidy the session renderer", "π Normalize CLI events", "finished"} {
		if !strings.Contains(plain, want) {
			t.Errorf("view does not contain %q", want)
		}
	}
	m.openSearch()
	m.searchQuery = "auth"
	plain = ansi.Strip(m.View().Content)
	if !strings.Contains(plain, "/ auth") || !strings.Contains(plain, "●") {
		t.Error("search or unread dot is not visible")
	}
	for _, row := range strings.Split(plain, "\n") {
		if strings.Contains(row, "●") && strings.Contains(row, "new") {
			t.Errorf("unread chat row contains a text label: %q", row)
		}
	}
	m.closeSearch()
	m.openFavorites(false)
	plain = ansi.Strip(m.View().Content)
	if !strings.Contains(plain, "Starred pairings") || !strings.Contains(plain, "GPT-5.2 Codex") {
		t.Error("favorite picker is not visible")
	}
}

func TestViewPreservesWideCharactersAndBoundaries(t *testing.T) {
	c := newCanvas(10, 1)
	c.put(0, 0, "a界b", "text", -1, 0)
	if got := ansi.Strip(c.String()); got != "a界b      " {
		t.Errorf("canvas = %q", got)
	}
	m := testModel()
	view := m.View()
	if !view.AltScreen || view.MouseMode != tea.MouseModeCellMotion {
		t.Error("view did not configure the terminal interface")
	}
	plain := ansi.Strip(view.Content)
	for _, want := range []string{"◇ orchestra", "1 running", "Trace the auth regression", "Codex", "Claude", "Pi", "OMP", "Thought process", "Ask anything"} {
		if !strings.Contains(plain, want) {
			t.Errorf("view does not contain %q", want)
		}
	}
}
