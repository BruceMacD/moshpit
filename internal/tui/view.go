package tui

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/alecthomas/chroma/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/mattn/go-runewidth"
	"pit/internal/session"
)

// Use neighboring steps of the 256-color gray ramp so the gap stays darker
// than either pane even when the terminal has a light default background.
const (
	windowBG    lipgloss.ANSIColor = 232
	paneBG      lipgloss.ANSIColor = 233
	sidebarBG   lipgloss.ANSIColor = 234
	inputBG     lipgloss.ANSIColor = 235
	selectionBG lipgloss.ANSIColor = 236
)

type styles struct {
	text     lipgloss.Style
	muted    lipgloss.Style
	accent   lipgloss.Style
	title    lipgloss.Style
	selected lipgloss.Style
	subtle   lipgloss.Style
	notice   lipgloss.Style
	// input and inputMuted draw the focused composer on a lighter background.
	input      lipgloss.Style
	inputMuted lipgloss.Style
	agents     [session.AgentCount]lipgloss.Style
	mosh       [moshColors]lipgloss.Style
}

func newStyles(bg lipgloss.ANSIColor) styles {
	base := lipgloss.NewStyle().Background(bg)
	muted := lipgloss.Color("245")
	if bg == selectionBG {
		muted = lipgloss.Color("247")
	}
	return styles{
		text:       base.Foreground(lipgloss.Color("252")),
		muted:      base.Foreground(muted),
		accent:     base.Foreground(lipgloss.Color("114")),
		title:      base.Foreground(lipgloss.Color("255")).Bold(true),
		selected:   base.Foreground(lipgloss.Color("255")).Reverse(true),
		subtle:     base.Foreground(lipgloss.Color("244")),
		notice:     base.Foreground(lipgloss.Color("223")),
		input:      base.Foreground(lipgloss.Color("255")).Background(inputBG),
		inputMuted: base.Foreground(lipgloss.Color("246")).Background(inputBG),
		agents: [session.AgentCount]lipgloss.Style{
			base.Foreground(lipgloss.Color("215")),
			base.Foreground(lipgloss.Color("116")),
			base.Foreground(lipgloss.Color("111")),
		},
		mosh: [moshColors]lipgloss.Style{
			crowd: base.Foreground(lipgloss.Color("#916CD2")),
			pit:   base.Foreground(lipgloss.Color("#C6A0FF")),
			lime:  base.Foreground(lipgloss.Color("#B3FF45")),
			ember: base.Foreground(lipgloss.Color("#FF7043")),
		},
	}
}

func (s styles) role(name string, agentIndex int) lipgloss.Style {
	switch name {
	case "muted":
		return s.muted
	case "accent", "success":
		return s.accent
	case "title":
		return s.title
	case "selected", "focus":
		return s.selected
	case "subtle":
		return s.subtle
	case "notice":
		return s.notice
	case "input":
		return s.input
	case "inputMuted":
		return s.inputMuted
	case "code":
		return s.text.Background(windowBG)
	case "codeHeader":
		return s.muted.Background(windowBG)
	case "copyButton":
		return s.title.Background(selectionBG)
	case "copyDone":
		return s.title.Foreground(windowBG).Background(lipgloss.Color("114"))
	case "copyFailed":
		return s.title.Foreground(windowBG).Background(lipgloss.Color("216"))
	case "agent":
		return s.agents[agentIndex]
	case "mosh":
		return s.mosh[agentIndex]
	default:
		return s.text
	}
}

type cell struct {
	text  string
	style int // index into canvasStyles
}

// A styleSpan overrides the line's base style in columns [start, end).
type styleSpan struct {
	start, end, style int
}

// ansiStyle is a style pre-rendered as the escape sequences around its text,
// so the canvas can write runs of cells without calling lipgloss per cell.
type ansiStyle struct{ prefix, suffix string }

var (
	canvasStylesMu sync.Mutex
	canvasStyles   []ansiStyle
	canvasStyleIDs = map[styleKey]int{}
)

type styleKey struct {
	role     string
	agent    int
	token    chroma.TokenType
	bg       lipgloss.ANSIColor
	markdown markdownStyle
}

func (key styleKey) id() int {
	if key.role != "agent" && key.role != "mosh" {
		key.agent = 0
	}
	if key.bg == 0 {
		key.bg = paneBG
	}
	canvasStylesMu.Lock()
	defer canvasStylesMu.Unlock()
	if id, ok := canvasStyleIDs[key]; ok {
		return id
	}
	style := newStyles(key.bg).role(key.role, key.agent)
	if key.markdown != 0 {
		style = key.markdown.apply(style)
	}
	if key.token != 0 {
		style = syntaxStyle(style, key.token)
	}
	rendered := style.Render("X")
	marker := strings.Index(rendered, "X")
	canvasStyles = append(canvasStyles, ansiStyle{rendered[:marker], rendered[marker+1:]})
	canvasStyleIDs[key] = len(canvasStyles) - 1
	return len(canvasStyles) - 1
}

type canvas struct {
	rows     [][]cell
	width    int
	bg       lipgloss.ANSIColor
	inputX   int
	inputY   int
	hasInput bool
}

