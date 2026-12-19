package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"pit/internal/session"
)

func welcome(path string) model {
	return newModel(path, session.Event{State: &session.State{Projects: []session.Project{{Name: "score", Path: path}}, SidebarWidth: 34}, Installed: [session.AgentCount]bool{session.Codex: true, session.Pi: true}}, defaultPalette)
}

func TestStartupUsesNonemptyHistory(t *testing.T) {
	state := session.State{
		Projects: []session.Project{{Name: "score", Path: "/work/score"}},
		Chats: []session.Chat{
			{ID: 1, Title: "New chat", Status: "ready"},
			{ID: 2, Title: "New chat", Draft: "  ", Agent: session.Pi},
		},
		SelectedID: 2, SidebarWidth: 34,
	}
	open := func() model {
		return resized(newModel("/work/score", session.Event{State: &state, Installed: [session.AgentCount]bool{session.Codex: true}}, defaultPalette), 80, 24)
	}
	m := open()
	screen := strings.Join(plainRows(m), "\n")
	if !strings.Contains(screen, "New session") || strings.Contains(screen, "Esc Back") || m.Init() == nil || len(m.chats) != 0 {
		t.Fatalf("blank history should open the welcome screen:\n%s", screen)
	}
	m.apply(session.Event{Kind: session.Deleted, ID: 1})
	m.apply(session.Event{Kind: session.Changed, Chat: &session.Chat{ID: 2, Title: "First prompt", Status: "working", Messages: []session.Message{{Role: "user", Text: "First prompt"}}}})
	press(&m, "esc")
	if m.form.open || len(m.chats) != 1 || m.chat().ID != 2 || len(m.chat().Messages) != 1 {
		t.Fatal("first prompt from another terminal did not become available")
	}

	state.Chats = append(state.Chats, session.Chat{ID: 3, Draft: "unsent"}, session.Chat{ID: 4, Messages: []session.Message{{Role: "user", Text: "saved"}}})
	m = open()
	if m.form.open || m.chat().ID != 3 {
		t.Fatal("an empty selection should fall back to the first saved chat")
	}
	state.SelectedID = 4
	m = open()
	if m.form.open || m.chat().ID != 4 {
		t.Fatal("filtering earlier blanks changed the saved selection")
	}
}

func TestWelcomeDoesNotCreateSessions(t *testing.T) {
	m := welcome("/work/score")
	for _, msg := range []tea.Msg{
		tea.WindowSizeMsg{Width: 80, Height: 24}, keyPress("p"), keyPress("/"), tea.PasteMsg{Content: "ignore"},
		keyPress("?"), keyPress("esc"), keyPress("n"), keyPress("f"), keyPress("esc"), keyPress("esc"), keyPress("n"),
	} {
		updated, _ := m.Update(msg)
		m = updated.(model)
		m.View()
	}
	if len(m.chats) != 0 || !m.form.open || m.showQuit || m.showFavorites || sent(m, session.Create, 0) {
		t.Fatal("expected clean return to welcome without requesting a chat")
	}
}

