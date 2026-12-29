package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
	"moshpit/internal/session"
)

func loadingWelcome(path string) model {
	return newModel(path, session.Event{State: &session.State{Projects: []session.Project{{Name: "score", Path: path}}, SidebarWidth: 34}, Installed: [session.AgentCount]bool{session.Codex: true, session.Pi: true}}, testTheme())
}

func welcome(path string) model {
	m := loadingWelcome(path)
	m.apply(session.Event{Kind: session.Catalog, Agent: session.Codex, Models: []string{"gpt-test"}})
	m.apply(session.Event{Kind: session.Catalog, Agent: session.Pi, Models: []string{"test/model"}})
	return m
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
		return resized(newModel("/work/score", session.Event{State: &state, Installed: [session.AgentCount]bool{session.Codex: true}}, testTheme()), 80, 24)
	}
	m := open()
	screen := strings.Join(plainRows(m), "\n")
	if !strings.Contains(screen, "New chat") || strings.Contains(screen, "Esc Back") || m.Init() == nil || len(m.chats) != 0 {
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
	if len(m.chats) != 0 || !m.form.open || m.showQuit || sent(m, session.Create, 0) {
		t.Fatal("expected clean return to welcome without requesting a chat")
	}
}

func TestWelcomeSelectionAndLayout(t *testing.T) {
	for _, size := range [][2]int{{120, 38}, {80, 24}, {44, 20}, {32, 14}, {26, 10}, {24, 10}} {
		m := resized(welcome("/work/score"), size[0], size[1])
		rows := plainRows(m)
		for _, row := range rows {
			if ansi.StringWidth(row) != m.width {
				t.Fatalf("width at %v: %q", size, row)
			}
		}
		screen := strings.Join(rows, "\n")
		for _, want := range []string{"Moshpit", "Project", "score", "Harness", "Codex", "gpt-test", "Worktree", "Start"} {
			if !strings.Contains(screen, want) {
				t.Fatalf("missing %q at %v\n%s", want, size, screen)
			}
		}
		position := -1
		for _, label := range []string{"New chat", "Project", "Harness", "gpt-test", "Worktree", "Start"} {
			if next := strings.Index(screen, label); next <= position {
				t.Fatalf("%q missing or out of order at %v\n%s", label, size, screen)
			} else {
				position = next
			}
		}
		view := m.View()
		if view.WindowTitle != "Moshpit" {
			t.Fatalf("window title = %q", view.WindowTitle)
		}
		if view.Cursor != nil || m.form.field != projectField {
			t.Fatal("expected initial focus on Project")
		}
		l := m.welcomeLayout()
		buffer := uv.NewScreenBuffer(m.width, m.height)
		uv.NewStyledString(view.Content).Draw(buffer, buffer.Bounds())
		for x := range m.width {
			highlighted := buffer.CellAt(x, l.project).Style.Attrs&uv.AttrReverse != 0
			if highlighted != (x >= l.x && x < l.x+l.width) {
				t.Fatalf("wrong Project highlight at column %d for %v", x, size)
			}
		}
		press(&m, "down")
		press(&m, "right")
		press(&m, "enter")
		press(&m, "right")
		if m.form.agent != session.Pi {
			t.Fatal("expected Pi after Codex")
		}
		press(&m, "down")
		if m.form.field != modelField || m.form.agent != session.Pi {
			t.Fatal("moving to Model lost the harness selection")
		}
		pressApply(&m)
		press(&m, "down")
		if m.form.field != worktreeField {
			t.Fatal("Worktree must follow Harness")
		}
		press(&m, "down")
		press(&m, "enter")
		acceptCreation(t, &m, session.Pi, "test/model", "/work/score")
		if len(m.chats) != 1 || m.chat().Agent != session.Pi || m.chat().ProjectPath != "/work/score" || m.focus != focusComposer || m.View().Cursor == nil {
			t.Fatalf("missing Pi composer at %v", size)
		}
	}
}

func TestRecentHarnessPairs(t *testing.T) {
	m := testModel()
	m.installed[session.Pi] = false
	m.chats = []chat{
		{ID: 1, Agent: session.Claude, Model: "Haiku", PinNumber: 1},
		{ID: 3, Agent: session.Claude, Model: "Opus"},
		{ID: 6, Agent: session.Codex, Model: "gpt-test", Thinking: "high"},
		{ID: 4, Agent: session.Claude, Model: "Sonnet"},
		{ID: 5, Agent: session.Codex, Model: "gpt-test", Thinking: "low"},
		{ID: 7, Agent: session.Pi, Model: "unavailable"},
		{ID: 8, Agent: session.Codex, Model: session.DefaultModel},
	}
	m.openForm()
	l := m.welcomeLayout()
	rows := plainRows(m)
	names := ansi.Cut(rows[l.combo], l.x, l.x+l.width)
	models := ansi.Cut(rows[l.combo+1], l.x, l.x+l.width)
	if !strings.Contains(rows[l.combo-1], "Harness") || !strings.Contains(models, "gpt-test") || m.form.thinkingLevel() != "high" {
		t.Fatalf("missing heading or most recent pair: %q / %q", names, models)
	}
	last := -1
	for _, pair := range [][2]string{{"✺ Codex", "gpt-test"}, {"✳ Claude", "Sonnet"}, {"✳ Claude", "Opus"}} {
		before, _, found := strings.Cut(models, pair[1])
		col := ansi.StringWidth(before)
		if !found || col <= last || !strings.HasPrefix(ansi.Cut(names, col, l.width), pair[0]) {
			t.Fatalf("misaligned or out-of-order pair %v: %q / %q", pair, names, models)
		}
		last = col
	}
	click(&m, l.x+last, l.combo)
	if m.selectedModel() != "Opus" {
		t.Fatal("clicking the harness name did not select the pair")
	}
	before, _, _ := strings.Cut(models, "Sonnet")
	click(&m, l.x+ansi.StringWidth(before), l.combo+1)
	if m.selectedModel() != "Sonnet" || m.form.thinkingLevel() != "" {
		t.Fatal("clicking the model should select Sonnet without changing its level")
	}
	press(&m, "right")
	if m.selectedModel() != "Opus" {
		t.Fatal("third most recent model was not available")
	}
	press(&m, "right")
	press(&m, "enter")
	if !strings.Contains(plainRows(m)[l.title], "Moshpit / Harness") {
		t.Fatal("the last button must open the harness editor")
	}
	press(&m, "down")
	press(&m, "right")
	press(&m, "esc")
	if m.selectedModel() != "Opus" || sent(m, session.Create, 0) {
		t.Fatal("cancel did not restore the selected pair")
	}
	press(&m, "+")
	press(&m, "down")
	press(&m, "right")
	pressApply(&m)
	if m.selectedModel() != "Haiku" || sent(m, session.Create, 0) {
		t.Fatal("Apply should select the new pair without creating a session")
	}
	pressStart(&m)
	acceptCreation(t, &m, session.Claude, "Haiku", "/repo")
	m.openForm()
	if m.selectedModel() != "Haiku" {
		t.Fatal("the newly created pair should lead the next form")
	}
}

