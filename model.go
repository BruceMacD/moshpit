package main

import (
	"context"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"github.com/mattn/go-runewidth"
)

const (
	claude = iota
	codex
	pi
	agentCount
)
const defaultModel = "Default"

// A chat follows the stream until the user scrolls away from the bottom.
const latest = 1<<31 - 1

var agents = [agentCount]struct{ name, mark string }{
	claude: {"Claude", "✳"},
	codex:  {"Codex", "✺"},
	pi:     {"Pi", "π"},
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
	approval    *harnessEvent
	id          int
	saved       int
	savedLast   message
	title       string
	agent       int
	model       string
	worktree    string
	status      string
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
	creating bool
}

type model struct {
	chats             []chat
	installed         [agentCount]bool
	welcomeAgent      int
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
	showDelete        bool
	notificationIndex int
	showFavorites     bool
	favoriteIndex     int

	searchQuery      string
	searchReturn     focus
	expanded         bool
	draggingSidebar  bool
	notice           string
	nextRunID        int
	spinner          int
	ticking          bool
	welcomeFrame     int
	welcomeTicking   bool
	harness          harness
	streams          map[int]*agentStream
	models           [agentCount][]string
	catalogRequested [agentCount]bool
	nextChatID       int
	ctx              context.Context
	cancel           context.CancelFunc
	persistNow       bool
	deletedID        int
	lines            *lineCache
}

type sidebarRow struct {
	chatIndex int
	y         int
	header    string
}

var spinnerFrames = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

func newModel(projectPath string) model {
	ctx, cancel := context.WithCancel(context.Background())
	m := model{
		projects:     []project{{name: filepath.Base(projectPath), path: projectPath}},
		sidebarWidth: 34, lines: &lineCache{}, harness: localHarness{},
		streams: make(map[int]*agentStream), ctx: ctx, cancel: cancel,
		models: [agentCount][]string{
			claude: {defaultModel, "Sonnet", "Opus", "Haiku"},
			codex:  {defaultModel}, pi: {defaultModel},
		},
	}
	// Check executables once, without launching a CLI or contacting a provider.
	m.welcomeAgent = -1
	for i, agent := range agents {
		_, err := exec.LookPath(strings.ToLower(agent.name))
		m.installed[i] = err == nil
		if m.installed[i] && m.welcomeAgent < 0 {
			m.welcomeAgent = i
		}
	}
	return m
}

func (m model) Init() tea.Cmd {
	if len(m.chats) == 0 {
		m.welcomeTicking = true
		return welcomeTick()
	}
	return nil
}

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmd tea.Cmd
	wasOpen, creating := m.form.open, m.form.creating
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.resizeSidebar(m.sidebarWidth)
	case tea.PasteMsg:
		if len(m.chats) > 0 && m.focus == focusComposer && !m.dialogOpen() {
			m.chat().insert(msg.Content)
			m.chat().scroll = latest
		}
	case tea.KeyPressMsg:
		quit, command := m.handleKey(msg)
		if quit {
			return m, tea.Quit
		}
		cmd = command
	case spinnerMsg:
		m.ticking = len(m.streams) > 0
		if m.ticking {
			m.spinner = (m.spinner + 1) % len(spinnerFrames)
			cmd = spinnerTick()
		}
	case welcomeFrameMsg:
		if m.welcomeTicking && len(m.chats) == 0 {
			m.welcomeFrame++
			cmd = welcomeTick()
		} else {
			m.welcomeTicking = false
		}
	case catalogMsg:
		m.addModels(msg)
	case worktreeMsg:
		m.form.creating = false
		if msg.err != nil {
			m.notice = msg.err.Error()
		} else {
			m.createChat()
			m.chat().worktree = msg.path
		}
	case agentEventMsg:
		cmd = m.applyAgentEvent(msg)
	case agentFinishedMsg:
		m.finishAgent(msg)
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

	if !wasOpen && m.form.open {
		cmd = m.discoverModels()
	}
	if !creating && m.form.creating {
		cmd = m.prepareWorktree()
	}
	if !m.welcomeTicking && len(m.chats) == 0 {
		m.welcomeTicking = true
		cmd = tea.Batch(cmd, welcomeTick())
	}
	return m, cmd
}

func (m *model) handleKey(key tea.KeyPressMsg) (bool, tea.Cmd) {
	if m.form.creating {
		return key.String() == "ctrl+c", nil
	}
	if m.showDelete {
		switch key.String() {
		case "y":
			m.deleteSelectedChat()
		case "esc", "n", "q", "ctrl+c":
			m.showDelete = false
		}
		return false, nil
	}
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
	if len(m.chats) == 0 {
		return m.handleWelcomeKey(key.String()), nil
	}
	if c := m.chat(); c.approval != nil && (m.focus == focusComposer || m.focus == focusChat) {
		if key.String() == "ctrl+y" || key.String() == "ctrl+n" {
			yes := key.String() == "ctrl+y"
			c.approval.reply <- yes
			c.approval = nil
			answer := "Request declined."
			if yes {
				answer = "Allowed once."
			}
			m.appendAgentText(c, "notice", answer)
			c.scroll = latest
			c.unread = false
			return false, nil
		}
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
	case "d", "delete":
		if m.focus == focusSidebar {
			m.showDelete = true
		}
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
		} else if m.focus == focusChat && m.chat().status == "working" {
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
			m.chat().scroll = latest
		}
	}
	return false, nil
}