func newCanvas(width, height int) *canvas {
	width, height = max(0, width), max(0, height)
	blank := cell{text: " ", style: styleKey{role: "text"}.id()}
	rows := make([][]cell, height)
	for i := range rows {
		rows[i] = make([]cell, width)
		for x := range width {
			rows[i][x] = blank
		}
	}
	return &canvas{rows: rows, width: width, inputX: -1, inputY: -1}
}

// on shares the cells but scopes the background to this drawing pass.
func (c canvas) on(bg lipgloss.ANSIColor) *canvas {
	c.bg = bg
	return &c
}

func (c *canvas) styleID(role string, agentIndex int) int {
	return styleKey{role: role, agent: agentIndex, bg: c.bg}.id()
}

func (c *canvas) put(y, x int, text, role string, width int, agentIndex int, spans ...styleSpan) {
	if y < 0 || y >= len(c.rows) || x >= c.width {
		return
	}
	left := max(0, x)
	if left >= c.width {
		return
	}
	available := c.width - left
	if width >= 0 {
		available = min(available, width)
	}
	if available <= 0 {
		return
	}
	style := c.styleID(role, agentIndex)
	column := 0
	for len(text) > 0 && column < available {
		cluster, charWidth := ansi.FirstGraphemeCluster(text, ansi.GraphemeWidth)
		text = text[len(cluster):]
		if charWidth == 0 {
			continue
		}
		if column+charWidth > available {
			break
		}
		index := left + column
		c.rows[y][index] = cell{text: cluster, style: style}
		for offset := 1; offset < charWidth; offset++ {
			c.rows[y][index+offset] = cell{style: style}
		}
		column += charWidth
	}
	for ; column < available; column++ {
		c.rows[y][left+column] = cell{text: " ", style: style}
	}
	for _, span := range spans {
		for col := span.start; col < min(span.end, available); col++ {
			c.rows[y][left+col].style = span.style
		}
	}
}

func (c *canvas) String() string {
	canvasStylesMu.Lock()
	styles := canvasStyles
	canvasStylesMu.Unlock()
	var out strings.Builder
	out.Grow(len(c.rows) * (c.width + 128))
	for y, row := range c.rows {
		if y > 0 {
			out.WriteByte('\n')
		}
		current := -1
		for _, cell := range row {
			if cell.style != current {
				if current >= 0 {
					out.WriteString(styles[current].suffix)
				}
				out.WriteString(styles[cell.style].prefix)
				current = cell.style
			}
			out.WriteString(cell.text)
		}
		if current >= 0 {
			out.WriteString(styles[current].suffix)
		}
	}
	return out.String()
}

// narrowWidth is the terminal width below which the sidebar and the
// conversation share the screen one at a time, as on a phone.
const narrowWidth = 70

func (m model) narrow() bool { return m.width < narrowWidth }

func (m model) showSidebar() bool {
	if m.form.open {
		return !m.narrow() && len(m.chats) > 0
	}
	return !m.narrow() || m.focus == focusSidebar || m.focus == focusSearch
}

func (m model) showConversation() bool {
	return !m.form.open && (!m.narrow() || !m.showSidebar())
}

func (m model) sidebarPaneWidth() int {
	if m.narrow() {
		return m.width
	}
	return m.sidebarWidth
}

func (m model) conversationX() int {
	if m.narrow() || len(m.chats) == 0 {
		return 0
	}
	return m.sidebarWidth
}

func (m model) dialogOpen() bool {
	return m.form.open || m.showHelp || m.showFavorites || m.showNotifications || m.showQuit || m.showDelete
}

func (m model) View() tea.View {
	if m.width == 0 || m.height == 0 {
		return tea.View{AltScreen: true, MouseMode: tea.MouseModeCellMotion}
	}
	c := newCanvas(m.width, m.height)
	if m.showSidebar() {
		m.sidebar(c.on(sidebarBG))
	}
	if m.form.open {
		m.welcomeView(c)
	} else if m.showConversation() {
		m.transcript(c)
		m.composer(c)
	}
	if !m.form.open || m.showSidebar() || m.notice != "" {
		m.statusBar(c.on(windowBG))
	}
	if m.form.dir != nil {
		m.pathView(c)
	} else if m.form.picking {
		m.pickerView(c)
	}
	if m.showHelp {
		m.helpView(c)
	}
	if m.showFavorites {
		m.favoritesView(c)
	}
	if m.showNotifications {
		m.notificationsView(c)
	}
	if m.showQuit {
		m.quitView(c)
	}
	if m.showDelete {
		m.deleteView(c)
	}
	view := tea.NewView(c.String())
	view.AltScreen = true
	view.MouseMode = tea.MouseModeCellMotion
	view.WindowTitle = "Pit"
	dialogOpen := m.dialogOpen()
	if m.focus == focusSearch && !dialogOpen {
		view.Cursor = tea.NewCursor(min(m.sidebarPaneWidth()-3, 4+runewidth.StringWidth(m.searchQuery)), 3)
	} else if c.hasInput && (m.form.dir != nil || (m.focus == focusComposer && !dialogOpen)) {
		view.Cursor = tea.NewCursor(c.inputX, c.inputY)
	}
	return view
}

