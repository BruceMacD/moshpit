package tui

import (
	"image/color"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
	"moshpit/internal/session"
)

func testTheme() *theme { return newTheme(defaultPalette, defaultSettings) }

func testModel() model {
	m := newModel("/repo", session.Event{
		State:     &session.State{Projects: []session.Project{{Name: "repo", Path: "/repo"}, {Name: "website", Path: "/git/website"}}, SidebarWidth: 34},
		Installed: [session.AgentCount]bool{true, true, true},
	}, testTheme())
	m.form = sessionForm{}
	m.outbox = nil
	m.welcomeTicking = false
	m.models[session.Claude] = []string{"Sonnet", "Opus", "Haiku"}
	m.models[session.Codex] = []string{"gpt-first", "gpt-test"}
	m.models[session.Pi] = []string{"test/model"}
	m.chats = []chat{
		{ID: 1, Agent: session.Codex, Model: "gpt-test", Title: "Trace the auth regression", Status: "working", PinNumber: 1, RunID: 1, RunStartedAt: m.spinnerTime,
			Messages: []session.Message{
				{Role: "user", Text: "Investigate the login timeout."},
				{Role: "thinking", Text: "Check the millisecond timestamps and compare expiry with the refresh window."},
				{Role: "tool", Text: "Read auth.go"},
				{Role: "result", Text: "time.Now().Unix()"},
				{Role: "agent", Text: "The refresh handler uses seconds for a millisecond timestamp. The wrong unit triggers an early logout."},
				{Role: "tool", Text: "Run go test ./..."},
				{Role: "agent", Text: "Fixed the unit mismatch. All five session tests pass."},
			}},
		{ID: 2, Agent: session.Claude, Model: "Sonnet", Title: "Fix the rate-limit window", Status: "done", Unread: true, Messages: []session.Message{{Role: "user", Text: "Check the millisecond boundary."}}},
		{ID: 3, Agent: session.Pi, Model: "test/model", Title: "Tidy the session renderer", Status: "ready", SessionID: "renderer"},
		{ID: 4, Agent: session.Pi, Model: "test/model", Title: "Normalize CLI events", Status: "ready", SessionID: "events"},
	}
	m.width, m.height = 120, 38
	return m
}

func sent(m model, kind string, id int) bool {
	for _, req := range m.outbox {
		if req.Kind == kind && req.ID == id {
			return true
		}
	}
	return false
}

// The client must wait for the server-assigned ID before opening the composer.
func acceptCreation(t *testing.T, m *model, agent int, name, path string) {
	t.Helper()
	for _, req := range m.outbox {
		if req.Kind != session.Create {
			continue
		}
		if req.Agent != agent || req.Model != name || req.Path != path || req.Worktree {
			t.Fatalf("unexpected creation request: %+v", req)
		}
		m.apply(session.Event{Kind: session.Created, Self: true, Chat: &session.Chat{ID: 99, Title: "New chat", Status: "ready", Agent: agent, Model: name, ProjectPath: path, Project: m.projects[m.form.project].Name, Worktree: "Current directory", Scroll: session.Latest}})
		return
	}
	t.Fatal("no create request")
}

func change(m *model, index int, status string, messages ...session.Message) {
	c := session.Chat(m.chats[index])
	c.Status, c.Messages, c.Unread = status, messages, status == "done"
	m.apply(session.Event{Kind: session.Changed, Chat: &c})
}

func press(m *model, key string) tea.Cmd {
	updated, cmd := m.Update(keyPress(key))
	*m = updated.(model)
	return cmd
}

func pressStart(m *model) {
	for range startField {
		if m.form.field == startField {
			break
		}
		press(m, "down")
	}
	press(m, "enter")
}

func pressApply(m *model) {
	for range applyField - agentField {
		if m.form.field == applyField {
			break
		}
		press(m, "down")
	}
	press(m, "enter")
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
	if key == "shift+enter" {
		return tea.KeyPressMsg{Code: tea.KeyEnter, Mod: tea.ModShift}
	}
	if key == "shift+tab" {
		return tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift}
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
	if m.showNotifications || m.updateDialog == nil {
		t.Fatal("u did not open harness updates")
	}
}

func TestMobileExitButton(t *testing.T) {
	const label = "[ Exit ]"
	for _, size := range [][2]int{{49, 23}, {36, 19}, {24, 12}, {40, 9}, {20, 7}} {
		m := resized(testModel(), size[0], size[1])
		m.chat().Draft = "keep this draft"
		rows := plainRows(m)
		x := m.width - len(label)
		if !strings.HasSuffix(rows[0], label) || !strings.Contains(rows[m.sidebarSearchY()], "Search") {
			t.Fatalf("missing Exit or Search at %v:\n%s", size, strings.Join(rows, "\n"))
		}
		c := m.renderCanvas()
		for _, cell := range c.rows[0][x:] {
			if m.theme.styles[cell.style].key.role != "muted" {
				t.Fatalf("Exit should use the muted color at %v", size)
			}
		}
		for row := range min(3, max(1, m.sidebarSearchY())) {
			for _, col := range []int{x, x + 4, m.width - 1} {
				tap := m
				if cmd := click(&tap, col, row); cmd == nil || cmd() != tea.Quit() {
					t.Fatalf("tap at (%d, %d) missed Exit at %v", col, row, size)
				}
				if tap.showQuit || len(tap.outbox) != 0 || tap.chat().Status != "working" || tap.chat().Draft != "keep this draft" {
					t.Fatal("Exit should only detach the current UI")
				}
			}
		}
		click(&m, 3, m.sidebarSearchY())
		m.searchQuery = strings.Repeat("x", m.width)
		if cursor := m.View().Cursor; cursor == nil || cursor.Y == 0 && cursor.X >= x || !strings.HasSuffix(plainRows(m)[0], label) {
			t.Fatalf("search overlaps Exit at %v", size)
		}
	}
}

func TestMobileExitRequiresChatListTap(t *testing.T) {
	m := resized(testModel(), 49, 23)
	x, y := m.width-4, 0
	mouseDown(&m, x, y)
	_, cmd := m.Update(tea.MouseReleaseMsg{X: x, Y: y + 1, Button: tea.MouseLeft})
	if cmd != nil {
		t.Fatal("dragging over Exit triggered a tap")
	}
	m.showQuit = true
	if cmd := click(&m, x, y); cmd != nil || m.showQuit {
		t.Fatal("a tap outside a dialog should only dismiss it")
	}
	m.openSelectedChat()
	if strings.Contains(plainRows(m)[y], "[ Exit ]") || click(&m, x, y) != nil || m.focus != focusSidebar {
		t.Fatal("the chat header should still return to the list")
	}
	m = resized(m, narrowWidth, 23)
	if strings.Contains(strings.Join(plainRows(m), "\n"), "[ Exit ]") || click(&m, m.sidebarRight()-6, y) != nil {
		t.Fatal("desktop should not have an Exit button")
	}
}

func TestMobileNewChatButton(t *testing.T) {
	const label = "+ New chat"
	for _, size := range [][2]int{{44, 28}, {33, 17}, {32, 16}, {24, 10}, {20, 7}} {
		m := resized(testModel(), size[0], size[1])
		y, x := m.height-3, (m.width-len(label))/2
		rows := plainRows(m)
		if ansi.Cut(rows[y], x, x+len(label)) != label {
			t.Fatalf("misaligned New chat label at %v: %q", size, rows[y])
		}
		first, edge := y, x-2
		if m.height >= 17 {
			first, edge = y-1, 1
			line := strings.Repeat("─", m.width-4)
			if rows[y-1] != " ╭"+line+"╮ " || rows[y+1] != " ╰"+line+"╯ " {
				t.Fatalf("missing New chat outline at %v: %q", size, rows[y-1:y+2])
			}
		} else if !strings.Contains(rows[y], "[ + New chat ]") {
			t.Fatalf("missing compact button at %v: %q", size, rows[y])
		}
		screen := uv.NewScreenBuffer(m.width, m.height)
		uv.NewStyledString(m.View().Content).Draw(screen, screen.Bounds())
		fg := screen.CellAt(edge, y).Style.Fg
		if fg == nil || color.RGBAModel.Convert(fg) != color.RGBAModel.Convert(m.theme.colors.Accent) ||
			screen.CellAt(x, y).Style.Attrs&uv.AttrBold == 0 {
			t.Fatalf("expected an accent border and bold New chat label at %v", size)
		}
		for line := first; line < m.statusY(); line++ {
			for _, col := range []int{0, m.width / 2, m.width - 1} {
				tapped := m
				click(&tapped, col, line)
				if !tapped.form.open || tapped.selected != m.selected {
					t.Fatalf("tap at (%d, %d) missed New chat at %v", col, line, size)
				}
			}
		}
	}
}

func TestEnterOpensChatComposer(t *testing.T) {
	m := testModel()
	m.chat().Status = "ready"
	press(&m, "enter")
	if m.focus != focusComposer {
		t.Fatalf("Enter focus = %v, want composer", m.focus)
	}
	cursor := m.View().Cursor
	if cursor == nil {
		t.Fatal("Enter did not place the cursor in the composer")
	}
	if cursor.Y != m.composerInputY() || cursor.X != m.composerInputX() {
		t.Fatalf("composer cursor = (%d, %d), want (%d, %d)", cursor.X, cursor.Y, m.composerInputX(), m.composerInputY())
	}
	c := newCanvas(m.width, m.height, m.theme)
	m.composer(c)
	if !c.hasInput || c.rows[c.inputY][c.inputX].text != "M" {
		t.Fatalf("cursor cell = (%d, %d), want M in Message; cell = %+v", c.inputX, c.inputY, c.rows[c.inputY][c.inputX])
	}
	for _, r := range "hello" {
		press(&m, string(r))
	}
	if m.chat().Draft != "hello" {
		t.Fatalf("draft after opening chat = %q", m.chat().Draft)
	}
	press(&m, "tab")
	if m.focus != focusSidebar || m.chat().Draft != "hello" {
		t.Fatal("Tab should return to the chat list and keep the draft")
	}
}

func TestTabCyclesBetweenChatListAndInput(t *testing.T) {
	for _, width := range []int{49, 120} {
		m := resized(testModel(), width, 24)
		m.selected = 1
		c := m.chat()
		c.Draft, c.Cursor, c.Scroll = "heo", 2, 0
		press(&m, "tab")
		if m.focus != focusComposer || m.View().Cursor == nil || c.Unread || c.Scroll != session.Latest {
			t.Fatalf("Tab did not open the selected chat for typing at width %d", width)
		}
		press(&m, "l")
		press(&m, "tab")
		if m.focus != focusSidebar || m.View().Cursor != nil || c.Draft != "helo" || c.Cursor != 3 {
			t.Fatalf("Tab should return to the chat list and preserve the draft at width %d", width)
		}
		press(&m, "tab")
		press(&m, "l")
		if m.focus != focusComposer || c.Draft != "hello" || c.Cursor != 4 || sent(m, session.Prompt, c.ID) {
			t.Fatalf("Tab did not resume editing at width %d: %q", width, c.Draft)
		}
	}
}

func TestTabReturnsToChatsDuringTurn(t *testing.T) {
	for _, width := range []int{24, 120} {
		m := resized(testModel(), width, 24)
		m.chats[1].Unread = false
		running, idle := "Esc Cancel", ""
		if !m.narrow() {
			running, idle = "Esc Cancel   Tab Chats", "Enter Send   Tab Chats"
		}
		press(&m, "enter")
		if footer := plainRows(m)[m.statusY()]; !strings.HasSuffix(strings.TrimSpace(footer), running) || strings.Contains(footer, "Send") {
			t.Fatalf("unexpected running footer at width %d: %q", width, footer)
		}
		press(&m, "tab")
		if m.focus != focusSidebar || sent(m, session.Cancel, m.chat().ID) {
			t.Fatal("Tab should return to the chat list without cancelling the turn")
		}
		change(&m, 0, "done")
		press(&m, "tab")
		if m.focus != focusComposer || m.View().Cursor == nil {
			t.Fatalf("Tab should resume typing after the turn finishes at width %d", width)
		}
		footer := strings.TrimSpace(plainRows(m)[m.statusY()])
		if m.narrow() && footer != "" || !strings.HasSuffix(footer, idle) || strings.Contains(footer, "Esc") {
			t.Fatalf("unexpected idle footer at width %d: %q", width, footer)
		}
	}
}

