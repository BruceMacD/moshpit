package main

import (
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"github.com/mattn/go-runewidth"
)

type agent struct {
	name   string
	mark   string
	models []string
}

var agents = []agent{
	{name: "Claude", mark: "✳", models: []string{"Sonnet 4.6", "Opus 4.6", "Haiku 4.5"}},
	{name: "Codex", mark: "✺", models: []string{"GPT-5.2 Codex", "GPT-5.2", "GPT-5.1 Codex mini"}},
	{name: "Pi", mark: "π", models: []string{"Claude Sonnet 4.6", "GPT-5.2", "Gemini 3 Pro"}},
	{name: "OMP", mark: "π", models: []string{"Claude Opus 4.6", "GPT-5.2 Codex", "Kimi K2.5"}},
}

type project struct {
	name string
	path string
}

type message struct {
	role string
	text string
}

type chat struct {
	title       string
	agent       int
	model       string
	branch      string
	worktree    string
	status      string
	age         string
	changes     string
	messages    []message
	draft       string
	cursor      int
	scroll      int
	project     string
	projectPath string
	pinned      bool
	unread      bool
	runID       int
	sessionID   string
}

type favorite struct {
	agent int
	model string
}

type focus int

const (
	focusSidebar focus = iota
	focusChat
	focusComposer
	focusSearch
)

type sessionForm struct {
	open     bool
	field    int
	project  int
	agent    int
	model    int
	worktree bool
}

type model struct {
	chats             []chat
	projects          []project
	favorites         []favorite
	selected          int
	focus             focus
	width             int
	height            int
	sidebarWidth      int
	form              sessionForm
	showHelp          bool
	helpScroll        int
	showNotifications bool
	showQuit          bool
	notificationIndex int
	showFavorites     bool
	favoriteIndex     int
	favoritesFromForm bool
	searchQuery       string
	searchReturn      focus
	expanded          bool
	draggingSidebar   bool
	notice            string
	nextRunID         int
	spinner           int
	harness           harness
	agentRunning      bool
	agentStream       *agentStream
	persistNow        bool
	lines             *lineCache
}

type activityTickMsg struct {
	runID     int
	remaining int
}

type agentEventMsg struct {
	runID int
	event harnessEvent
}

type agentFinishedMsg struct {
	runID int
	err   error
}

type agentStream struct {
	events  chan harnessEvent
	done    chan error
	process harnessRequest
}

type sidebarRow struct {
	chatIndex int
	y         int
	header    string
}

const (
	activityInterval = 140 * time.Millisecond
	activityTicks    = 12
)

var spinnerFrames = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

func newModel(projectPath string) model {
	return model{
		chats: sampleChats(),
		projects: []project{
			{name: "orchestra", path: projectPath},
			{name: "website", path: "~/git/website"},
			{name: "api", path: "~/git/api"},
		},
		favorites:    []favorite{{agent: 1, model: "GPT-5.2 Codex"}},
		sidebarWidth: 34,
		lines:        &lineCache{},
		notice:       "Local preview · agents run in mock mode",
		nextRunID:    1,
		harness:      newClaudeHarness(),
	}
}