func TestCompactRecentHarnessSelection(t *testing.T) {
	for _, size := range [][2]int{{49, 45}, {49, 23}, {32, 14}, {26, 10}, {24, 8}} {
		m := resized(testModel(), size[0], size[1])
		m.openForm()
		l := m.welcomeLayout()
		screen := strings.Join(plainRows(m), "\n")
		if strings.ContainsAny(screen, "‹›") || !strings.Contains(screen, "[ More ]") {
			t.Fatalf("expected direct recent choices and More at %v:\n%s", size, screen)
		}
		for i, want := range []string{"test/model", "Sonnet", "gpt-test"} {
			r := l.recent[i]
			if size[1] >= 23 && (r.height < 2 || r.width != l.width) {
				t.Fatalf("small tap target for %s at %v: %+v", want, size, r)
			}
			for y := r.y; y < r.y+r.height; y++ {
				for _, x := range []int{r.x, r.x + r.width/2, r.x + r.width - 1} {
					click(&m, x, y)
					if m.selectedModel() != want || m.form.previous != nil || m.form.worktree || m.form.picking || m.View().Cursor != nil {
						t.Fatalf("tap %d,%d at %v, want only %s selected:\n%s", x, y, size, want, strings.Join(plainRows(m), "\n"))
					}
				}
			}
		}
		click(&m, l.x+l.width-2, l.combo)
		if m.form.previous == nil {
			t.Fatal("More should open the harness editor")
		}
		press(&m, "esc")
		pressStart(&m)
		acceptCreation(t, &m, session.Codex, "gpt-test", "/repo")
	}
}

func TestHarnessStrip(t *testing.T) {
	m := resized(testModel(), 110, 24)
	m.installed[session.OMP] = true
	m.chats = m.chats[:1]
	m.openForm()
	press(&m, "c")
	row := func() string {
		l := m.welcomeLayout()
		return ansi.Cut(plainRows(m)[l.harness], l.x, l.x+l.width)
	}
	check := func(want string, before, after bool) {
		t.Helper()
		line := row()
		if !strings.Contains(line, want) || strings.Contains(line, "‹") != before || strings.Contains(line, "›") != after {
			t.Fatalf("expected %q with overflow left=%t right=%t, got %q", want, before, after, line)
		}
		screen := uv.NewScreenBuffer(m.width, m.height)
		uv.NewStyledString(m.View().Content).Draw(screen, screen.Bounds())
		for _, a := range session.Agents {
			if prefix, _, ok := strings.Cut(line, a.Name); ok {
				l := m.welcomeLayout()
				cell := screen.CellAt(l.x+ansi.StringWidth(prefix), l.harness)
				if highlighted := cell.Style.Attrs&uv.AttrReverse != 0; highlighted != (a.Name == want && (!m.narrow() || m.form.field == agentField)) {
					t.Fatalf("wrong highlight for %s, expected %s: %q", a.Name, want, line)
				}
			}
		}
	}
	if !strings.Contains(row(), "✳ Claude  ✺ Codex  π Pi  Π Omp") {
		t.Fatalf("missing installed harnesses: %q", row())
	}
	check("Codex", false, true)
	press(&m, "down")
	check("Codex", false, true)
	m = resized(m, 24, 10)
	check("Codex", false, false)
	press(&m, "up")
	press(&m, "left")
	check("Claude", false, false)
	press(&m, "right")
	press(&m, "right")
	check("Pi", false, false)
	press(&m, "right")
	check("Omp", false, false)
	for range 3 {
		press(&m, "right")
	}
	if m.form.agent != session.Antigravity {
		t.Fatal("missing harnesses must follow installed harnesses")
	}
	press(&m, "right")
	check("Claude", false, false)
	m = resized(m, 110, 24)
	check("Claude", false, true)
}

func TestModelStrip(t *testing.T) {
	m := resized(testModel(), 100, 24)
	m.chats = m.chats[:1]
	m.openForm()
	press(&m, "c")
	row := func() string {
		l := m.welcomeLayout()
		return ansi.Cut(plainRows(m)[l.model], l.x, l.x+l.width)
	}
	check := func(want string) {
		t.Helper()
		line := row()
		prefix, _, found := strings.Cut(line, want)
		if !strings.HasSuffix(line, "[see all]") || !found || strings.ContainsAny(line, "‹›…") {
			t.Fatalf("expected %q in a fixed row of full names: %q", want, line)
		}
		l := m.welcomeLayout()
		screen := uv.NewScreenBuffer(m.width, m.height)
		uv.NewStyledString(m.View().Content).Draw(screen, screen.Bounds())
		if screen.CellAt(l.x+ansi.StringWidth(prefix), l.model).Style.Attrs&uv.AttrReverse == 0 {
			t.Fatalf("missing highlight for %q in %q", want, line)
		}
	}
	if !strings.Contains(row(), "gpt-first  gpt-test") {
		t.Fatalf("expected both models: %q", row())
	}
	check("gpt-test")
	press(&m, "down")
	press(&m, "left")
	check("gpt-first")

	m.apply(session.Event{Kind: session.Catalog, Agent: session.Codex, Models: []string{
		"provider/family/very-long-model-2026", "mini",
	}})
	m = resized(m, 71, 10) // Compact desktop pane with room for one long choice.
	check("gpt-first")
	fixed := row()
	press(&m, "right")
	check("[see all]")
	press(&m, "right")
	check("gpt-first")
	press(&m, "left")
	check("[see all]")
	if fixed != row() || m.selectedModel() != "gpt-first" {
		t.Fatalf("moving to [see all] scrolled or changed the model: %q -> %q", fixed, row())
	}
	press(&m, "enter")
	if !m.form.picking || !strings.Contains(strings.Join(plainRows(m), "\n"), "Search models") {
		t.Fatal("Enter on [see all] should open the searchable picker")
	}
	press(&m, "down")
	press(&m, "enter")
	check("gpt-test")
	fixed = row()
	press(&m, "right")
	check("mini")
	press(&m, "right")
	check("[see all]")
	press(&m, "enter")
	press(&m, "esc")
	check("mini")
	if fixed != row() {
		t.Fatalf("inline choices moved: %q -> %q", fixed, row())
	}
	pressApply(&m)
	pressStart(&m)
	acceptCreation(t, &m, session.Codex, "mini", "/repo")
}