func TestMobileChatFooter(t *testing.T) {
	m := testModel()
	m.focus = focusComposer
	m.chat().Status = "done"
	m.chats[1].Unread = false
	for _, width := range []int{20, 40, narrowWidth - 1} {
		m = resized(m, width, 24)
		check := func(want string) {
			t.Helper()
			footer := strings.TrimSpace(plainRows(m)[m.statusY()])
			if strings.Contains(footer, "Tab") || strings.Contains(footer, "Send") || !strings.Contains(footer, want) || want == "" && footer != "" {
				t.Fatalf("unexpected mobile footer at %d columns: got %q, want %q", width, footer, want)
			}
		}
		check("")
		m.chat().insert("draft")
		check("Esc Clear")
		press(&m, "esc")
		m.chat().Suggestion = "Run the tests"
		check("→ Accept")
		m.chat().Suggestion = ""
		m.chat().insert("/usage")
		check("Enter Run")
		press(&m, "esc")
		m.focus = focusChat
		check("Write")
		m.focus = focusComposer
	}
	m = resized(m, narrowWidth, 24)
	if footer := plainRows(m)[m.statusY()]; !strings.Contains(footer, "Enter Send   Tab Chats") {
		t.Fatalf("desktop footer did not return on resize: %q", footer)
	}
}

func TestNoApprovalsShortcut(t *testing.T) {
	for i, agent := range session.Agents {
		m := resized(testModel(), 49, 23)
		m.focus = focusComposer
		c := m.chat()
		c.Agent, c.Status, c.ApprovalMode = i, "ready", session.NoApprovals
		for _, width := range []int{24, 49, 120} {
			resizedModel := resized(m, width, 23)
			row := plainRows(resizedModel)[resizedModel.statusY()]
			if strings.Contains(row, "No approvals") || strings.Contains(row, "Shift+Tab") {
				t.Fatalf("unexpected default %s footer at %d columns: %s", agent.Name, width, row)
			}
		}
		press(&m, "shift+tab")
		if !sent(m, session.SetApprovalMode, c.ID) || m.outbox[len(m.outbox)-1].ApprovalMode != session.Ask {
			t.Fatalf("%s should switch to Ask in one press", agent.Name)
		}
	}
}

func TestShiftTabSwitchesReviewForOneChat(t *testing.T) {
	m := testModel()
	m.focus = focusComposer
	c := m.chat()
	c.Status = "ready"
	c.insert("keep me")
	footer := func() string { return plainRows(m)[m.statusY()] }
	if strings.Contains(footer(), "Ask") || strings.Contains(footer(), "Shift+Tab") {
		t.Fatalf("approval mode visible before Shift+Tab: %s", footer())
	}
	if press(&m, "shift+tab") == nil || m.approvalHint == nil {
		t.Fatal("missing approval hint or expiry timer")
	}
	first := m.approvalHint
	if len(m.outbox) != 1 || !sent(m, session.SetApprovalMode, c.ID) || m.outbox[0].ApprovalMode != session.AutoReview {
		t.Fatalf("expected Auto request, got %+v", m.outbox)
	}
	changed := session.Chat(*c)
	changed.ApprovalMode, changed.Messages, changed.Draft, changed.Cursor = session.AutoReview, nil, "", 0
	m.apply(session.Event{Kind: session.Changed, Chat: &changed})
	if !strings.Contains(footer(), "Auto (Shift+Tab)") || c.Draft != "keep me" || c.Cursor != len(c.Draft) || m.focus != focusComposer || m.chats[1].ApprovalMode != session.Ask {
		t.Fatalf("mode switch lost focus or changed another chat: %s", footer())
	}
	m.focus = focusChat
	c.Status = "working"
	c.Approval = &session.Approval{ID: 1, Text: "Edit file"}
	if !strings.Contains(footer(), "Ask → Auto next") || !strings.Contains(footer(), "Ctrl+N Deny") {
		t.Fatalf("missing queued mode or approval controls: %s", footer())
	}
	press(&m, "shift+tab")
	if len(m.outbox) != 2 || m.outbox[1].Kind != session.SetApprovalMode || m.outbox[1].ApprovalMode != session.NoApprovals {
		t.Fatalf("expected No approvals request, got %+v", m.outbox)
	}
	second := m.approvalHint
	changed = session.Chat(*c)
	changed.ApprovalMode, changed.Messages = session.NoApprovals, nil
	m.apply(session.Event{Kind: session.Changed, Chat: &changed})
	next, _ := m.Update(first)
	m = next.(model)
	if !strings.Contains(footer(), "Ask → No approvals next") {
		t.Fatalf("old timer hid a newer selection: %s", footer())
	}
	next, _ = m.Update(second)
	m = next.(model)
	if strings.Contains(footer(), "No approvals") || !strings.Contains(footer(), "Ctrl+N Deny") ||
		c.ApprovalMode != session.NoApprovals || c.Approval == nil || len(m.outbox) != 2 {
		t.Fatalf("expiry should only hide the mode: %s", footer())
	}
}