func sampleChats() []chat {
	return []chat{
		{
			title: "Trace the auth regression", agent: 1, model: "GPT-5.2 Codex", project: "orchestra",
			branch: "fix/session-refresh", worktree: ".trees/session-refresh",
			status: "working", age: "2m", changes: "2 files  +28 −6", pinned: true, runID: 1,
			messages: []message{
				{role: "user", text: "Users are logged out after exactly thirty minutes. Find the cause and fix it."},
				{role: "thinking", text: "I’ll trace the refresh path and compare token expiry with session expiry."},
				{role: "tool", text: "Read 4 files · Ran 2 commands"},
				{role: "agent", text: "The refresh handler compares seconds with a millisecond timestamp. The session expires immediately after the first refresh."},
				{role: "tool", text: "Edited 2 files · 5 tests passed"},
				{role: "agent", text: "Fixed the unit mismatch and added a regression test for the first refresh. All five session tests pass."},
			},
		},
		{
			title: "Fix the rate-limit window", agent: 0, model: "Sonnet 4.6", project: "orchestra",
			branch: "fix/rate-window", worktree: ".trees/rate-window",
			status: "done", age: "18m", changes: "2 files  +12 −1", unread: true,
			messages: []message{
				{role: "user", text: "Clients can exceed the rate limit at a window boundary. Find out why and fix it."},
				{role: "thinking", text: "I’ll inspect the window rollover and reproduce the boundary case in a test."},
				{role: "tool", text: "Read 2 files · Ran 1 command"},
				{role: "agent", text: "The estimate drops the previous window one millisecond after rollover. The next request can then use a full allowance."},
				{role: "tool", text: "Edited 2 files · 5 tests passed"},
				{role: "agent", text: "The estimate now includes the previous window’s share. A test covers the first millisecond after rollover. Nothing is committed."},
			},
		},
		{
			title: "Tidy the session renderer", agent: 2, model: "Claude Sonnet 4.6", project: "orchestra",
			branch: "main", worktree: "Current directory", status: "ready", age: "1h", changes: "No changes",
			messages: []message{
				{role: "user", text: "Explain how the session renderer handles partial messages."},
				{role: "tool", text: "Read 3 files"},
				{role: "agent", text: "Partial deltas update the current block. A completed message replaces that block, so completed text never appears twice."},
			},
		},
		{
			title: "Normalize CLI events", agent: 3, model: "GPT-5.2 Codex", project: "orchestra",
			branch: "main", worktree: "Current directory", status: "ready", age: "3h", changes: "No changes",
			messages: []message{
				{role: "user", text: "What should the shared event model contain?"},
				{role: "agent", text: "Start with messages, tool activity, usage, errors, and completion. Keep provider payloads beside the normalized event."},
			},
		},
	}
}

func (m model) Init() tea.Cmd {
	var commands []tea.Cmd
	for _, chat := range m.chats {
		if chat.agent != 0 && chat.status == "working" {
			commands = append(commands, activityCommand(chat.runID, activityTicks))
		}
	}
	return tea.Batch(commands...)
}

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.resizeSidebar(m.sidebarWidth)
	case tea.PasteMsg:
		if m.focus == focusComposer && !m.form.open && !m.showHelp && !m.showFavorites && !m.showNotifications && !m.showQuit {
			m.chat().insert(msg.Content)
			m.chat().scroll = 10_000
		}
	case tea.KeyPressMsg:
		quit, command := m.handleKey(msg)
		if quit {
			return m, tea.Quit
		}
		return m, command
	case activityTickMsg:
		return m, m.advanceActivity(msg)
	case agentEventMsg:
		return m, m.applyAgentEvent(msg)
	case agentFinishedMsg:
		return m, m.finishAgent(msg)
	case tea.MouseClickMsg:
		m.handleMouseClick(msg.Mouse())
	case tea.MouseMotionMsg:
		if m.draggingSidebar && msg.Button == tea.MouseLeft {
			m.resizeSidebar(msg.X + 1)
		}
	case tea.MouseReleaseMsg:
		m.draggingSidebar = false
	case tea.MouseWheelMsg:
		m.handleMouseWheel(msg.Mouse())
	}
	return m, nil
}

func activityCommand(runID, remaining int) tea.Cmd {
	return tea.Tick(activityInterval, func(time.Time) tea.Msg {
		return activityTickMsg{runID: runID, remaining: remaining - 1}
	})
}