// sidebarRight is the first column the sidebar's content must not reach.
func (m model) sidebarRight() int {
	if m.narrow() {
		return m.width
	}
	return m.sidebarWidth - 1
}

func (m model) sidebar(c *canvas) {
	right := m.sidebarRight()
	for y := 0; y < m.statusY(); y++ {
		c.put(y, 0, "", "text", right, 0)
	}
	c.put(panePadding, 2, "◇ pit", "title", right-3, 0)
	if running := m.runningCount(); running > 0 {
		label := fmt.Sprintf("%s %d running", spinnerFrames[m.spinner], running)
		if 15+runewidth.StringWidth(label) > right-1 {
			label = fmt.Sprintf("%s %d", spinnerFrames[m.spinner], running)
		}
		x := max(15, right-1-runewidth.StringWidth(label))
		c.put(panePadding, x, label, "agent", right-1-x, 1)
	}
	search := m.searchQuery
	role := "muted"
	if search == "" {
		search = "Search chats"
	}
	if m.focus == focusSearch {
		role = "text"
	}
	c.put(3, 2, "/ "+fit(search, right-6, true), role, right-3, 0)
	rows := m.sidebarRows()
	if len(rows) == 0 && m.searchQuery != "" {
		c.put(6, 2, "No matching chats", "muted", right-3, 0)
	}
	for _, row := range rows {
		chat := m.chats[row.chatIndex]
		if row.header != "" {
			c.put(row.y-2, 2, row.header, "muted", right-3, 0)
		}
		item := c
		titleRole := "text"
		if row.chatIndex == m.selected && !m.form.open {
			item = c.on(selectionBG)
			titleRole = "title"
			if m.lowColor {
				titleRole = "selected"
			}
			item.put(row.y+1, 1, "", "muted", right-2, 0)
		}
		pin := " "
		if chat.Pinned {
			pin = "⌖"
		}
		mark := session.Agents[chat.Agent].Mark
		markWidth := runewidth.StringWidth(mark)
		titleWidth := right - 4 - markWidth
		if chat.Unread {
			titleWidth = right - 7 - markWidth
		}
		item.put(row.y, 1, " "+mark+pin+fit(chat.Title, titleWidth, true), titleRole, right-2, 0)
		item.put(row.y, 2, mark, "agent", markWidth, chat.Agent)
		item.put(row.y, 2+markWidth, pin, "muted", 1, 0)
		statusRole := "muted"
		status := chat.Status
		if chat.Approval != nil {
			statusRole = "notice"
			status = "approval"
		} else if chat.Status == "working" {
			statusRole = "agent"
			status = spinnerFrames[m.spinner] + " running"
		}
		item.put(row.y+1, 4, session.Agents[chat.Agent].Name, "muted", min(9, right-4), chat.Agent)
		item.put(row.y+1, 13, "· "+status, statusRole, right-14, chat.Agent)
		if chat.Unread {
			item.put(row.y, right-3, "●", "accent", 1, 0)
		}
	}
	if m.form.open {
		m.highlightAction(c, m.paneBottom(), " + New chat", right-2)
	} else {
		shortcut := "/new"
		if m.focus == focusSidebar {
			shortcut = "n"
		}
		shortcutWidth := runewidth.StringWidth(shortcut)
		c.put(m.paneBottom(), 2, "+ New chat", "accent", right-5-shortcutWidth, 0)
		c.put(m.paneBottom(), right-1-shortcutWidth, shortcut, "muted", shortcutWidth, 0)
	}
	if m.narrow() {
		return
	}
	// The empty column is still the resize handle.
	gap := c.on(windowBG)
	handle, role := "", "muted"
	if m.draggingSidebar {
		handle, role = "│", "accent"
	} else if m.lowColor {
		handle = "│"
	}
	for y := 0; y < m.statusY(); y++ {
		gap.put(y, right, handle, role, 1, 0)
	}
}

type transcriptLine struct {
	text  string
	role  string
	spans []styleSpan
	code  *copyButton // Only set on the block header.
}

// lineCache keeps the last transcript layout. Layout helpers run several
// times per keypress and frame, and rewrapping a long chat each time is slow.
type lineCache struct {
	key       lineCacheKey
	messages  []session.Message
	lines     []transcriptLine
	blocks    map[codeBlock][]transcriptLine
	lastStart int
}

type lineCacheKey struct {
	approval               *session.Approval
	selected, agent, inner int
	expanded               bool
}