func TestReviewModeShortcutRespectsContext(t *testing.T) {
	m := testModel()
	press(&m, "shift+tab")
	if len(m.outbox) != 0 {
		t.Fatal("Shift+Tab changed a setting from the sidebar")
	}
	m.focus = focusComposer
	press(&m, "$")
	m.apply(skillResults(m.chat().ID))
	press(&m, "shift+tab")
	if m.completion.selected != len(m.completion.matches)-1 || sent(m, session.SetApprovalMode, m.chat().ID) {
		t.Fatal("Shift+Tab should navigate the skill picker")
	}
	press(&m, "esc")
	m.selected = 2
	press(&m, "shift+tab")
	if !sent(m, session.SetApprovalMode, m.chat().ID) || m.outbox[len(m.outbox)-1].ApprovalMode != session.NoApprovals {
		t.Fatal("Pi should go from Ask directly to No approvals")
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
	pressStart(&m)
	acceptCreation(t, &m, session.Pi, "test/model", "/repo")
	if m.form.open || len(m.chats) != 5 || m.chat().Title != "New chat" {
		t.Fatalf("session form did not create a chat: %+v", m.chat())
	}
}

func TestSidebarActivityOnlyReordersRecent(t *testing.T) {
	m := testModel()
	m.selected = 2
	m.chats[2].PinNumber = 2
	m.chats = append(m.chats, chat{ID: 5, PinNumber: 3, Status: "working", RunID: 3})
	headings := map[int]string{0: "PINNED", 3: "RECENT"}
	check := func(recent ...int) {
		t.Helper()
		want := append([]int{1, 3, 5}, recent...)
		var ids []int
		for i, row := range m.sidebarRows() {
			if row.header != headings[i] {
				t.Fatalf("row %d has heading %q, want %q", i, row.header, headings[i])
			}
			ids = append(ids, m.chats[row.chatIndex].ID)
		}
		if !slices.Equal(ids, want) || m.chat().ID != 3 {
			t.Fatalf("sidebar order %v, want %v, selected %d", ids, want, m.chat().ID)
		}
	}
	check(2, 4)
	m.chats[3].RunID = 2
	change(&m, 3, "working")
	check(2, 4)
	change(&m, 0, "working", session.Message{Role: "agent", Text: "progress"})
	check(2, 4)
	change(&m, 0, "done")
	check(2, 4)
	m.chats[0].Unread = false
	check(2, 4)
	m.chats[1].RunID = 4
	change(&m, 1, "working")
	check(2, 4)
	change(&m, 3, "done")
	check(4, 2)
	change(&m, 1, "done")
	check(2, 4)
	change(&m, 4, "done")
	check(2, 4)
	m.chats[1].Unread, m.chats[3].Unread, m.chats[4].Unread = false, false, false
	check(2, 4)
}

func TestSidebarKeepsParentInPlaceDuringDelivery(t *testing.T) {
	m := testModel()
	m.chats[0].PinNumber = 0
	m.chats[1].Unread, m.chats[1].Status, m.chats[1].RunID = false, "working", 2
	m.chats[2].SessionID, m.chats[2].Draft, m.chats[2].LastUsedAt = "", "unsent", time.Unix(3, 1)
	m.chats[3].RunID, m.chats[3].LastUsedAt = 3, time.Unix(3, 0)
	m.selected = 0
	check := func() {
		t.Helper()
		if got := m.visibleChats(); !slices.Equal(got, []int{1, 0, 4, 2, 3}) {
			t.Fatalf("unexpected order during delegation: %v", got)
		}
	}
	m.apply(session.Event{Kind: session.Created, Chat: &session.Chat{
		ID: 5, ParentID: 1, Status: "working", RunID: 4, LastUsedAt: time.Unix(4, 0),
		Messages: []session.Message{{Role: "user", Text: "check tests"}},
	}})
	check()
	for _, run := range []int{5, 6} {
		change(&m, 0, "waiting")
		check()
		parent := session.Chat(m.chats[0])
		parent.Messages = []session.Message{{Role: "user", Text: "background results"}}
		parent.RunID, parent.ContinuationOf, parent.Status = run, 1, "working"
		parent.LastUsedAt = time.Unix(int64(run), 0)
		m.apply(session.Event{Kind: session.Changed, Chat: &parent})
		check()
	}
	change(&m, 4, "done")
	check()
	change(&m, 0, "done")
	if got := m.visibleChats(); !slices.Equal(got, []int{1, 0, 4, 2, 3}) {
		t.Fatalf("completed task did not return to recent history: %v", got)
	}
}

func TestChildUpdatesOnlyForApproval(t *testing.T) {
	m := testModel()
	m.chats[1].Unread = false
	child := session.Chat{ID: 5, ParentID: 1, Status: "working", RunID: 2, Unread: true, Approval: &session.Approval{ID: 1}}
	m.apply(session.Event{Kind: session.Created, Chat: &child})
	if got := m.unreadChats(); !slices.Equal(got, []int{4}) {
		t.Fatalf("missing child approval: %v", got)
	}
	// An older server can set both the unread flag and the footer notice.
	child.Status, child.Approval = "done", nil
	m.apply(session.Event{Kind: session.Changed, Chat: &child, Notice: "finished"})
	if len(m.unreadChats()) != 0 || m.notice != "" {
		t.Fatalf("child completion notified: %v, %q", m.unreadChats(), m.notice)
	}
}

func TestCompactSidebarRows(t *testing.T) {
	m := testModel()
	m.chats[0].PinNumber = 0
	rows := m.sidebarRows()
	screen := m.renderCanvas()
	for i, row := range rows {
		if row.y != m.sidebarListY()+i {
			t.Fatalf("expected adjacent one-line chats, got %+v", rows)
		}
		var line strings.Builder
		for _, cell := range screen.rows[row.y][1 : m.sidebarRight()-1] {
			line.WriteString(cell.text)
		}
		c := m.chats[row.chatIndex]
		want := session.Agents[c.Agent].Mark + " " + c.Title
		marker := []string{"●", spinnerFrames[m.spinner], "", ""}[i]
		if got := strings.Join(strings.Fields(line.String()), " "); got != strings.TrimSpace(want+" "+marker) {
			t.Fatalf("unexpected chat row %q", got)
		}
		if marker != "" && screen.rows[row.y][m.sidebarRight()-3].text != marker {
			t.Fatalf("misaligned marker on %q", line.String())
		}
	}
	updated, _ := m.Update(spinnerMsg(time.Now()))
	m = updated.(model)
	if got := m.renderCanvas().rows[rows[1].y][m.sidebarRight()-3].text; got != spinnerFrames[1] {
		t.Fatalf("sidebar spinner did not advance: %q", got)
	}
	click(&m, 5, rows[2].y)
	if m.chat().ID != 4 {
		t.Fatal("clicking a compact row selected its neighbor")
	}
}

func TestLoopIndicators(t *testing.T) {
	m := testModel()
	m.openSelectedChat()
	c := m.chat()
	c.Title = strings.Repeat("x", 80)
	c.Loop = &session.Loop{ID: c.RunID, Interval: 5 * time.Minute}
	check := func(marker string) {
		t.Helper()
		screen := m.renderCanvas()
		for _, row := range m.sidebarRows() {
			if row.chatIndex != m.selected {
				continue
			}
			cells := screen.rows[row.y]
			x := m.sidebarRight() - 9 // cycle, spinner and /1
			if cells[x].text != "↻" || strings.TrimSpace(cells[x-1].text+cells[x+1].text) != "" ||
				strings.TrimSpace(cells[x+2].text) != marker {
				t.Fatalf("expected cycle icon followed by %q, got %+v", marker, cells[x-1:x+3])
			}
			return
		}
		t.Fatal("missing loop chat")
	}
	check(spinnerFrames[m.spinner])
	c.Status, c.Unread = "done", true
	check("●")
	c.Unread = false
	check("")
	if !strings.Contains(strings.Join(plainRows(m), "\n"), "↻ Every 5m  ·  /stop to end") {
		t.Fatal("missing schedule between turns")
	}
	c.Loop = nil
	if strings.Contains(strings.Join(plainRows(m), "\n"), "↻") {
		t.Fatal("stale cycle icon after stop")
	}
}

func TestSidebarSpinnerFillsOnCompletion(t *testing.T) {
	m := testModel()
	m.openSelectedChat()
	m.trueColor, m.images = true, newImagePreviews()
	m.images.uploadSpinner(m.theme.colors)
	check := func(id, frame int) {
		t.Helper()
		screen := m.renderCanvas()
		for _, row := range m.sidebarRows() {
			if m.chats[row.chatIndex].ID != id {
				continue
			}
			x := m.sidebarRight() - 3
			if m.chats[row.chatIndex].pinned() {
				x -= 4 // /1 and its padding
			}
			for col := range 2 {
				cell := screen.rows[row.y][x+col]
				imageID := m.theme.styles[cell.style].key.imageID
				if frame < 0 {
					if imageID != 0 || cell.text == "●" {
						t.Fatal("stale completion marker")
					}
				} else if imageID != m.images.spinnerID || cell.text != imageCell(frame, col, 0).text {
					t.Fatalf("chat %d missing progress frame %d", id, frame)
				}
			}
			return
		}
		t.Fatalf("missing chat %d", id)
	}
	tick := func() {
		next, _ := m.Update(spinnerMsg(m.spinnerTime.Add(100 * time.Millisecond)))
		m = next.(model)
	}
	for frame := range spinnerFrames {
		check(1, frame)
		tick()
	}
	check(1, 0)
	change(&m, 0, "done")
	check(1, filledFrame)
	if m.chat().Unread {
		t.Fatal("completion in the open chat should not count as unread")
	}
	for range 10 {
		tick()
	}
	check(1, -1)
	if m.ticking {
		t.Fatal("idle chats kept the spinner running")
	}
	change(&m, 2, "working")
	change(&m, 2, "done")
	check(3, filledFrame)
	m.selected = 2
	m.openSelectedChat()
	check(3, -1)
}

func TestRecentChatsWithoutTimestampsUseCreationOrder(t *testing.T) {
	m := testModel()
	m.chats[0].PinNumber = 0
	m.chats[0].Status, m.chats[0].RunID = "done", 0
	m.chats[1].Unread = false
	for _, id := range []int{6, 5} {
		m.apply(session.Event{Kind: session.Created, Chat: &session.Chat{ID: id, Draft: "saved"}})
	}
	rows := m.sidebarRows()
	if m.chat().ID != 1 || len(rows) != 6 {
		t.Fatalf("incoming chats changed selection or history: %+v", rows)
	}
	for i, row := range rows {
		if got := m.chats[row.chatIndex].ID; got != 6-i {
			t.Fatalf("row %d shows chat %d, want %d", i, got, 6-i)
		}
	}
}

func TestDraftStaysAtFirstEditInRecentHistory(t *testing.T) {
	m := testModel()
	m.chats[1].Unread = false
	m.chats[1].RunID, m.chats[1].LastUsedAt = 2, time.Now().Add(-time.Minute)
	press(&m, "n")
	pressStart(&m)
	acceptCreation(t, &m, session.Pi, "test/model", "/repo")
	draft := m.selected
	if !m.chat().LastUsedAt.IsZero() {
		t.Fatal("blank composer already has a timestamp")
	}
	press(&m, "x")
	started := m.chat().LastUsedAt
	if started.IsZero() || m.visibleChats()[1] != draft || !strings.Contains(plainRows(m)[panePadding], "just now") {
		t.Fatal("first draft did not become the newest recent chat")
	}
	if d := m.outbox[len(m.outbox)-1].Draft; d == nil || !d.StartedAt.Equal(started) {
		t.Fatal("the server did not receive the sidebar's draft timestamp")
	}

	// A newer prompt started in another terminal. Opening its reply should
	// leave it ahead of the older draft even after it loses unread priority.
	m.chats[3].RunID, m.chats[3].LastUsedAt = 3, started.Add(time.Millisecond)
	change(&m, 3, "working", session.Message{Role: "user", Text: "next"})
	change(&m, 3, "done", session.Message{Role: "agent", Text: "done"})
	m.selected = 3
	m.openSelectedChat()
	m.selected = draft
	m.openSelectedChat()
	press(&m, "y")
	if !m.chat().LastUsedAt.Equal(started) || m.chat().Title != "xy" {
		t.Fatal("editing should change only the draft title")
	}
	if got := m.visibleChats(); !slices.Equal(got, []int{0, 3, draft, 1, 2}) {
		t.Fatalf("old draft popped above newer chat: %v", got)
	}
	press(&m, "ctrl+u")
	if !m.chat().LastUsedAt.IsZero() || slices.Contains(m.visibleChats(), draft) {
		t.Fatal("withdrawn draft kept its timestamp or row")
	}
}

func TestNewChatAppearsImmediatelyAndStaysThroughSubmit(t *testing.T) {
	m := testModel()
	press(&m, "n")
	pressStart(&m)
	acceptCreation(t, &m, session.Pi, "test/model", "/repo")
	first := m.sidebarRows()[2].y
	check := func(want string) {
		t.Helper()
		rows := plainRows(m)
		if m.chat().Title != want || !strings.Contains(rows[first], "π "+want) || !strings.Contains(rows[first+1], "Normalize CLI events") {
			t.Fatalf("expected complete new chat %q above the previous one:\n%s", want, strings.Join(rows, "\n"))
		}
	}
	press(&m, "x")
	check("x")
	press(&m, "y")
	check("xy")
	press(&m, "backspace")
	check("x")
	press(&m, "ctrl+u")
	if m.chat().Title != "New chat" || !strings.Contains(plainRows(m)[first], "Normalize CLI events") {
		t.Fatal("clearing the draft left a stale title or sidebar entry")
	}
	const prompt = "  \n  Check   the cache\r\nDo not restart it"
	updated, _ := m.Update(tea.PasteMsg{Content: prompt})
	m = updated.(model)
	check("Check the cache")
	press(&m, "enter")
	check("Check the cache")
	change(&m, m.selected, "working", session.Message{Role: "user", Text: prompt})
	press(&m, "z")
	check("Check the cache")
}

func TestSummaryTypesAcrossTitleSurfaces(t *testing.T) {
	m := testModel()
	m.chats[1].Unread = false
	m.focus = focusComposer
	const title = "E\u0301crire 日本語"
	c := session.Chat(*m.chat())
	c.Title, c.Messages = title, nil
	updated, cmd := m.Update(session.Event{Kind: session.Changed, Chat: &c})
	m = updated.(model)
	if cmd == nil || !m.chat().matches("日本語") {
		t.Fatal("expected animation with the full title already searchable")
	}
	check := func(prefix string) {
		t.Helper()
		rows := plainRows(m)
		if !strings.Contains(rows[m.sidebarRows()[0].y], prefix) || !strings.Contains(rows[panePadding], prefix) ||
			!strings.Contains(rows[m.statusY()], `\m/ `+prefix) || m.displayTitle(m.chat()) != prefix {
			t.Fatalf("expected synchronized title %q:\n%s", prefix, strings.Join(rows, "\n"))
		}
	}
	check("E\u0301")
	next := m.typingTitles[c.ID].next
	updated, _ = m.Update(titleTick(next.Add(2 * titleInterval)))
	m = updated.(model)
	change(&m, m.selected, "done")
	check("E\u0301cri")
	m.width = 54
	if !strings.Contains(strings.Join(plainRows(m), "\n"), "E\u0301cri") {
		t.Fatal("mobile header lost the partial title")
	}
	m.width = 120
	updated, cmd = m.Update(titleTick(next.Add(time.Second)))
	m = updated.(model)
	check(title)
	if cmd != nil {
		t.Fatal("animation continued after revealing the title")
	}
}

func TestConcurrentTitleChangesSkipDrafts(t *testing.T) {
	m := testModel()
	for i, title := range []string{"Refresh credentials", "Resolve boundary", "Remote draft"} {
		c := session.Chat(m.chats[i])
		c.Title, c.Messages = title, nil
		updated, _ := m.Update(session.Event{Kind: session.Changed, Chat: &c})
		m = updated.(model)
	}
	if m.displayTitle(&m.chats[2]) != "Remote draft" {
		t.Fatal("remote draft was animated")
	}
	next := m.typingTitles[2].next
	updated, _ := m.Update(session.Event{Kind: session.Deleted, ID: 1})
	m = updated.(model)
	updated, _ = m.Update(titleTick(next))
	m = updated.(model)
	if m.displayTitle(&m.chats[0]) != "Re" || len(m.typingTitles) != 1 {
		t.Fatal("deleting the first chat interrupted another chat's title")
	}
}

func TestNewChatGlowFadesInPlace(t *testing.T) {
	m := testModel()
	press(&m, "n")
	pressStart(&m)
	acceptCreation(t, &m, session.Pi, "test/model", "/repo")
	first := m.sidebarRows()[2].y
	press(&m, "a")
	glow := m.glow
	if glow == nil {
		t.Fatal("first draft should light up its row")
	}
	press(&m, "b")
	frame := func(elapsed time.Duration) color.RGBA {
		t.Helper()
		updated, _ := m.Update(glowTick{glow, glow.start.Add(elapsed)})
		m = updated.(model)
		screen := uv.NewScreenBuffer(m.width, m.height)
		uv.NewStyledString(m.View().Content).Draw(screen, screen.Bounds())
		bg := func(x, y int) color.RGBA {
			return color.RGBAModel.Convert(screen.CellAt(x, y).Style.Bg).(color.RGBA)
		}
		got := bg(1, first)
		if got != bg(m.sidebarRight()-2, first) || screen.CellAt(1, first+1).Style.Bg != nil {
			t.Fatal("glow must cover only the new chat row")
		}
		return got
	}
	start := frame(0)
	middle := frame(glowDuration / 2)
	end := frame(glowDuration)
	if start.B <= middle.B || middle.B <= end.B || end != color.RGBAModel.Convert(m.theme.colors.Selection) {
		t.Fatalf("expected blue glow to settle into the selection: %v → %v → %v", start, middle, end)
	}
}

func TestPinnedChatsLeadIdleChats(t *testing.T) {
	m := testModel()
	m.chats[0].Status = "done"
	m.chats[1].Unread = false
	m.chats[0].PinNumber = 0
	press(&m, "p")
	if !sent(m, session.Pin, 1) || !m.outbox[0].Enabled {
		t.Fatal("missing pin request")
	}
	m.chats[0].PinNumber = 1
	visible := m.visibleChats()
	if !m.chats[visible[0]].pinned() || m.chat() != &m.chats[0] || m.sidebarRows()[0].chatIndex != 0 {
		t.Fatalf("pinned chat is not first: %v", visible)
	}
	press(&m, "p")
	if m.outbox[len(m.outbox)-1].Enabled {
		t.Fatal("second p did not request unpin")
	}
}

func TestSidebarSeparatesPinnedAndRecentSections(t *testing.T) {
	m := resized(testModel(), 44, 28)
	m.chats[0].Status = "done"
	m.chats[1].Unread = false
	rows := plainRows(m)
	// Check the rendered sidebar, including the space around each heading.
	want := []string{
		sidebarLogo[2], "", "/ Search chats", "", "", "PINNED", "", "",
		m.chats[0].Title, "", "", "RECENT", "", "", m.chats[3].Title, "", "", m.chats[2].Title,
	}
	for i, text := range want {
		row := rows[panePadding+len(sidebarLogo)-1+i]
		if !strings.Contains(row, text) || (text == "" && strings.TrimSpace(row) != "") {
			t.Fatalf("expected %q on sidebar row %d:\n%s", text, i, strings.Join(rows, "\n"))
		}
	}
}

func TestSidebarHeadingSpacing(t *testing.T) {
	for _, size := range []struct{ width, height, gap int }{
		{44, 28, 3}, {44, 13, 2}, {narrowWidth, 24, 2},
	} {
		m := resized(testModel(), size.width, size.height)
		for i, heading := range []string{"PINNED", "RECENT"} {
			m.selected = i // Scroll the second section into view on short screens.
			screen := plainRows(m)
			y := -1
			for _, row := range m.sidebarRows() {
				if row.chatIndex == i {
					y = row.titleY - size.gap
				}
			}
			if y < 0 || !strings.Contains(screen[y], heading) {
				t.Fatalf("expected %s %d lines above the title at %dx%d:\n%s", heading, size.gap, size.width, size.height, strings.Join(screen, "\n"))
			}
			if size.gap == 3 {
				for _, line := range []int{y - 1, y, y + 1} {
					click(&m, 5, line)
					if m.focus != focusSidebar || m.selected != i {
						t.Fatalf("tap on %s at row %d opened a chat", heading, line)
					}
				}
			}
		}
	}
}

func TestMobileSidebarTapTargets(t *testing.T) {
	m := resized(testModel(), narrowWidth-1, 29)
	m.chats[1].PinNumber = 2
	for _, query := range []string{"", "test/model"} {
		if query != "" {
			m.openSearch()
		}
		m.searchQuery = query
		m.ensureVisibleSelection()
		rows := m.sidebarRows()
		screen := plainRows(m)
		if len(rows) != len(m.visibleChats()) {
			t.Fatalf("missing rows for %q: %+v", query, rows)
		}
		for i, row := range rows {
			if row.height != 3 || i > 0 && row.header == "" && row.y-rows[i-1].y != 3 {
				t.Fatalf("expected three lines per mobile chat: %+v", rows)
			}
			if !strings.Contains(screen[row.y+1], m.chats[row.chatIndex].Title) || strings.TrimSpace(screen[row.y]+screen[row.y+2]) != "" {
				t.Fatalf("expected the title centered in row %d:\n%s", row.y, strings.Join(screen, "\n"))
			}
			for _, x := range []int{0, m.width / 2, m.width - 1} {
				for _, y := range []int{row.y, row.y + 1, row.y + 2} {
					tapped := m
					tapped.chats = slices.Clone(m.chats)
					click(&tapped, x, y)
					if tapped.focus != focusComposer || tapped.selected != row.chatIndex || tapped.searchQuery != "" {
						t.Fatalf("tap (%d, %d) selected %d, want %d in composer", x, y, tapped.selected, row.chatIndex)
					}
				}
			}
		}
	}
	m.searchQuery = ""
	click(&m, m.width-1, m.sidebarSearchY()+1)
	if m.focus != focusSearch {
		t.Fatal("search padding did not open search")
	}
	press(&m, "esc")
	click(&m, 0, m.paneBottom()+1)
	if !m.form.open {
		t.Fatal("new chat padding did not open session setup")
	}
}

func TestSidebarSearchSpacing(t *testing.T) {
	for _, size := range [][2]int{{44, 24}, {26, 14}, {24, 10}} {
		m := resized(testModel(), size[0], size[1])
		m.chats[0].PinNumber = 0
		m.selected = 1
		rows := plainRows(m)
		y := m.sidebarSearchY()
		if !strings.Contains(rows[y], "Search chats") || strings.TrimSpace(rows[y-2]) == "" ||
			strings.TrimSpace(rows[y-1]+rows[y+1]) != "" || !strings.Contains(rows[m.sidebarListY()+1], "Fix the") {
			t.Fatalf("uneven search spacing at %v:\n%s", size, strings.Join(rows, "\n"))
		}
		click(&m, 5, y)
		if cursor := m.View().Cursor; m.focus != focusSearch || cursor == nil || cursor.Y != y {
			t.Fatalf("search click and cursor missed row %d at %v", y, size)
		}
		m.searchQuery = "no-such-chat"
		rows = plainRows(m)
		if strings.TrimSpace(rows[y+1]) != "" || !strings.Contains(rows[y+2], "No matching chats") {
			t.Fatalf("empty search spacing at %v:\n%s", size, strings.Join(rows, "\n"))
		}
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
	if m.searchQuery != "" || m.focus != focusComposer || m.chat().Title != "Fix the rate-limit window" {
		t.Fatalf("search did not open match: %q", m.chat().Title)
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

func TestRunNotifiesWhenAnotherChatFinishes(t *testing.T) {
	m := testModel()
	m.selected = 1
	m.chats[1].Status, m.chats[1].Unread = "ready", false
	m.focus = focusComposer
	m.chat().insert("Investigate the cache")
	press(&m, "enter")
	if !sent(m, session.Prompt, 2) {
		t.Fatal("missing prompt")
	}
	m.selected = 2
	change(&m, 1, "done")
	if m.chats[1].Status != "done" || !m.chats[1].Unread {
		t.Fatalf("completion did not notify: %+v", m.chats[1])
	}
	m.focus = focusChat
	m.handleKey(keyPress("n"))
	press(&m, "enter")
	if m.selected != 1 || m.chats[1].Unread || m.showNotifications {
		t.Fatal("opening update did not mark it read")
	}
}

func TestWorkingComposerQueuesOrSteers(t *testing.T) {
	m := testModel()
	m.focus = focusComposer
	m.chat().insert("next task")
	if got := plainRows(m)[m.statusY()]; !strings.Contains(got, "Enter Queue") || !strings.Contains(got, "Alt+Enter Steer") {
		t.Fatal(got)
	}
	press(&m, "enter")
	press(&m, "enter")
	if len(m.outbox) != 1 || m.outbox[0].Kind != session.Prompt || m.outbox[0].Text != "next task" || m.chat().Draft != "" {
		t.Fatalf("wrong queued submission: %+v", m.outbox)
	}
	m.chat().Mailbox = session.NewMailbox([]session.QueuedPrompt{{RunID: 5, Text: "next task"}})
	if got := strings.Join(plainRows(m), "\n"); !strings.Contains(got, "1 queued · next task") || !strings.Contains(got, "Ctrl+X Drop last") {
		t.Fatal(got)
	}
	press(&m, "ctrl+x")
	if cmd := m.outbox[len(m.outbox)-1]; cmd.Kind != session.Unqueue || cmd.QueuedID != 5 {
		t.Fatal(cmd)
	}
	m.chat().insert("course correction")
	updated, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter, Mod: tea.ModAlt})
	m = updated.(model)
	cmd := m.outbox[len(m.outbox)-1]
	if cmd.Kind != session.Steer || cmd.RunID != 1 || cmd.Text != "course correction" || m.chat().Draft != "" {
		t.Fatal(cmd)
	}
	m.apply(session.Event{Kind: session.Failure, Failed: &cmd, Notice: "turn ended"})
	if m.chat().Draft != cmd.Text {
		t.Fatal("lost unconfirmed steering draft")
	}
	m.chat().Approval = &session.Approval{ID: 1}
	m.outbox = nil
	m.send(true)
	if len(m.outbox) != 0 || m.chat().Draft != cmd.Text {
		t.Fatal("steering bypassed approval")
	}
	m.send(false)
	if !sent(m, session.Prompt, 1) {
		t.Fatal("could not queue during approval")
	}
}

func TestNewFormCreatesPiSessionWithoutWorktree(t *testing.T) {
	m := testModel()
	m.openForm()
	press(&m, "right")
	pressStart(&m)
	acceptCreation(t, &m, session.Pi, "test/model", "/git/website")
	if len(m.chats) != 5 {
		t.Fatalf("got %d chats, want 5", len(m.chats))
	}
	got := m.chat()
	if got.Title != "New chat" || got.Project != "website" || got.ProjectPath != "/git/website" {
		t.Errorf("wrong project session: %+v", got)
	}
	if got.Agent != 2 || got.Model != "test/model" {
		t.Errorf("wrong harness or model: %+v", got)
	}
	if got.Worktree != "Current directory" || m.form.open {
		t.Errorf("wrong workspace state: %+v, form open %v", got, m.form.open)
	}
}

func TestDirectCreateStartsClaudeComposer(t *testing.T) {
	m := testModel()
	m.openForm()
	press(&m, "down")
	press(&m, "right")
	pressStart(&m)
	acceptCreation(t, &m, session.Claude, "Sonnet", "/repo")
	if m.form.open || m.focus != focusComposer || len(m.chats) != 5 || m.chat().Agent != 0 {
		t.Fatalf("form state = %+v, focus = %v, chat = %+v", m.form, m.focus, m.chat())
	}
	view := m.View()
	if view.Cursor == nil {
		t.Fatal("new chat did not place the terminal cursor in the composer")
	}
	for _, r := range "hello" {
		press(&m, string(r))
	}
	if m.chat().Draft != "hello" {
		t.Fatalf("new Claude chat draft = %q", m.chat().Draft)
	}
}

func TestOnlyStartCreatesSelectedHarness(t *testing.T) {
	m := testModel()
	m.openForm()
	press(&m, "+")
	press(&m, "ctrl+enter")
	selected := m.form.combo
	for _, next := range []int{modelField, thinkingField, applyField} {
		press(&m, "enter")
		if m.form.field != next || m.form.picking || m.form.combo != selected || sent(m, session.Create, 0) {
			t.Fatalf("Enter should focus field %d without changing the selection: %+v", next, m.form)
		}
	}
	press(&m, "enter")
	if m.form.previous != nil || m.form.agent != session.Pi || sent(m, session.Create, 0) {
		t.Fatal("Apply should return to the form with Pi selected")
	}
	pressStart(&m)
	acceptCreation(t, &m, session.Pi, "test/model", "/repo")
	if got := m.chat(); got.Title != "New chat" || got.Agent != session.Pi || got.Worktree != "Current directory" {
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
	rows := plainRows(m)
	for i, line := range compactLogo {
		if !strings.Contains(rows[panePadding+i], line) {
			t.Fatalf("clipped wordmark at minimum sidebar width: %q", rows[panePadding+i])
		}
	}
	if search := rows[m.sidebarSearchY()]; !strings.Contains(search, "Search chats") || !strings.Contains(search, " 1│") {
		t.Fatalf("search and running count overlap: %q", search)
	}
	m.sidebarWidth = 120
	updated, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 38})
	m = updated.(model)
	if m.sidebarWidth != 84 {
		t.Errorf("resized width = %d, want 84", m.sidebarWidth)
	}
}

func TestPaneBackgrounds(t *testing.T) {
	m := testModel()
	m.focus = focusComposer
	m.chat().Unread = true
	// Simulate a terminal that doesn't answer the background query.
	if err := m.theme.colors.Pane.UnmarshalText([]byte("#0D1117")); err != nil {
		t.Fatal(err)
	}
	screen := uv.NewScreenBuffer(m.width, m.height)
	uv.NewStyledString(m.View().Content).Draw(screen, screen.Bounds())
	check := func(x, y int, want color.Color) {
		t.Helper()
		got := screen.CellAt(x, y).Style.Bg
		if (got == nil) != (want == nil) || (got != nil && color.RGBAModel.Convert(got) != color.RGBAModel.Convert(want)) {
			t.Fatalf("background at (%d, %d) = %v, want %v", x, y, got, want)
		}
	}
	divider := m.sidebarRight()
	selected := m.sidebarRows()[0].y
	for y := 1; y < m.statusY()-1; y++ {
		if y != selected {
			check(divider-2, y, nil)
		}
	}
	for x := 1; x < divider-1; x++ {
		check(x, selected, m.theme.colors.Selection)
	}
	inputY := m.composerInputY()
	for x := divider + 2; x < m.width-1; x++ {
		for dy := -1; dy <= 1; dy++ {
			check(x, m.transcriptTop()+1+dy, color.RGBA{22, 26, 32, 255})
			check(x, inputY+dy, m.theme.colors.Input)
		}
		check(x, inputY-2, nil)
		check(x, m.transcriptTop()+3, nil)
	}
	for x := range m.width {
		if bg := screen.CellAt(x, m.statusY()).Style.Bg; bg != nil {
			t.Fatalf("footer column %d sets background %v instead of inheriting the terminal's", x, bg)
		}
	}
}

func TestTerminalBackgroundRetintsCachedUserMessage(t *testing.T) {
	m := testModel()
	m.chat().Messages = []session.Message{
		{Role: "user", Text: "**Example**\n```go\nvar n = 2\n```"},
		{Role: "agent", Text: "**Response**"},
	}
	// The background response may arrive after we render the first frame.
	m.View()
	updated, _ := m.Update(tea.BackgroundColorMsg{Color: color.RGBA{30, 40, 50, 255}})
	m = updated.(model)
	screen := uv.NewScreenBuffer(m.width, m.height)
	uv.NewStyledString(m.View().Content).Draw(screen, screen.Bounds())
	for i, line := range m.transcriptLines() {
		if line.text == "" {
			continue
		}
		for x := m.conversationX() + 1; x < m.width-1; x++ {
			got := screen.CellAt(x, m.transcriptTop()+i).Style.Bg
			if line.text != "Response" {
				if got == nil || color.RGBAModel.Convert(got) != (color.RGBA{39, 48, 58, 255}) {
					t.Fatalf("message %q at column %d has background %v", line.text, x, got)
				}
			} else if got != nil {
				t.Fatalf("unexpected fill on reply %q at column %d", line.text, x)
			}
		}
	}
}

func TestFooterSpacingAndUpdates(t *testing.T) {
	m := resized(testModel(), 80, 24)
	press(&m, "enter")
	rows := plainRows(m)
	y := m.height - 1
	if !strings.Contains(rows[y], "1 unread") || !strings.HasPrefix(rows[y-1], "╰─") {
		t.Fatalf("expected the footer below the panes: %q", rows[y-1:])
	}
	if !strings.HasPrefix(rows[0], "╭─") || !strings.Contains(rows[1], sidebarLogo[0]) || !strings.Contains(rows[y-2], "+ New chat") {
		t.Fatal("sidebar padding differs above the title and below New chat")
	}
	if row := rows[y-2]; !strings.HasPrefix(row, "│ + New chat") || !strings.Contains(row, "/new │") {
		t.Fatalf("expected equal padding inside the sidebar borders: %q", row)
	}
	if m.composerInputY()+1 >= y-1 {
		t.Fatal("composer touches the footer")
	}
	click(&m, 3, y-1)
	if m.showNotifications {
		t.Fatal("clicking above the footer opened updates")
	}
	click(&m, 3, y)
	if !m.showNotifications {
		t.Fatal("clicking the footer did not open updates")
	}
}

func TestPaneOutlinesAndNativeGutter(t *testing.T) {
	m := testModel()
	for _, profile := range []colorprofile.Profile{colorprofile.ASCII, colorprofile.ANSI, colorprofile.ANSI256, colorprofile.TrueColor} {
		updated, _ := m.Update(tea.ColorProfileMsg{Profile: profile})
		m = updated.(model)
		screen := uv.NewScreenBuffer(m.width, m.height)
		uv.NewStyledString(m.View().Content).Draw(screen, screen.Bounds())
		divider := m.sidebarWidth - 1
		for y := range m.statusY() {
			if c := screen.CellAt(divider, y); c.Content != " " || c.Style.Bg != nil {
				t.Fatalf("expected a native gutter at row %d: %+v", y, c)
			}
			for _, x := range []int{0, divider - 1, divider + 1, m.width - 1} {
				c := screen.CellAt(x, y)
				if c.Style.Bg != nil || (y > 0 && y < m.statusY()-1 && c.Content != "│") {
					t.Fatalf("missing pane edge at %d,%d: %q", x, y, c.Content)
				}
				if c.Style.Fg == nil || color.RGBAModel.Convert(c.Style.Fg) != color.RGBAModel.Convert(m.theme.colors.Border) {
					t.Fatalf("expected palette border color at %d,%d: %+v", x, y, c.Style)
				}
			}
		}
	}
}

func TestComposerStatusAndClearInput(t *testing.T) {
	m := testModel()
	m.chats = m.chats[:1]
	m.chats[0].Messages = nil
	m.chats[0].Status = "ready"
	m.chats[0].Agent = 0
	m.chats[0].Model = "Sonnet 4.6"
	m.chats[0].Worktree = ".trees/session-7"

	m.focus = focusComposer
	rows := plainRows(m)
	for _, row := range rows[1 : m.statusY()-1] {
		if strings.Contains(row, "─") {
			t.Fatal("unexpected horizontal rule inside the conversation")
		}
	}
	if !strings.Contains(rows[2], "Claude  /  Sonnet 4.6") {
		t.Fatalf("missing model in chat header: %q", rows[2])
	}
	for y := m.transcriptTop(); y <= m.paneBottom(); y++ {
		got := strings.TrimSpace(ansi.Cut(rows[y], m.conversationX()+1, m.width-1))
		want := ""
		if y == m.composerInputY() {
			want = "Message…"
		}
		if got != want {
			t.Fatalf("empty chat row %d: got %q, want %q", y, got, want)
		}
	}
}

func TestComposerEscapeClearsIdleDraft(t *testing.T) {
	for _, status := range []string{"ready", "done", "error", "cancelled"} {
		t.Run(status, func(t *testing.T) {
			m := testModel()
			m.focus = focusComposer
			c := m.chat()
			c.Status = status
			c.insert("a draft")
			c.Cursor = 2
			if status == "done" {
				c.Suggestion = "Run the tests"
			}
			if !strings.Contains(plainRows(m)[m.statusY()], "Esc Clear") {
				t.Fatal("missing clear shortcut")
			}
			press(&m, "esc")
			if c.Draft != "" || c.Cursor != 0 || m.replySuffix() != "" || m.focus != focusComposer {
				t.Fatal("Esc should leave the composer empty and focused")
			}
			if len(m.outbox) != 1 || m.outbox[0].Kind != session.Preferences || m.outbox[0].Draft == nil || *m.outbox[0].Draft != (session.Draft{}) {
				t.Fatalf("expected only an empty draft update, got %+v", m.outbox)
			}
		})
	}
}

func TestComposerEscapeKeepsDraftDuringRun(t *testing.T) {
	m := testModel()
	m.focus = focusComposer
	m.chat().insert("next prompt")
	press(&m, "esc")
	if !sent(m, session.Cancel, m.chat().ID) || m.chat().Draft != "next prompt" || m.chat().Cursor != len("next prompt") {
		t.Fatal("Esc should cancel the active run and keep the draft")
	}
}

func TestGenerationStatusAboveComposer(t *testing.T) {
	m := resized(testModel(), 46, 18)
	m.focus = focusComposer
	m.chat().Scroll = session.Latest
	m.chat().Project = "repo"
	m.chat().insert("follow up")
	start := m.chat().RunStartedAt
	input := m.composerInputY()
	rows := plainRows(m)
	activity := input - 2
	if strings.TrimSpace(rows[input-1]) != "" || strings.TrimSpace(rows[input]) != "follow up" {
		t.Fatalf("expected only padding and draft below activity: %q", rows[input-1:input+1])
	}
	for _, tc := range []struct {
		elapsed time.Duration
		want    string
	}{{time.Second, "1s"}, {90 * time.Second, "1m30s"}} {
		updated, _ := m.Update(spinnerMsg(start.Add(tc.elapsed)))
		m = updated.(model)
		next := plainRows(m)
		if !strings.HasSuffix(strings.TrimSpace(next[activity]), "Writing reply  "+tc.want) || strings.Fields(rows[activity])[0] == strings.Fields(next[activity])[0] {
			t.Fatalf("activity did not advance: %q to %q", rows[activity], next[activity])
		}
		if next[input-1] != rows[input-1] || next[input] != rows[input] {
			t.Fatalf("activity changed the composer: %q", next[input-2:input+1])
		}
	}
	m.chat().Approval = &session.Approval{Text: "Read file?"}
	if got := plainRows(m)[activity]; !strings.Contains(got, "Waiting for approval") || strings.Contains(got, "Writing reply") {
		t.Fatalf("approval still shows generation: %q", got)
	}
	m.chat().Approval = nil
	change(&m, 0, "done")
	if got := plainRows(m); strings.TrimSpace(got[activity]) != "" || got[input-1] != rows[input-1] || got[input] != rows[input] {
		t.Fatalf("finishing should only clear the activity row: %q", got[activity:input+1])
	}
}

func TestGenerationStepFitsBesideTimer(t *testing.T) {
	m := resized(testModel(), 42, 18)
	m.focus = focusComposer
	m.chat().Scroll = session.Latest
	m.chat().RunStartedAt = m.spinnerTime.Add(-90 * time.Second)
	m.chat().insert("keep this draft")
	for _, tc := range []struct {
		role, text, step, want string
	}{
		{"user", "another request", "", "Generating"},
		{"thinking", "details", "", "Thinking"},
		{"tool", "Run go test ./...", "", "Running go test ./..."},
		{"tool", "Read main.go", "Checking argument parsing", "Checking argument parsing"},
		{"tool", "Edit file", "Editing " + strings.Repeat("界", 40), "Editing 界"},
		{"result", "ok", "Generating", "Generating"},
	} {
		m.chat().RunStep = tc.step
		change(&m, 0, "working", session.Message{Role: tc.role, Text: tc.text})
		rows := plainRows(m)
		line := strings.TrimSpace(rows[m.composerScreenY()-1])
		if !strings.Contains(line, tc.want) || !strings.HasSuffix(line, "  1m30s") || !strings.Contains(rows[m.composerInputY()], "keep this draft") {
			t.Fatalf("step %q with draft: %q", tc.want, rows)
		}
	}
}

func TestChatLastUse(t *testing.T) {
	for elapsed, want := range map[time.Duration]string{
		-time.Second: "just now", 59 * time.Second: "just now", time.Minute: "1 minute ago",
		5 * time.Minute: "5 minutes ago", time.Hour: "1 hour ago", 48 * time.Hour: "2 days ago",
	} {
		if got := timeAgo(elapsed); got != want {
			t.Fatalf("timeAgo(%s) = %q, want %q", elapsed, got, want)
		}
	}
	m := testModel()
	m.selected = 1
	m.openSelectedChat()
	c := m.chat()
	c.Title = strings.Repeat("long title ", 15)
	c.LastUsedAt = time.Now().Add(-5 * time.Minute)
	for _, w := range []int{120, 80, 42, 26} {
		m = resized(m, w, 30)
		rows := plainRows(m)
		margin, width := m.conversationLayout()
		if m.narrow() {
			if !strings.HasSuffix(rows[2], " 5m ago"+strings.Repeat(" ", margin)) || strings.Contains(rows[2], "·") {
				t.Fatalf("misaligned last use without a project at %d: %q", w, rows[2])
			}
			if strings.TrimSpace(rows[3]) != fit(c.Title, width, true) {
				t.Fatalf("timestamp shortened the mobile title: %q", rows[3])
			}
			continue
		}
		line := rows[panePadding]
		if !strings.Contains(line, "long") || !strings.HasSuffix(strings.TrimRight(line, " │"), "5 minutes ago") ||
			ansi.StringWidth(strings.TrimRight(line, " │")) != w-margin {
			t.Fatalf("misaligned last use at %d: %q", w, line)
		}
	}
	m = resized(m, 120, 30)
	press(&m, "x")
	if !strings.Contains(plainRows(m)[panePadding], "5 minutes ago") {
		t.Fatal("typing a draft hid the timestamp")
	}
	press(&m, "enter")
	if strings.Contains(plainRows(m)[panePadding], "ago") {
		t.Fatal("sending should hide the timestamp immediately")
	}
	c.LastUsedAt, c.RunID = time.Now(), 10
	change(&m, m.selected, "working", session.Message{Role: "user", Text: "x"})
	change(&m, m.selected, "done")
	press(&m, "tab")
	if strings.Contains(plainRows(m)[panePadding], "just now") {
		t.Fatal("finishing or changing focus within a chat restored the timestamp")
	}
	press(&m, "up")
	if m.chat().ID == c.ID {
		t.Fatal("expected to leave the chat")
	}
	press(&m, "down")
	if m.chat().ID != c.ID || !strings.Contains(plainRows(m)[panePadding], "just now") {
		t.Fatal("returning to the chat should restore its new timestamp")
	}
}

func TestChatProjectHeader(t *testing.T) {
	m := testModel()
	m.openSelectedChat()
	c := m.chat()
	c.ProjectPath, c.Project = "/src/team/端末 tools/", "/src/team/端末 tools"
	c.Worktree = "/src/team/.worktrees/silver-fox"
	c.Title, c.Model = "Auth", "gpt-5.5"
	c.LastUsedAt = time.Now().Add(-5 * time.Minute)
	c.Messages = []session.Message{{Role: "agent", Text: "First reply"}}
	for _, size := range [][2]int{{120, 30}, {70, 24}} {
		m = resized(m, size[0], size[1])
		rows := plainRows(m)
		_, y := position(t, m, "5 minutes ago")
		margin, _ := m.conversationLayout()
		for i, suffix := range []string{"5 minutes ago", "端末 tools"} {
			row := strings.TrimRight(rows[y+i], " │")
			if !strings.HasSuffix(row, suffix) || ansi.StringWidth(row) != m.width-margin {
				t.Fatalf("misaligned header at %dx%d: %q", m.width, m.height, row)
			}
		}
		header := strings.Join(rows[:m.transcriptTop()], "\n")
		if strings.Contains(header, "/src") || strings.Contains(header, "silver-fox") ||
			!strings.Contains(header, c.Model) || !strings.Contains(header, c.Title) ||
			!strings.Contains(rows[m.transcriptTop()], "First reply") {
			t.Fatalf("wrong project or overlapping header at %dx%d:\n%s", m.width, m.height, header)
		}
	}
	m.hideLastUsed = c.ID
	if row := plainRows(m)[panePadding+1]; !strings.Contains(row, "端末 tools") {
		t.Fatalf("hiding the timestamp also hid the project: %q", row)
	}
}

func TestMobileChatDetails(t *testing.T) {
	now := time.Now()
	const day = 24 * time.Hour
	for _, tc := range []struct {
		project string
		age     time.Duration
		width   int
		want    string
	}{
		{"repo", 0, 15, "repo · just now"},
		{"repo", 0, 10, "repo · now"},
		{"端末", 2 * time.Hour, 13, "端末 · 2h ago"},
		{"端末", 3 * day, 9, "端末 · 3d"},
		{"端末", 3 * day, 8, "端末"},
		{"端末 tools", 3 * day, 5, "端末…"},
		{"", 30 * day, 3, "1mo"},
		{"", 365 * day, 6, "1y ago"},
	} {
		if got := mobileChatDetails(tc.project, now.Add(-tc.age), tc.width); got != tc.want {
			t.Errorf("project %q at width %d: got %q, want %q", tc.project, tc.width, got, tc.want)
		}
	}
}

func TestMobileChatProjectHeader(t *testing.T) {
	m := testModel()
	m.openSelectedChat()
	c := m.chat()
	c.ProjectPath, c.Project = "/src/moshpit/", "/src/moshpit"
	c.Worktree = "/src/.worktrees/silver-fox"
	c.Title, c.Model = "Fix mobile keyboard handling", "gpt-5.5"
	c.LastUsedAt = time.Now().Add(-5 * time.Minute)
	c.Messages = []session.Message{{Role: "agent", Text: "First reply"}}
	for _, size := range []struct {
		width, height, modelY int
		details               string
	}{
		{42, 22, 1, "moshpit · 5m ago"},
		{35, 13, 1, "moshpit · 5m ago"},
		{34, 12, 1, "moshpit · 5m"},
		{31, 11, 0, "moshpit · 5m"},
		{30, 11, 0, "moshpit"},
		{28, 12, 1, "moshpit"},
		{24, 10, 0, "moshpit"},
		{32, 28, 1, "moshpit · 5m"},
	} {
		m = resized(m, size.width, size.height)
		rows := plainRows(m)
		margin, width := m.conversationLayout()
		titleY := m.mobileTitleY()
		header := strings.Join(rows[:m.transcriptTop()], "\n")
		if !strings.HasSuffix(strings.TrimRight(rows[size.modelY], " "), c.Model) ||
			!strings.HasSuffix(rows[size.modelY+1], " "+size.details+strings.Repeat(" ", margin)) ||
			strings.TrimSpace(rows[titleY]) != fit(c.Title, width, true) ||
			strings.Contains(header, "/src") || strings.Contains(header, "silver-fox") ||
			!strings.Contains(rows[m.transcriptTop()], "First reply") {
			t.Fatalf("misplaced header at %dx%d:\n%s", m.width, m.height, header)
		}
		if (titleY == 3 && !strings.Contains(rows[2], "╰─────────────╯")) ||
			(m.transcriptTop() == 5 && strings.TrimSpace(rows[4]) != "") {
			t.Fatalf("lost mobile button or padding at %dx%d:\n%s", m.width, m.height, header)
		}
	}
	m.hideLastUsed = c.ID
	if row := plainRows(m)[2]; !strings.HasSuffix(strings.TrimSpace(row), "moshpit") || strings.Contains(row, "·") {
		t.Fatalf("hiding timestamp left stray metadata: %q", row)
	}
}

func TestLongProjectAndModelShareHeader(t *testing.T) {
	m := resized(testModel(), narrowWidth, 24)
	m.chat().Project = "/src/" + strings.Repeat("界", 40)
	m.chat().Model = "gpt-" + strings.Repeat("a", 40)
	row := plainRows(m)[2]
	if !strings.Contains(row, "gpt-") || !strings.Contains(row, "…  界") ||
		!strings.HasSuffix(strings.TrimRight(row, " │"), "…") || ansi.StringWidth(row) != m.width {
		t.Fatalf("expected a gap between shortened model and project: %q", row)
	}
}

func TestGenerationTimeFollowsSelectedRun(t *testing.T) {
	m := testModel()
	m.focus = focusComposer
	m.chats[1].Status = "working"
	m.chats[1].RunID = 2
	m.chats[1].RunStartedAt = m.spinnerTime.Add(-12 * time.Second)
	m.selected = 1
	change(&m, 1, "working", session.Message{Role: "agent", Text: "Streaming"})
	if got := plainRows(m)[m.composerScreenY()-1]; !strings.Contains(got, "12s") {
		t.Fatalf("stream reset the second chat's timer: %q", got)
	}
	m.selected = 0
	if got := plainRows(m)[m.composerScreenY()-1]; !strings.Contains(got, "Writing reply  0s") {
		t.Fatalf("switched to the wrong timer: %q", got)
	}
}

func TestComposerFollowsUserMessage(t *testing.T) {
	m := testModel()
	m.selected = 1
	m.chat().Messages = []session.Message{{Role: "user", Text: "Investigate the cache"}}
	m.chat().Status = "working"
	m.focus = focusComposer
	cursor := m.View().Cursor
	if cursor == nil || cursor.Y != m.composerInputY() {
		t.Fatalf("composer cursor = %+v, want input row %d", cursor, m.composerInputY())
	}
	plain := ansi.Strip(m.View().Content)
	prompt := strings.Index(plain, " Investigate the cache")
	input := strings.Index(plain, "Message…")
	if prompt < 0 || input < 0 || input <= prompt {
		t.Fatal("composer does not follow the user message")
	}
}

func TestComposerNewline(t *testing.T) {
	m := testModel()
	m.selected = 1
	m.openSelectedChat()
	c := m.chat()
	c.insert("界second")
	c.Cursor = len("界")
	press(&m, "shift+enter")
	if c.Draft != "界\nsecond" || c.Cursor != len("界\n") || sent(m, session.Prompt, c.ID) {
		t.Fatalf("Shift+Enter left %q at %d with commands %+v", c.Draft, c.Cursor, m.outbox)
	}
	x, y := m.composerInputX(), m.composerInputY()
	rows := plainRows(m)
	if !strings.Contains(rows[y], "界") || !strings.Contains(rows[y+1], "second") {
		t.Fatalf("expected two draft lines, got %q", rows[y:y+2])
	}
	if cursor := m.View().Cursor; cursor == nil || cursor.X != x || cursor.Y != y+1 {
		t.Fatalf("expected cursor at the start of the second line, got %+v", cursor)
	}
	press(&m, "backspace")
	if c.Draft != "界second" || c.Cursor != len("界") {
		t.Fatalf("backspace left %q at %d", c.Draft, c.Cursor)
	}
	press(&m, "shift+enter")
	press(&m, "ctrl+j")
	press(&m, "enter")
	for _, cmd := range m.outbox {
		if cmd.Kind == session.Prompt && cmd.Text == "界\n\nsecond" && c.Draft == "" {
			return
		}
	}
	t.Fatalf("Enter did not send the complete draft: %+v", m.outbox)
}

func TestComposerMultilineViewport(t *testing.T) {
	m := resized(testModel(), 32, 12)
	m.openSelectedChat()
	for range 2 {
		updated, _ := m.Update(tea.PasteMsg{Content: strings.Repeat("界abc\r\n", 10)})
		m = updated.(model)
	}
	press(&m, "shift+enter")
	press(&m, "a")
	press(&m, "b")
	x := m.composerInputX()
	check := func(column int) {
		t.Helper()
		cursor := m.View().Cursor
		if cursor == nil || cursor.X != x+column || cursor.Y < m.transcriptTop() || cursor.Y > m.paneBottom() {
			t.Fatalf("expected visible cursor at column %d, got %+v", column, cursor)
		}
	}
	check(2)
	press(&m, "up")
	check(0)
	press(&m, "down")
	press(&m, "right")
	press(&m, "right")
	check(2)
	if m.chat().Draft != strings.Repeat("界abc\n", 20)+"\nab" || sent(m, session.Prompt, m.chat().ID) {
		t.Fatalf("unexpected multiline draft %q", m.chat().Draft)
	}
	press(&m, "ctrl+a")
	check(0)
	press(&m, "right")
	press(&m, "down")
	check(2)
	if m.chat().Cursor != len("界abc\n界") {
		t.Fatalf("down landed at byte %d", m.chat().Cursor)
	}
}

func TestComposerAddsStreamedExchange(t *testing.T) {
	m := testModel()
	m.chats[0].Status = "ready"
	m.focus = focusComposer
	m.chat().insert("Investigate the cache")
	press(&m, "enter")
	if !sent(m, session.Prompt, 1) {
		t.Fatal("missing prompt")
	}
	change(&m, 0, "working", session.Message{Role: "user", Text: "Investigate the cache"})
	messages := m.chat().Messages
	if got := messages[len(messages)-1]; got.Role != "user" || got.Text != "Investigate the cache" {
		t.Errorf("wrong prompt: %+v", got)
	}
	change(&m, 0, "working", session.Message{Role: "agent", Text: "Hello"})
	change(&m, 0, "working", session.Message{Role: "agent", Text: " world"})
	messages = m.chat().Messages
	if got := messages[len(messages)-1]; got.Role != "agent" || got.Text != "Hello world" {
		t.Errorf("wrong streamed response: %+v", got)
	}
}

func TestComposerAcceptsPastedSlashCommand(t *testing.T) {
	m := testModel()
	m.focus = focusComposer
	updated, _ := m.Update(tea.PasteMsg{Content: "/new"})
	m = updated.(model)
	if m.chat().Draft != "/new" {
		t.Fatalf("pasted draft = %q", m.chat().Draft)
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
	m.chat().Cursor = 0
	press(&m, "right")
	press(&m, "right")
	press(&m, "!")
	if m.chat().Draft != "hé!🙂" {
		t.Errorf("inserted draft = %q", m.chat().Draft)
	}
	press(&m, "backspace")
	press(&m, "backspace")
	if m.chat().Draft != "h🙂" || m.chat().Cursor != 1 {
		t.Errorf("backspace left %q at byte %d", m.chat().Draft, m.chat().Cursor)
	}
	press(&m, "delete")
	if m.chat().Draft != "h" {
		t.Errorf("delete left %q", m.chat().Draft)
	}
}

func TestSlashNewOpensFormWithoutSending(t *testing.T) {
	m := testModel()
	m.focus = focusComposer
	m.chat().insert("/new")
	before := len(m.chat().Messages)
	press(&m, "enter")
	if !m.form.open || m.chat().Draft != "" || len(m.chat().Messages) != before {
		t.Errorf("form open %v, draft %q, messages %d", m.form.open, m.chat().Draft, len(m.chat().Messages))
	}
}

func TestMouseSelectionAndSidebarDrag(t *testing.T) {
	m := testModel()
	m.chats[3].Unread = true
	click(&m, 5, m.sidebarRows()[1].y)
	if m.chat().ID != 4 || m.focus != focusSidebar || m.chat().Unread {
		t.Errorf("selection = %d, focus = %v, unread = %v", m.selected, m.focus, m.chat().Unread)
	}
	mouseDown(&m, 33, 10)
	updated, _ := m.Update(tea.MouseMotionMsg{X: 40, Y: 10, Button: tea.MouseLeft})
	m = updated.(model)
	if m.sidebarWidth != 41 || !m.draggingSidebar {
		t.Errorf("drag width = %d, dragging %v", m.sidebarWidth, m.draggingSidebar)
	}
	screen := uv.NewScreenBuffer(m.width, m.height)
	uv.NewStyledString(m.View().Content).Draw(screen, screen.Bounds())
	line := screen.CellAt(40, 10)
	if line.Content != "│" || color.RGBAModel.Convert(line.Style.Fg) != color.RGBAModel.Convert(m.theme.colors.Accent) {
		t.Errorf("missing drag indicator: %+v", line)
	}
	updated, _ = m.Update(tea.MouseReleaseMsg{X: 40, Y: 10, Button: tea.MouseLeft})
	m = updated.(model)
	if m.draggingSidebar || !strings.Contains(plainRows(m)[0], "╮ ╭") {
		t.Error("mouse release did not stop dragging")
	}
}

func TestViewShowsActivityFeatures(t *testing.T) {
	m := testModel()
	m.resizeSidebar(38)
	m.chats[0].Status = "done"
	m.chats[0].Unread = true
	m.notice = "✓ Trace the auth regression finished"
	plain := ansi.Strip(m.View().Content)
	for _, want := range []string{"✺ Trace the auth regression", "✳ Fix the rate-limit window", "π Tidy the session renderer", "π Normalize CLI events", "finished"} {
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
}

func TestViewPreservesWideCharactersAndBoundaries(t *testing.T) {
	c := newCanvas(10, 1, testTheme())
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
	for _, want := range []string{"1 running", "Trace the auth regression", "Codex", "✳", "π", "Thinking", "Message…"} {
		if !strings.Contains(plain, want) {
			t.Errorf("view does not contain %q", want)
		}
	}
}

func resized(m model, width, height int) model {
	updated, _ := m.Update(tea.WindowSizeMsg{Width: width, Height: height})
	return updated.(model)
}

func click(m *model, x, y int) tea.Cmd {
	mouseDown(m, x, y)
	updated, cmd := m.Update(tea.MouseReleaseMsg{X: x, Y: y, Button: tea.MouseLeft})
	*m = updated.(model)
	return cmd
}

func mouseDown(m *model, x, y int) {
	updated, _ := m.Update(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
	*m = updated.(model)
}

func plainRows(m model) []string {
	return strings.Split(ansi.Strip(m.View().Content), "\n")
}

func TestNarrowLayoutShowsOnePane(t *testing.T) {
	m := resized(testModel(), 44, 28)
	m.chat().Status = "ready"
	m.sidebarWidth = 34
	sidebar := plainRows(m)
	rows := strings.Join(sidebar, "\n")
	if strings.Contains(strings.Join(sidebar[:m.newChatAction().y], "\n"), "│") ||
		!strings.Contains(rows, "Trace the auth regression") || strings.Contains(rows, "Message…") {
		t.Fatalf("narrow sidebar is not shown alone:\n%s", rows)
	}
	press(&m, "enter")
	conversation := plainRows(m)
	rows = strings.Join(conversation, "\n")
	if strings.Contains(rows, "Search chats") || !strings.Contains(rows, "Message…") {
		t.Fatalf("narrow conversation is not shown alone:\n%s", rows)
	}
	if !strings.Contains(conversation[0], "╭─────────────╮") || !strings.Contains(conversation[2], "╰─────────────╯") ||
		!strings.Contains(conversation[1], "│ ← All chats │") || !strings.Contains(conversation[1], "Codex  /  gpt-test") ||
		!strings.Contains(conversation[3], m.chat().Title) || strings.TrimSpace(conversation[4]) != "" {
		t.Fatalf("missing navigation or session details:\n%s", rows)
	}
	cursor := m.View().Cursor
	if cursor == nil || cursor.X != m.composerInputX() || cursor.Y != m.composerInputY() || cursor.Y >= m.height-1 {
		t.Fatalf("narrow composer cursor = %+v", cursor)
	}
	m.focus = focusChat
	click(&m, 3, 1)
	if m.focus != focusSidebar {
		t.Fatalf("clicking the back button gave focus %v", m.focus)
	}
	click(&m, 5, m.sidebarRows()[2].y)
	if m.chat().ID != 4 || m.focus != focusComposer {
		t.Fatalf("narrow chat click selected %d with focus %v", m.selected, m.focus)
	}
	if m = resized(m, 120, 38); m.sidebarWidth != 34 {
		t.Fatalf("narrow terminal changed the saved sidebar width to %d", m.sidebarWidth)
	}
}

func TestSidebarRightArrowOnlyOpensChatInWideLayout(t *testing.T) {
	m := resized(testModel(), narrowWidth-1, 24)
	m.selected = 1 // Unread chat.
	m.chat().Scroll = 1
	press(&m, "right")
	if m.focus != focusSidebar || m.selected != 1 || !m.chat().Unread || m.chat().Scroll != 1 {
		t.Fatal("Right Arrow should leave the narrow chat list and selected chat unchanged")
	}

	m = resized(m, narrowWidth, 24)
	press(&m, "right")
	if m.focus != focusComposer || m.chat().Unread || m.chat().Scroll != session.Latest {
		t.Fatal("Right Arrow should open the selected chat in the wide layout")
	}
}

func TestNarrowChatHeaderOnResize(t *testing.T) {
	m := testModel()
	form := m
	form.openForm()
	m.openSelectedChat()
	m.chat().Title, m.chat().Model = "Auth", "gpt-5.5"
	m.chat().Messages = []session.Message{{Role: "agent", Text: "First reply"}}
	m.chat().insert("unfinished")
	for _, size := range []struct {
		width, height, header, title int
		button                       string
	}{
		{32, 28, 5, 3, "│ ← All chats │"},
		{32, 13, 5, 3, "│ ← All chats │"},
		{28, 12, 4, 3, "│ ← All chats │"},
		{27, 12, 4, 3, "│ ← Chats │"},
		{32, 11, 3, 2, "[ ← All chats ]"},
		{24, 10, 3, 2, "[ ← Chats ]"},
		{24, 18, 5, 3, "│ ← Chats │"},
		{32, 28, 5, 3, "│ ← All chats │"},
	} {
		m = resized(m, size.width, size.height)
		rows := plainRows(m)
		if m.mobileHeaderHeight() != size.header || !strings.Contains(rows[1], size.button) || !strings.Contains(rows[1], "gpt-5.5") ||
			strings.TrimSpace(rows[size.title]) != "Auth" || strings.TrimSpace(rows[size.header]) != "First reply" {
			t.Fatalf("misplaced header or reply at %dx%d:\n%s", m.width, m.height, strings.Join(rows, "\n"))
		}
		cursor := m.View().Cursor
		if cursor == nil || cursor.Y <= size.header || cursor.Y > m.paneBottom() || strings.TrimSpace(rows[cursor.Y]) != "unfinished" {
			t.Fatalf("draft hidden at height %d:\n%s", m.height, strings.Join(rows, "\n"))
		}

		form = resized(form, size.width, size.height)
		if form.mobileHeaderHeight() != size.header || !strings.Contains(plainRows(form)[size.title], "New chat") {
			t.Fatalf("misplaced New chat header at %dx%d", m.width, m.height)
		}
		chatView, formView := m.renderCanvas(), form.renderCanvas()
		end := 1 + ansi.StringWidth(size.button)
		for y := range size.title {
			if !slices.Equal(formView.rows[y][:end], chatView.rows[y][:end]) {
				t.Fatalf("back buttons differ between New chat and the conversation at %dx%d on row %d", m.width, m.height, y)
			}
		}
	}
}

func TestNarrowSessionHeaderReturnsToChats(t *testing.T) {
	m := testModel()
	m.chat().insert("unfinished")
	for _, size := range []struct{ height, header int }{{28, 5}, {12, 4}, {10, 3}} {
		m = resized(m, 32, size.height)
		m.chat().Scroll = 1
		for _, from := range []focus{focusChat, focusComposer} {
			for y := range size.header {
				for _, x := range []int{0, 7, m.width / 2, m.width - 1} {
					m.focus = from
					click(&m, x, y)
					if m.focus != focusSidebar || m.chat().Draft != "unfinished" || m.chat().Scroll != 1 {
						t.Fatalf("tap at (%d, %d) from %v at height %d did not return to chats with draft and scroll intact", x, y, from, m.height)
					}
				}
			}
		}
		m.focus = focusChat
		click(&m, 2, size.header)
		if m.focus != focusComposer {
			t.Fatal("the back target covered the first message row")
		}
	}
}

func TestRowsFitEveryTerminalSize(t *testing.T) {
	for _, size := range [][2]int{{120, 38}, {80, 24}, {60, 30}, {44, 20}, {32, 14}, {24, 10}} {
		m := resized(testModel(), size[0], size[1])
		check := func(state string) {
			t.Helper()
			rows := plainRows(m)
			if len(rows) != m.height {
				t.Fatalf("%dx%d %s: %d rows", m.width, m.height, state, len(rows))
			}
			for i, row := range rows {
				if width := ansi.StringWidth(row); width != m.width {
					t.Fatalf("%dx%d %s: row %d is %d cells: %q", m.width, m.height, state, i, width, row)
				}
			}
		}
		check("sidebar")
		press(&m, "enter")
		check("composer")
		press(&m, "tab")
		press(&m, "?")
		check("help")
		press(&m, "esc")
		press(&m, "n")
		check("welcome")
		screen := strings.Join(plainRows(m), "\n")
		back := "Esc Back"
		switch {
		case m.width < 28:
			back = "← Chats"
		case m.narrow():
			back = "← All chats"
		}
		for _, want := range []string{"New chat", back, "Project", "Harness", "Pi", "Worktree", "Start"} {
			if !strings.Contains(screen, want) {
				t.Fatalf("%dx%d missing %s on new chat screen:\n%s", m.width, m.height, want, screen)
			}
		}
		if strings.Contains(screen, "Search chats") == m.narrow() || strings.Contains(screen, "Message…") || m.View().Cursor != nil {
			t.Fatalf("unexpected panes on the new chat screen:\n%s", screen)
		}
		press(&m, "+")
		check("harness details")
		screen = strings.Join(plainRows(m), "\n")
		for _, want := range []string{"Moshpit / Harness", "Harness", "Model", "Thinking", "Auto", "Cancel", "Apply"} {
			if !strings.Contains(screen, want) {
				t.Fatalf("%dx%d missing %s on custom combo screen:\n%s", m.width, m.height, want, screen)
			}
		}
	}
}

func TestComposerFollowsExpandedToolActivity(t *testing.T) {
	m := testModel()
	m.chat().Status = "ready"
	m.focus = focusChat
	m.expanded = true
	m.chat().Scroll = 10_000
	rows := plainRows(m)
	composer := m.composerInputY()
	last := -1
	for i, row := range rows {
		if strings.Contains(row, "five session tests pass") {
			last = i
		}
	}
	if last < 0 || composer <= last || !strings.Contains(rows[composer], "Message…") {
		t.Fatalf("composer at row %d overlaps transcript ending at row %d", composer, last)
	}
	m.chat().Messages = nil
	if len(m.transcriptLines()) != 0 {
		t.Fatal("empty chat should have a blank transcript")
	}
}

func TestComposerStaysVisibleOnShortTerminal(t *testing.T) {
	m := resized(testModel(), 80, 24)
	m.chat().Status = "ready"
	press(&m, "enter")
	if y := m.composerInputY(); y > m.height-2 || !strings.Contains(plainRows(m)[y], "Message…") {
		t.Fatalf("composer input row %d is not visible", y)
	}
	m.focus = focusChat
	press(&m, "k")
	if m.chat().Scroll != m.maxScroll()-1 {
		t.Fatalf("scrolling up moved to %d, want %d", m.chat().Scroll, m.maxScroll()-1)
	}
	updated, _ := m.Update(tea.MouseWheelMsg{X: 50, Y: 10, Button: tea.MouseWheelUp})
	m = updated.(model)
	if m.chat().Scroll != m.maxScroll()-3 {
		t.Fatalf("wheel scroll = %d, want %d", m.chat().Scroll, m.maxScroll()-3)
	}
}

func TestSidebarKeepsSelectionVisible(t *testing.T) {
	for height := 7; height <= 24; height++ {
		m := resized(testModel(), 40, height)
		m.selected = m.visibleChats()[0]
		for range m.chats {
			rows := m.sidebarRows()
			selected := -1
			for _, row := range rows {
				if row.chatIndex == m.selected {
					selected = row.y
				}
			}
			if selected < m.sidebarListY() || selected+2 >= m.newChatAction().y {
				t.Fatalf("height %d clipped selected chat %d at %d", height, m.selected, selected)
			}
			canvas := m.renderCanvas()
			for y, line := range canvas.rows {
				highlight := y >= selected && y <= selected+2
				if (m.theme.styles[line[m.width-1].style].key.bg == selectionBG) != highlight {
					t.Fatalf("height %d incorrect highlight at %d for chat at %d", height, y, selected)
				}
			}
			screen := plainRows(m)
			if !strings.Contains(screen[selected+1], m.chat().Title) || strings.TrimSpace(screen[selected]+screen[selected+2]) != "" {
				t.Fatalf("off-center selection at height %d:\n%s", height, strings.Join(screen, "\n"))
			}
			press(&m, "j")
		}
	}
}

func TestDialogsCloseOnOutsideClickAndApplyItems(t *testing.T) {
	m := testModel()
	press(&m, "?")
	click(&m, 0, 0)
	if m.showHelp {
		t.Fatal("clicking outside help did not close it")
	}
	m.focus = focusChat
	press(&m, "n")
	r := m.notificationsRect()
	click(&m, r.x+5, r.y+2)
	if m.showNotifications || m.selected != 1 || m.focus != focusComposer {
		t.Fatalf("clicking an update: open %v, selected %d, focus %v", m.showNotifications, m.selected, m.focus)
	}
}

func TestWrapKeepsWords(t *testing.T) {
	rows := hanging("Thinking  ·  ", "     ", "I’ll trace the refresh path and compare token expiry with session expiry.", 40)
	want := []string{"Thinking  ·  I’ll trace the refresh path", "     and compare token expiry with", "     session expiry."}
	if strings.Join(rows, "\n") != strings.Join(want, "\n") {
		t.Fatalf("hanging wrap = %q", rows)
	}
}

func TestCtrlCClearsDraftBeforeExit(t *testing.T) {
	m := testModel()
	m.openSelectedChat()
	m.ticking = true
	c := m.chat()
	c.insert("follow up")
	c.attach(session.Attachment{Text: "pasted text"})
	c.Cursor = 2
	if cmd := press(&m, "ctrl+c"); cmd != nil || m.exitHint != nil || m.focus != focusComposer {
		t.Fatal("clearing the draft should leave the composer focused without prompting to exit")
	}
	if c.Draft != "" || c.Cursor != 0 || c.Attachments != nil {
		t.Fatal("Ctrl+C should clear the entire draft")
	}
	if len(m.outbox) != 1 || m.outbox[0].Kind != session.Preferences || m.outbox[0].Draft == nil || *m.outbox[0].Draft != (session.Draft{}) {
		t.Fatalf("only the cleared draft should go to the server: %+v", m.outbox)
	}
	m.outbox = nil
	if cmd := press(&m, "ctrl+c"); cmd == nil || strings.TrimSpace(plainRows(m)[m.statusY()]) != "press ctrl+c again to exit" {
		t.Fatal("Ctrl+C with an empty composer should show the exit prompt in the footer")
	}
	if cmd := press(&m, "ctrl+c"); cmd == nil || cmd() != tea.Quit() || len(m.outbox) != 0 || c.Status != "working" {
		t.Fatal("confirming should only detach this UI")
	}
}

func TestCtrlDKeepsDraftOnExit(t *testing.T) {
	m := resized(testModel(), 36, 12)
	m.openSelectedChat()
	pasteDraft(&m, "/ex")
	if m.completion == nil {
		t.Fatal("expected a slash completion")
	}
	before := m.preferences().draft
	m.outbox = nil
	press(&m, "ctrl+d")
	if got := strings.TrimSpace(plainRows(m)[m.statusY()]); got != "press ctrl+d again to exit" {
		t.Fatalf("mobile footer = %q", got)
	}
	if cmd := press(&m, "ctrl+d"); cmd == nil || cmd() != tea.Quit() || m.preferences().draft != before || len(m.outbox) != 0 {
		t.Fatal("Ctrl+D twice should exit without changing the draft")
	}
}

func TestExitRequiresSameShortcutWhilePromptIsVisible(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := testModel()
		m.ticking = true
		first := press(&m, "ctrl+c")
		press(&m, "ctrl+d")
		if m.exitHint == nil || m.exitHint.key != "ctrl+d" {
			t.Fatal("switching shortcuts should start a new confirmation")
		}
		time.Sleep(time.Second)
		start := time.Now()
		expire := press(&m, "ctrl+c")
		if first == nil || expire == nil || m.exitHint == nil || m.exitHint.key != "ctrl+c" {
			t.Fatal("expected a fresh Ctrl+C prompt")
		}
		repeat := keyPress("ctrl+c")
		repeat.IsRepeat = true
		for _, msg := range []tea.Msg{first(), tea.KeyPressMsg{Code: tea.KeyLeftCtrl}, repeat} {
			next, cmd := m.Update(msg)
			m = next.(model)
			if cmd != nil || m.exitHint == nil {
				t.Fatalf("%T disrupted a newer prompt", msg)
			}
		}
		next, _ := m.Update(expire())
		m = next.(model)
		if time.Since(start) != 5*time.Second || m.exitHint != nil || strings.Contains(plainRows(m)[m.statusY()], "again to exit") {
			t.Fatal("the prompt should expire five seconds after the last shortcut")
		}
	})
}

func TestExitPromptDismissedByOtherInput(t *testing.T) {
	m := testModel()
	m.chat().insert("saved draft")
	press(&m, "ctrl+c")
	if m.exitHint == nil || m.chat().Draft != "saved draft" {
		t.Fatal("Ctrl+C in the sidebar should leave the draft alone")
	}
	press(&m, "n")
	if m.exitHint != nil || !m.form.open {
		t.Fatal("another key should dismiss the prompt and still work")
	}
	press(&m, "ctrl+c")
	if !strings.Contains(plainRows(m)[m.statusY()], "press ctrl+c again to exit") {
		t.Fatal("New chat should show a fresh exit prompt")
	}
	click(&m, 1, m.statusY())
	if m.exitHint != nil || !m.form.open {
		t.Fatal("clicking the prompt should only dismiss it")
	}
	press(&m, "tab")
	press(&m, "enter")
	press(&m, "ctrl+d")
	pasteDraft(&m, "!")
	if m.exitHint != nil || m.chat().Draft != "saved draft!" {
		t.Fatal("pasting should resume editing the draft")
	}
}

func TestEscInSessionListConfirmsQuit(t *testing.T) {
	m := testModel()
	if quit := m.handleKey(keyPress("esc")); quit || !m.showQuit {
		t.Fatalf("Esc in the list: quit %v, confirm shown %v", quit, m.showQuit)
	}
	if !strings.Contains(ansi.Strip(m.View().Content), "Quit now?") {
		t.Fatal("quit confirmation is not visible")
	}
	if quit := m.handleKey(keyPress("esc")); quit || m.showQuit {
		t.Fatalf("Esc in the confirmation: quit %v, confirm shown %v", quit, m.showQuit)
	}
	m.handleKey(keyPress("esc"))
	if quit := m.handleKey(keyPress("enter")); !quit {
		t.Fatal("Enter did not confirm quitting")
	}
	m = testModel()
	m.focus = focusComposer
	m.handleKey(keyPress("esc"))
	if !sent(m, session.Cancel, m.chat().ID) || m.focus != focusComposer {
		t.Fatal("Esc should cancel a running agent without leaving the composer")
	}
	change(&m, 0, "cancelled")
	m.handleKey(keyPress("esc"))
	if m.showQuit || m.focus != focusComposer {
		t.Fatalf("Esc in the composer: confirm shown %v, focus %v", m.showQuit, m.focus)
	}
}

func TestSendingKeepsComposerFocus(t *testing.T) {
	m := testModel()
	m.selected = 2
	m.focus = focusComposer
	m.chat().insert("Explain the renderer")
	press(&m, "enter")
	if m.focus != focusComposer || !sent(m, session.Prompt, 3) {
		t.Fatalf("after sending: focus %v, status %q", m.focus, m.chat().Status)
	}
	if cursor := m.View().Cursor; cursor == nil || cursor.Y != m.composerInputY() {
		t.Fatalf("composer cursor after sending = %+v", cursor)
	}
}

func TestShiftBackspaceDeletesWord(t *testing.T) {
	m := testModel()
	m.focus = focusComposer
	m.chat().insert("fix the héllo  wörld")
	for _, key := range []tea.KeyPressMsg{
		{Code: tea.KeyBackspace, Mod: tea.ModShift},
		{Code: tea.KeyBackspace, Mod: tea.ModAlt},
	} {
		updated, _ := m.Update(key)
		m = updated.(model)
	}
	if m.chat().Draft != "fix the " || m.chat().Cursor != len("fix the ") {
		t.Fatalf("after deleting two words: %q at %d", m.chat().Draft, m.chat().Cursor)
	}
	m.chat().Cursor = len("fix")
	updated, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyBackspace, Mod: tea.ModShift})
	m = updated.(model)
	if m.chat().Draft != " the " || m.chat().Cursor != 0 {
		t.Fatalf("deleting a word mid-draft left %q at %d", m.chat().Draft, m.chat().Cursor)
	}
	updated, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyBackspace, Mod: tea.ModShift})
	m = updated.(model)
	if m.chat().Draft != " the " {
		t.Fatalf("deleting at the start changed the draft to %q", m.chat().Draft)
	}
}