func (m *model) advanceActivity(tick activityTickMsg) tea.Cmd {
	for i := range m.chats {
		chat := &m.chats[i]
		if chat.runID != tick.runID || chat.status != "working" {
			continue
		}
		m.spinner = (m.spinner + 1) % len(spinnerFrames)
		if tick.remaining > 0 {
			return activityCommand(tick.runID, tick.remaining)
		}
		chat.status = "done"
		chat.age = "now"
		chat.scroll = 10_000
		chat.messages = append(chat.messages, message{
			role: "agent",
			text: "This is a static preview. Connect an asynchronous agent backend to receive a response.",
		})
		if m.selected != i {
			chat.unread = true
		}
		m.notice = "✓ " + chat.title + " finished"
		return nil
	}
	return nil
}

// handleKey returns whether the mock should quit and an optional asynchronous command.
func (m *model) handleKey(key tea.KeyPressMsg) (bool, tea.Cmd) {
	if m.showQuit {
		switch key.String() {
		case "enter", "y", "ctrl+c":
			return true, nil
		case "esc", "n", "q":
			m.showQuit = false
		}
		return false, nil
	}
	if m.showFavorites {
		return m.handleFavoritesKey(key), nil
	}
	if m.showNotifications {
		return m.handleNotificationsKey(key), nil
	}
	if m.showHelp {
		switch key.String() {
		case "esc", "?", "q", "enter":
			m.showHelp = false
		case "j", "down":
			m.helpScroll = min(m.helpMaxScroll(), m.helpScroll+1)
		case "k", "up":
			m.helpScroll = max(0, min(m.helpMaxScroll(), m.helpScroll)-1)
		case "ctrl+c":
			return true, nil
		}
		return false, nil
	}
	if m.focus == focusSearch {
		return m.handleSearchKey(key), nil
	}
	if m.form.open {
		return m.handleFormKey(key), nil
	}
	if m.focus == focusComposer {
		return m.handleComposerKey(key)
	}
	m.notice = ""
	switch key.String() {
	case "q", "ctrl+c":
		return true, nil
	case "?":
		m.showHelp = true
		m.helpScroll = 0
	case "/":
		m.openSearch()
	case "p":
		m.chat().pinned = !m.chat().pinned
	case "n":
		if m.focus == focusSidebar {
			m.openForm()
		} else {
			m.showNotifications = true
			m.notificationIndex = 0
		}
	case "u":
		m.showNotifications = true
		m.notificationIndex = 0
	case "f":
		m.openFavorites(false)
	case "[":
		m.resizeSidebar(m.sidebarWidth - 2)
	case "]":
		m.resizeSidebar(m.sidebarWidth + 2)
	case "tab":
		if m.focus == focusSidebar {
			m.focus = focusChat
		} else {
			m.focus = focusSidebar
		}
	case "j", "down":
		if m.focus == focusSidebar {
			m.moveSelection(1)
		} else {
			m.scrollBy(1)
		}
	case "k", "up":
		if m.focus == focusSidebar {
			m.moveSelection(-1)
		} else {
			m.scrollBy(-1)
		}
	case "h", "left":
		if m.focus == focusChat {
			m.focus = focusSidebar
		}
	case "esc":
		if m.focus == focusSidebar {
			m.showQuit = true
		} else if m.focus == focusChat && m.chat().status == "working" && m.chat().agent == 0 {
			m.cancelAgent(m.chat().runID)
		}
	case "enter", "l", "right":
		if m.focus == focusSidebar {
			m.openSelectedChat()
		} else if key.String() == "enter" {
			m.focus = focusComposer
		}
	case "i":
		if m.focus == focusChat {
			m.focus = focusComposer
		}
	case "e":
		if m.focus == focusChat {
			m.expanded = !m.expanded
		}
	case "g":
		if m.focus == focusChat {
			m.chat().scroll = 10_000
		}
	}
	return false, nil
}

