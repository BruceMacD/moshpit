package tui

import (
	"slices"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
	"moshpit/internal/session"
	"moshpit/internal/uiconfig"
)

// A chat is the terminal's local view of a server session, with editing methods.
type chat session.Chat

type focus int

const (
	focusSidebar focus = iota
	focusChat
	focusComposer
	focusSearch
)

type combo struct {
	agent, model, thinking int
}

func (c combo) thinkingLevel() string {
	return session.ThinkingLevels[c.agent][c.thinking]
}

type sessionForm struct {
	combo
	chatID int // Nonzero when the model picker edits an existing chat.
	recent []combo
	more   bool
	// Fixed until the layout, catalog or full-picker selection changes.
	modelItems []stripItem
	// Copy the defaults when the form opens so other terminals can't change a selection.
	fast           [session.AgentCount]bool
	waitingForFast bool
	// A non-nil snapshot means we're editing a one-session combo.
	previous *combo
	open     bool
	field    int
	project  int
	worktree bool
	creating bool
	picking  bool
	browsing bool // Touch navigation leaves the path and search fields unfocused.
	choice   int
	query    string
	matches  []int
	dir      *directoryInput
}

type model struct {
	chats             []chat
	installed         [session.AgentCount]bool
	updates           *[session.AgentCount]session.HarnessUpdate
	updateDialog      *updateDialog
	projects          []session.Project
	selected          int
	returnChatID      int
	focus             focus
	width             int
	height            int
	sidebarWidth      int
	customWidth       int
	sidebarScroll     sidebarScroll
	submitting        int
	hideLastUsed      int // Suppress the timestamp for the rest of this visit.
	glow              *chatGlow
	typingTitles      map[int]titleReveal
	dismissedReplies  map[int]int // Chat ID to the run dismissed in this terminal.
	lowColor          bool
	legacyPaste       bool // An older server can only persist and send plain text.
	theme             *theme
	ui                *uiConfig
	savedUI           *uiConfig
	preview           *uiFiles
	uiError           string
	form              sessionForm
	completion        *completionMenu
	waitingSlash      *completionMenu
	commands          map[int]commandCatalog
	review            *approvalReview
	approvalHint      *approvalHint
	questions         map[int]*questionForm
	showHelp          bool
	helpScroll        int
	showNotifications bool
	showQuit          bool
	exitHint          *exitHint
	showDelete        bool
	notificationIndex int

	searchQuery     string
	searchReturn    focus
	expanded        bool
	draggingSidebar bool
	selection       textSelection
	notice          string
	copyFeedback    *copyFeedback
	outbox          []session.Command
	spinner         int
	doneTicks       int // Briefly fill the selected chat's ring when its reply is read immediately.
	spinnerTime     time.Time
	ticking         bool
	welcomeFrame    int
	welcomeTicking  bool
	models          [session.AgentCount][]string
	fastModels      [session.AgentCount][]string
	fastDefaults    [session.AgentCount]bool
	pendingFast     map[int]bool // Chats waiting for /fast model discovery.
	claudeAliases   map[string]string
	claudeLabels    map[string]string
	catalog         [session.AgentCount]catalogState
	lines           *lineCache
	images          *imagePreviews
	trueColor       bool
}

type exitHint struct{ key string }

const mobileRowHeight = uiconfig.MobileRowHeight // Center chat titles and section headings between blank lines.

// Swiping moves the list independently of the selected chat. Keep its
// position when returning from a chat, and follow the selection on keypress.
type sidebarScroll struct {
	offset    int
	manual    bool
	layout    *sidebarLayout
	lastWheel time.Time
	direction int
	quick     bool
}

type sidebarRow struct {
	rect
	chatIndex int
	titleY    int
	header    string
	headerY   int
}

type sidebarLayout struct {
	rows            []sidebarRow
	top, bottom     int // The list excludes Search and New chat.
	offset, maximum int
}

const (
	glowDuration = 440 * time.Millisecond
	glowPeak     = 22 // Percent of the theme accent blended into the row.
)

type chatGlow struct {
	id       int
	start    time.Time
	strength uint8
}

type glowTick struct {
	glow *chatGlow
	now  time.Time
}

func (g *chatGlow) tick() tea.Cmd {
	return tea.Tick(time.Second/30, func(now time.Time) tea.Msg { return glowTick{g, now} })
}

func (m *model) glowChat(c *chat) tea.Cmd {
	if m.lowColor || m.layout().ReducedMotion || !m.showSidebar() || m.focus == focusSearch || c.pinned() || m.hiddenChat(c) {
		return nil
	}
	m.glow = &chatGlow{id: c.ID, start: time.Now(), strength: glowPeak}
	return m.glow.tick()
}

const titleInterval = 25 * time.Millisecond

type titleTick time.Time

type titleReveal struct {
	title string
	end   int
	next  time.Time
}

func tickTitles() tea.Cmd {
	return tea.Tick(titleInterval, func(now time.Time) tea.Msg { return titleTick(now) })
}

// Advance by elapsed time so a slow frame doesn't delay the rest of the title.
func (r *titleReveal) advance(now time.Time) {
	for r.end < len(r.title) && !now.Before(r.next) {
		cluster, _ := ansi.FirstGraphemeCluster(r.title[r.end:], ansi.GraphemeWidth)
		r.end += len(cluster)
		r.next = r.next.Add(titleInterval)
	}
}

func (m *model) displayTitle(c *chat) string {
	if r, ok := m.typingTitles[c.ID]; ok && m.focus != focusSearch {
		return r.title[:r.end]
	}
	return c.Title
}

type spinnerMsg time.Time

func spinnerTick() tea.Cmd {
	return tea.Tick(100*time.Millisecond, func(now time.Time) tea.Msg { return spinnerMsg(now) })
}

type minuteTick struct{}