// transcriptLines lays out the selected chat's messages for the conversation width.
func (m model) transcriptLines() []transcriptLine {
	chat := m.chats[m.selected]
	_, inner := m.conversationLayout()
	key := lineCacheKey{approval: chat.Approval, selected: m.selected, agent: chat.Agent, inner: inner, expanded: m.expanded}
	cache := m.lines
	if cache == nil {
		cache = &lineCache{}
	}
	var lines []transcriptLine
	start := 0
	if cache.key == key {
		if slices.Equal(cache.messages, chat.Messages) {
			return cache.lines
		}
		// A stream appends blocks or extends the last one. Reuse the
		// completed prefix, including all wrapped and highlighted lines.
		n := len(cache.messages)
		if n > 0 && len(chat.Messages) >= n && slices.Equal(cache.messages[:n-1], chat.Messages[:n-1]) {
			start = n - 1
			lines = cache.lines[:cache.lastStart]
		}
	}
	// Keep only blocks still in the transcript as a streamed reply grows.
	blocks := make(map[codeBlock][]transcriptLine)
	add := func(role string, rows ...string) {
		for _, row := range rows {
			lines = append(lines, transcriptLine{text: row, role: role})
		}
	}
	if len(chat.Messages) == 0 {
		hint := "Write a prompt below to start " + session.Agents[chat.Agent].Name + " in " + chat.Project + "."
		add("text", "")
		add("muted", wrap(hint, inner)...)
		add("text", "")
	}
	for i, message := range chat.Messages[start:] {
		cache.lastStart = len(lines)
		switch message.Role {
		case "user":
			// User messages sit on the same lighter background as the focused input.
			// Pad them like the input box: a shaded row above and below, two columns in.
			add("input", "")
			lines = append(lines, m.messageLines(start+i, message.Text, "input", inner, blocks)...)
			add("input", "")
		case "thinking":
			if inner >= 48 {
				add("subtle", hanging("Thinking  ·  ", "     ", message.Text, inner)...)
			} else {
				add("subtle", "Thinking")
				add("subtle", hanging("     ", "     ", message.Text, inner)...)
			}
		case "tool":
			if m.expanded {
				add("muted", hanging("› ", "  ", message.Text, inner)...)
			} else {
				summary := strings.Join(strings.Fields(message.Text), " ")
				if tool, path, ok := strings.Cut(summary, " "); ok && filepath.IsAbs(path) && runewidth.StringWidth(summary)+2 > inner {
					summary = tool + " …/" + filepath.Base(path)
				}
				add("muted", fit("› "+summary, inner, true))
			}
		case "result":
			if !m.expanded && !strings.HasPrefix(message.Text, "Failed:") {
				continue
			}
			add("subtle", hanging("  ", "  ", message.Text, inner)...)
		case "notice":
			add("notice", wrap(message.Text, inner)...)
		default:
			lines = append(lines, m.messageLines(start+i, message.Text, "text", inner, blocks)...)
		}
		add("text", "")
	}
	if chat.Approval != nil {
		add("notice", "Allow this action?")
		add("text", wrap(chat.Approval.Text, inner)...)
		add("text", "")
	}
	cache.key, cache.lines, cache.blocks = key, lines, blocks
	cache.messages = append(cache.messages[:start], chat.Messages[start:]...)
	return lines
}

func (m model) highlightAction(c *canvas, y int, label string, width int) {
	role := "accent"
	if m.lowColor {
		role = "selected"
	}
	c.on(selectionBG).put(y, 1, label, role, width, 0)
}

// The entire shaded header is a back target, including the padding.
func (m model) mobileHeaderHeight() int {
	if !m.narrow() || len(m.chats) == 0 || m.showSidebar() {
		return 0
	}
	if m.form.open {
		// Keep eight rows of controls and one row for notices.
		return max(1, min(transcriptTop, m.height-9))
	}
	return transcriptTop
}

// mobileHeader returns the space beside the button for session details.
func (m model) mobileHeader(c *canvas, title string) rect {
	height := m.mobileHeaderHeight()
	c = c.on(sidebarBG)
	for y := range height {
		c.put(y, 0, "", "text", m.width, 0)
	}
	back := " ← Chats "
	if m.form.open && (m.focus == focusComposer || m.focus == focusChat) {
		back = " ← Back "
	}
	y := min(panePadding, max(0, height-2))
	width := ansi.StringWidth(back)
	m.highlightAction(c, y, back, width)
	side := rect{x: width + 2, y: y, width: max(0, m.width-width-4), height: 1}
	if height == 1 {
		c.put(y, side.x, fit(title, side.width, true), "title", side.width, 0)
	} else {
		c.put(y+1, 2, fit(title, m.width-4, true), "title", max(0, m.width-4), 0)
	}
	return side
}

func (m model) transcriptHeader(c *canvas, x, width int) {
	chat := m.chats[m.selected]
	agent := session.Agents[chat.Agent]
	modelName := chat.Model
	if m.isFavorite(chat.Agent, chat.Model) {
		modelName += "  ★"
	}
	modelLabel := agent.Name + "  /  " + modelName
	markWidth := ansi.StringWidth(agent.Mark) + 1
	y := 2
	if m.narrow() {
		side := m.mobileHeader(c, chat.Title)
		c = c.on(sidebarBG)
		if markWidth+ansi.StringWidth(modelLabel) > side.width {
			modelLabel = modelName
		}
		width = min(side.width, markWidth+ansi.StringWidth(modelLabel))
		x, y = side.x+side.width-width, side.y
	} else {
		c.put(panePadding, x, fit(chat.Title, width, true), "title", width, 0)
	}
	if width > markWidth {
		c.put(y, x, agent.Mark, "agent", markWidth, chat.Agent)
		c.put(y, x+markWidth, fit(modelLabel, width-markWidth, true), "muted", width-markWidth, 0)
	}
}