func (m *model) handleFormKey(key tea.KeyPressMsg) bool {
	switch key.String() {
	case "ctrl+c":
		return true
	case "ctrl+enter":
		m.createChat()
	case "esc":
		m.form.open = false
	case "f":
		m.openFavorites(true)
	case "tab", "down":
		m.form.field = (m.form.field + 1) % 5
	case "shift+tab", "up":
		m.form.field = (m.form.field + 4) % 5
	case "left":
		m.changeForm(-1)
	case "right":
		m.changeForm(1)
	case "space":
		if m.form.field == 3 {
			m.form.worktree = !m.form.worktree
		}
	case "enter":
		if m.form.field == 4 {
			m.createChat()
		} else {
			m.form.field++
		}
	}
	return false
}

func (m *model) handleComposerKey(key tea.KeyPressMsg) (bool, tea.Cmd) {
	if key.String() == "ctrl+c" {
		return true, nil
	}
	chat := m.chat()
	chat.scroll = 10_000
	switch key.String() {
	case "esc", "tab":
		// Leaving the composer returns to the session list.
		m.focus = focusSidebar
	case "enter":
		switch strings.TrimSpace(chat.draft) {
		case "/new":
			chat.draft, chat.cursor = "", 0
			m.openForm()
		case "/fav":
			chat.draft, chat.cursor = "", 0
			m.toggleFavorite()
		default:
			return false, m.send()
		}
	case "backspace":
		chat.deleteBeforeCursor()
	case "shift+backspace", "alt+backspace", "ctrl+backspace", "ctrl+w":
		chat.deleteWordBeforeCursor()
	case "delete":
		chat.deleteAtCursor()
	case "left":
		chat.moveCursor(-1)
	case "right":
		chat.moveCursor(1)
	case "ctrl+a", "home":
		chat.cursor = 0
	case "ctrl+e", "end":
		chat.cursor = len(chat.draft)
	case "ctrl+u":
		chat.draft, chat.cursor = "", 0
	default:
		if key.Text != "" {
			chat.insert(key.Text)
		}
	}
	return false, nil
}

func (m *model) handleSearchKey(key tea.KeyPressMsg) bool {
	switch key.String() {
	case "ctrl+c":
		return true
	case "esc":
		m.closeSearch()
	case "enter":
		if len(m.visibleChats()) > 0 {
			m.searchQuery = ""
			m.openSelectedChat()
		}
	case "up", "ctrl+k":
		m.moveSelection(-1)
	case "down", "ctrl+j":
		m.moveSelection(1)
	case "backspace":
		if len(m.searchQuery) > 0 {
			m.searchQuery = m.searchQuery[:previousRune(m.searchQuery, len(m.searchQuery))]
			m.ensureVisibleSelection()
		}
	case "shift+backspace", "alt+backspace", "ctrl+backspace", "ctrl+w":
		m.searchQuery = m.searchQuery[:previousWord(m.searchQuery, len(m.searchQuery))]
		m.ensureVisibleSelection()
	case "ctrl+u":
		m.searchQuery = ""
		m.ensureVisibleSelection()
	default:
		if key.Text != "" {
			m.searchQuery += key.Text
			m.ensureVisibleSelection()
		}
	}
	return false
}

func (m *model) handleNotificationsKey(key tea.KeyPressMsg) bool {
	updates := m.unreadChats()
	switch key.String() {
	case "ctrl+c":
		return true
	case "esc", "n", "q":
		m.showNotifications = false
	case "j", "down":
		m.notificationIndex = min(max(0, len(updates)-1), m.notificationIndex+1)
	case "k", "up":
		m.notificationIndex = max(0, m.notificationIndex-1)
	case "enter":
		if len(updates) > 0 {
			m.selected = updates[min(m.notificationIndex, len(updates)-1)]
			m.chat().unread = false
			m.showNotifications = false
			m.openSelectedChat()
		}
	}
	return false
}