func tickMinute() tea.Cmd {
	return tea.Tick(time.Minute, func(time.Time) tea.Msg { return minuteTick{} })
}

func (m model) Init() tea.Cmd {
	var cmd tea.Cmd
	if len(m.chats) == 0 {
		cmd = welcomeTick()
	} else if m.ticking {
		cmd = spinnerTick()
	}
	return tea.Batch(cmd, tickMinute())
}

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	// Consecutive wheel events can share the sorted list. Discard it before
	// anything can move, filter, resize or remove a row.
	if _, wheel := msg.(tea.MouseWheelMsg); !wheel {
		m.sidebarScroll.layout = nil
	}
	if now, ok := msg.(titleTick); ok {
		for id, r := range m.typingTitles {
			r.advance(time.Time(now))
			if r.end == len(r.title) {
				delete(m.typingTitles, id)
			} else {
				m.typingTitles[id] = r
			}
		}
		if len(m.typingTitles) == 0 {
			m.typingTitles = nil
			return m, nil
		}
		return m, tickTitles()
	}
	var cmd tea.Cmd
	before := m.preferences()
	count := len(m.chats)
	wasBlank := count > 0 && m.hiddenChat(m.chat())
	wasEditing := m.focus == focusComposer || m.focus == focusChat
	switch msg := msg.(type) {
	case uiChange:
		cmd = m.changeUI(msg)
	case minuteTick:
		return m, tickMinute()
	case tea.BackgroundColorMsg:
		old := m.theme.colors
		m.theme.setBackground(msg.Color)
		if m.images != nil {
			cmd = m.images.refreshIcons(old, m.theme, m.installed)
		}
	case tea.ColorProfileMsg:
		m.lowColor = msg.Profile < colorprofile.ANSI256
		m.trueColor = msg.Profile == colorprofile.TrueColor
	case tea.KeyboardEnhancementsMsg:
		// Bubble Tea queries the keyboard after entering the alternate screen.
		// Kitty images uploaded before that switch belong to the main screen.
		if m.trueColor && supportsImagePlaceholders() {
			cmd = queryGraphics()
		}
	case uv.CellSizeEvent:
		if m.images != nil && msg.Width > 0 && msg.Height > 0 {
			m.images.cell.X, m.images.cell.Y = msg.Width, msg.Height
		}
	case uv.KittyGraphicsEvent:
		if m.trueColor && m.images == nil && msg.Options.ID == graphicsQueryID && string(msg.Payload) == "OK" {
			m.images = newImagePreviews()
			cmd = tea.Raw(ansi.WindowOp(16) + m.images.uploadLogos(m.theme, m.installed) + m.images.uploadSpinner(m.theme.colors))
		}
	case imageLoaded:
		cmd = m.finishImage(msg)
	case tea.WindowSizeMsg:
		wasNarrow := m.narrow()
		m.selection = textSelection{}
		m.draggingSidebar = false
		m.width, m.height = msg.Width, msg.Height
		if !m.narrow() {
			m.sidebarScroll = sidebarScroll{}
		}
		if m.ui != nil && wasNarrow != m.narrow() {
			cmd = m.applyLayout()
		}
		if m.layout().Sidebar.Width == 0 {
			m.resizeSidebar(m.sidebarWidth)
		} else if m.form.previous != nil {
			m.fitModels()
		}
	case tea.PasteMsg:
		m.exitHint = nil
		if m.updateDialog != nil {
			break
		}
		if d := m.activeQuestion(); d != nil {
			d.paste(msg.Content)
			m.selection = textSelection{}
			break
		}
		m.form.browsing = false
		if d := m.form.dir; d != nil {
			if !d.saving {
				m.insertPath(strings.TrimRight(msg.Content, "\r\n"))
			}
		} else if !m.showHelp && m.form.acceptsModelSearch() {
			text := strings.Join(strings.Fields(msg.Content), " ")
			if m.form.picking {
				m.filterModels(m.form.query + text)
			} else if text != "" {
				m.openModelSearch(text)
			}
		} else if len(m.chats) > 0 && m.editingDraft() {
			m.pasteComposer(msg.Content)
		}
		m.selection = textSelection{}
	case tea.KeyPressMsg:
		// Some terminals report the modifier press separately from the shortcut.
		if msg.Code >= tea.KeyLeftShift && msg.Code <= tea.KeyIsoLevel5Shift {
			break
		}
		// Leave Ctrl+C on selected text to the copy handler below.
		key := msg.Keystroke()
		if key == "ctrl+d" || key == "ctrl+c" && !m.selection.active() {
			if msg.IsRepeat {
				break
			}
			m.selection = textSelection{}
			if key == "ctrl+c" && m.editingDraft() && (before.draft.Text != "" || before.draft.Attachments != nil) {
				m.exitHint = nil
				m.clearDraft()
				break
			}
			if m.exitHint != nil && m.exitHint.key == key {
				return m, tea.Quit
			}
			hint := &exitHint{key: key}
			m.exitHint = hint
			cmd = tea.Tick(5*time.Second, func(time.Time) tea.Msg { return hint })
			break
		}
		m.exitHint = nil
		if m.preview != nil && m.showUIBanner() && (msg.String() == "ctrl+g" || msg.String() == "ctrl+r") {
			m.finishPreview(msg.String() == "ctrl+g")
			break
		}
		if msg.Code != tea.KeyTab {
			m.form.browsing = false
		}
		var handled bool
		if m.selection.down || m.selection.active() {
			if handled, cmd = m.handleSelectionKey(msg); handled {
				break
			}
		}
		if msg.String() == "ctrl+k" && !m.dialogOpen() && m.focus != focusSearch && m.showConversation() {
			cmd = m.copyCode()
			return m, cmd
		}
		if msg.String() == "enter" && m.editingDraft() && m.completion == nil {
			if handled, cmd = m.handleSlashCommand(before); handled {
				break
			}
		}
		previous := m.approvalHint
		if m.handleKey(msg) {
			return m, tea.Quit
		}
		if hint := m.approvalHint; hint != nil && hint != previous {
			cmd = tea.Tick(5*time.Second, func(time.Time) tea.Msg { return hint })
		}
	case *exitHint:
		if m.exitHint == msg {
			m.exitHint = nil
		}
	case *approvalHint:
		if m.approvalHint == msg {
			m.approvalHint = nil
		}
	case glowTick:
		if m.glow == msg.glow {
			left := max(0, 1-float64(msg.now.Sub(msg.glow.start))/float64(glowDuration))
			msg.glow.strength = uint8(glowPeak*left*left + 0.5)
			if msg.glow.strength == 0 {
				m.glow = nil
			} else {
				cmd = msg.glow.tick()
			}
		}
	case spinnerMsg:
		m.doneTicks = max(0, m.doneTicks-1)
		m.ticking = m.runningCount() > 0 || m.doneTicks > 0
		if m.ticking {
			m.spinner = (m.spinner + 1) % len(spinnerFrames)
			m.spinnerTime = time.Time(msg)
			cmd = spinnerTick()
		}
	case welcomeFrameMsg:
		if m.form.open && m.showMosh() {
			m.welcomeFrame++
			cmd = welcomeTick()
		} else {
			m.welcomeTicking = false
		}
	case *directoryRead:
		if d := m.form.dir; d != nil && d.loading == msg {
			m.receiveDirectories(session.Event{Path: msg.parent, Notice: "Directory timed out. Tab to retry"})
		}
	case session.Event:
		if msg.Kind == session.Stopped {
			return m, tea.Quit
		}
		typing := m.typingTitles != nil
		m.apply(msg)
		if m.review != nil && (len(m.chats) == 0 || m.chat().Approval == nil || m.chat().Approval.ID != m.review.id) {
			m.review = nil
			m.selection = textSelection{}
		}
		if after := m.preferences(); before.id != after.id || before.draft != after.draft {
			m.selection = textSelection{}
		}
		if !typing && m.typingTitles != nil {
			cmd = tickTitles()
		}
	case copyResult:
		if f := m.copyFeedback; f == msg.feedback {
			if msg.err != nil {
				cmd = f.finish("Copy failed: " + msg.err.Error())
			} else {
				cmd = f.finish(f.success)
			}
		}
	case copyExpired:
		if m.copyFeedback == msg.feedback {
			m.copyFeedback = nil
		}
	case tea.MouseClickMsg:
		onExitHint := m.exitHint != nil && msg.Y == m.statusY()
		m.exitHint = nil
		if !onExitHint {
			m.mouseDown(msg.Mouse())
		}
	case tea.MouseMotionMsg:
		if msg.Button == tea.MouseLeft {
			if m.draggingSidebar {
				width := msg.X + 1
				if m.rightSidebar() {
					width = m.width - msg.X
				}
				m.resizeSidebar(width)
			} else {
				m.extendSelection(msg.Mouse())
			}
		}
	case tea.MouseReleaseMsg:
		cmd = m.mouseUp(msg.Mouse())
	case tea.MouseWheelMsg:
		m.exitHint = nil
		m.selection = textSelection{}
		m.handleMouseWheel(msg.Mouse())
	}

	if len(m.chats) > count {
		// A draft can also arrive from a different terminal.
		cmd = tea.Batch(cmd, m.glowChat(&m.chats[count]))
	} else if wasBlank && len(m.chats) > 0 && m.chat().ID == before.id && !m.hiddenChat(m.chat()) {
		cmd = tea.Batch(cmd, m.glowChat(m.chat()))
	}
	m.syncPreferences(before)
	if len(m.chats) == 0 || m.chat().ID != m.hideLastUsed || !m.showConversation() {
		m.hideLastUsed = 0
	}
	if !m.editingDraft() || len(m.chats) == 0 || m.chat().ID != before.id {
		m.completion, m.waitingSlash = nil, nil
	}
	leftComposer := m.focus == focusSidebar || m.focus == focusSearch || len(m.chats) == 0 || m.chat().ID != before.id
	if leftComposer {
		m.approvalHint = nil
	}
	if wasEditing && before.id != 0 && leftComposer {
		if i := m.index(before.id); i >= 0 && m.hiddenChat(&m.chats[i]) {
			m.queue(session.Command{Kind: session.Discard, ID: before.id})
		}
	}
	if m.doneTicks > 0 && (len(m.chats) == 0 || m.chat().ID != before.id || m.chat().Status != "done" || !m.showConversation()) {
		m.doneTicks = 0
	}
	if !m.ticking && (m.runningCount() > 0 || m.doneTicks > 0) {
		m.ticking = true
		cmd = tea.Batch(cmd, spinnerTick())
	}
	if !m.welcomeTicking && m.form.open && m.showMosh() {
		m.welcomeTicking = true
		cmd = tea.Batch(cmd, welcomeTick())
	}
	if m.images != nil {
		cmd = tea.Batch(cmd, m.loadVisibleImage())
	}
	return m, cmd
}