func TestWelcomeSelectionAndLayout(t *testing.T) {
	for _, size := range [][2]int{{120, 38}, {80, 24}, {44, 20}, {32, 14}, {26, 10}} {
		m := resized(welcome("/work/score"), size[0], size[1])
		rows := plainRows(m)
		for _, row := range rows {
			if ansi.StringWidth(row) != m.width {
				t.Fatalf("width at %v: %q", size, row)
			}
		}
		screen := strings.Join(rows, "\n")
		for _, want := range []string{"Pit", "Claude", "Not found", "Codex", "Pi", "Installed", "Project", "score", "Model", "Default", "Worktree", "f Favorites", "Start"} {
			if !strings.Contains(screen, want) {
				t.Fatalf("missing %q at %v\n%s", want, size, screen)
			}
		}
		if size[1] >= 18 && (!strings.Contains(screen, "Manage your agents") || !strings.Contains(screen, "projects.")) {
			t.Fatalf("missing product description at %v\n%s", size, screen)
		}
		position := -1
		for _, label := range []string{"New session", "Project", "Harness", "Claude", "Codex", "Pi ", "Model", "Worktree", "Start"} {
			if next := strings.Index(screen, label); next <= position {
				t.Fatalf("%q missing or out of order at %v\n%s", label, size, screen)
			} else {
				position = next
			}
		}
		if m.View().Cursor != nil || m.form.field != projectField {
			t.Fatal("expected initial focus on Project")
		}
		press(&m, "tab")
		press(&m, "left")
		if m.form.agent != session.Pi {
			t.Fatal("selection did not wrap past a missing agent")
		}
		press(&m, "down")
		if m.form.field != modelField || m.form.agent != session.Pi {
			t.Fatal("moving to Model lost the harness selection")
		}
		press(&m, "tab")
		if m.form.field != worktreeField {
			t.Fatal("Worktree must follow Model")
		}
		press(&m, "tab")
		press(&m, "enter")
		acceptCreation(t, &m, session.Pi, session.DefaultModel, "/work/score")
		if len(m.chats) != 1 || m.chat().Agent != session.Pi || m.chat().ProjectPath != "/work/score" || m.focus != focusComposer || m.View().Cursor == nil {
			t.Fatalf("missing Pi composer at %v", size)
		}
	}
}

func TestArrowsSelectInstalledHarnessRows(t *testing.T) {
	m := testModel()
	m.installed[session.Codex] = false
	press(&m, "n")
	press(&m, "down")
	press(&m, "down")
	if m.form.field != agentField || m.form.agent != session.Pi {
		t.Fatal("Down should select Pi past unavailable Codex")
	}
	press(&m, "up")
	if m.form.field != agentField || m.form.agent != session.Claude {
		t.Fatal("Up should select Claude past unavailable Codex")
	}
	press(&m, "up")
	if m.form.field != projectField {
		t.Fatal("Up from the first harness should return to Project")
	}
	press(&m, "tab")
	press(&m, "tab")
	if m.form.field != modelField || m.form.agent != session.Claude {
		t.Fatal("Tab should leave the harness selection unchanged")
	}
	press(&m, "up")
	press(&m, "down")
	pressStart(&m)
	acceptCreation(t, &m, session.Pi, session.DefaultModel, "/repo")
}

func TestWelcomeMosh(t *testing.T) {
	m := resized(welcome("/project"), 80, 32)
	first := strings.Join(plainRows(m), "\n")
	r := m.welcomeLayout()
	rows := plainRows(m)
	field := strings.Join(rows[r.y:r.y+8], "\n")
	hasParticles := false
	for _, char := range field {
		if char > 0x2800 && char <= 0x28ff {
			hasParticles = true
			break
		}
	}
	if !hasParticles {
		t.Fatalf("expected subcell particles\n%s", field)
	}
	for y, row := range rows[r.y : r.y+8] {
		for _, char := range row {
			if char >= 0x2800 && char <= 0x28ff {
				continue
			}
			if char != ' ' {
				t.Fatalf("non-particle content in row %d: %q", r.y+y, row)
			}
		}
	}
	if !strings.Contains(rows[r.y+8], "Pit") {
		t.Fatalf("title should follow the visualization\n%s", first)
	}
	if m.Init() == nil {
		t.Fatal("welcome animation did not start")
	}
	var updated tea.Model
	var tick tea.Cmd
	for range 12 {
		updated, tick = m.Update(welcomeFrameMsg{})
		m = updated.(model)
		if tick == nil || !m.welcomeTicking {
			t.Fatal("welcome animation did not advance")
		}
	}
	if m.welcomeFrame != 12 {
		t.Fatal("welcome animation lost frames")
	}
	m.welcomeFrame = 0
	before := plainRows(m)
	m.welcomeFrame = 1
	after := plainRows(m)
	changed, cells := 0, 0
	for y := r.y; y < r.y+8; y++ {
		for _, char := range before[y] {
			if char >= 0x2800 && char <= 0x28ff {
				cells++
			}
		}
		for x, char := range []rune(after[y]) {
			if char >= 0x2800 && char <= 0x28ff && []rune(before[y])[x] != char {
				changed++
			}
		}
	}
	if changed == 0 || changed >= cells {
		t.Fatalf("expected subcell movement without a full-field jump: %d changed, %d cells", changed, cells)
	}
	if second := strings.Join(plainRows(m), "\n"); first == second {
		t.Fatal("dots did not move")
	}
	pressStart(&m)
	acceptCreation(t, &m, session.Codex, session.DefaultModel, "/project")
	updated, tick = m.Update(welcomeFrameMsg{})
	m = updated.(model)
	if tick != nil || m.welcomeTicking {
		t.Fatal("welcome animation continued in a chat")
	}
}