func (m *model) handleFavoritesKey(key tea.KeyPressMsg) bool {
	switch key.String() {
	case "ctrl+c":
		return true
	case "esc", "f":
		m.showFavorites = false
	case "j", "down":
		m.favoriteIndex = min(max(0, len(m.favorites)-1), m.favoriteIndex+1)
	case "k", "up":
		m.favoriteIndex = max(0, m.favoriteIndex-1)
	case "d":
		if len(m.favorites) > 0 {
			m.favorites = append(m.favorites[:m.favoriteIndex], m.favorites[m.favoriteIndex+1:]...)
			m.favoriteIndex = min(m.favoriteIndex, max(0, len(m.favorites)-1))
			m.notice = "Removed starred pairing"
		}
	case "enter":
		if len(m.favorites) > 0 {
			m.applyFavorite(m.favorites[m.favoriteIndex])
		}
	}
	return false
}

func (m *model) openForm() {
	m.form = sessionForm{open: true, worktree: true}
}

func (m *model) changeForm(direction int) {
	switch m.form.field {
	case 0:
		m.form.project = wrapIndex(m.form.project+direction, len(m.projects))
	case 1:
		m.form.agent = wrapIndex(m.form.agent+direction, len(agents))
		m.form.model = 0
	case 2:
		m.form.model = wrapIndex(m.form.model+direction, len(agents[m.form.agent].models))
	case 3:
		m.form.worktree = !m.form.worktree
	}
}

func (m *model) createChat() {
	number := len(m.chats) + 1
	slug := fmt.Sprintf("session-%d", number)
	project := m.projects[m.form.project]
	chat := chat{
		title: fmt.Sprintf("New session %d", number), agent: m.form.agent,
		model: agents[m.form.agent].models[m.form.model], branch: "main",
		worktree: "Current directory", status: "ready", age: "now", changes: "No changes",
		project: project.name, projectPath: project.path,
	}
	if m.form.worktree {
		chat.branch = "orchestra/" + slug
		chat.worktree = ".trees/" + slug
	}
	m.chats = append(m.chats, chat)
	m.selected = len(m.chats) - 1
	m.form.open = false
	m.focus = focusComposer
	chat.cursor = len(chat.draft)
	m.chats[m.selected] = chat
	m.notice = "Created a mock session · no agent started"
	if chat.agent == 0 {
		m.notice = "Created Claude session · ready for a prompt"
	}
}

func (m *model) send() tea.Cmd {
	chat := m.chat()
	text := strings.TrimSpace(chat.draft)
	if text == "" {
		return nil
	}
	if chat.status == "working" {
		m.notice = "This agent is already working"
		return nil
	}
	if chat.agent == 0 && m.agentRunning {
		m.notice = "Wait for the active Claude run or cancel it with Esc"
		return nil
	}
	chat.messages = append(chat.messages, message{role: "user", text: text})
	chat.draft, chat.cursor = "", 0
	chat.scroll = 10_000
	chat.status = "working"
	chat.age = "now"
	chat.unread = false
	m.nextRunID++
	chat.runID = m.nextRunID
	m.spinner = 0
	if chat.agent != 0 {
		m.notice = "Mock agent running · completion will appear in notifications"
		return activityCommand(chat.runID, activityTicks)
	}
	request := harnessRequest{
		runID: chat.runID, prompt: text, model: chat.model,
		directory: claudeWorkingDirectory(*chat), sessionID: chat.sessionID,
	}
	m.persistNow = true
	m.agentRunning = true
	m.notice = "Claude Code running · Esc in conversation to cancel"
	return m.startAgent(request)
}

func (m *model) toggleFavorite() {
	chat := m.chat()
	for i, favorite := range m.favorites {
		if favorite.agent == chat.agent && favorite.model == chat.model {
			m.favorites = append(m.favorites[:i], m.favorites[i+1:]...)
			m.favoriteIndex = min(m.favoriteIndex, max(0, len(m.favorites)-1))
			m.notice = "Removed starred harness/model pairing"
			return
		}
	}
	m.favorites = append(m.favorites, favorite{agent: chat.agent, model: chat.model})
	m.favoriteIndex = len(m.favorites) - 1
	m.notice = "★ Starred " + agents[chat.agent].name + " · " + chat.model
}