func (m *model) handleKey(key tea.KeyPressMsg) bool {
	if m.updateDialog != nil {
		m.updateKey(key.String())
		return false
	}
	if m.form.creating {
		return false
	}
	if m.form.dir != nil {
		m.handlePathKey(key)
		return false
	}
	if m.showDelete {
		switch key.String() {
		case "y":
			m.showDelete = false
			m.queue(session.Command{Kind: session.Delete, ID: m.chat().ID, RunID: m.chat().RunID})
		case "esc", "n", "q":
			m.showDelete = false
		}
		return false
	}
	if m.showQuit {
		switch key.String() {
		case "enter", "y":
			return true
		case "esc", "n", "q":
			m.showQuit = false
		}
		return false
	}
	if m.showNotifications {
		m.handleNotificationsKey(key)
		return false
	}
	if m.showHelp {
		switch key.String() {
		case "esc", "?", "q", "enter":
			m.showHelp = false
		case "j", "down":
			m.helpScroll = min(m.helpMaxScroll(), m.helpScroll+1)
		case "k", "up":
			m.helpScroll = max(0, min(m.helpMaxScroll(), m.helpScroll)-1)
		}
		return false
	}
	// Handle New chat before its pickers. The path editor above owns
	// completion, and the standalone /model picker keeps its own shortcuts.
	if m.form.open && key.Code == tea.KeyTab {
		if key.String() == "tab" && len(m.chats) > 0 {
			m.form, m.notice = sessionForm{}, ""
			m.focus = focusSidebar
		}
		return false
	}
	if m.form.open && key.String() == "u" && (!m.form.picking || m.form.field == agentField) {
		m.openUpdates()
		return false
	}
	if m.form.picking {
		m.handlePickerKey(key)
		return false
	}
	if m.form.open {
		k := key.String()
		if m.form.previous != nil && key.Text != "" && k != "space" && k != "/" && k != "?" {
			m.openModelSearch(key.Text)
			return false
		}
		return m.handleWelcomeKey(k)
	}
	if m.focus == focusSearch {
		m.handleSearchKey(key)
		return false
	}
	if d := m.activeQuestion(); d != nil {
		m.questionKey(d, key)
		return false
	}
	if (m.focus == focusComposer || m.focus == focusChat) && key.String() == "ctrl+o" && m.chat().Question != nil && m.chat().Approval == nil {
		m.openQuestion()
		return false
	}
	if (m.focus == focusComposer || m.focus == focusChat) && m.chat().Approval != nil && m.handleApprovalKey(key.String()) {
		return false
	}
	if m.focus == focusComposer && m.completion != nil && m.handleCompletionKey(key.String()) {
		return false
	}
	if m.waitingSlash != nil {
		switch key.String() {
		case "tab":
			m.waitingSlash.accept = true
			return false
		case "esc":
			m.waitingSlash = nil
			return false
		}
		m.waitingSlash = nil
	}
	if (m.focus == focusComposer || m.focus == focusChat) && key.String() == "shift+tab" {
		c := m.chat()
		mode := m.selectedApprovalMode().Next(c.Agent)
		m.setApprovalMode(mode)
		m.approvalHint = &approvalHint{chatID: c.ID, requested: mode, pending: true}
		return false
	}
	if m.focus == focusComposer {
		m.handleComposerKey(key)
		return false
	}
	m.notice = ""
	if m.rightSidebar() {
		switch key.Code {
		case tea.KeyLeft:
			key.Code = tea.KeyRight
		case tea.KeyRight:
			key.Code = tea.KeyLeft
		}
	}
	switch key.String() {
	case "q":
		return true
	case "?":
		m.showHelp = true
		m.helpScroll = 0
	case "/":
		m.openSearch()
	case "p":
		c := m.chat()
		m.queue(session.Command{Kind: session.Pin, ID: c.ID, Enabled: !c.pinned()})
		if c.pinned() {
			// Choose the next row before the unpinned chat enters Recent.
			m.moveSelection(1)
			if m.chat() == c {
				m.moveSelection(-1)
			}
		}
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
	case "N":
		m.showNotifications = true
		m.notificationIndex = 0
	case "u":
		m.openUpdates()
	case "[":
		m.resizeSidebar(m.sidebarPaneWidth() - 2)
	case "]":
		m.resizeSidebar(m.sidebarPaneWidth() + 2)
	case "tab":
		if m.focus == focusSidebar {
			m.openSelectedChat()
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
		} else if m.focus == focusChat && m.chat().active() {
			m.cancelAgent()
		}
	case "enter", "l", "right":
		if key.String() == "right" && m.narrow() {
			return false
		}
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
			m.chat().Scroll = session.Latest
		}
	}
	return false
}