func TestWelcomeVisualBounds(t *testing.T) {
	for _, width := range []int{24, 37, 80, 600} {
		m := resized(welcome("/project"), width, 26)
		r := m.welcomeLayout()
		left, right := strings.Repeat(" ", r.x), strings.Repeat(" ", width-r.x-r.width)
		for _, frame := range []int{0, 80, 160, 240, 319} {
			m.welcomeFrame = frame
			rows := plainRows(m)
			for _, row := range rows[r.y : r.y+8] {
				if ansi.StringWidth(row) != width || !strings.HasPrefix(row, left) || !strings.HasSuffix(row, right) {
					t.Fatalf("visual crossed the welcome bounds at %d columns, frame %d: %q", width, frame, row)
				}
			}
			if !strings.Contains(rows[r.y+8], "Pit") {
				t.Fatalf("visual covered the title at %d columns, frame %d", width, frame)
			}
		}
	}
}

func TestWelcomeMouseAndNoAgents(t *testing.T) {
	m := resized(newModel("/project", session.Event{State: &session.State{Projects: []session.Project{{Name: "project", Path: "/project"}}}}, defaultPalette), 80, 24)
	press(&m, "down")
	press(&m, "enter")
	if sent(m, session.Create, 0) || !strings.Contains(m.View().Content, "PATH") {
		t.Fatal("missing install guidance")
	}
	m = resized(welcome("/project"), 80, 24)
	l := m.welcomeLayout()
	click(&m, l.x+5, l.first)
	if m.form.agent != session.Codex || sent(m, session.Create, 0) {
		t.Fatal("selected an unavailable agent")
	}
	click(&m, l.x+5, l.first+session.Pi*l.step)
	if m.form.agent != session.Pi || sent(m, session.Create, 0) {
		t.Fatal("agent selection must allow model changes before starting")
	}
	click(&m, l.x+l.width-3, l.footer)
	acceptCreation(t, &m, session.Pi, session.DefaultModel, "/project")
}

func TestNewSessionSidebar(t *testing.T) {
	m := resized(testModel(), 80, 24)
	press(&m, "n")
	rows := plainRows(m)
	if !strings.Contains(rows[m.sidebarRows()[0].y], m.chat().Title) || m.welcomeLayout().x <= m.sidebarWidth {
		t.Fatalf("new session did not fit beside the chat list:\n%s", strings.Join(rows, "\n"))
	}
	click(&m, m.sidebarWidth-1, 2)
	updated, _ := m.Update(tea.MouseMotionMsg{X: 43, Y: 2, Button: tea.MouseLeft})
	updated, _ = updated.Update(tea.MouseReleaseMsg{X: 43, Y: 2, Button: tea.MouseLeft})
	m = updated.(model)
	if m.sidebarWidth != 44 || m.welcomeLayout().x <= m.sidebarWidth {
		t.Fatal("resizing the sidebar did not move the form")
	}
	l := m.welcomeLayout()
	click(&m, l.x+2, l.project)
	if !m.form.picking || m.pickerLayout().x < m.sidebarWidth {
		t.Fatal("project picker covered the sidebar")
	}
	press(&m, "esc")
	click(&m, 5, m.sidebarRows()[1].y)
	if m.form.open || m.chat().ID != 4 || m.focus != focusSidebar || m.chat().Unread {
		t.Fatal("clicking a chat did not leave the form and open the chat")
	}
	press(&m, "n")
	click(&m, 5, sidebarSearchY)
	if cursor := m.View().Cursor; m.form.open || m.focus != focusSearch || cursor == nil || cursor.Y != sidebarSearchY {
		t.Fatal("search was not accessible from the new session sidebar")
	}
}