func (m model) transcript(c *canvas) {
	x := m.conversationX()
	margin, inner := m.conversationLayout()
	m.transcriptHeader(c, x+margin, inner)
	lines := m.transcriptLines()
	scroll := m.scrollOffset()
	for i := scroll; i < len(lines); i++ {
		y := transcriptTop + i - scroll
		if y > m.paneBottom() {
			break
		}
		line := lines[i]
		c.put(y, x+margin, line.text, line.role, inner, 0, line.spans...)
		if line.code != nil && line.code.width > 0 {
			m.drawCopy(c, y, x+margin, line.code)
		}
	}
}

// transcriptTop is the first screen row of the scrolling conversation body.
const transcriptTop = 4

// Both panes have the same inset from the top edge and the footer.
const panePadding = 1

func (m model) statusY() int    { return m.height - 1 }
func (m model) paneBottom() int { return m.statusY() - 1 - panePadding }

func (m model) composer(c *canvas) {
	chat := m.chats[m.selected]
	x := m.conversationX()
	margin, inner := m.conversationLayout()
	y := m.composerScreenY()
	if y < transcriptTop || y > m.paneBottom() {
		return
	}
	status := "●"
	if chat.Approval != nil {
		status = "?"
	} else if chat.Status == "working" {
		status = spinnerFrames[m.spinner]
	} else if chat.Status == "error" {
		status = "×"
	}
	modelLabel := session.Agents[chat.Agent].Mark + " " + session.Agents[chat.Agent].Name + " · " + chat.Model
	if m.isFavorite(chat.Agent, chat.Model) {
		modelLabel = "★ " + modelLabel
	}
	workspace := chat.Project
	if chat.Worktree != "Current directory" {
		workspace = chat.Worktree
		if filepath.IsAbs(workspace) {
			workspace = filepath.Base(workspace)
		}
	}
	left := fit(status+" "+modelLabel, max(1, inner-4), true)
	right := fit(workspace, inner-runewidth.StringWidth(left)-6, true)
	c.put(y, x+margin, left, "muted", inner, 0)
	c.put(y, x+margin, status, "agent", 1, chat.Agent)
	rightWidth := runewidth.StringWidth(right)
	c.put(y, x+margin+inner-rightWidth, right, "muted", rightWidth, 0)
	inputY := m.composerInputY()
	if inputY > m.paneBottom() {
		return
	}
	placeholder := chat.Draft
	role := "text"
	if placeholder == "" {
		placeholder = "Message…   /new chat   /fav pairing"
		if chat.Approval != nil {
			placeholder = "Waiting for approval…"
		}
		if chat.Approval == nil && chat.Status == "working" {
			placeholder = "Message…"
		}
		role = "muted"
	}
	available := max(1, inner-2*composerInset)
	start := byteOffsetForCell(chat.Draft, max(0, runewidth.StringWidth(chat.Draft[:chat.Cursor])-available+1))
	visible := placeholder
	if chat.Draft != "" {
		visible = chat.Draft[start:]
	}
	inputX := m.composerInputX()
	if m.focus == focusComposer {
		// Shade the input box, with a padding row above and below the text,
		// so the focused session's composer stands out.
		role = map[string]string{"text": "input", "muted": "inputMuted"}[role]
		for row := inputY - composerPadding; row <= min(inputY+composerPadding, m.paneBottom()); row++ {
			c.put(row, x+margin, "", role, inner, 0)
		}
	}
	c.put(inputY, inputX, fit(visible, available, chat.Draft == ""), role, available, 0)
	c.inputX = inputX + runewidth.StringWidth(chat.Draft[start:chat.Cursor])
	c.inputY = inputY
	c.hasInput = true
}

const composerInset = 2

func (m model) composerInputX() int {
	margin, _ := m.conversationLayout()
	return m.conversationX() + margin + composerInset
}

// composerY is the composer's row in transcript coordinates, before scrolling.
func (m model) composerY() int { return transcriptTop + len(m.transcriptLines()) }

func (m model) composerScreenY() int { return m.composerY() - m.scrollOffset() }

// composerPadding is the number of blank rows above and below the input text.
const composerPadding = 1

// composerHeight counts the composer's status line and its padded input box.
const composerHeight = 2 + 2*composerPadding

// composerInputY is the screen row of the input text.
func (m model) composerInputY() int { return m.composerScreenY() + 1 + composerPadding }

func (m model) maxScroll() int {
	viewport := m.paneBottom() - transcriptTop + 1
	return max(0, len(m.transcriptLines())+composerHeight-viewport)
}

func (m model) scrollOffset() int {
	return max(0, min(m.chats[m.selected].Scroll, m.maxScroll()))
}