// The renderer and Right Arrow must agree on exactly what would be inserted.
func (m model) replySuffix() string {
	if !m.editingDraft() || m.completion != nil {
		return ""
	}
	c := m.chat()
	if c.Status != "done" || c.Approval != nil || c.Cursor != len(c.Draft) || len(c.Suggestion) <= c.Cursor {
		return ""
	}
	if id, ok := m.dismissedReplies[c.ID]; ok && id == c.RunID {
		return ""
	}
	if !strings.EqualFold(c.Suggestion[:c.Cursor], c.Draft) {
		return ""
	}
	return c.Suggestion[c.Cursor:]
}

func (m *model) dismissReply() {
	if m.dismissedReplies == nil {
		m.dismissedReplies = make(map[int]int)
	}
	m.dismissedReplies[m.chat().ID] = m.chat().RunID
}

func (m *model) handleSlashCommand(before preferences) (bool, tea.Cmd) {
	c := m.chat()
	command, arg := c.slashCommand()
	if command == "" || command == "/loop" {
		return false, nil
	}
	if command == "/approval" && !m.chooseApproval(arg) {
		return true, nil // Leave an invalid mode in place for editing.
	}
	c.Draft, c.Cursor, c.Attachments = "", 0, nil
	m.notice = ""
	if isPinCommand(command) {
		i := m.pinIndex(command[1:])
		if i < 0 {
			m.notice = "No chat pinned to " + command
			return true, nil
		}
		if i != m.selected {
			// Save the cleared command on its original chat before the
			// normal preference sync selects and reads the destination.
			m.syncPreferences(before)
			m.selected = i
		}
		m.openSelectedChat()
		return true, nil
	}
	switch command {
	case "/copy":
		return true, m.copyReply()
	case "/chats":
		m.focus = focusSidebar
	case "/model":
		m.openChatModels()
	case "/fast":
		m.dismissReply()
		m.toggleFast()
	case "/usage":
		c.Scroll = session.Latest
		m.queue(session.Command{Kind: session.ReportUsage, ID: c.ID})
	case "/stop":
		if c.Loop != nil {
			m.queue(session.Command{Kind: session.Cancel, ID: c.ID, RunID: c.RunID, LoopID: c.Loop.ID})
			m.notice = "Stopping loop…"
		} else if c.active() {
			m.cancelAgent()
		} else {
			m.notice = "No active run in this chat"
		}
	case "/exit":
		return true, tea.Quit
	case "/quit-all":
		c.Scroll = session.Latest
		m.queue(session.Command{Kind: session.QuitAll})
	case "/new":
		c.Scroll = session.Latest
		m.openForm()
	}
	return true, nil
}