func TestHarnessChangesOnlyOnExplicitSelection(t *testing.T) {
	m := testModel()
	m.chats = m.chats[:2]
	m.installed[session.Codex] = false
	press(&m, "n")
	press(&m, "c")
	press(&m, "down")
	press(&m, "right")
	press(&m, "up")
	if m.form.field != agentField || m.selectedModel() != "Opus" {
		t.Fatal("vertical navigation changed the selected harness or model")
	}
	l := m.welcomeLayout()
	updated, _ := m.Update(tea.MouseWheelMsg{X: l.x + 3, Y: l.harness, Button: tea.MouseWheelDown})
	m = updated.(model)
	if m.form.field != modelField || m.form.agent != session.Claude || m.selectedModel() != "Opus" {
		t.Fatal("scrolling over Harness changed the settings")
	}
	press(&m, "up")
	press(&m, "space")
	press(&m, "down")
	if screen := strings.Join(plainRows(m), "\n"); !strings.Contains(screen, "Choose harness") || !strings.Contains(screen, "› π Pi") || !strings.Contains(screen, "✺ Codex") {
		t.Fatalf("expected both installed and missing harnesses in the picker:\n%s", screen)
	}
	press(&m, "esc")
	if m.selectedModel() != "Opus" {
		t.Fatal("cancelling the picker reset the model")
	}
	press(&m, "right")
	if m.form.agent != session.Pi || m.selectedModel() != "test/model" {
		t.Fatal("Right should skip unavailable Codex and select Pi's model")
	}
	press(&m, "left")
	if m.form.agent != session.Claude {
		t.Fatal("Left should skip unavailable Codex")
	}
	press(&m, "space")
	press(&m, "down")
	press(&m, "enter")
	pressApply(&m)
	pressStart(&m)
	acceptCreation(t, &m, session.Pi, "test/model", "/repo")
}

func TestMissingHarnessSelection(t *testing.T) {
	m := testModel()
	for i := range m.installed {
		m.installed[i] = i != session.OpenCode
	}
	// An old session and a cached model must not make the CLI available.
	m.chats = append(m.chats, chat{ID: 9, Agent: session.OpenCode, Model: "old-model"})
	m.models[session.OpenCode] = []string{"old-model"}
	m.openForm()
	original := m.form.combo
	for _, pair := range m.form.recent {
		if pair.agent == session.OpenCode {
			t.Fatal("uninstalled harness in recent choices")
		}
	}
	press(&m, "+")
	press(&m, "space")
	p := m.pickerLayout()
	y := p.y + 1 + p.rows
	rows := plainRows(m)
	if !strings.Contains(rows[y-1], "Antigravity") || !strings.Contains(rows[y], "OpenCode") {
		t.Fatalf("OpenCode must follow the installed harnesses: %q", rows[p.y+2:y+1])
	}
	role := func(x, y int) string {
		c := m.renderCanvas()
		return c.theme.styles[c.rows[y][x].style].key.role
	}
	if role(p.x+6, y) != "disabled" {
		t.Fatal("missing harness is not gray in the picker")
	}
	m.outbox = nil
	click(&m, p.x+6, y)
	l := m.welcomeLayout()
	rows = plainRows(m)
	prefix, _, found := strings.Cut(rows[l.harness], "OpenCode")
	if !found || role(ansi.StringWidth(prefix), l.harness) != "disabledSelected" {
		t.Fatalf("missing harness lost its disabled highlight: %q", rows[l.harness])
	}
	if !strings.Contains(rows[l.footer], "OpenCode is not installed  [ Apply ]") || role(l.x+l.width-3, l.footer) != "disabled" {
		t.Fatalf("expected explanation and disabled Apply: %q", rows[l.footer])
	}
	if strings.Contains(rows[l.model], "old-model") || strings.Contains(rows[l.model], "[see all]") {
		t.Fatalf("missing harness offered model selection: %q", rows[l.model])
	}
	click(&m, l.x+l.width-2, l.footer)
	click(&m, l.x+3, l.thinking)
	click(&m, l.x+l.width-2, l.model)
	press(&m, "/")
	press(&m, "x")
	pressApply(&m)
	if m.form.agent != session.OpenCode || m.form.field != agentField || m.form.picking || m.form.previous == nil || len(m.outbox) != 0 {
		t.Fatalf("missing harness accepted input: %+v, requests %v", m.form, m.outbox)
	}
	click(&m, l.x+1, l.footer)
	if m.form.previous != nil || m.form.combo != original {
		t.Fatal("Cancel should restore the previous harness and model")
	}
}

func TestMissingHarnessNavigation(t *testing.T) {
	for _, size := range [][2]int{{120, 38}, {80, 24}, {49, 24}, {32, 14}, {24, 10}} {
		m := resized(testModel(), size[0], size[1])
		m.installed = [session.AgentCount]bool{session.Codex: true}
		m.openForm()
		press(&m, "+")
		m.outbox = nil
		press(&m, "left")
		l := m.welcomeLayout()
		rows := plainRows(m)
		message := strings.Join(strings.Fields(strings.Join(rows[l.footer-2:l.footer+1], " ")), " ")
		if m.form.agent != session.Antigravity || !strings.Contains(message, "Antigravity is not installed") || !strings.Contains(rows[l.footer], "[ Apply ]") {
			t.Fatalf("missing explanation at %v: %q", size, message)
		}
		click(&m, l.x+l.width-2, l.footer)
		press(&m, "enter")
		if m.form.previous == nil || len(m.outbox) != 0 {
			t.Fatalf("activated an unavailable harness at %v", size)
		}
		press(&m, "space")
		if !m.form.picking || m.form.choice != session.AgentCount-1 {
			t.Fatalf("could not reopen the picker on the missing harness at %v", size)
		}
		press(&m, "esc")
		press(&m, "right")
		if m.form.agent != session.Codex || strings.Contains(plainRows(m)[l.footer], "not installed") {
			t.Fatalf("failed to return to an installed harness at %v", size)
		}
		pressApply(&m)
		if m.form.previous != nil || m.form.agent != session.Codex {
			t.Fatalf("Apply stayed disabled at %v", size)
		}
	}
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
	if r.title != r.y+9 || strings.TrimSpace(rows[r.title-1]) != "" || !strings.Contains(rows[r.title], "New chat") {
		t.Fatalf("expected a gap between the animation and New chat\n%s", first)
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
	acceptCreation(t, &m, session.Codex, "gpt-test", "/project")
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
			if !strings.Contains(rows[r.title], "New chat") {
				t.Fatalf("visual covered the title at %d columns, frame %d", width, frame)
			}
		}
	}
}

func TestWelcomeAnimationSpacing(t *testing.T) {
	for _, size := range []struct {
		width, height, top, title, project int
	}{
		{120, 37, 7, 16, 17}, // Desktop with room above the animation.
		{80, 24, 1, 9, 11},   // Keep the top border clear.
		{40, 44, 7, 3, 16},   // The mobile title stays above the animation.
		{40, 30, 5, 3, 13},   // Keep the entire back target clear.
	} {
		m := resized(testModel(), size.width, size.height)
		m.openForm()
		l := m.welcomeLayout()
		if l.y != size.top || l.title != size.title || l.project != size.project {
			t.Fatalf("wrong animation or form position at %dx%d: %+v", size.width, size.height, l)
		}
		rows := plainRows(m)
		if !strings.Contains(rows[l.title], "New chat") || !strings.Contains(rows[l.project], "Project") {
			t.Fatalf("animation covered the form at %dx%d:\n%s", size.width, size.height, strings.Join(rows, "\n"))
		}
	}
}