func (m model) statusBar(c *canvas) {
	y, inset := m.statusY(), 2
	if m.width < 40 {
		inset = 1
	}
	width := max(0, m.width-2*inset)
	c.put(y, 0, "", "text", m.width, 0)
	if m.form.open {
		c.put(y, inset, fit(m.notice, width, true), "notice", width, 0)
		return
	}
	unread := len(m.unreadChats())
	updates := ""
	if unread > 0 {
		updates = fmt.Sprintf("   ● %d update", unread)
		if unread > 1 {
			updates += "s"
		}
	}
	title := "PIT  /  " + m.chats[m.selected].Title
	label := ""
	hint := "/ Search   p Pin   d Delete   u Updates   ? Help"
	switch m.focus {
	case focusChat:
		hint = "Enter Write   Tab Chats   ? Help"
	case focusComposer:
		hint = "Enter Send   Esc Done"
		if m.chat().Status == "working" {
			hint = "Esc Cancel   Tab Chats"
		}
	case focusSearch:
		hint = "Enter Open   Esc Cancel"
	}
	if m.narrow() {
		if unread > 0 {
			label = fmt.Sprintf("● %d", unread)
		}
		available := width - runewidth.StringWidth(label) - 1
		hints := []string{hint, "/ Search   d Delete   u Updates   ? Help", "/ Search   d Delete   ? Help", "d Delete   ? Help", "? Help"}
		switch m.focus {
		case focusChat:
			hints = []string{"Enter Write   Tab Chats   ? Help", "Enter Write   Tab Chats", "Tab Chats"}
		case focusComposer:
			hints = []string{hint, "↵ Send   Esc Done"}
		case focusSearch:
			hints = []string{"Enter Open   Esc Cancel", "↵ Open   Esc Cancel"}
		}
		hint = hints[len(hints)-1]
		for _, candidate := range hints {
			if runewidth.StringWidth(candidate) <= available {
				hint = candidate
				break
			}
		}
		if m.notice != "" {
			hint = m.notice
		}
		hint = fit(hint, max(0, available), true)
	} else if m.notice != "" {
		hint = m.notice
	}
	if f := m.copyFeedback; f != nil && f.chatID == m.chat().ID && f.notice != "" {
		hint = f.notice
	}
	if m.chat().Approval != nil && (m.focus == focusComposer || m.focus == focusChat) {
		hint = "Ctrl+Y Allow once   Ctrl+N Deny"
		if m.width < 37 {
			hint = "^Y Allow once  ^N Deny"
		}
	}
	hintWidth := min(width, runewidth.StringWidth(hint))
	labelWidth := max(0, width-hintWidth-1)
	if !m.narrow() {
		// Keep the update count and shorten the title when space runs out.
		label = fit(title, labelWidth-runewidth.StringWidth(updates), true) + updates
	}
	c.put(y, inset, fit(label, labelWidth, true), "title", labelWidth, 0)
	c.put(y, inset+width-hintWidth, fit(hint, hintWidth, true), "notice", hintWidth, 0)
}

type rect struct{ x, y, width, height int }

func (r rect) contains(x, y int) bool {
	return x >= r.x && x < r.x+r.width && y >= r.y && y < r.y+r.height
}

func (m model) centered(width, height int) rect {
	left := 0
	if m.form.open {
		left = m.conversationX()
	}
	available := m.width - left
	margin := 4
	if available < 40 {
		margin = 2
	}
	width, height = max(0, min(width, available-margin)), max(0, min(height, m.height-2))
	return rect{left + max(0, (available-width)/2), max(0, (m.height-height)/2), width, height}
}

func (m model) favoritesRect() rect {
	return m.centered(60, max(9, len(m.favorites)+6))
}

func (m model) favoritesView(c *canvas) {
	r := m.favoritesRect()
	if r.width < 8 || r.height < 4 {
		return
	}
	x, y, width, height := r.x, r.y, r.width, r.height
	m.dialogBackground(c, r)
	if len(m.favorites) == 0 {
		c.put(y+2, x+3, fit("No starred pairings.", width-6, true), "muted", width-6, 0)
		c.put(y+3, x+3, fit("Use /fav in a chat to add one.", width-6, true), "muted", width-6, 0)
	}
	for i, favorite := range m.favorites {
		if 2+i >= height-3 {
			break
		}
		role := "text"
		if i == m.favoriteIndex {
			role = "focus"
		}
		label := " " + session.Agents[favorite.Agent].Mark + "  " + session.Agents[favorite.Agent].Name + "  /  " + favorite.Model
		c.put(y+2+i, x+2, fit(label, width-4, true), role, width-4, 0)
	}
	hint := "Enter Apply   d Remove   Esc Close"
	if runewidth.StringWidth(hint) > width-6 {
		hint = "↵ Apply  d Remove  Esc"
	}
	c.put(y+height-2, x+3, fit(hint, width-6, true), "muted", width-6, 0)
	m.dialogFrame(c, r, " Starred pairings ")
}

func (m model) notificationsRect() rect {
	return m.centered(60, max(9, len(m.unreadChats())+6))
}