func TestNewSessionMobileBack(t *testing.T) {
	m := resized(testModel(), 40, 24)
	press(&m, "n")
	click(&m, m.width-1, 3)
	if m.form.open || m.focus != focusSidebar {
		t.Fatal("tapping the header padding did not return to the chat list")
	}
	press(&m, "enter")
	m.chat().insert("/new")
	press(&m, "enter")
	if !strings.Contains(plainRows(m)[1], "← Back") {
		t.Fatal("missing back button after /new")
	}
	click(&m, 1, 1)
	if m.form.open || m.focus != focusComposer || m.View().Cursor == nil {
		t.Fatal("back did not return to the composer")
	}
}

func TestNewSessionMouseOptions(t *testing.T) {
	for _, size := range [][2]int{{80, 24}, {32, 14}, {26, 10}} {
		m := resized(testModel(), size[0], size[1])
		click(&m, 4, m.paneBottom())
		l := m.welcomeLayout()
		right := l.x + l.width - 1
		click(&m, l.x+1, l.footer)
		if !m.showFavorites {
			t.Fatal("missing favorites action")
		}
		r := m.favoritesRect()
		click(&m, r.x+3, r.y+2)
		if m.form.agent != session.Codex || m.form.model != 1 {
			t.Fatalf("favorite not applied: %+v", m.form)
		}
		click(&m, right, l.project)
		click(&m, right-3, l.model)
		if m.form.model != 0 {
			t.Fatal("previous model did not select Default")
		}
		click(&m, right, l.model)
		click(&m, right, l.worktree)
		if !strings.Contains(plainRows(m)[l.worktree], "[x]") {
			t.Fatal("worktree not checked")
		}
		click(&m, right, l.footer)
		req := m.outbox[len(m.outbox)-1]
		if req.Kind != session.Create || req.Agent != session.Codex || req.Model != "gpt-test" || !req.Worktree || req.Path != "/git/website" {
			t.Fatalf("wrong creation request at %v: %+v", size, req)
		}
		m.apply(session.Event{Kind: session.Failure, Failed: &req, Notice: "Worktree failed"})
		rows := plainRows(m)
		if !strings.Contains(rows[m.statusY()], "Worktree failed") || !strings.Contains(rows[l.footer], "Start") || !m.form.worktree || m.form.creating {
			t.Fatal("failed worktree must keep options available for retry")
		}
		click(&m, right, l.title)
		if m.form.open || m.selected != 0 || m.focus != focusSidebar {
			t.Fatal("Back did not restore the chat list")
		}
	}
}