func TestWelcomeMouseAndNoAgents(t *testing.T) {
	m := resized(newModel("/project", session.Event{State: &session.State{Projects: []session.Project{{Name: "project", Path: "/project"}}}}, testTheme()), 80, 24)
	if !strings.Contains(m.View().Content, "PATH") || !strings.Contains(m.View().Content, "More") {
		t.Fatal("missing install guidance or harness list")
	}
	press(&m, "down")
	press(&m, "enter")
	if len(m.outbox) != 0 || !strings.Contains(m.View().Content, "Claude is not installed") {
		t.Fatal("the harness list should work with no installed agents")
	}
	m = resized(welcome("/project"), 80, 24)
	l := m.welcomeLayout()
	click(&m, l.x+l.width-2, l.combo)
	click(&m, l.x+5, l.harness)
	if !m.form.picking || m.choiceCount() != session.AgentCount {
		t.Fatal("clicking Harness should list every supported agent")
	}
	picker := m.pickerLayout()
	click(&m, picker.x+3, picker.y+3)
	if m.form.agent != session.Pi || sent(m, session.Create, 0) {
		t.Fatal("agent selection must allow model changes before starting")
	}
	click(&m, l.x+l.width-3, l.footer)
	if sent(m, session.Create, 0) {
		t.Fatal("Apply should not start a session")
	}
	click(&m, l.x+l.width-3, l.footer)
	acceptCreation(t, &m, session.Pi, "test/model", "/project")
}

func TestNewSessionSidebar(t *testing.T) {
	m := resized(testModel(), 80, 24)
	m.resizeSidebar(38)
	press(&m, "n")
	rows := plainRows(m)
	if !strings.Contains(rows[m.sidebarRows()[0].y], m.chat().Title) || m.welcomeLayout().x <= m.sidebarWidth {
		t.Fatalf("new chat did not fit beside the chat list:\n%s", strings.Join(rows, "\n"))
	}
	mouseDown(&m, m.sidebarWidth-1, 2)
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
	click(&m, 5, m.sidebarRows()[2].y)
	if m.form.open || m.chat().ID != 4 || m.focus != focusSidebar || m.chat().Unread {
		t.Fatal("clicking a chat did not leave the form and open the chat")
	}
	press(&m, "n")
	click(&m, 5, m.sidebarSearchY())
	if cursor := m.View().Cursor; m.form.open || m.focus != focusSearch || cursor == nil || cursor.Y != m.sidebarSearchY() {
		t.Fatal("search was not accessible from the new chat sidebar")
	}
}

func TestNewSessionTabReturnsToSidebar(t *testing.T) {
	for _, width := range []int{120, 36} {
		for _, keys := range [][]string{
			{"n"}, {"n", "enter", "down"}, {"n", "+"}, {"n", "+", "space"},
			{"n", "+", "down", "down", "space"}, {"/new"}, {"/new", "+", "/", "t"},
		} {
			m := resized(testModel(), width, 24)
			m.selected = 2
			if keys[0] == "/new" {
				m.openSelectedChat()
				m.chat().insert("/new")
				press(&m, "enter")
			} else {
				m.chat().insert("keep this draft")
				press(&m, "n")
			}
			for _, key := range keys[1:] {
				press(&m, key)
			}
			if !m.form.open {
				t.Fatalf("expected New chat after %v", keys)
			}
			before, draft := m.form, m.chat().Draft
			m.outbox = nil
			press(&m, "shift+tab")
			if !m.form.open || m.form.field != before.field || m.form.choice != before.choice || m.form.query != before.query {
				t.Fatalf("Shift+Tab changed the form after %v at width %d", keys, width)
			}
			press(&m, "tab")
			if m.dialogOpen() || m.focus != focusSidebar || !m.showSidebar() || m.View().Cursor != nil ||
				m.selected != 2 || m.chat().Draft != draft || len(m.outbox) != 0 {
				t.Fatalf("Tab did not return directly to chats after %v at width %d", keys, width)
			}
			press(&m, "tab")
			if !m.editingDraft() || m.chat().Draft != draft {
				t.Fatalf("second Tab did not resume the selected chat after %v", keys)
			}
		}
	}
}

func TestNewSessionTabWithoutChats(t *testing.T) {
	m := resized(welcome("/repo"), 40, 24)
	for _, key := range []string{"tab", "shift+tab"} {
		press(&m, key)
		if !m.form.open || m.form.field != projectField || m.showQuit {
			t.Fatalf("%s moved focus on first launch", key)
		}
	}
	press(&m, "enter")
	press(&m, "up")
	press(&m, "tab")
	if !m.form.choosingProject() || m.form.choice != -1 {
		t.Fatal("Tab changed the project picker without a sidebar")
	}
}

func TestNewSessionTabExceptions(t *testing.T) {
	m := testModel()
	press(&m, "n")
	press(&m, "enter")
	press(&m, "a")
	m.apply(session.Event{Kind: session.Directories, Dirs: []string{"work/"}})
	press(&m, "down")
	press(&m, "shift+tab")
	if m.form.dir.selected != 0 {
		t.Fatal("Shift+Tab moved the directory selection")
	}
	press(&m, "tab")
	if m.form.dir == nil || m.form.dir.path != "work/" {
		t.Fatal("Tab should still complete directory names")
	}
	press(&m, "esc")
	press(&m, "tab")
	if m.form.open || m.focus != focusSidebar {
		t.Fatal("Tab should leave the project picker after closing the path editor")
	}
	m.openSelectedChat()
	m.openChatModels()
	press(&m, "shift+tab")
	if !m.form.picking || m.form.choice != 0 {
		t.Fatal("Shift+Tab should still select the previous model in a chat")
	}
	press(&m, "tab")
	if !m.form.picking || m.form.choice != 1 || m.focus != focusComposer {
		t.Fatal("Tab should still select the next model in a chat")
	}
}