func (m model) notificationsView(c *canvas) {
	updates := m.unreadChats()
	r := m.notificationsRect()
	if r.width < 8 || r.height < 4 {
		return
	}
	x, y, width, height := r.x, r.y, r.width, r.height
	m.dialogBackground(c, r)
	if len(updates) == 0 {
		c.put(y+2, x+3, fit("No unread updates.", width-6, true), "muted", width-6, 0)
		c.put(y+3, x+3, fit("Finished agents will appear here.", width-6, true), "muted", width-6, 0)
	}
	for i, chatIndex := range updates {
		if 2+i >= height-3 {
			break
		}
		role := "text"
		if i == m.notificationIndex {
			role = "focus"
		}
		chat := m.chats[chatIndex]
		prefix := " ✓ Done  "
		if chat.Approval != nil {
			prefix = " ? Approval  "
		}
		if chat.Status == "error" {
			prefix = " × Failed  "
		}
		if chat.Status == "cancelled" {
			prefix = " Cancelled  "
		}
		label := prefix + session.Agents[chat.Agent].Name + "  /  " + chat.Title
		c.put(y+2+i, x+2, fit(label, width-4, true), role, width-4, 0)
	}
	hint := "Enter Open   j/k Navigate   Esc Close"
	if runewidth.StringWidth(hint) > width-6 {
		hint = "↵ Open  j/k Move  Esc"
	}
	c.put(y+height-2, x+3, fit(hint, width-6, true), "muted", width-6, 0)
	m.dialogFrame(c, r, " Agent updates ")
}

func (m model) deleteRect() rect { return m.centered(50, 7) }

func (m model) deleteView(c *canvas) {
	r := m.deleteRect()
	if r.width < 8 || r.height < 4 {
		return
	}
	m.dialogBackground(c, r)
	chat := m.chat()
	question := " Delete chat? "
	if chat.Status == "working" {
		question = " Stop run and delete chat? "
		if r.width < len(question)+4 {
			question = " Stop and delete? "
		}
	}
	inner := r.width - 6
	middle := r.y + r.height/2
	c.put(middle-1, r.x+3, fit(chat.Title, inner, true), "title", inner, chat.Agent)
	if r.height >= 6 {
		info := session.Agents[chat.Agent].Name + "  /  " + chat.Project
		c.put(middle, r.x+3, fit(info, inner, true), "muted", inner, chat.Agent)
		middle++
	}
	detail := "Removes the local transcript and draft."
	if len(detail) > inner {
		detail = "Remove chat and draft?"
	}
	c.put(middle, r.x+3, fit(detail, inner, true), "text", inner, 0)
	m.dialogFrame(c, r, question)
	m.dialogFooter(c, r, " y Delete   Esc Cancel ", " y Delete  Esc Back ", " y / Esc ")
}

func (m model) quitRect() rect { return m.centered(36, 7) }

func (m model) quitView(c *canvas) {
	r := m.quitRect()
	if r.width < 8 || r.height < 4 {
		return
	}
	m.dialogBackground(c, r)
	question := "Quit now?"
	c.put(r.y+r.height/2-1, r.x+max(2, (r.width-runewidth.StringWidth(question))/2), question, "title", r.width-4, 0)
	hint := "Enter Quit   Esc Cancel"
	if runewidth.StringWidth(hint) > r.width-4 {
		hint = "↵ Quit  Esc"
	}
	hint = fit(hint, r.width-4, true)
	c.put(r.y+r.height/2+1, r.x+max(2, (r.width-runewidth.StringWidth(hint))/2), hint, "muted", r.width-4, 0)
	m.dialogFrame(c, r, "")
}

func (m model) dialogBackground(c *canvas, r rect) {
	x, width := r.x, r.width
	if m.narrow() {
		// Clear whole rows so partial sidebar text does not show beside the dialog.
		x, width = 0, m.width
	}
	for row := 0; row < r.height; row++ {
		c.put(r.y+row, x, "", "text", width, 0)
	}
}

func (m model) dialogFrame(c *canvas, r rect, title string) {
	x, y, width, height := r.x, r.y, r.width, r.height
	c.put(y, x, "╭"+strings.Repeat("─", max(0, width-2))+"╮", "muted", width, 0)
	for row := 1; row < height-1; row++ {
		c.put(y+row, x, "│", "muted", 1, 0)
		c.put(y+row, x+width-1, "│", "muted", 1, 0)
	}
	c.put(y+height-1, x, "╰"+strings.Repeat("─", max(0, width-2))+"╯", "muted", width, 0)
	if title != "" {
		title = fit(title, max(0, width-4), true)
		titleWidth := runewidth.StringWidth(title)
		c.put(y, x+max(2, (width-titleWidth)/2), title, "title", titleWidth, 0)
	}
}

// dialogFooter draws the first hint that fits in the dialog's bottom border.
func (m model) dialogFooter(c *canvas, r rect, hints ...string) {
	hint := hints[len(hints)-1]
	for _, candidate := range hints {
		if runewidth.StringWidth(candidate) <= r.width-4 {
			hint = candidate
			break
		}
	}
	hint = fit(hint, max(0, r.width-4), true)
	hintWidth := runewidth.StringWidth(hint)
	c.put(r.y+r.height-1, r.x+max(2, (r.width-hintWidth)/2), hint, "muted", hintWidth, 0)
}

type helpEntry struct{ key, description string }