func (m *model) handleFormKey(key tea.KeyPressMsg) bool {
	switch key.String() {
	case "ctrl+c":
		return true
	case "ctrl+enter":
		m.requestChat()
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
			m.requestChat()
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
	chat.scroll = latest
	switch key.String() {
	case "esc", "tab":
		if key.String() == "esc" && m.streams[chat.runID] != nil {
			m.cancelAgent(chat.runID)
			return false, nil
		}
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
	m.form = sessionForm{open: true}
	if len(m.chats) == 0 && m.welcomeAgent >= 0 {
		m.form.agent = m.welcomeAgent
	}
	m.notice = ""
}

func (m *model) changeForm(direction int) {
	switch m.form.field {
	case 0:
		m.form.project = wrapIndex(m.form.project+direction, len(m.projects))
	case 1:
		m.form.agent = wrapIndex(m.form.agent+direction, len(agents))
		m.form.model = 0
	case 2:
		m.form.model = wrapIndex(m.form.model+direction, len(m.models[m.form.agent]))
	case 3:
		m.form.worktree = !m.form.worktree
	}
}

func (m *model) requestChat() {
	if m.form.worktree {
		m.form.creating = true
		m.notice = "Creating worktree…"
		return
	}
	m.createChat()
}

func (m *model) createChat() {
	project := m.projects[m.form.project]
	m.nextChatID++
	c := chat{
		id: m.nextChatID, title: "New chat", agent: m.form.agent,
		model: m.models[m.form.agent][m.form.model], worktree: "Current directory",
		status: "ready", project: project.name, projectPath: project.path, scroll: latest,
	}
	m.chats = append(m.chats, c)
	m.selected = len(m.chats) - 1
	m.form = sessionForm{}
	m.focus = focusComposer
	m.notice = ""
}

func promptTitle(prompt string) string {
	return fit(strings.Join(strings.Fields(prompt), " "), 64, true)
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
	if len(chat.messages) == 0 {
		chat.title = promptTitle(text)
	}
	chat.messages = append(chat.messages, message{role: "user", text: text})
	chat.draft, chat.cursor = "", 0
	chat.scroll = latest
	chat.status = "working"
	chat.unread = false
	m.nextRunID++
	chat.runID = m.nextRunID
	dir := chat.projectPath
	if filepath.IsAbs(chat.worktree) {
		dir = chat.worktree
	}
	m.persistNow = true
	m.notice = agents[chat.agent].name + " running · Esc to cancel"
	return m.startAgent(harnessRequest{
		runID: chat.runID, agent: chat.agent, prompt: text,
		model: chat.model, directory: dir, sessionID: chat.sessionID,
	})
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

	m.favoriteIndex = 0
	var agentIndex int
	var modelName string
	if fromForm {
		agentIndex = m.form.agent
		modelName = m.models[m.form.agent][m.form.model]
	} else {
		agentIndex, modelName = m.chat().agent, m.chat().model
	}
	for i, favorite := range m.favorites {
		if favorite.agent == agentIndex && favorite.model == modelName {
			m.favoriteIndex = i
			break
		}
	}
}

func (m *model) applyFavorite(f favorite) {
	m.showFavorites = false
	if !m.form.open && m.chat().status == "working" {
		m.notice = "Wait for this run to finish before changing models"
		return
	}
	if !m.form.open && f.agent != m.chat().agent && (len(m.chat().messages) > 0 || m.chat().sessionID != "") {
		// A native conversation belongs to one harness.
		m.openForm()
	}
	if m.form.open {
		m.form.agent = f.agent
		m.form.model = max(0, slices.Index(m.models[f.agent], f.model))
	} else {
		m.chat().agent, m.chat().model = f.agent, f.model
	}
	m.notice = "Applied ★ " + agents[f.agent].name + " · " + f.model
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
	m.chat().scroll = latest
}

func (m *model) deleteSelectedChat() {
	m.showDelete = false
	m.deletedID = m.chat().id
	position := slices.Index(m.visibleChats(), m.selected)
	// Keep the previous slice intact until SQLite commits the deletion.
	m.chats = slices.Delete(slices.Clone(m.chats), m.selected, m.selected+1)
	m.selected = 0
	if visible := m.visibleChats(); len(visible) > 0 {
		m.selected = visible[min(max(0, position), len(visible)-1)]
	}
	m.lines = &lineCache{}
	m.notice = "Chat deleted"
}

func (m *model) scrollBy(rows int) {
	next := max(0, m.scrollOffset()+rows)
	if next >= m.maxScroll() {
		next = latest
	}
	m.chat().scroll = next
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
	if m.form.creating || mouse.Button != tea.MouseLeft {
		return
	}
	if m.handleDialogClick(mouse) {
		return
	}
	if len(m.chats) == 0 {
		m.clickWelcome(mouse.X, mouse.Y)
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
		m.chat().scroll = latest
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
	case m.showDelete:
		if !m.deleteRect().contains(mouse.X, mouse.Y) {
			m.showDelete = false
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
		r, rows, _ := m.formLayout()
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
			case 0, 2:
				m.changeForm(1)
			case 1:
				if m.formHarnessGap(r) == 0 {
					m.changeForm(1)
					break
				}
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
				m.requestChat()
			}
		}
	default:
		return false
	}
	return true
}

func (m *model) handleMouseWheel(mouse tea.Mouse) {
	if m.form.open || m.showFavorites || m.showNotifications || m.showQuit || m.showDelete {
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
	if len(m.chats) == 0 {
		m.moveWelcome(direction)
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