func (m *model) clearDraft() {
	c := m.chat()
	c.Draft, c.Cursor, c.Attachments = "", 0, nil
	m.completion, m.waitingSlash = nil, nil
	m.notice = ""
	// Clearing a nonmatching draft can reveal the suggestion again.
	if m.replySuffix() != "" {
		m.dismissReply()
	}
}

func (m *model) handleComposerKey(key tea.KeyPressMsg) {
	chat := m.chat()
	if chat.Attachments != nil {
		m.notice = ""
	}
	switch key.String() {
	case "esc":
		if chat.active() {
			m.cancelAgent()
			return
		}
		m.clearDraft()
		return
	case "tab":
		m.focus = focusSidebar
		return
	}
	chat.Scroll = session.Latest
	switch key.String() {
	case "ctrl+x":
		if q := chat.Mailbox; q != nil {
			m.queue(session.Command{Kind: session.Unqueue, ID: chat.ID, QueuedID: q.LastID})
		}
		return
	case "enter", "alt+enter":
		m.send(key.String() == "alt+enter")
		m.completion = nil
		return
	case "up", "down":
		chat.moveLine(m.draftRows(), key.Code == tea.KeyUp)
	case "right":
		if suffix := m.replySuffix(); suffix != "" {
			chat.insert(suffix)
			m.dismissReply()
			return
		}
		fallthrough
	default:
		chat.editKey(key)
	}
	m.matchCompletions()
}

func (chat *chat) editKey(key tea.KeyPressMsg) {
	switch key.String() {
	case "shift+enter", "ctrl+j":
		chat.insert("\n")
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
		chat.Cursor = 0
	case "ctrl+e", "end":
		chat.Cursor = len(chat.Draft)
	case "ctrl+u":
		chat.Draft, chat.Cursor, chat.Attachments = "", 0, nil
	default:
		if key.Text != "" {
			chat.insert(key.Text)
		}
	}
}