var helpEntries = []helpEntry{
	{"/new", "New session"}, {"/fav", "Star harness/model pairing"},
	{"f", "Open starred pairings"}, {"/", "Search chats and messages"},
	{"n (sidebar)", "New chat"}, {"n / u", "Open agent updates"},
	{"Tab (new chat)", "Next setting"}, {"← / →", "Change setting"},
	{"Enter (setting)", "Choose a project or model"}, {"Enter (Start)", "Start session"},
	{"Esc (new chat)", "Back to chats"},
	{"d (sidebar)", "Delete selected chat"}, {"p", "Pin or unpin selected chat"},
	{"Tab", "Switch chats and conversation"}, {"j / k / arrows", "Select a chat"},
	{"Enter", "Open the selected chat"}, {"[ / ]", "Resize the sidebar"},
	{"i / Enter", "Edit the composer"}, {"Enter", "Send the prompt"},
	{"Ctrl+Y / Ctrl+N", "Allow once or deny a tool request"}, {"Esc", "Cancel the active run"},
	{"e", "Expand tool activity"}, {"g", "Show the newest message"},
	{"Ctrl+K", "Copy the last code block at or above the viewport"},
	{"/quit-all", "Stop all agents, the server and every UI"},
	{"Esc", "Back to the session list or close a dialog"}, {"q / Esc (list)", "Quit"},
}

func (m model) helpLines(inner int) []transcriptLine {
	lines := []transcriptLine{{text: "Keyboard controls", role: "title"}, {role: "muted"}}
	columns := true
	for _, entry := range helpEntries {
		columns = columns && 17+runewidth.StringWidth(entry.description) <= inner
	}
	for _, entry := range helpEntries {
		if columns {
			lines = append(lines, transcriptLine{text: fmt.Sprintf("%-17s%s", entry.key, entry.description), role: "text"})
			continue
		}
		lines = append(lines, transcriptLine{text: entry.key, role: "text"})
		for _, row := range wrap(entry.description, max(1, inner-2)) {
			lines = append(lines, transcriptLine{text: "  " + row, role: "muted"})
		}
	}
	return lines
}

func (m model) helpRect() (rect, []transcriptLine) {
	r := m.centered(60, 0)
	lines := m.helpLines(r.width - 4)
	r = m.centered(60, len(lines)+4)
	return r, lines
}

func (m model) helpMaxScroll() int {
	r, lines := m.helpRect()
	return max(0, len(lines)-(r.height-4))
}

func (m model) helpView(c *canvas) {
	r, lines := m.helpRect()
	if r.width < 8 || r.height < 5 {
		return
	}
	m.dialogBackground(c, r)
	visible := r.height - 4
	scroll := max(0, min(m.helpScroll, m.helpMaxScroll()))
	for i := 0; i < visible && scroll+i < len(lines); i++ {
		line := lines[scroll+i]
		c.put(r.y+1+i, r.x+2, fit(line.text, r.width-4, true), line.role, r.width-4, 0)
	}
	footer := "Esc Close"
	if m.helpMaxScroll() > 0 {
		footer = "j/k Scroll   Esc Close"
	}
	c.put(r.y+r.height-2, r.x+2, fit(footer, r.width-4, true), "muted", r.width-4, 0)
	m.dialogFrame(c, r, "")
}

func (m model) isFavorite(agentIndex int, modelName string) bool {
	for _, favorite := range m.favorites {
		if favorite.Agent == agentIndex && favorite.Model == modelName {
			return true
		}
	}
	return false
}

func (m model) conversationLayout() (int, int) {
	width := max(0, m.width-m.conversationX())
	margin := 2
	if width >= 76 {
		margin = 4
	}
	return margin, max(1, width-margin*2)
}

func fit(text string, width int, ellipsis bool) string {
	if width <= 0 {
		return ""
	}
	if ellipsis {
		return ansi.Truncate(text, width, "…")
	}
	return ansi.Truncate(text, width, "")
}

func wrap(text string, width int) []string {
	if text == "" {
		return []string{""}
	}
	width = max(1, width)
	var rows []string
	for paragraph := range strings.SplitSeq(text, "\n") {
		if paragraph == "" {
			rows = append(rows, "")
			continue
		}
		rows = append(rows, strings.Split(ansi.Wrap(paragraph, width, ""), "\n")...)
	}
	return rows
}

// hanging wraps text to width with first before the first row and rest before every other row.
func hanging(first, rest, text string, width int) []string {
	firstWidth := max(1, width-runewidth.StringWidth(first))
	restWidth := max(1, width-runewidth.StringWidth(rest))
	var rows []string
	for paragraph := range strings.SplitSeq(text, "\n") {
		if len(rows) > 0 {
			rows = append(rows, wrapPrefixed(rest, paragraph, restWidth)...)
			continue
		}
		head := wrap(paragraph, firstWidth)[0]
		rows = append(rows, first+head)
		remainder := ""
		if strings.HasPrefix(paragraph, head) {
			remainder = strings.TrimLeft(paragraph[len(head):], " ")
		}
		if remainder != "" {
			rows = append(rows, wrapPrefixed(rest, remainder, restWidth)...)
		}
	}
	return rows
}

func wrapPrefixed(prefix, text string, width int) []string {
	rows := wrap(text, width)
	for i := range rows {
		rows[i] = prefix + rows[i]
	}
	return rows
}

func byteOffsetForCell(text string, cell int) int {
	if cell <= 0 {
		return 0
	}
	width := 0
	for offset, r := range text {
		if width >= cell {
			return offset
		}
		width += runewidth.RuneWidth(r)
	}
	return len(text)
}