func TestEnterPicksProjectAndModelBeforeCreating(t *testing.T) {
	m := testModel()
	press(&m, "n")
	press(&m, "enter")
	screen := strings.Join(plainRows(m), "\n")
	for _, want := range []string{"Choose project", "› repo", "website", "/repo"} {
		if !strings.Contains(screen, want) {
			t.Fatalf("missing %s:\n%s", want, screen)
		}
	}
	press(&m, "down")
	press(&m, "esc")
	if !m.form.open || m.form.project != 0 || m.form.picking || sent(m, session.Create, 0) {
		t.Fatal("cancelling the project picker changed the session")
	}
	press(&m, "enter")
	press(&m, "down")
	press(&m, "enter")
	press(&m, "tab")
	press(&m, "tab")
	press(&m, "enter")
	if screen := strings.Join(plainRows(m), "\n"); !strings.Contains(screen, "Choose model") || !strings.Contains(screen, "Sonnet") {
		t.Fatalf("model choices not visible:\n%s", screen)
	}
	press(&m, "down")
	press(&m, "enter")
	if m.form.picking || m.form.field != modelField || sent(m, session.Create, 0) {
		t.Fatal("choosing a model should return to the form without starting")
	}
	press(&m, "enter")
	if !strings.Contains(strings.Join(plainRows(m), "\n"), "› Sonnet") {
		t.Fatal("picker lost the current model")
	}
	press(&m, "down")
	press(&m, "esc")
	pressStart(&m)
	acceptCreation(t, &m, session.Claude, "Sonnet", "/git/website")
}

func TestCompactPickerMouseAndScroll(t *testing.T) {
	m := resized(testModel(), 26, 10)
	press(&m, "n")
	l := m.welcomeLayout()
	click(&m, l.x+3, l.project)
	p := m.pickerLayout()
	click(&m, p.x+3, p.y+3)
	if m.form.project != 1 || m.form.picking {
		t.Fatal("could not click second project")
	}
	click(&m, l.x+3, l.model)
	m.apply(session.Event{Kind: session.Catalog, Agent: session.Claude, Models: []string{"provider/fifth", "provider/last"}})
	for range 5 {
		updated, _ := m.Update(tea.MouseWheelMsg{X: p.x + 3, Y: p.y + 2, Button: tea.MouseWheelDown})
		m = updated.(model)
	}
	p = m.pickerLayout()
	last := p.y + 1 + p.rows
	if row := plainRows(m)[last]; !strings.Contains(row, "› provider/last") {
		t.Fatalf("scrolled selection not visible: %s", row)
	}
	click(&m, p.x+3, last)
	click(&m, l.x+3, l.model)
	click(&m, 0, 0)
	if m.form.picking || !m.form.open || sent(m, session.Create, 0) {
		t.Fatal("outside click should only dismiss the picker")
	}
	click(&m, l.x+l.width-2, l.footer)
	acceptCreation(t, &m, session.Claude, "provider/last", "/git/website")
}

func TestOnlyProjectStillOpensPicker(t *testing.T) {
	m := resized(welcome("/project"), 80, 24)
	press(&m, "enter")
	if !strings.Contains(strings.Join(plainRows(m), "\n"), "Choose project") || sent(m, session.Create, 0) {
		t.Fatal("Enter skipped the single-project picker")
	}
	press(&m, "enter")
	press(&m, "tab")
	press(&m, "tab")
	press(&m, "enter")
	if !strings.Contains(strings.Join(plainRows(m), "\n"), "Choose model") || sent(m, session.Create, 0) {
		t.Fatal("Enter skipped the single-model picker")
	}
}

func TestWelcomeReturnsToComposer(t *testing.T) {
	m := testModel()
	m.focus = focusComposer
	m.chat().insert("/new")
	press(&m, "enter")
	updated, _ := m.Update(welcomeFrameMsg{})
	m = updated.(model)
	if m.welcomeFrame == 0 || !m.form.open {
		t.Fatal("missing animated welcome after /new")
	}
	for _, key := range []string{"tab", "tab", "tab", "space"} {
		press(&m, key)
	}
	if !m.form.worktree {
		t.Fatal("Space did not select a worktree")
	}
	press(&m, "esc")
	if m.form.open || m.focus != focusComposer || m.View().Cursor == nil || sent(m, session.Create, 0) {
		t.Fatal("Esc did not return to composer")
	}
}