func TestNewSessionMobileBack(t *testing.T) {
	for _, size := range [][2]int{{40, 24}, {32, 13}, {28, 11}, {24, 9}, {24, 8}} {
		m := resized(testModel(), size[0], size[1])
		press(&m, "n")
		l := m.welcomeLayout()
		rows := plainRows(m)
		if !strings.Contains(rows[l.title], "New chat") || !strings.Contains(rows[l.project], "Project") ||
			!strings.Contains(rows[l.footer], "Start") || l.footer >= m.statusY() {
			t.Fatalf("header crowded the form at %v:\n%s", size, strings.Join(rows, "\n"))
		}
		if m.height >= 13 && !strings.Contains(rows[l.project+1], m.projects[m.form.project].Path) {
			t.Fatalf("header displaced the project path at %v", size)
		}
		click(&m, l.x+1, l.project)
		if !m.form.choosingProject() {
			t.Fatalf("header covered the project at %v", size)
		}
		click(&m, 1, 0)
		if !m.form.open || m.form.choosingProject() {
			t.Fatalf("Back did not restore the form at %v", size)
		}
		click(&m, m.width-1, m.mobileHeaderHeight()-1)
		if m.form.open || m.focus != focusSidebar {
			t.Fatalf("tapping the header padding did not return to the chat list at %v", size)
		}
	}
	m := resized(testModel(), 40, 24)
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

func TestMobileNewSessionBrowseWithoutKeyboard(t *testing.T) {
	m := resized(testModel(), 42, 32)
	tap := func(x, y int) {
		t.Helper()
		click(&m, x, y)
		if cursor := m.View().Cursor; cursor != nil {
			t.Fatalf("tap at (%d, %d) focused text at (%d, %d):\n%s", x, y, cursor.X, cursor.Y, strings.Join(plainRows(m), "\n"))
		}
	}
	tap(5, m.paneBottom())
	l := m.welcomeLayout()
	tap(l.x+3, l.project)
	tap(l.x+3, l.project)
	if m.form.dir == nil {
		t.Fatal("Add project did not open the directory list")
	}
	m.apply(session.Event{Kind: session.Directories, Dirs: []string{"work/", "src/"}})
	path := m.pathLayout()
	tap(path.x+3, path.y+3)
	if m.form.dir.path != "work/" {
		t.Fatal("tapping a directory should browse into it")
	}
	click(&m, path.x+2, path.y+1)
	if cursor := m.View().Cursor; cursor == nil || cursor.Y != path.y+1 {
		t.Fatal("tapping the path should enable editing")
	}
	tap(2, 1)
	tap(2, 1)
	tap(l.x+2, l.worktree)
	tap(l.x+l.width-2, l.combo)
	tap(l.x+l.width-2, l.model)
	if !m.form.picking || m.form.field != modelField {
		t.Fatal("Model did not open the model list")
	}
	press(&m, "shift+tab")
	if m.View().Cursor != nil {
		t.Fatal("Shift+Tab should leave model search unfocused while browsing")
	}
	p := m.pickerLayout()
	click(&m, p.x+4, p.y+1)
	if cursor := m.View().Cursor; cursor == nil || cursor.Y != p.y+1 {
		t.Fatal("tapping model search should focus it")
	}
	tap(p.x+4, p.itemY(0))
	tap(l.x+l.width-2, l.model)
	press(&m, "t")
	if m.form.query != "t" || m.View().Cursor == nil {
		t.Fatal("typing while browsing should start a search with the first key")
	}
}

func TestMobileSessionActionTargets(t *testing.T) {
	for _, size := range [][2]int{{42, 32}, {32, 24}, {32, 14}, {24, 9}} {
		m := resized(testModel(), size[0], size[1])
		click(&m, 5, m.paneBottom())
		l := m.welcomeLayout()
		rows := plainRows(m)
		if strings.Trim(strings.TrimSpace(rows[l.footer]), "│[] ") != "Start" {
			t.Fatalf("missing Start button at %v: %q", size, rows[l.footer])
		}
		first, last := l.footer, l.footer
		if m.height >= 24 {
			first, last = first-1, last+1
			if !strings.Contains(rows[first], "╭") || !strings.Contains(rows[last], "╯") || last >= m.statusY() {
				t.Fatalf("misplaced Start outline at %v", size)
			}
		}
		for y := first; y <= last; y++ {
			for _, x := range []int{l.x, m.width / 2, l.x + l.width - 1} {
				tapped := m
				click(&tapped, x, y)
				if !tapped.form.creating || tapped.form.worktree {
					t.Fatalf("missed Start at %v (%d, %d)", size, x, y)
				}
			}
		}
		click(&m, l.x+l.width-2, l.combo)
		for y := first; y <= last; y++ {
			for _, x := range []int{l.x, l.x + l.width - 1} {
				tapped := m
				click(&tapped, x, y)
				if tapped.form.previous != nil || !tapped.form.open || tapped.form.creating {
					t.Fatalf("missed Cancel or Apply at %v (%d, %d)", size, x, y)
				}
			}
		}
	}
}

func TestDesktopNewSessionStillFocusesTextFields(t *testing.T) {
	m := resized(testModel(), 100, 30)
	m.openForm()
	l := m.welcomeLayout()
	click(&m, l.x+1, l.project)
	click(&m, l.x+1, l.project)
	if m.form.dir == nil || m.View().Cursor == nil {
		t.Fatal("desktop path field should open focused")
	}
	press(&m, "esc")
	press(&m, "esc")
	click(&m, l.x+l.width-2, l.combo)
	click(&m, l.x+l.width-2, l.model)
	if !m.form.picking || m.View().Cursor == nil {
		t.Fatal("desktop model search should open focused")
	}
}

func TestNewSessionMouseOptions(t *testing.T) {
	for _, size := range [][2]int{{80, 24}, {49, 45}, {49, 23}, {32, 14}, {26, 10}} {
		m := resized(testModel(), size[0], size[1])
		click(&m, 4, m.paneBottom())
		l := m.welcomeLayout()
		right := l.x + l.width - 1
		click(&m, right, l.project)
		if m.narrow() {
			if !m.form.choosingProject() || m.form.project != 0 {
				t.Fatal("the right edge should open the list without changing the project")
			}
			p := m.pickerLayout()
			click(&m, right, p.itemY(1))
		}
		click(&m, right-1, l.combo)
		selectChoice := func(y int, name, arrow string) {
			t.Helper()
			row := ansi.Cut(plainRows(m)[y], l.x, l.x+l.width)
			prefix, _, ok := strings.Cut(row, name)
			if m.narrow() || !ok && y == l.model {
				click(&m, right, y)
				p := m.pickerLayout()
				for i := range p.rows {
					if strings.Contains(plainRows(m)[p.itemY(i)], name) {
						click(&m, p.x+3, p.itemY(i))
						break
					}
				}
			} else {
				if !ok {
					prefix, _, ok = strings.Cut(row, arrow)
				}
				if !ok {
					t.Fatalf("can't reach %s at %v: %q", name, size, row)
				}
				click(&m, l.x+ansi.StringWidth(prefix), y)
			}
			selected := m.selectedModel()
			if y == l.harness {
				selected = session.Agents[m.form.agent].Name
			}
			if selected != name || m.form.picking {
				t.Fatalf("could not select %s at %v: %q", name, size, row)
			}
		}
		selectChoice(l.harness, "Codex", "‹")
		selectChoice(l.harness, "Pi", "›")
		selectChoice(l.harness, "Codex", "‹")
		selectChoice(l.model, "gpt-test", "")
		selectChoice(l.model, "gpt-first", "")
		selectChoice(l.model, "gpt-test", "")
		click(&m, right, l.footer)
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

func TestEnterActivatesSessionSettings(t *testing.T) {
	m := testModel()
	m.openForm()
	press(&m, "enter")
	if m.form.field != projectField || !m.form.picking {
		t.Fatal("Enter on Project should open the picker")
	}
	press(&m, "esc")
	press(&m, "down")
	press(&m, "enter")
	if m.form.field != worktreeField || m.form.worktree {
		t.Fatal("Enter on a recent pair should advance to Worktree")
	}
	press(&m, "enter")
	if m.form.field != worktreeField || !m.form.worktree || sent(m, session.Create, 0) {
		t.Fatal("Enter should toggle Worktree without advancing or starting")
	}
	press(&m, "down")
	press(&m, "enter")
	req := m.outbox[len(m.outbox)-1]
	if req.Kind != session.Create || req.Thinking != "" || !req.Worktree || req.Model != "test/model" {
		t.Fatalf("wrong settings after Enter navigation: %+v", req)
	}
}

func TestThinkingLevelForOneSession(t *testing.T) {
	m := resized(testModel(), 110, 24)
	m.chats = m.chats[:1]
	m.openForm()
	press(&m, "c")
	press(&m, "down")
	press(&m, "down")
	l := m.welcomeLayout()
	row := plainRows(m)[l.thinking]
	before, _, ok := strings.Cut(row, " High ")
	if !ok {
		t.Fatalf("missing High choice: %q", row)
	}
	click(&m, ansi.StringWidth(before)+1, l.thinking)
	pressApply(&m)
	if !strings.Contains(plainRows(m)[l.combo+1], "gpt-test · High") {
		t.Fatalf("missing selected thinking level: %s", plainRows(m)[l.combo+1])
	}
	press(&m, "c")
	press(&m, "right")
	press(&m, "down")
	press(&m, "down")
	if m.form.thinkingLevel() != "" {
		t.Fatal("a different harness should start on Auto")
	}
	press(&m, "right")
	if m.form.thinkingLevel() != "off" {
		t.Fatal("Pi should offer explicit Off separately from Auto")
	}
	press(&m, "space")
	if !strings.Contains(strings.Join(plainRows(m), "\n"), "Thinking level") {
		t.Fatal("missing thinking picker")
	}
	press(&m, "down")
	press(&m, "enter")
	if m.form.thinkingLevel() != "minimal" {
		t.Fatal("thinking picker did not select Minimal")
	}
	press(&m, "esc")
	pressStart(&m)
	req := m.outbox[len(m.outbox)-1]
	if req.Kind != session.Create || req.Agent != session.Codex || req.Thinking != "high" {
		t.Fatalf("Cancel should restore the applied level: %+v", req)
	}
	m.openForm()
	if m.form.thinkingLevel() != "" {
		t.Fatal("custom level leaked to the next session")
	}
}

func TestProjectStepsUseWelcomeColumn(t *testing.T) {
	for _, size := range [][2]int{{120, 38}, {80, 24}, {40, 22}, {26, 10}} {
		m := resized(testModel(), size[0], size[1])
		m.openForm()
		l := m.welcomeLayout()
		base := plainRows(m)
		press(&m, "enter")
		check := func(title string, y int) {
			t.Helper()
			rows := plainRows(m)
			back := "Cancel"
			if title == "Add project" {
				back = "Back"
			}
			if !strings.Contains(rows[l.title], title) || !strings.Contains(rows[l.footer], back) {
				t.Fatalf("missing project page at %v:\n%s", size, strings.Join(rows, "\n"))
			}
			for i, row := range rows {
				if strings.Contains(ansi.Cut(row, l.x, l.x+l.width), "Worktree") ||
					ansi.Cut(row, 0, m.conversationX()) != ansi.Cut(base[i], 0, m.conversationX()) {
					t.Fatalf("wrong content behind %s at %v: %q", title, size, row)
				}
			}
			if m.showMosh() {
				for i := l.y; i < l.y+8; i++ {
					if rows[i] != base[i] {
						t.Fatalf("%s covered the animation at %v", title, size)
					}
				}
			}
			buffer := uv.NewScreenBuffer(m.width, m.height)
			uv.NewStyledString(m.View().Content).Draw(buffer, buffer.Bounds())
			for x := m.conversationX(); x < m.width; x++ {
				reverse := buffer.CellAt(x, y).Style.Attrs&uv.AttrReverse != 0
				if reverse != (x >= l.x && x < l.x+l.width) {
					t.Fatalf("%s highlight at column %d for %v", title, x, size)
				}
			}
		}
		check("Choose project", m.pickerLayout().itemY(0))
		click(&m, l.x+2, l.project)
		m.apply(session.Event{Kind: session.Directories, Dirs: []string{"work/"}})
		press(&m, "down")
		check("Add project", m.pathLayout().itemY(0))
		click(&m, l.x+1, l.footer)
		check("Choose project", m.pickerLayout().itemY(0))
		click(&m, l.x+1, l.footer)
		if !m.form.open || m.form.picking || m.form.project != 0 || !strings.Contains(plainRows(m)[l.title], "New chat") {
			t.Fatal("Back should return to New chat without changing the project")
		}
	}
}

func TestProjectPageScrollAndBack(t *testing.T) {
	m := resized(testModel(), 26, 10)
	m.projects = append(m.projects, session.Project{Name: "notes", Path: strings.Repeat("/projects", 10) + "/notes"})
	m.openForm()
	press(&m, "space")
	press(&m, "down")
	press(&m, "down")
	l := m.welcomeLayout()
	rows := plainRows(m)
	if !strings.Contains(rows[l.project+2], "● notes") || !strings.Contains(rows[l.footer-2], "/notes") {
		t.Fatalf("selected project or path scrolled out of view:\n%s", strings.Join(rows, "\n"))
	}
	click(&m, l.x+l.width-1, l.footer)
	if m.form.project != 2 || m.form.picking {
		t.Fatal("Select did not apply the highlighted project")
	}
	press(&m, "enter")
	press(&m, "up")
	click(&m, 2, 1)
	if !m.form.open || m.form.picking || m.form.project != 2 {
		t.Fatal("mobile Back should cancel the selection")
	}
	m = resized(m, 120, 38)
	press(&m, "enter")
	press(&m, "a")
	click(&m, 4, m.sidebarRows()[2].y)
	if m.form.open || m.form.picking || m.form.dir != nil || m.chat().ID != 4 {
		t.Fatal("clicking a chat should leave project setup")
	}
}

func TestSpacePicksProjectAndModelBeforeCreating(t *testing.T) {
	m := testModel()
	m.chats = m.chats[:2]
	press(&m, "n")
	press(&m, "space")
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
	press(&m, "space")
	press(&m, "down")
	press(&m, "enter")
	press(&m, "c")
	press(&m, "down")
	press(&m, "space")
	if screen := strings.Join(plainRows(m), "\n"); !strings.Contains(screen, "Choose model") || !strings.Contains(screen, "Sonnet") {
		t.Fatalf("model choices not visible:\n%s", screen)
	}
	press(&m, "down")
	press(&m, "enter")
	if m.form.picking || m.form.field != modelField || sent(m, session.Create, 0) {
		t.Fatal("choosing a model should return to the form without starting")
	}
	press(&m, "space")
	if !strings.Contains(strings.Join(plainRows(m), "\n"), "› Opus") {
		t.Fatal("picker lost the current model")
	}
	press(&m, "down")
	press(&m, "esc")
	pressApply(&m)
	pressStart(&m)
	acceptCreation(t, &m, session.Claude, "Opus", "/git/website")
}

func TestCompactPickerMouseAndScroll(t *testing.T) {
	m := resized(testModel(), 26, 10)
	m.chats = m.chats[:2]
	press(&m, "n")
	l := m.welcomeLayout()
	click(&m, l.x+3, l.project)
	p := m.pickerLayout()
	click(&m, p.x+3, p.y+3)
	if m.form.project != 1 || m.form.picking {
		t.Fatal("could not click second project")
	}
	click(&m, l.x+l.width-2, l.combo)
	click(&m, l.x+3, l.model)
	m.apply(session.Event{Kind: session.Catalog, Agent: session.Claude, Models: []string{"provider/fifth", "provider/last"}})
	for range 5 {
		updated, _ := m.Update(tea.MouseWheelMsg{X: p.x + 3, Y: p.y + 2, Button: tea.MouseWheelDown})
		m = updated.(model)
	}
	p = m.pickerLayout()
	last := p.y + 1 + p.rows
	if row := plainRows(m)[last]; !strings.Contains(row, "● provider/last") {
		t.Fatalf("scrolled selection not visible: %s", row)
	}
	click(&m, p.x+3, last)
	click(&m, l.x+3, l.model)
	click(&m, 0, 0)
	if m.form.picking || !m.form.open || sent(m, session.Create, 0) {
		t.Fatal("outside click should only dismiss the picker")
	}
	click(&m, l.x+l.width-2, l.footer)
	click(&m, l.x+l.width-2, l.footer)
	acceptCreation(t, &m, session.Claude, "provider/last", "/git/website")
}

func TestModelSearchSelectionAndCancel(t *testing.T) {
	m := resized(testModel(), 26, 10)
	m.openForm()
	press(&m, "+")
	m.apply(session.Event{Kind: session.Catalog, Agent: session.Pi, Models: []string{
		"other/alpha", "Qwen/one", "other/beta", "qwen/two", "qwen/three", "qwen/four",
	}})
	l := m.welcomeLayout()
	line := plainRows(m)[l.model]
	if !strings.Contains(line, "test/model") || strings.ContainsAny(line, "‹›…") {
		t.Fatalf("expected the current model in a single tappable row: %q", line)
	}
	click(&m, m.width/2, l.model)
	if m.View().Cursor != nil || !strings.Contains(plainRows(m)[m.pickerLayout().y+1], "Search models") {
		t.Fatal("tapping Model should show the list without focusing search")
	}
	for _, key := range []string{"q", "w", "e", "n", "/"} {
		press(&m, key)
	}
	p := m.pickerLayout()
	if !strings.Contains(plainRows(m)[p.y+2], "● Qwen/one") || m.selectedModel() != "test/model" {
		t.Fatal("typing a provider should filter without applying the match")
	}
	for range 3 {
		m.handleMouseWheel(tea.Mouse{Button: tea.MouseWheelDown})
	}
	p = m.pickerLayout()
	if !strings.Contains(plainRows(m)[p.y+1+p.rows], "● qwen/four") {
		t.Fatal("scrolling did not reveal the last filtered model")
	}
	click(&m, p.x+4, p.y+1+p.rows)
	if m.selectedModel() != "qwen/four" || m.form.picking {
		t.Fatal("click should select the matching catalog entry, not its row number")
	}
	press(&m, "space")
	press(&m, "k")
	press(&m, "j")
	press(&m, "enter")
	if !strings.Contains(strings.Join(plainRows(m), "\n"), "No matching models") {
		t.Fatal("Enter on an empty search should leave the picker open")
	}
	press(&m, "ctrl+u")
	if !strings.Contains(strings.Join(plainRows(m), "\n"), "● qwen/four") {
		t.Fatal("clearing the query should return to the selected model")
	}
	press(&m, "a")
	press(&m, "esc")
	pressApply(&m)
	pressStart(&m)
	acceptCreation(t, &m, session.Pi, "qwen/four", "/repo")
}

func TestTypingOpensModelSearch(t *testing.T) {
	m := resized(testModel(), 26, 10)
	m.openForm()
	press(&m, "+")
	m.apply(session.Event{Kind: session.Catalog, Agent: session.Pi, Models: []string{"alpha", "qwen", "beta"}})
	press(&m, "enter")
	press(&m, "q")
	if line := plainRows(m)[m.pickerLayout().y+1]; !strings.Contains(line, "🔍 q") || m.View().Cursor == nil {
		t.Fatalf("search lost the first typed character: %q", line)
	}
	press(&m, "enter")
	if m.selectedModel() != "qwen" || m.form.field != modelField {
		t.Fatal("typing should open a filtered picker and select the matching model")
	}
	updated, _ := m.Update(tea.PasteMsg{Content: "beta"})
	m = updated.(model)
	press(&m, "enter")
	if m.selectedModel() != "beta" {
		t.Fatal("pasting a model name should start a fresh search")
	}
}

func TestTypingBeforeCatalogArrives(t *testing.T) {
	m := resized(loadingWelcome("/repo"), 80, 24)
	press(&m, "+")
	press(&m, "b")
	if !strings.Contains(plainRows(m)[m.pickerLayout().y+2], "Loading") {
		t.Fatal("search should wait for model discovery")
	}
	m.apply(session.Event{Kind: session.Catalog, Agent: session.Codex, Models: []string{"alpha", "beta"}})
	press(&m, "enter")
	if m.selectedModel() != "beta" {
		t.Fatal("the pending query should filter the incoming catalog")
	}
}

func TestClaudeDiscoveryAndSelection(t *testing.T) {
	const opus, sonnet = "claude-opus-5-5", "claude-sonnet-5-5"
	catalog := session.Event{
		Kind: session.Catalog, Agent: session.Claude, Models: []string{opus, sonnet},
		ModelAliases: map[string]string{"opus": opus, "sonnet": sonnet},
		ModelLabels:  map[string]string{opus: "Opus 5.5", sonnet: "Sonnet 5.5"},
	}
	newClaude := func(chats ...session.Chat) model {
		state := &session.State{Projects: []session.Project{{Name: "repo", Path: "/repo"}}, Chats: chats, SidebarWidth: 34}
		m := resized(newModel("/repo", session.Event{State: state, Installed: [session.AgentCount]bool{session.Claude: true}}, testTheme()), 120, 36)
		if !m.form.open {
			m.openForm()
		}
		return m
	}
	m := newClaude()
	if len(m.outbox) != 1 || m.outbox[0].Kind != session.Discover || m.outbox[0].Agent != session.Claude || m.outbox[0].Path != "/repo" || m.selectedModel() != "" {
		t.Fatalf("expected Claude discovery: %+v", m.outbox)
	}
	press(&m, "+")
	m.openModelSearch("sonnet 5.5")
	m.apply(catalog)
	if m.choiceCount() != 1 || m.selectedModel() != opus || !strings.Contains(strings.Join(plainRows(m), "\n"), "Sonnet 5.5") {
		t.Fatal("missing CLI default or versioned label during search")
	}
	m.filterModels(sonnet)
	if m.choiceCount() != 1 {
		t.Fatal("exact Claude model ID was not searchable")
	}
	press(&m, "enter")
	pressApply(&m)
	pressStart(&m)
	acceptCreation(t, &m, session.Claude, sonnet, "/repo")
	if !strings.Contains(strings.Join(plainRows(m), "\n"), "Claude  /  Sonnet 5.5") {
		t.Fatal("versioned label missing in chat header")
	}

	// Model discovery can finish while the editor is open on a saved alias.
	m = newClaude(session.Chat{ID: 1, Agent: session.Claude, Model: "Sonnet", SessionID: "saved"})
	press(&m, "+")
	m.apply(catalog)
	press(&m, "esc")
	if m.selectedModel() != sonnet || m.chat().Model != "Sonnet" || len(m.models[session.Claude]) != 2 {
		t.Fatalf("resolved shortcut and saved chat diverged: %q, %+v", m.selectedModel(), m.chat())
	}
	pressStart(&m)
	acceptCreation(t, &m, session.Claude, sonnet, "/repo")
	m.openForm()
	if len(m.form.recent) != 1 {
		t.Fatal("alias and pinned ID duplicated the same recent model")
	}
}

func TestModelSearchTracksCatalogGrowth(t *testing.T) {
	m := resized(testModel(), 26, 10)
	m.openForm()
	press(&m, "+")
	press(&m, "/")
	updated, _ := m.Update(tea.PasteMsg{Content: "LONG-PROVIDER/MODEL-界\n"})
	m = updated.(model)
	press(&m, "backspace")
	press(&m, "down")
	press(&m, "enter")
	if !m.form.picking || m.selectedModel() != "test/model" {
		t.Fatal("empty search changed the session")
	}
	m.apply(session.Event{Kind: session.Catalog, Agent: session.Pi, Models: []string{
		"other/ignored", "long-provider/model-a", "long-provider/model-b",
	}})
	press(&m, "down")
	m.apply(session.Event{Kind: session.Catalog, Agent: session.Pi, Models: []string{
		"long-provider/model-b", "long-provider/model-c",
	}})
	if cursor := m.View().Cursor; cursor == nil || cursor.X >= m.width || m.choiceCount() != 3 {
		t.Fatal("late models should extend the active search without duplicates or cursor overflow")
	}
	press(&m, "enter")
	pressApply(&m)
	pressStart(&m)
	acceptCreation(t, &m, session.Pi, "long-provider/model-b", "/repo")
}

func TestOnlyProjectStillOpensPicker(t *testing.T) {
	m := resized(welcome("/project"), 80, 24)
	press(&m, "space")
	if !strings.Contains(strings.Join(plainRows(m), "\n"), "Choose project") || sent(m, session.Create, 0) {
		t.Fatal("Space skipped the single-project picker")
	}
	press(&m, "enter")
	press(&m, "c")
	press(&m, "down")
	press(&m, "space")
	if !strings.Contains(strings.Join(plainRows(m), "\n"), "Choose model") || sent(m, session.Create, 0) {
		t.Fatal("Space skipped the single-model picker")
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
	for _, key := range []string{"down", "down", "space"} {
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

func TestAllHarnessesSelectable(t *testing.T) {
	m := resized(testModel(), 80, 24)
	for i := range session.Agents {
		m.installed[i] = true
	}
	m.openForm()
	press(&m, "+")
	first := m.form.agent
	for i := range session.AgentCount {
		want := (first + i) % session.AgentCount
		if m.form.agent != want {
			t.Fatalf("agent %d, want %d", m.form.agent, want)
		}
		row := plainRows(m)[m.welcomeLayout().harness]
		if !strings.Contains(row, session.Agents[want].Name) {
			t.Fatalf("missing selected harness %s in %q", session.Agents[want].Name, row)
		}
		press(&m, "right")
	}
	if m.form.agent != first {
		t.Fatal("did not wrap")
	}
}

func TestMobileSessionPickers(t *testing.T) {
	m := resized(testModel(), 49, 45)
	m.openForm()
	l := m.welcomeLayout()
	click(&m, m.width/2, l.combo)
	original := m.form.combo
	for _, field := range []struct {
		y, id int
		title string
	}{
		{l.harness, agentField, "Choose harness"},
		{l.model, modelField, "Choose model"},
		{l.thinking, thinkingField, "Thinking level"},
	} {
		for _, x := range []int{0, m.width / 2, m.width - 1} {
			for _, y := range []int{field.y - 1, field.y, field.y + 1} {
				click(&m, x, y)
				screen := strings.Join(plainRows(m), "\n")
				if !m.form.picking || m.form.field != field.id || !strings.Contains(screen, field.title) ||
					!strings.Contains(screen, "← Back") || strings.ContainsAny(screen, "‹›") || strings.Contains(screen, "Apply") || m.View().Cursor != nil {
					t.Fatalf("unexpected picker on tap at %d,%d, want %s:\n%s", x, y, field.title, screen)
				}
				click(&m, x, 1)
				if m.form.picking || m.form.previous == nil || m.form.combo != original {
					t.Fatal("Back should keep the current settings")
				}
			}
		}
	}
	click(&m, l.x, l.harness)
	p := m.pickerLayout()
	if p.rowHeight != 3 || p.rows != session.AgentCount {
		t.Fatalf("expected a tall target for every harness: %+v", p)
	}
	for row, agent := range m.harnesses() {
		for _, y := range []int{p.itemY(row) - 1, p.itemY(row), p.itemY(row) + 1} {
			tap := m
			click(&tap, m.width-1, y)
			if tap.form.agent != agent || tap.form.picking || tap.form.previous == nil {
				t.Fatalf("could not select %s at row %d", session.Agents[agent].Name, y)
			}
			if !tap.installed[agent] {
				if !strings.Contains(strings.Join(plainRows(tap), "\n"), session.Agents[agent].Name+" is not installed") {
					t.Fatalf("missing installation notice for %s", session.Agents[agent].Name)
				}
				click(&tap, l.x+l.width-2, l.footer)
				if tap.form.previous == nil || tap.form.creating {
					t.Fatal("applied a missing harness")
				}
			}
		}
	}
}

func TestMobileSessionPagingAndResize(t *testing.T) {
	m := resized(testModel(), 49, 45)
	m.openForm()
	l := m.welcomeLayout()
	click(&m, l.x+1, l.combo)
	for _, letter := range "abcdefghijklmnopqrstuvwxyz" {
		m.addModel(m.form.agent, "suite/"+string(letter))
	}
	original := m.selectedModel()
	click(&m, l.x+1, l.model)
	m = resized(m, 49, 23)
	p := m.pickerLayout()
	page := p.y + p.height - 2
	if p.rowHeight != 2 || !strings.Contains(plainRows(m)[page], "Next") || strings.Contains(plainRows(m)[page], "Prev") {
		t.Fatalf("first page: %q", plainRows(m)[page])
	}
	click(&m, m.width-1, page)
	next := m.pickerLayout()
	if next.first != p.rows || !strings.Contains(plainRows(m)[page], "Prev") || m.selectedModel() != original {
		t.Fatal("Next should reveal the following page without applying a model")
	}
	click(&m, 0, page)
	if m.pickerLayout().first != 0 {
		t.Fatal("Prev did not return to the first page")
	}
	for i := 0; i < m.choiceCount(); i++ {
		p = m.pickerLayout()
		if p.first+p.rows == m.choiceCount() {
			break
		}
		click(&m, m.width-2, page)
	}
	if strings.Contains(plainRows(m)[page], "Next") || m.View().Cursor != nil {
		t.Fatal("last page should have neither Next nor a text cursor")
	}
	click(&m, m.width/2, p.itemY(p.rows-1)+1)
	if m.form.picking || m.selectedModel() != "suite/z" {
		t.Fatalf("last item after resize: %q", m.selectedModel())
	}
	press(&m, "right")
	if m.selectedModel() != original {
		t.Fatalf("keyboard did not wrap after the final model: %q", m.selectedModel())
	}
}