func TestClickingConversationFocusesInput(t *testing.T) {
	m := resized(testModel(), 120, 38)
	m.focus = focusSidebar
	click(&m, 60, m.height-3)
	if m.focus != focusComposer {
		t.Fatalf("clicking below the input gave focus %v", m.focus)
	}
	m = resized(testModel(), 80, 20)
	m.selected = 1
	m.chat().Scroll = 0
	click(&m, 50, 6)
	if m.focus != focusComposer || m.View().Cursor == nil {
		t.Fatalf("clicking a message: focus %v, cursor %v", m.focus, m.View().Cursor)
	}
	if y := m.composerInputY(); y > m.paneBottom() {
		t.Fatalf("focused input row %d is off screen", y)
	}
}

func TestStopWaitingForChildResults(t *testing.T) {
	for _, width := range []int{36, 100} {
		m := resized(testModel(), width, 30)
		m.openSelectedChat()
		c := m.chat()
		c.Status = "waiting"
		c.insert("unfinished")
		rows := plainRows(m)
		if !strings.Contains(strings.Join(rows, "\n"), "Waiting for child results") ||
			!strings.Contains(rows[m.statusY()], "Esc Stop") {
			t.Fatalf("missing wait status or action: %v", rows)
		}
		press(&m, "esc")
		if !sent(m, session.Cancel, c.ID) || m.outbox[0].RunID != c.RunID || m.chat().Draft != "unfinished" {
			t.Fatalf("Esc should stop the wait without discarding the draft: %+v", m.outbox)
		}
	}
}

func TestQueueOnlyHarness(t *testing.T) {
	m := testModel()
	m.focus = focusComposer
	m.chat().Agent = session.OpenCode
	m.chat().insert("follow up")
	if got := plainRows(m)[m.statusY()]; strings.Contains(got, "Steer") || !strings.Contains(got, "Enter Queue") {
		t.Fatal(got)
	}
	m.send(true)
	if len(m.outbox) != 0 || m.chat().Draft != "follow up" {
		t.Fatal("steering consumed draft")
	}
	m.send(false)
	if !sent(m, session.Prompt, 1) {
		t.Fatal("queue unavailable")
	}
}