func (m *model) handleSearchKey(key tea.KeyPressMsg) {
	switch key.String() {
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
}

func (m *model) handleNotificationsKey(key tea.KeyPressMsg) {
	updates := m.unreadChats()
	switch key.String() {
	case "esc", "n", "q":
		m.showNotifications = false
	case "j", "down":
		m.notificationIndex = min(max(0, len(updates)-1), m.notificationIndex+1)
	case "k", "up":
		m.notificationIndex = max(0, m.notificationIndex-1)
	case "enter":
		if len(updates) > 0 {
			m.selected = updates[min(m.notificationIndex, len(updates)-1)]
			m.chat().Unread = false
			m.showNotifications = false
			m.openSelectedChat()
		}
	}
}

func (m *model) send(steer bool) {
	c := m.chat()
	if strings.TrimSpace(c.Draft) == "" {
		return
	}
	if m.pendingFast[c.ID] && !steer {
		// Keep the draft editable until we know which speed the turn will use.
		return
	}
	cmd, err := c.prompt()
	if err != nil {
		m.notice = err.Error()
		return
	}
	if steer {
		command, _ := c.slashCommand()
		switch {
		case c.Status != "working":
			m.notice = "No active run to steer"
			return
		case !session.SupportsSteering(c.Agent):
			m.notice = "Use Enter to queue a follow-up"
			return
		case c.Approval != nil:
			m.notice = "Answer the approval before steering"
			return
		case c.Question != nil:
			m.notice = "Answer the question before steering"
			return
		case c.Steering:
			m.notice = "Waiting for steering confirmation"
			return
		case cmd.Kind != session.Prompt || command != "":
			m.notice = "Use Enter for commands"
			return
		}
		cmd.Kind = session.Steer
	}
	m.notice = ""
	m.queue(cmd)
	m.dismissReply()
	if c.Status != "working" {
		m.hideLastUsed = c.ID
	}
	c.Draft, c.Cursor, c.Attachments = "", 0, nil
	if len(c.Messages) == 0 && c.SessionID == "" {
		// Keep the row and live title until the server accepts the first prompt.
		m.submitting = c.ID
	}
}

func (c *chat) active() bool { return c.Status == "working" || c.Status == "waiting" }

func (m *model) cancelAgent() {
	m.queue(session.Command{Kind: session.Cancel, ID: m.chat().ID, RunID: m.chat().RunID})
	m.notice = "Cancelling run…"
	if m.chat().Status == "waiting" {
		m.notice = "Stopping wait…"
	}
}

func (m *model) openSearch() {
	m.searchReturn = m.focus
	m.focus = focusSearch
	m.searchQuery = ""
	m.ensureVisibleSelection()
}

func (m *model) closeSearch() {
	m.sidebarScroll = sidebarScroll{}
	m.searchQuery = ""
	m.focus = m.searchReturn
}

func (m *model) ensureVisibleSelection() {
	m.sidebarScroll = sidebarScroll{}
	if i := m.pinIndex(m.searchQuery); i >= 0 {
		m.selected = i
		return
	}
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
	m.sidebarScroll = sidebarScroll{}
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
	m.sidebarScroll.manual = false
	m.focus = focusComposer
	m.chat().Unread = false
	m.chat().Scroll = session.Latest
	m.openQuestion()
}

func (m *model) removeChat(index int) {
	delete(m.questions, m.chats[index].ID)
	if m.form.chatID == m.chats[index].ID {
		m.form.closePicker()
	}
	delete(m.typingTitles, m.chats[index].ID)
	delete(m.commands, m.chats[index].ID)
	delete(m.pendingFast, m.chats[index].ID)
	delete(m.dismissedReplies, m.chats[index].ID)
	position := slices.Index(m.visibleChats(), index)
	m.chats = slices.Delete(m.chats, index, index+1)
	if index < m.selected {
		m.selected--
	} else if index == m.selected {
		m.showDelete = false
		m.selected = 0
		if visible := m.visibleChats(); len(visible) > 0 {
			m.selected = visible[min(max(0, position), len(visible)-1)]
		}
		m.notice = "Chat deleted"
	}
	if len(m.chats) == 0 {
		m.focus, m.searchQuery = focusSidebar, ""
		m.showNotifications = false
		if !m.form.open {
			m.openForm()
		}
	}
	m.lines = &lineCache{}
}

func (m *model) scrollBy(rows int) {
	scroll := m.scrollPosition()
	next := max(0, scroll.offset+scroll.first+rows)
	if next >= scroll.maximum {
		next = session.Latest
	}
	m.chat().Scroll = next
}

func (c *chat) empty() bool { return (*session.Chat)(c).Empty() }

func (m *model) hiddenChat(c *chat) bool { return c.ID != m.submitting && c.empty() }

const (
	sidebarUnread = iota
	sidebarWorking
	sidebarChildWorking
	sidebarIdle
)

func (c *chat) sidebarPriority() int {
	switch {
	case c.Unread:
		return sidebarUnread
	case c.active():
		if c.ParentID != 0 {
			return sidebarChildWorking
		}
		return sidebarWorking
	default:
		return sidebarIdle
	}
}

func (c *chat) sidebarRunID() int {
	// Delivery allocates a fresh run for each batch of child results.
	// Keep the original position until the whole task finishes.
	if c.ContinuationOf != 0 && c.active() {
		return c.ContinuationOf
	}
	return c.RunID
}

func (m *model) visibleChats() []int {
	query := strings.ToLower(strings.TrimSpace(m.searchQuery))
	pin := m.pinIndex(query)
	indices := make([]int, 0, len(m.chats))
	for i := range m.chats {
		chat := &m.chats[i]
		if m.hiddenChat(chat) || (query != "" && i != pin && !chat.matches(query)) {
			continue
		}
		indices = append(indices, i)
	}
	sort.SliceStable(indices, func(i, j int) bool {
		a, b := &m.chats[indices[i]], &m.chats[indices[j]]
		if a.pinned() != b.pinned() {
			return a.pinned()
		}
		if a.pinned() {
			return a.PinNumber < b.PinNumber
		}
		priority := a.sidebarPriority()
		if other := b.sidebarPriority(); priority != other {
			return priority < other
		}
		// An unsent first draft belongs at the time it was started.
		if priority == sidebarIdle && !a.LastUsedAt.Equal(b.LastUsedAt) {
			return a.LastUsedAt.After(b.LastUsedAt)
		}
		// Run IDs increase across all chats. Streaming deltas and late
		// completions must never promote an older run over a newer one.
		if aRun, bRun := a.sidebarRunID(), b.sidebarRunID(); aRun != bRun {
			return aRun > bRun
		}
		// Older servers and databases can have missing or tied timestamps.
		return a.ID > b.ID
	})
	return indices
}

func (c chat) matches(query string) bool {
	if strings.Contains(strings.ToLower(c.Title+" "+c.Project+" "+c.ProjectPath+" "+session.Agents[c.Agent].Name+" "+c.Model), query) {
		return true
	}
	for _, message := range c.Messages {
		if strings.Contains(strings.ToLower(message.Text), query) {
			return true
		}
	}
	return false
}

func (m model) unreadChats() []int {
	var indices []int
	for i, chat := range m.chats {
		if chat.Unread {
			indices = append(indices, i)
		}
	}
	return indices
}

func (m model) runningCount() int {
	count := 0
	for _, chat := range m.chats {
		if chat.Status == "working" {
			count++
		}
	}
	return count
}

// Search and New chat use the space next to the list for their tap targets.
func (m model) sidebarAction(y int) rect {
	height := 1
	if m.narrow() {
		height = 2
	}
	return rect{m.sidebarX(), y, m.sidebarRight() - m.sidebarX(), height}
}

func (m model) newChatAction() rect {
	r := m.sidebarAction(m.paneBottom())
	// The full wordmark, Search and two chat rows still fit at 17 lines.
	if m.narrow() && m.height >= 17 {
		r.y--
		r.height++
	}
	return r
}

func (m model) sidebarLayout() sidebarLayout {
	visible := m.visibleChats()
	all := make([]sidebarRow, 0, len(visible))
	top, bottom := m.sidebarListY(), m.newChatAction().y
	available := bottom - top
	s := m.layout().Sidebar
	height, headerRows := max(s.RowHeight, len(s.Row)), 2
	if height > available {
		height = 1
	}
	if m.narrow() {
		// Shrink the headings before the chat rows. When only one row
		// fits, a heading on its own would leave no chat to tap.
		switch {
		case available <= mobileRowHeight:
			headerRows = 0
		case available < 2*mobileRowHeight:
			headerRows = 1
		default:
			headerRows = mobileRowHeight
		}
	}
	if !s.Sections {
		headerRows = 0
	}
	contentHeight := max(1, min(len(s.Row), height))
	y := top
	wasPinned := false
	selectedY := 0
	for position, index := range visible {
		header := ""
		pinned := m.chats[index].pinned()
		if headerRows > 0 && m.searchQuery == "" && pinned != wasPinned {
			if pinned {
				header = "PINNED"
			} else {
				header = "RECENT"
			}
			if position > 0 && height == contentHeight {
				y++
			}
			y += headerRows
		}
		all = append(all, sidebarRow{
			rect:      rect{m.sidebarX(), y, m.sidebarRight() - m.sidebarX(), height},
			chatIndex: index, titleY: y + (height-contentHeight)/2,
			header: header, headerY: y - 1 - headerRows/2,
		})
		if index == m.selected {
			selectedY = y
		}
		wasPinned = pinned
		y += height
	}
	list := sidebarLayout{rows: all, top: top, bottom: bottom, maximum: max(0, y-bottom)}
	if m.narrow() {
		list.offset = min(m.sidebarScroll.offset, list.maximum)
		if !m.sidebarScroll.manual {
			// Only move as far as necessary to reveal the full highlight.
			list.offset = max(0, selectedY+height-bottom, min(list.offset, selectedY-top))
		}
		return list
	}
	// On desktop leave a gap above New chat and align the first chat or
	// heading with the top of the list.
	if available > height {
		list.bottom--
	}
	list.offset = max(0, selectedY+height-list.bottom)
	for _, row := range all {
		if row.y-list.offset < top {
			continue
		}
		first := row.y
		if row.header != "" && row.headerY-list.offset >= top {
			first = row.headerY
		}
		list.offset = first - top
		break
	}
	return list
}

func (m model) sidebarRows() []sidebarRow {
	var list sidebarLayout
	var rows []sidebarRow
	if cached := m.sidebarScroll.layout; cached != nil {
		list = *cached
		list.offset = m.sidebarScroll.offset
		// Clipping must leave the cached row positions intact for the next swipe.
		rows = make([]sidebarRow, 0, max(0, min(len(list.rows), list.bottom-list.top)))
	} else {
		list = m.sidebarLayout()
		rows = list.rows[:0]
	}
	content := max(1, len(m.layout().Sidebar.Row))
	first := sort.Search(len(list.rows), func(i int) bool {
		r := list.rows[i]
		return min(r.titleY+content, r.y+r.height) > list.top+list.offset
	})
	for _, row := range list.rows[first:] {
		row.y -= list.offset
		row.titleY -= list.offset
		row.headerY -= list.offset
		if row.headerY >= list.bottom || !m.narrow() && row.y >= list.bottom {
			break
		}
		if row.headerY < list.top {
			row.header = ""
		}
		// Only visible rows can be tapped. Clip their padding to the
		// viewport so it never paints over or intercepts either action.
		if row.titleY >= list.bottom {
			if row.header == "" {
				continue
			}
			row.height = 0 // The heading is visible before its first chat.
		} else {
			end := min(row.y+row.height, list.bottom)
			row.y = max(row.y, list.top)
			row.height = end - row.y
		}
		rows = append(rows, row)
	}
	return rows
}

// Start at one line per event. Speed up after two short gaps in the
// same direction. Leave momentum to the terminal so taps stop immediately.
func (m *model) scrollSidebar(direction int, now time.Time) {
	const flickGap = 40 * time.Millisecond
	s := &m.sidebarScroll
	quick := direction == s.direction && now.Sub(s.lastWheel) <= flickGap
	lines := direction
	if quick && s.quick {
		lines *= 2
	}
	s.direction, s.quick, s.lastWheel = direction, quick, now

	if s.layout == nil {
		list := m.sidebarLayout()
		s.layout = &list
		s.offset = list.offset
	}
	offset := max(0, min(s.layout.maximum, s.offset+lines))
	if offset != s.offset {
		s.offset, s.manual = offset, true
	}
}

func (m *model) chat() *chat { return &m.chats[m.selected] }

func (m *model) resizeSidebar(width int) {
	// Narrow terminals use the full screen; preserve the saved sidebar width.
	if !m.narrow() {
		width = m.clampSidebar(width)
		if m.layout().Sidebar.Width != 0 {
			m.customWidth = width
		} else {
			m.sidebarWidth = width
		}
	}
	if m.form.previous != nil {
		m.fitModels()
	}
}

func (m *model) handleMouseClick(mouse tea.Mouse) tea.Cmd {
	if m.form.creating || (m.form.dir != nil && m.form.dir.saving) || mouse.Button != tea.MouseLeft {
		return nil
	}
	if mouse.Y == m.height-1 && m.showUIBanner() {
		keep, revert := m.uiBanner(nil)
		if keep.contains(mouse.X, mouse.Y) || revert.contains(mouse.X, mouse.Y) {
			m.finishPreview(keep.contains(mouse.X, mouse.Y))
		}
		return nil
	}
	// The text fields opt back in only when tapped directly.
	m.form.browsing = m.narrow() && m.form.open
	if m.handleDialogClick(mouse) {
		return nil
	}
	if m.showConversation() && mouse.Y < m.mobileHeaderHeight() {
		m.review, m.completion = nil, nil
		m.focus = focusSidebar
		return nil
	}
	if d := m.activeQuestion(); d != nil && m.inConversation(mouse.X) {
		m.clickQuestion(d, mouse.X, mouse.Y)
		return nil
	}
	if m.showConversation() && m.inConversation(mouse.X) && m.chat().Question != nil && m.chat().Approval == nil &&
		(mouse.Y == m.statusY() && (m.focus == focusComposer || m.focus == focusChat) ||
			mouse.Y == m.composerScreenY()-1-m.attachmentHeight() && mouse.Y >= m.transcriptTop()) {
		m.openQuestion()
		return nil
	}
	if m.review != nil {
		if m.inConversation(mouse.X) {
			return nil
		}
		m.review = nil
	}
	if m.completion != nil {
		l := m.completionLayout()
		if l.contains(mouse.X, mouse.Y) {
			m.insertCompletion(l.first + mouse.Y - l.y)
			return nil
		}
		m.completion = nil
	}
	if mouse.Y == m.statusY() && m.statusBar(nil).contains(mouse.X, mouse.Y) {
		m.openUpdates()
		return nil
	}
	if m.form.open && m.inConversation(mouse.X) {
		m.clickWelcome(mouse.X, mouse.Y)
		return nil
	}
	if mouse.Y == m.statusY() {
		if !m.form.open && len(m.unreadChats()) > 0 && mouse.X < m.width/2 {
			m.showNotifications = true
			m.notificationIndex = 0
		}
		return nil
	}
	if m.showConversation() && m.inConversation(mouse.X) {
		m.handleConversationClick(mouse)
		return nil
	}
	return m.handleSidebarClick(mouse)
}

func (m *model) handleSidebarClick(mouse tea.Mouse) tea.Cmd {
	header := m.sidebarHeader()
	if header.exit.contains(mouse.X, mouse.Y) {
		return tea.Quit
	}
	if header.search.contains(mouse.X, mouse.Y) && mouse.Y < m.sidebarListY() {
		m.form, m.notice = sessionForm{}, ""
		m.focus = focusSidebar
		m.openSearch()
		return nil
	}
	for _, row := range m.sidebarRows() {
		if row.contains(mouse.X, mouse.Y) {
			m.form, m.notice = sessionForm{}, ""
			m.selected = row.chatIndex
			m.searchQuery = ""
			m.openSelectedChat()
			if !m.narrow() {
				m.focus = focusSidebar
			}
			return nil
		}
	}
	if m.form.open {
		return nil
	}
	m.focus = focusSidebar
	if m.newChatAction().contains(mouse.X, mouse.Y) {
		m.openForm()
	}
	return nil
}

func (m *model) handleConversationClick(mouse tea.Mouse) {
	if m.focus == focusSearch {
		m.closeSearch()
	}
	// Any click in the conversation focuses the input. Keep the reading
	// position unless the input is scrolled out of view.
	layout := m.composerLayout()
	m.focus = focusComposer
	for _, card := range m.attachmentCards() {
		if card.contains(mouse.X, mouse.Y) {
			a := card.item
			if mouse.Y == card.y && mouse.X >= card.x+card.width-4 && mouse.X < card.x+card.width-1 {
				m.chat().replace(a.Start, a.End(), "")
				m.notice = ""
			} else {
				m.chat().Cursor = a.End()
			}
			m.chat().Scroll = session.Latest
			return
		}
	}
	if offset := layout.offset(mouse.X, mouse.Y); offset >= 0 {
		row := layout.rows[mouse.Y-layout.y]
		m.chat().Cursor = m.chat().snap(min(row.last, offset), true)
	} else if layout.cursorY < m.transcriptTop() || layout.cursorY > m.paneBottom() {
		m.chat().Scroll = session.Latest
	}
}

// handleDialogClick handles a click while a dialog is open and reports whether one was.
func (m *model) handleDialogClick(mouse tea.Mouse) bool {
	switch {
	case m.updateDialog != nil:
		m.clickUpdate(mouse.X, mouse.Y)
	case m.form.picking && m.form.field != projectField:
		m.clickPicker(mouse.X, mouse.Y)
	case m.showHelp:
		r, _ := m.helpRect()
		if !r.contains(mouse.X, mouse.Y) {
			m.showHelp = false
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
	default:
		return false
	}
	return true
}

func (m *model) handleMouseWheel(mouse tea.Mouse) {
	if m.form.creating || m.showNotifications || m.showQuit || m.showDelete {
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
	if m.updateDialog != nil {
		m.moveUpdate(direction)
		return
	}
	if m.review != nil {
		m.scrollReview(direction * 2)
		return
	}
	if m.showHelp {
		m.helpScroll = max(0, min(m.helpMaxScroll(), m.helpScroll+direction))
		return
	}
	if d := m.form.dir; d != nil {
		d.move(direction)
		return
	}
	if m.form.picking {
		m.moveChoice(direction)
		return
	}
	if m.form.open && m.inConversation(mouse.X) {
		m.moveForm(direction, false)
		return
	}
	if d := m.activeQuestion(); d != nil && m.inConversation(mouse.X) {
		l := m.questionLayout(d)
		if mouse.Y >= l.top && mouse.Y < l.send.y+l.send.height {
			l.scroll(d, direction*2)
		} else {
			m.scrollBy(direction * 2)
		}
		return
	}
	if m.completion != nil && m.completionLayout().contains(mouse.X, mouse.Y) {
		m.completion.move(direction)
		return
	}
	if m.showConversation() && m.inConversation(mouse.X) {
		m.scrollBy(direction * 2)
		if m.focus == focusComposer {
			m.focus = focusChat
		}
		return
	}
	if m.narrow() {
		m.scrollSidebar(direction, time.Now())
		return
	}
	m.moveSelection(direction)
}

func (c *chat) insert(text string) {
	c.replace(c.Cursor, c.Cursor, text)
}

func (c *chat) deleteBeforeCursor() {
	if c.Cursor == 0 {
		return
	}
	c.replace(previousRune(c.Draft, c.Cursor), c.Cursor, "")
}

// deleteWordBeforeCursor deletes back to the start of the previous word,
// including any spaces between that word and the cursor.
func (c *chat) deleteWordBeforeCursor() {
	c.replace(previousWord(c.Draft, c.Cursor), c.Cursor, "")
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
	if c.Cursor == len(c.Draft) {
		return
	}
	c.replace(c.Cursor, nextRune(c.Draft, c.Cursor), "")
}

func (c *chat) moveCursor(direction int) {
	if direction < 0 {
		c.Cursor = c.snap(previousRune(c.Draft, c.Cursor), false)
	} else {
		c.Cursor = c.snap(nextRune(c.Draft, c.Cursor), true)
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