func (m *model) openFavorites(fromForm bool) {
	m.showFavorites = true
	m.favoritesFromForm = fromForm
	m.favoriteIndex = 0
	agentIndex, modelName := m.chat().agent, m.chat().model
	if fromForm {
		agentIndex = m.form.agent
		modelName = agents[m.form.agent].models[m.form.model]
	}
	for i, favorite := range m.favorites {
		if favorite.agent == agentIndex && favorite.model == modelName {
			m.favoriteIndex = i
			break
		}
	}
}

func (m *model) applyFavorite(favorite favorite) {
	if m.favoritesFromForm && m.form.open {
		m.form.agent = favorite.agent
		m.form.model = 0
		for i, modelName := range agents[favorite.agent].models {
			if modelName == favorite.model {
				m.form.model = i
				break
			}
		}
	} else {
		m.chat().agent = favorite.agent
		m.chat().model = favorite.model
	}
	m.showFavorites = false
	m.notice = "Applied ★ " + agents[favorite.agent].name + " · " + favorite.model
}

func (m *model) openSearch() {
	m.searchReturn = m.focus
	m.focus = focusSearch
	m.searchQuery = ""
	m.ensureVisibleSelection()
}

func (m *model) closeSearch() {
	m.searchQuery = ""
	m.focus = m.searchReturn
}

func (m *model) ensureVisibleSelection() {
	visible := m.visibleChats()
	if len(visible) == 0 {
		return
	}
	for _, index := range visible {
		if index == m.selected {
			return
		}
	}
	m.selected = visible[0]
}

func (m *model) moveSelection(direction int) {
	visible := m.visibleChats()
	if len(visible) == 0 {
		return
	}
	position := 0
	for i, index := range visible {
		if index == m.selected {
			position = i
			break
		}
	}
	m.selected = visible[max(0, min(len(visible)-1, position+direction))]
}

func (m *model) openSelectedChat() {
	m.focus = focusComposer
	m.chat().unread = false
	m.chat().scroll = 10_000
}

func (m *model) scrollBy(rows int) {
	m.chat().scroll = max(0, min(m.maxScroll(), m.scrollOffset()+rows))
}

func (m *model) visibleChats() []int {
	query := strings.ToLower(strings.TrimSpace(m.searchQuery))
	indices := make([]int, 0, len(m.chats))
	for i, chat := range m.chats {
		if query != "" && !chat.matches(query) {
			continue
		}
		indices = append(indices, i)
	}
	sort.SliceStable(indices, func(i, j int) bool {
		return m.chats[indices[i]].pinned && !m.chats[indices[j]].pinned
	})
	return indices
}

func (c chat) matches(query string) bool {
	if strings.Contains(strings.ToLower(c.title+" "+c.project+" "+c.projectPath+" "+agents[c.agent].name+" "+c.model), query) {
		return true
	}
	for _, message := range c.messages {
		if strings.Contains(strings.ToLower(message.text), query) {
			return true
		}
	}
	return false
}

func (m model) unreadChats() []int {
	var indices []int
	for i, chat := range m.chats {
		if chat.unread {
			indices = append(indices, i)
		}
	}
	return indices
}

func (m model) runningCount() int {
	count := 0
	for _, chat := range m.chats {
		if chat.status == "working" {
			count++
		}
	}
	return count
}

func (m model) sidebarRows() []sidebarRow {
	visible := m.visibleChats()
	all := make([]sidebarRow, 0, len(visible))
	y := 6
	previousPinned := false
	selectedBottom := 0
	for position, index := range visible {
		header := ""
		if m.searchQuery == "" {
			if position == 0 && m.chats[index].pinned {
				y++ // Blank row after PINNED.
				header = "PINNED"
			} else if position > 0 && previousPinned && !m.chats[index].pinned {
				y += 3 // Blank rows around RECENT.
				header = "RECENT"
			}
		}
		all = append(all, sidebarRow{chatIndex: index, y: y, header: header})
		if index == m.selected {
			selectedBottom = y + 1
		}
		previousPinned = m.chats[index].pinned
		y += 2
	}
	// Chats may use rows 5 through height-5; scroll so the selected chat stays visible.
	last := m.height - 5
	offset := max(0, selectedBottom-last)
	rows := make([]sidebarRow, 0, len(all))
	for _, row := range all {
		row.y -= offset
		if row.y < 5 {
			continue
		}
		if row.y+1 > last {
			break
		}
		if row.y-2 < 5 {
			row.header = ""
		}
		rows = append(rows, row)
	}
	return rows
}

func (m *model) chat() *chat { return &m.chats[m.selected] }

func (m *model) resizeSidebar(width int) {
	if m.narrow() {
		// The sidebar fills the screen on narrow terminals; keep the saved width for wider ones.
		return
	}
	m.sidebarWidth = max(23, min(max(23, m.width-36), width))
}

func (m *model) handleMouseClick(mouse tea.Mouse) {
	if mouse.Button != tea.MouseLeft {
		return
	}
	if m.handleDialogClick(mouse) {
		return
	}
	if !m.narrow() {
		distance := mouse.X - m.sidebarWidth + 1
		if distance >= -1 && distance <= 1 && mouse.Y < m.height-1 {
			m.draggingSidebar = true
			return
		}
	}
	if mouse.Y >= m.height-1 {
		if len(m.unreadChats()) > 0 && mouse.X < m.width/2 {
			m.showNotifications = true
			m.notificationIndex = 0
		}
		return
	}
	if m.showConversation() && mouse.X >= m.conversationX() {
		m.handleConversationClick(mouse)
		return
	}
	m.focus = focusSidebar
	if mouse.Y == 3 {
		m.openSearch()
		return
	}
	for _, row := range m.sidebarRows() {
		if mouse.Y == row.y || mouse.Y == row.y+1 {
			m.selected = row.chatIndex
			m.searchQuery = ""
			m.openSelectedChat()
			if !m.narrow() {
				m.focus = focusSidebar
			}
			return
		}
	}
	if mouse.Y == m.height-4 {
		m.openForm()
	}
}

func (m *model) handleConversationClick(mouse tea.Mouse) {
	if m.focus == focusSearch {
		m.closeSearch()
	}
	if m.narrow() && mouse.Y <= 1 {
		m.focus = focusSidebar
		return
	}
	// Any click in the conversation focuses the input. Keep the reading
	// position unless the input is scrolled out of view.
	m.focus = focusComposer
	if y := m.composerInputY(); y < transcriptTop || y > m.transcriptBottom() {
		m.chat().scroll = 10_000
	}
}

// handleDialogClick handles a click while a dialog is open and reports whether one was.
func (m *model) handleDialogClick(mouse tea.Mouse) bool {
	switch {
	case m.showHelp:
		r, _ := m.helpRect()
		if !r.contains(mouse.X, mouse.Y) {
			m.showHelp = false
		}
	case m.showFavorites:
		r := m.favoritesRect()
		if !r.contains(mouse.X, mouse.Y) {
			m.showFavorites = false
			return true
		}
		if index := mouse.Y - r.y - 2; index >= 0 && index < len(m.favorites) && 2+index < r.height-3 {
			m.favoriteIndex = index
			m.applyFavorite(m.favorites[index])
		}
	case m.showQuit:
		if !m.quitRect().contains(mouse.X, mouse.Y) {
			m.showQuit = false
		}
	case m.showNotifications:
		r := m.notificationsRect()
		if !r.contains(mouse.X, mouse.Y) {
			m.showNotifications = false
			return true
		}
		updates := m.unreadChats()
		if index := mouse.Y - r.y - 2; index >= 0 && index < len(updates) && 2+index < r.height-3 {
			m.notificationIndex = index
			m.selected = updates[index]
			m.showNotifications = false
			m.openSelectedChat()
		}
	case m.form.open:
		r, rows, _, _, _ := m.formLayout()
		if !r.contains(mouse.X, mouse.Y) {
			m.form.open = false
			return true
		}
		row := mouse.Y - r.y
		for field, fieldRow := range rows {
			if row != fieldRow {
				continue
			}
			m.form.field = field
			switch field {
			case 1:
				x := r.x + 4
				for i, agent := range agents {
					labelWidth := runewidth.StringWidth("○ " + agent.name)
					if mouse.X >= x && mouse.X < x+labelWidth {
						m.form.agent, m.form.model = i, 0
					}
					x += labelWidth + m.formHarnessGap(r)
				}
			case 3:
				m.form.worktree = !m.form.worktree
			case 4:
				m.createChat()
			}
		}
	default:
		return false
	}
	return true
}

func (m *model) handleMouseWheel(mouse tea.Mouse) {
	if m.form.open || m.showFavorites || m.showNotifications || m.showQuit {
		return
	}
	direction := 0
	switch mouse.Button {
	case tea.MouseWheelDown:
		direction = 1
	case tea.MouseWheelUp:
		direction = -1
	default:
		return
	}
	if m.showHelp {
		m.helpScroll = max(0, min(m.helpMaxScroll(), m.helpScroll+direction))
		return
	}
	if m.showConversation() && mouse.X >= m.conversationX() {
		if m.focus == focusComposer {
			m.focus = focusChat
		}
		m.scrollBy(direction * 2)
		return
	}
	m.moveSelection(direction)
}

func (c *chat) insert(text string) {
	c.draft = c.draft[:c.cursor] + text + c.draft[c.cursor:]
	c.cursor += len(text)
}

func (c *chat) deleteBeforeCursor() {
	if c.cursor == 0 {
		return
	}
	start := previousRune(c.draft, c.cursor)
	c.draft = c.draft[:start] + c.draft[c.cursor:]
	c.cursor = start
}

// deleteWordBeforeCursor deletes back to the start of the previous word,
// including any spaces between that word and the cursor.
func (c *chat) deleteWordBeforeCursor() {
	start := previousWord(c.draft, c.cursor)
	c.draft = c.draft[:start] + c.draft[c.cursor:]
	c.cursor = start
}

// previousWord returns the byte offset where the word before offset begins.
func previousWord(text string, offset int) int {
	for offset > 0 {
		start := previousRune(text, offset)
		if r, _ := utf8.DecodeRuneInString(text[start:]); !unicode.IsSpace(r) {
			break
		}
		offset = start
	}
	for offset > 0 {
		start := previousRune(text, offset)
		if r, _ := utf8.DecodeRuneInString(text[start:]); unicode.IsSpace(r) {
			break
		}
		offset = start
	}
	return offset
}

func (c *chat) deleteAtCursor() {
	if c.cursor == len(c.draft) {
		return
	}
	end := nextRune(c.draft, c.cursor)
	c.draft = c.draft[:c.cursor] + c.draft[end:]
}

func (c *chat) moveCursor(direction int) {
	if direction < 0 {
		c.cursor = previousRune(c.draft, c.cursor)
	} else {
		c.cursor = nextRune(c.draft, c.cursor)
	}
}

func previousRune(text string, offset int) int {
	if offset <= 0 {
		return 0
	}
	for offset--; offset > 0 && !isRuneStart(text[offset]); offset-- {
	}
	return offset
}

func nextRune(text string, offset int) int {
	if offset >= len(text) {
		return len(text)
	}
	for offset++; offset < len(text) && !isRuneStart(text[offset]); offset++ {
	}
	return offset
}

func isRuneStart(b byte) bool { return b&0xc0 != 0x80 }

func wrapIndex(index, length int) int {
	index %= length
	if index < 0 {
		index += length
	}
	return index
}
