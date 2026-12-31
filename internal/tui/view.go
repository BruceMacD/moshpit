package tui

import (
	"cmp"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/mattn/go-runewidth"
	"moshpit/internal/session"
	"moshpit/internal/uiconfig"
)

type cell struct {
	text  string
	style int // index into the client's theme
}

// A styleSpan overrides the line's base style in columns [start, end).
type styleSpan struct {
	start, end, style int
}

type canvas struct {
	rows       [][]cell
	width      int
	theme      *theme
	bg         surface
	glow       uint8
	fade       uint8
	inputX     int
	inputY     int
	hasInput   bool
	draft      composerLayout
	imagePaths map[int]string
	logos      agentLogos
	spinnerID  int
	spinner    string
	custom     *uiconfig.Style
}

func newCanvas(width, height int, t *theme) *canvas {
	width, height = max(0, width), max(0, height)
	blank := cell{text: " ", style: t.id(styleKey{role: "text"})}
	rows := make([][]cell, height)
	for i := range rows {
		rows[i] = make([]cell, width)
		for x := range width {
			rows[i][x] = blank
		}
	}
	return &canvas{theme: t, rows: rows, width: width, inputX: -1, inputY: -1}
}

// on shares the cells but scopes the background to this drawing pass.
func (c canvas) on(bg surface) *canvas {
	c.bg = bg
	return &c
}

func (c canvas) styled(style *uiconfig.Style) *canvas {
	c.custom = style
	return &c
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
	style := c.theme.id(styleKey{role: role, agent: agentIndex, bg: c.bg, glow: c.glow, fade: c.fade, custom: c.custom})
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
		id := span.style
		if c.fade != 0 {
			id = c.theme.faded(id, c.fade)
		}
		for col := span.start; col < min(span.end, available); col++ {
			c.rows[y][left+col].style = id
		}
	}
}

// band paints from the pane boundary to the terminal edge. Text and style
// spans still start at the content column, just like an ordinary inset row.
func (c *canvas) band(y, left, x int, text, role string, spans ...styleSpan) {
	c.put(y, left, "", role, x-left, 0)
	c.put(y, x, text, role, c.width-x, 0, spans...)
}

func (c *canvas) String() string {
	styles := c.theme.styles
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
	if width := m.layout().Sidebar.Width; width != 0 {
		return m.clampSidebar(cmp.Or(m.customWidth, width))
	}
	return m.clampSidebar(m.sidebarWidth)
}

func (m model) clampSidebar(width int) int {
	return max(23, min(m.width-36, width))
}

func (m model) rightSidebar() bool {
	return !m.narrow() && len(m.chats) > 0 && m.layout().Sidebar.Position == "right"
}

func (m model) dividerX() int {
	if m.rightSidebar() {
		return m.width - m.sidebarPaneWidth()
	}
	return m.sidebarPaneWidth() - 1
}

func (m model) sidebarX() int {
	if m.rightSidebar() {
		return m.dividerX() + 1
	}
	return 0
}

func (m model) conversationX() int {
	if m.narrow() || len(m.chats) == 0 || m.rightSidebar() {
		return 0
	}
	return m.sidebarPaneWidth()
}

func (m model) conversationRight() int {
	if m.rightSidebar() {
		return m.dividerX()
	}
	return m.width
}

func (m model) inConversation(x int) bool {
	return x >= m.conversationX() && x < m.conversationRight()
}

func (m model) dialogOpen() bool {
	return m.updateDialog != nil || m.form.open || m.form.picking || m.showHelp || m.showNotifications || m.showQuit || m.showDelete || m.review != nil
}

func (m model) editingDraft() bool {
	return m.focus == focusComposer && !m.dialogOpen() && m.activeQuestion() == nil
}

func (m model) renderCanvas() *canvas {
	c := newCanvas(m.width, m.height, m.theme)
	l := m.layout()
	c.spinner = l.Spinner
	if l.ReducedMotion {
		c.spinner = "static"
	}
	if m.images != nil && m.trueColor {
		if l.Icons == "auto" {
			c.logos = m.images.logos
		}
		if c.spinner == "auto" {
			c.spinnerID = m.images.spinnerID
		}
	}
	if m.showSidebar() {
		m.sidebar(c)
	}
	c.width = m.conversationRight()
	if m.form.open {
		m.welcomeView(c)
	} else if m.review != nil {
		m.approvalView(c)
	} else if m.showConversation() {
		m.transcript(c)
	}
	c.width = m.width
	if m.framed() {
		c.frame(m.sidebarX(), m.sidebarRight(), m.statusY())
		c.frame(m.conversationX(), m.conversationRight(), m.statusY())
	}
	if m.draggingSidebar && !m.narrow() {
		for y := range m.statusY() {
			c.put(y, m.dividerX(), "│", "accent", 1, 0)
		}
	}
	if f := m.copyFeedback; m.form.open && f != nil && f.chatID == m.preferences().id && f.notice != "" {
		c.put(m.statusY(), 0, " "+f.notice, "notice", m.width, 0)
	} else if !m.form.open || m.showSidebar() || m.notice != "" || m.sessionUpdateHint() != "" {
		m.statusBar(c)
	}
	if m.showUIBanner() {
		m.uiBanner(c)
	}
	if m.form.picking && m.form.field != projectField {
		m.pickerView(c)
	}
	if m.showHelp {
		m.helpView(c)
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
	if m.updateDialog != nil {
		m.updatesView(c)
	}
	if h := m.exitHint; h != nil {
		hint := fittingHint(m.width, "press "+h.key+" again to exit", h.key+" again to exit", h.key+" to exit")
		padding := strings.Repeat(" ", max(0, (m.width-len(hint))/2))
		c.put(m.statusY(), 0, padding+hint, "notice", m.width, 0)
	}
	return c
}

func (m model) View() tea.View {
	if m.width == 0 || m.height == 0 {
		return tea.View{AltScreen: true, MouseMode: tea.MouseModeCellMotion}
	}
	c := m.renderCanvas()
	if m.selection.active() {
		m.selection.draw(c)
	}
	view := tea.NewView(c.String())
	view.AltScreen = true
	view.MouseMode = tea.MouseModeCellMotion
	view.WindowTitle = "Moshpit"
	if m.selection.active() || m.updateDialog != nil {
		return view
	}
	dialogOpen := m.dialogOpen()
	if m.focus == focusSearch && !dialogOpen {
		search := m.sidebarHeader().search
		view.Cursor = tea.NewCursor(search.x+min(m.sidebarPaneWidth()-3, search.width-2, 4+runewidth.StringWidth(m.searchQuery)), search.y)
	} else if c.hasInput && (m.formInputFocused() || m.activeQuestion() != nil || (m.focus == focusComposer && !dialogOpen)) {
		view.Cursor = tea.NewCursor(c.inputX, c.inputY)
	}
	return view
}

func (m model) formInputFocused() bool {
	if m.narrow() && m.form.browsing {
		return false
	}
	return m.form.dir != nil && !m.form.dir.saving || m.form.picking && m.form.field == modelField
}

// Single-pane layouts keep the full terminal width. A short session form
// needs both edge rows for its controls.
func (m model) framed() bool {
	return !m.narrow() && len(m.chats) > 0 && m.height >= 12 && m.layout().Borders
}

func (c *canvas) frame(left, right, height int) {
	style := c.theme.id(styleKey{role: "border"})
	top, bottom := c.rows[0], c.rows[height-1]
	top[left], top[right-1] = cell{"╭", style}, cell{"╮", style}
	bottom[left], bottom[right-1] = cell{"╰", style}, cell{"╯", style}
	for x := left + 1; x < right-1; x++ {
		top[x], bottom[x] = cell{"─", style}, cell{"─", style}
	}
	for y := 1; y < height-1; y++ {
		c.rows[y][left], c.rows[y][right-1] = cell{"│", style}, cell{"│", style}
	}
}

// sidebarRight is the first column the sidebar's content must not reach.
func (m model) sidebarRight() int {
	if m.narrow() {
		return m.width
	}
	return m.sidebarX() + m.sidebarPaneWidth() - 1
}

// MOSHPIT drawn on a 2×4 dot grid per cell. The narrow cut keeps the
// pointed strokes intact rather than clipping the end of the name.
var sidebarLogo = [...]string{
	"⠱⣦⡀⣠⡶⠁⣠⠾⣄ ⢀⣤⣾⡀⢰⡇⢰⡇⠸⣦⠴⣄ ⣷⠄⡤⣴⠶⠃",
	"⠠⣿⠘⢸⡧ ⢿⡄⢹⡇⠙⠷⣤⡁⢺⡷⢾⡇⠠⣿⠴⠋⠐⣿ ⠐⣿",
	" ⠻ ⢸⠃ ⠈⠳⡏ ⠓⡾⠋ ⠘⡇⠸⠃ ⢻   ⠻⠁⢈⠟",
}

var compactLogo = [...]string{
	"⢷⡀⣰⠇⣠⠧⡀⢠⣎⠠⡇⢸⠸⡴⡄⡇⡤⡶⠇",
	"⢼⠘⢸⠄⣇ ⡇⠓⢦⠐⡗⢺⠠⡗⠃⡇ ⡇",
	"⠘⠄⢸ ⠈⢞⠁⢳⠋ ⢇⠸ ⢇ ⠇⢈⠇",
}

const mobileExitLabel = "[ Exit ]"

type sidebarHeader struct {
	wordmark     []string
	search, exit rect
}

func (m model) sidebarHeader() sidebarHeader {
	h := sidebarHeader{search: m.sidebarAction(0)}
	right := h.search.width
	if m.narrow() {
		// Extend the top-right target to the left and below the label.
		const width = len(mobileExitLabel) + 3
		if right >= 20 {
			h.exit = rect{right - width, 0, width, mobileRowHeight}
			right = h.exit.x + 1
		}
		if m.height < 10 {
			// Share the top row with Search to leave a full chat row visible.
			h.search.width -= h.exit.width
			h.exit.height = 1
			return h
		}
	}
	switch {
	case !m.layout().Sidebar.Logo:
		h.search.y = panePadding
		if m.narrow() {
			h.exit.height = 1
		}
		return h
	case right-3 < 19 || m.height < 12 || m.narrow() && m.height < 16:
		h.wordmark = []string{"MOSHPIT"}
	case right-4 < 29:
		h.wordmark = compactLogo[:]
	default:
		h.wordmark = sidebarLogo[:]
	}
	h.search.y = panePadding + len(h.wordmark) + 1
	return h
}

func (m model) sidebarSearchY() int {
	return m.sidebarHeader().search.y
}

func (m model) sidebarListY() int {
	y := m.sidebarSearchY()
	if m.narrow() && m.paneBottom()-(y+2) < mobileRowHeight {
		// Give the gap below Search to the first chat on very short screens.
		return y + 1
	}
	return y + 2
}

func (m model) sidebarSearch(c *canvas, r rect) {
	searchY, right := r.y, r.width
	search := m.searchQuery
	role := "muted"
	if m.focus == focusSearch {
		role = "text"
	}
	if search == "" {
		if right < 18 {
			c.put(searchY, 2, "Search", role, right-2, 0)
			return
		}
		search = "Search chats"
	}
	c.put(searchY, 2, "/ "+fit(search, right-6, true), role, right-3, 0)
	if running := m.runningCount(); running > 0 {
		space := right - 1 - (4 + runewidth.StringWidth(search) + 1)
		label := fmt.Sprintf("%d running", running)
		if len(label)+2 > space {
			label = fmt.Sprint(running)
		}
		if len(label)+2 <= space {
			c.progress(searchY, right-3-len(label), m.spinner)
			c.put(searchY, right-1-len(label), label, "activity", len(label), 0)
		}
	}
}

func (m model) sidebar(c *canvas) {
	// Sidebar painting uses local columns. Hit targets stay in screen
	// coordinates, including when the sidebar is on the right.
	right := m.sidebarRight() - m.sidebarX()
	if x := m.sidebarX(); x != 0 {
		side := *c
		side.width, side.rows = right, make([][]cell, len(c.rows))
		for y, row := range c.rows {
			side.rows[y] = row[x:]
		}
		c = &side
	}
	header := m.sidebarHeader()
	for i, line := range header.wordmark {
		c.put(panePadding+i, 2, line, "title", right-3, 0)
	}
	if r := header.exit; r.width > 0 {
		c.put(r.y, right-len(mobileExitLabel), mobileExitLabel, "muted", len(mobileExitLabel), 0)
	}
	m.sidebarSearch(c, header.search)
	rows := m.sidebarRows()
	newChat := m.newChatAction()
	if top := header.search.y + 2; len(rows) == 0 && m.searchQuery != "" && top < newChat.y {
		c.put(top, 2, "No matching chats", "muted", right-3, 0)
	}
	for _, row := range rows {
		if row.header != "" {
			c.put(row.headerY, 2, row.header, "muted", right-3, 0)
		}
		if row.height == 0 {
			continue
		}
		chat := m.chats[row.chatIndex]
		y := row.titleY
		item := *c
		titleRole := "text"
		if row.chatIndex == m.selected && !m.form.open {
			item.bg = selectionBG
			titleRole = "title"
			if m.lowColor {
				titleRole = "selected"
			}
		}
		if m.glow != nil && m.glow.id == chat.ID {
			item.glow = m.glow.strength
		}
		style := m.appearance(&chat, true).titleStyle
		for line := row.y; line < row.y+row.height; line++ {
			item.put(line, 0, "", titleRole, right, 0)
		}
		if fields := m.layout().Sidebar.Row; fields != nil {
			for i, keys := range fields {
				if y+i >= row.y && y+i < row.y+row.height {
					m.drawFields(&item, &chat, keys, y+i, 2, right-4, titleRole, style)
				}
			}
			continue
		}
		mark := session.Agents[chat.Agent].Mark
		markWidth := runewidth.StringWidth(mark)
		// Keep the shortcut at the right edge as activity comes and goes.
		edge, shortcut := right, ""
		if chat.pinned() {
			shortcut = fmt.Sprintf("/%d", chat.PinNumber)
			edge -= len(shortcut) + 2 // Same inset as the New chat shortcut.
		}
		titleWidth := edge - 4 - markWidth
		filled := chat.Unread || (row.chatIndex == m.selected && m.doneTicks > 0)
		if chat.Loop != nil {
			// Keep the cycle icon still as the progress indicator comes and goes.
			titleWidth -= 5
		} else if filled || chat.Status == "working" {
			titleWidth -= 3
		}
		title := m.displayTitle(&chat)
		visible := fit(title, titleWidth, m.lowColor)
		item.styled(style).put(y, 3+markWidth, visible, titleRole, ansi.StringWidth(visible), 0)
		if !m.lowColor && visible != "" && len(visible) < len(title) {
			item.fadeTitle(y, 3+markWidth, ansi.StringWidth(visible))
		}
		item.put(y, 2, mark, "agent", markWidth, chat.Agent)
		item.agentIcon(y, 1)
		if shortcut != "" {
			item.put(y, edge, shortcut, "muted", len(shortcut), 0)
		}
		if chat.Loop != nil {
			item.put(y, edge-5, "↻", "accent", 1, 0)
		}
		if chat.Question != nil {
			item.put(y, edge-3, "?", "notice", 1, 0)
		} else if filled {
			item.progress(y, edge-3, filledFrame)
		} else if chat.Status == "working" {
			item.progress(y, edge-3, m.spinner)
		}
	}
	if m.narrow() {
		label := fittingHint(right-4, "+ New chat", "+ New", "+")
		c.mobileButton(1, m.paneBottom(), right-2, label, newChat.height == 3)
		if m.focus == focusSidebar && right >= 24 {
			c.put(m.paneBottom(), right-4, "n", "muted", 1, 0)
		}
	} else if m.form.open {
		role := "accent"
		if m.lowColor {
			role = "selected"
		}
		c.on(selectionBG).put(m.paneBottom(), 0, "  + New chat", role, right, 0)
	} else {
		shortcut := "/new"
		if m.focus == focusSidebar {
			shortcut = "n"
		}
		const inset = 2
		shortcutWidth := runewidth.StringWidth(shortcut)
		shortcutX := right - inset - shortcutWidth
		c.put(m.paneBottom(), inset, "+ New chat", "accent", shortcutX-inset-1, 0)
		c.put(m.paneBottom(), shortcutX, shortcut, "muted", shortcutWidth, 0)
	}
}

// Walk back by whole graphemes so a double-width glyph gets one shade.
func (c *canvas) fadeTitle(y, start, width int) {
	row := c.rows[y][start : start+width]
	for _, fade := range [...]uint8{100, 80, 63, 44, 26, 11} {
		if len(row) == 0 {
			break
		}
		i := len(row) - 1
		for i > 0 && row[i].text == "" {
			i--
		}
		style := c.theme.faded(row[i].style, fade)
		for j := i; j < len(row); j++ {
			row[j].style = style
		}
		row = row[:i]
	}
}

type transcriptLine struct {
	text     string
	role     string
	spans    []styleSpan
	code     *codeBlock // Source shared by the fence and wrapped body rows.
	wrap     *softWrap  // Non-nil when this row continues the preceding source line.
	image    *imageBlock
	imageRow int
}

type softWrap struct {
	space  string // Whitespace omitted at the break, empty within a long word.
	indent int    // Display columns added to the continuation.
}

// lineCache keeps the last transcript layout. Layout helpers run several
// times per keypress and frame, and rewrapping a long chat each time is slow.
type lineCache struct {
	draft     draftCache
	key       lineCacheKey
	messages  []session.Message
	lines     []transcriptLine
	blocks    map[codeBlock][]transcriptLine
	approval  []transcriptLine
	lastStart int
}

type lineCacheKey struct {
	approval                          *session.Approval
	previewRows                       int
	usageReports                      int
	selected, agent, inner, codeWidth int
	reasoning                         bool
	tools                             string
	imageRows, cellWidth, cellHeight  int
	directory                         string
}

// Code uses every interior cell, unlike prose which has a reading margin.
func (m model) codeBounds() (x, width int) {
	x = m.conversationX()
	width = m.conversationRight() - x
	if m.framed() {
		x++
		width -= 2
	}
	return x, width
}

// transcriptLines lays out the selected chat's messages for the conversation width.
func (m model) transcriptLines() []transcriptLine {
	chat := m.chats[m.selected]
	_, inner := m.conversationLayout()
	_, codeWidth := m.codeBounds()
	opts := m.layout().Transcript
	appearance := m.appearance(&chat, false)
	tools := appearance.tools
	if m.expanded {
		if tools == "expanded" {
			tools = "summary"
		} else {
			tools = "expanded"
		}
	}
	key := lineCacheKey{approval: chat.Approval, selected: m.selected, agent: chat.Agent, inner: inner, codeWidth: codeWidth, reasoning: appearance.reasoning, tools: tools}
	key.usageReports = len(chat.UsageReports)
	if m.images != nil && m.trueColor {
		key.imageRows = m.imageRows()
		key.cellWidth, key.cellHeight = m.images.cell.X, m.images.cell.Y
		key.directory = (*session.Chat)(&chat).Directory()
	}
	if chat.Approval != nil {
		rows := m.composerHeight()
		// Leave the composer and a little conversation visible on short screens.
		key.previewRows = max(2, min(8, m.transcriptHeight()-rows-5-m.attachmentHeight()))
	}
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
		// completed prefix, including all wrapped lines.
		n := len(cache.messages)
		if n > 0 && len(chat.Messages) >= n && slices.Equal(cache.messages[:n-1], chat.Messages[:n-1]) {
			start = n - 1
			lines = cache.lines[:cache.lastStart]
		}
	}
	blocks := make(map[codeBlock][]transcriptLine)
	add := func(role string, rows ...string) {
		for _, row := range rows {
			lines = append(lines, transcriptLine{text: row, role: role})
		}
	}
	space := func(role string, n int) {
		for range n {
			add(role, "")
		}
	}
	render := func(message session.Message) {
		switch message.Role {
		case "user":
			space("user", opts.UserPadding)
			lines = append(lines, m.messageLines(message.Text, "user", inner, blocks)...)
			space("user", opts.UserPadding)
		case "thinking":
			if !key.reasoning {
				return
			}
			if inner >= 48 {
				add("subtle", hanging("Thinking  ·  ", "     ", message.Text, inner)...)
			} else {
				add("subtle", "Thinking")
				add("subtle", hanging("     ", "     ", message.Text, inner)...)
			}
		case "tool":
			if tools == "hidden" {
				return
			}
			if tools == "expanded" {
				add("muted", hanging("› ", "  ", message.Text, inner)...)
			} else {
				summary := strings.Join(strings.Fields(message.Text), " ")
				if tool, path, ok := strings.Cut(summary, " "); ok && filepath.IsAbs(path) && runewidth.StringWidth(summary)+2 > inner {
					summary = tool + " …/" + filepath.Base(path)
				}
				add("muted", fit("› "+summary, inner, true))
			}
		case "result":
			if tools != "expanded" && !strings.HasPrefix(message.Text, "Failed:") {
				return
			}
			add("subtle", hanging("  ", "  ", message.Text, inner)...)
		case "notice":
			add("notice", wrap(message.Text, inner)...)
		default:
			lines = append(lines, m.messageLines(message.Text, "text", inner, blocks)...)
		}
		space("text", opts.Spacing)
	}
	reports := chat.UsageReports
	renderReports := func(after int) {
		for len(reports) > 0 && reports[0].After <= after {
			report := reports[0]
			reports = reports[1:]
			if report.After == after {
				render(session.Message{Role: "user", Text: "/usage"})
				lines = append(lines, usageLines(report.Usage, min(inner, 50))...)
				space("text", opts.Spacing)
			}
		}
	}
	if start == 0 {
		renderReports(0)
	}
	for i, message := range chat.Messages[start:] {
		cache.lastStart = len(lines)
		render(message)
		renderReports(start + i + 1)
	}
	cache.approval = nil
	if chat.Approval != nil {
		cache.approval = m.approvalLines(chat.Approval, inner)
		lines = append(lines, cache.approval[:min(key.previewRows, len(cache.approval))]...)
	}
	cache.key, cache.lines, cache.blocks = key, lines, blocks
	cache.messages = append(cache.messages[:start], chat.Messages[start:]...)
	return lines
}

// The entire header is a back target, including the padding.
func (m model) mobileHeaderHeight() int {
	if !m.narrow() || (len(m.chats) == 0 && !m.form.picking) || m.showSidebar() {
		return 0
	}
	if m.form.open {
		// Keep six form rows and a notice even with the keyboard open.
		return max(1, min(m.transcriptTop(), m.height-7))
	}
	return m.transcriptTop()
}

// The title follows the button, or is absent (-1) outside the mobile header.
func (m model) mobileTitleY() int {
	return min(3, m.mobileHeaderHeight()-1)
}

// Center the label on y. On short screens brackets keep the button visible
// without using a line above and below it.
func (c *canvas) mobileButton(x, y, width int, label string, tall bool) {
	labelWidth := ansi.StringWidth(label)
	if width < labelWidth+2 {
		c.put(y, x, label, "title", labelWidth, 0)
		return
	}
	left, right := "[", "]"
	if tall {
		left, right = "│", "│"
		border := strings.Repeat("─", width-2)
		c.put(y-1, x, "╭"+border+"╮", "accent", width, 0)
		c.put(y+1, x, "╰"+border+"╯", "accent", width, 0)
	} else if width > labelWidth+4 {
		x += (width - labelWidth - 4) / 2
		width = labelWidth + 4
	}
	c.put(y, x, left, "accent", 1, 0)
	c.put(y, x+(width-labelWidth)/2, label, "title", labelWidth, 0)
	c.put(y, x+width-1, right, "accent", 1, 0)
}

func (m model) mobileBackButton(c *canvas, titleY int) int {
	label := "← All chats"
	if m.form.open && (m.form.choosingProject() || m.form.previous != nil || m.focus == focusComposer || m.focus == focusChat) {
		label = fittingHint(m.width-6, "← Back", "←")
	} else if m.width < 28 { // Leave space for the icon and a short model name.
		label = fittingHint(m.width-6, "← Chats", "←")
	}
	width := ansi.StringWidth(label) + 4
	y := min(panePadding, max(0, titleY-1))
	c.mobileButton(1, y, width, label, titleY == 3)
	return width
}

func ageUnit(elapsed time.Duration) (count int, name, short string) {
	const day = 24 * time.Hour
	for _, unit := range []struct {
		size        time.Duration
		name, short string
	}{
		{365 * day, "year", "y"}, {30 * day, "month", "mo"}, {day, "day", "d"},
		{time.Hour, "hour", "h"}, {time.Minute, "minute", "m"},
	} {
		if count := elapsed / unit.size; count > 0 {
			return int(count), unit.name, unit.short
		}
	}
	return 0, "", ""
}

func timeAgo(elapsed time.Duration) string {
	count, unit, _ := ageUnit(elapsed)
	switch count {
	case 0:
		return "just now"
	case 1:
		return "1 " + unit + " ago"
	default:
		return fmt.Sprintf("%d %ss ago", count, unit)
	}
}

func mobileChatDetails(project string, lastUsed time.Time, width int) string {
	if !lastUsed.IsZero() {
		prefix := project
		if prefix != "" {
			prefix += " · "
		}
		long, short := "just now", "now"
		if count, _, unit := ageUnit(time.Since(lastUsed)); count > 0 {
			short = fmt.Sprintf("%d%s", count, unit)
			long = short + " ago"
		}
		if age := fittingHint(width-ansi.StringWidth(prefix), long, short, ""); age != "" {
			return prefix + age
		}
	}
	return fit(project, width, true)
}

func (m model) transcriptHeader(c *canvas, x, width int) {
	chat := m.chats[m.selected]
	style := m.appearance(&chat, false).titleStyle
	if rows := m.layout().Chat.Header; rows != nil {
		m.customHeader(c, rows, x, width, style)
		return
	}
	agent := session.Agents[chat.Agent]
	modelName := m.modelLabel(chat.Agent, chat.Model)
	modelLabel := agent.Name
	if namedModel(modelName) {
		modelLabel += "  /  " + modelName
	} else {
		modelName = agent.Name
	}
	markWidth := ansi.StringWidth(agent.Mark) + 1
	titleWidth, titleY, right := width, panePadding, x+width
	lastUsed := chat.LastUsedAt
	if chat.ID == m.hideLastUsed {
		lastUsed = time.Time{}
	}
	// The registered name can be an absolute path when two projects
	// share a name. A worktree still belongs to its original project.
	project := chat.projectName()
	modelX, modelY, modelWidth := x, 2, width
	if m.narrow() {
		titleY = m.mobileTitleY()
		buttonWidth := m.mobileBackButton(c, titleY)
		modelWidth = max(0, right-buttonWidth-2)
		modelY = min(panePadding, titleY-1)
		if details := mobileChatDetails(project, lastUsed, modelWidth); details != "" {
			// On a three-row header, move the model up to keep the title full width.
			modelY = min(modelY, titleY-2)
			w := ansi.StringWidth(details)
			c.put(modelY+1, right-w, details, "metadata", w, 0)
		}
	} else {
		if !lastUsed.IsZero() {
			age := timeAgo(time.Since(lastUsed))
			if room := width - len(age) - 2; room >= 4 {
				titleWidth = room
				c.put(titleY, right-len(age), age, "metadata", len(age), 0)
			}
		}
		if project != "" {
			room := max(width/2, width-markWidth-ansi.StringWidth(modelName)-2)
			project = fit(project, room, true)
			w := ansi.StringWidth(project)
			modelWidth -= w + 2
			c.put(titleY+1, right-w, project, "metadata", w, 0)
		}
	}
	title := fit(m.displayTitle(&chat), titleWidth, true)
	c.styled(style).put(titleY, x, title, "title", titleWidth, 0)
	room := modelWidth - markWidth
	speed := ""
	if chat.Speed == session.Fast {
		speed = fittingHint(room-ansi.StringWidth(modelName), " · Fast", " Fast", " ↯")
		room -= ansi.StringWidth(speed)
	}
	if ansi.StringWidth(modelLabel) > room {
		modelLabel = modelName
	}
	modelLabel = fit(modelLabel, room, true) + speed
	if m.narrow() {
		modelWidth = min(modelWidth, markWidth+ansi.StringWidth(modelLabel))
		modelX = right - modelWidth
	}
	if modelWidth > markWidth {
		c.put(modelY, modelX, agent.Mark, "agent", markWidth, chat.Agent)
		c.agentIcon(modelY, modelX)
		c.put(modelY, modelX+markWidth, modelLabel, "metadata", modelWidth-markWidth, 0)
	}
}

func (m model) transcript(c *canvas) {
	x := m.conversationX()
	margin, inner := m.conversationLayout()
	m.transcriptHeader(c, x+margin, inner)
	codeX, codeWidth := m.codeBounds()
	lines := m.transcriptLines()
	pos := m.scrollPosition()
	scroll, end := pos.offset, pos.end
	// An approval can reach the top edge on small screens. Keep it legible.
	fadeUntil := len(lines)
	if m.chat().Approval != nil {
		fadeUntil -= min(len(m.lines.approval), m.lines.key.previewRows)
	}
	// Trailing padding or a hidden composer alone isn't more transcript.
	more := !m.lowColor && slices.ContainsFunc(lines[end:], func(l transcriptLine) bool { return l.text != "" || l.image != nil })
	edge := [...]uint8{100, 65, 30}
	// When only a few lines fit above a question, keep all of them legible.
	if pos.question != nil && end-scroll <= 4 {
		edge = [3]uint8{}
	} else if end-scroll <= 2 {
		edge[0] = 65
	}
	body := *c
	top := m.transcriptTop()
	for i := scroll; i < end; i++ {
		y := top + i - scroll
		body.fade = 0
		if !m.lowColor && scroll > 0 && i-scroll < len(edge) && i < fadeUntil {
			body.fade = edge[i-scroll]
		}
		if more && end-1-i < len(edge) {
			body.fade = max(body.fade, edge[end-1-i])
		}
		line := lines[i]
		switch {
		case line.image != nil && line.image.cells.X > 0:
			body.put(y, x+margin, line.text, line.role, inner, 0)
			c.imageRow(y, x+margin+ansi.StringWidth(line.text), line.imageRow, line.image.cells.X, m.images.placed[*line.image], line.image.path)
		case line.code != nil:
			body.put(y, codeX, line.text, line.role, codeWidth, 0, line.spans...)
		case line.role == "user" || line.role == "userMuted":
			body.band(y, x, x+margin, line.text, line.role, line.spans...)
		default:
			body.put(y, x+margin, line.text, line.role, inner, 0, line.spans...)
		}
	}
	if pos.question != nil {
		m.questionView(c, m.activeQuestion(), pos.question)
	} else {
		m.composer(c)
	}
}

// The mobile button, title and bottom padding take five rows. Drop the
// padding, then collapse the button, to leave six rows when the keyboard opens.
func (m model) transcriptTop() int {
	const minBodyRows = 6
	if rows := m.layout().Chat.Header; rows != nil && !m.form.open {
		if m.narrow() {
			// Always leave a way back to All chats, even with no header.
			return max(1, min(3+len(rows), m.paneBottom()+1-minBodyRows))
		}
		if len(rows) == 0 && !m.framed() {
			return 0
		}
		return panePadding + len(rows)
	}
	if !m.narrow() {
		return 3
	}
	return max(3, min(5, m.paneBottom()+1-minBodyRows))
}

func (m model) transcriptHeight() int {
	return max(0, m.paneBottom()+1-m.transcriptTop())
}

// Both panes have the same inset from the top edge and the footer.
const panePadding = 1

func (m model) statusY() int {
	// Keep the customized status bar visible during a preview. On short
	// terminals the controls can borrow the usual hint row when it's idle.
	if m.preview != nil && m.height >= 13 {
		return m.height - 2
	}
	return m.height - 1
}
func (m model) paneBottom() int { return m.statusY() - 1 - panePadding }

func (m model) runStatus(c *canvas, y, x, width int) {
	chat := m.chat()
	switch {
	case chat.Approval != nil:
		if hidden := len(m.lines.approval) - m.lines.key.previewRows; hidden > 0 {
			count := fmt.Sprintf("%d more lines", hidden)
			if hidden == 1 {
				count = "1 more line"
			}
			hint := fittingHint(width, "… "+count+"   Ctrl+O View all", fmt.Sprintf("… +%d   ^O View all", hidden), "… ^O More")
			c.put(y, x, fit(hint, width, true), "accent", width, 0)
		} else if chat.Approval.Title == "" {
			c.put(y, x, fit("? Waiting for approval", width, true), "notice", width, 0)
		}
	case chat.Question != nil:
		hint := fittingHint(width, "? Answer question   Ctrl+O", "? Answer   Ctrl+O", "? Answer")
		c.put(y, x, hint, "notice", width, 0)
	case chat.Status == "working":
		timer := ""
		if m.layout().StatusBar.Elapsed {
			timer = m.elapsed(chat)
		}
		label := chat.RunStep
		if m.updates != nil && m.updates[chat.Agent].Status == session.Installing {
			label = "Waiting for " + session.Agents[chat.Agent].Name + " update"
		} else if label == "" {
			// Earlier servers only send the transcript, not live tool state.
			label = "Generating"
			if n := len(chat.Messages); n > 0 {
				label = chat.Messages[n-1].Step()
			}
		}
		room := width - 4 - len(timer)
		if q := chat.Mailbox; q != nil {
			queued := fmt.Sprintf("%d queued · %s", q.Count, q.Preview)
			label = fittingHint(room, label+" · "+queued, queued)
		}
		if chat.Steering {
			label = "Sending steering message…"
		}
		if room >= 4 {
			label = fit(cleanContent(label), room, true) + "  "
		} else {
			label = ""
		}
		c.progress(y, x, m.spinner)
		c.put(y, x+2, label+timer, "activity", max(0, width-2), 0)
	case chat.Status == "waiting":
		c.put(y, x, "Waiting for child results", "activity", width, 0)
	case chat.Status == "error":
		c.put(y, x, "× Run failed", "notice", width, 0)
	case chat.Loop != nil:
		interval := chat.Loop.Interval.String()
		if chat.Loop.Interval%time.Minute == 0 {
			interval = strings.TrimSuffix(interval, "0s")
			if chat.Loop.Interval%time.Hour == 0 {
				interval = strings.TrimSuffix(interval, "0m")
			}
		}
		c.put(y, x, "↻ Every "+interval+"  ·  /stop to end", "activity", width, 0)
	}
}

func (m model) composer(c *canvas) {
	x := m.conversationX()
	margin, inner := m.conversationLayout()
	draft := m.composerLayout()
	config := m.layout().Composer
	top := draft.y - m.composerPaddingY()
	bodyTop, bottom := m.transcriptTop(), m.paneBottom()
	if top-1-m.attachmentHeight() > bottom {
		return
	}
	if status := top - 1 - m.attachmentHeight(); status >= bodyTop {
		m.runStatus(c, status, x+margin, inner)
	}
	for _, card := range m.attachmentCards() {
		card.draw(c)
	}
	input := c
	role, muted := "text", "muted"
	if m.focus == focusComposer {
		input = c.styled(config.Style)
		role, muted = "input", "inputMuted"
		if !config.Compact && top >= bodyTop && top <= bottom {
			input.put(top, x, "", role, c.width-x, 0)
		}
	}
	if len(draft.rows) == 0 {
		return
	}
	c.draft = draft
	suffix := m.replySuffix()
	for i, row := range draft.rows {
		y := draft.y + i
		if m.chat().Draft == "" && suffix == "" {
			input.band(y, x, draft.x, fit(config.Placeholder, draft.width, true), muted)
		} else {
			input.band(y, x, draft.x, row.text, role, m.attachmentSpans(row)...)
		}
	}
	if y := draft.y + len(draft.rows); !config.Compact && m.focus == focusComposer && y <= bottom {
		input.put(y, x, "", role, c.width-x, 0)
	}
	if draft.cursorY < bodyTop || draft.cursorY > bottom {
		return
	}
	c.inputX, c.inputY, c.hasInput = draft.cursorX, draft.cursorY, true
	if suffix != "" {
		room := draft.width - (c.inputX - draft.x)
		input.put(c.inputY, c.inputX, fit(suffix, room, true), "inputMuted", room, 0)
	}
	if m.completion != nil {
		m.completionView(c)
	}
}

func (m model) composerPaddingY() int {
	if m.layout().Composer.Compact {
		return 0
	}
	return 1
}

func (m model) composerInset() int {
	_, inner := m.conversationLayout()
	return min(m.layout().Composer.Padding, (inner-1)/2)
}

type composerLayout struct {
	x, y, width      int
	cursorX, cursorY int
	rows             []draftRow
}

func (m model) composerLayout() composerLayout {
	scroll := m.scrollPosition()
	l := composerLayout{x: m.composerInputX(), y: scroll.inputY, width: m.composerWidth()}
	c, rows := m.chat(), m.draftRows()
	current := c.cursorRow(rows)
	visible := max(0, min(len(rows)-scroll.first, m.paneBottom()-l.y+1))
	l.rows = rows[scroll.first : scroll.first+visible]
	l.cursorX = l.x + ansi.StringWidth(c.Draft[rows[current].start:c.Cursor])
	l.cursorY = l.y + current - scroll.first
	return l
}

// Clicks and drags use the same visible text as the renderer.
func (l composerLayout) offset(x, y int) int {
	if y < l.y || y >= l.y+len(l.rows) {
		return -1
	}
	row := l.rows[y-l.y]
	return row.start + byteOffsetForCell(row.text, x-l.x)
}

func (m model) composerInputX() int {
	margin, _ := m.conversationLayout()
	return m.conversationX() + margin + m.composerInset()
}

func (m model) composerScreenY() int { return m.composerInputY() - m.composerPaddingY() }
func (m model) composerInputY() int  { return m.scrollPosition().inputY }
func (m model) maxScroll() int       { return m.scrollPosition().maximum }
func (m model) scrollOffset() int    { return m.scrollPosition().offset }

type chatScroll struct {
	offset   int // Rows scrolled past before the draft.
	end      int // Exclusive end of the visible transcript.
	first    int // First visible draft row.
	inputY   int // Screen position of that row.
	maximum  int // Maximum combined scroll distance.
	question *questionLayout
}

// Questions stay in place while the conversation scrolls above them.
// Ordinary drafts scroll with the transcript until the first draft line
// reaches the header or a pending approval.
func (m model) scrollPosition() chatScroll {
	c, lines := m.chat(), m.transcriptLines()
	if d := m.activeQuestion(); d != nil {
		l := m.questionLayout(d)
		height := l.top - m.transcriptTop()
		// With the phone keyboard up, spend the last few rows on the
		// reply itself instead of its trailing padding.
		if height <= 4 {
			for len(lines) > height && lines[len(lines)-1].text == "" && lines[len(lines)-1].image == nil {
				lines = lines[:len(lines)-1]
			}
		}
		maximum := max(0, len(lines)-height)
		offset := max(0, min(c.Scroll, maximum))
		return chatScroll{offset: offset, end: offset + height, maximum: maximum, inputY: l.y, question: &l}
	}
	rows := m.draftRows()
	viewport := max(1, m.transcriptHeight())
	leading := 1 + m.attachmentHeight() + m.composerPaddingY()
	start := len(lines) + leading
	preview := 0
	if c.Approval != nil {
		preview = min(len(m.lines.approval), m.lines.key.previewRows)
	}
	// Keep the approval visible and drop bottom padding before hiding text.
	keep := 0
	if preview > 0 {
		keep = min(viewport-1, preview+leading)
	}
	bottom := start + len(rows)
	// On short phones, use the bottom padding for the last reply line
	// and its trailing spacer before scrolling the reply out of view.
	reserve := preview
	if m.narrow() {
		reserve = max(reserve, 2)
	}
	if reserve+leading+len(rows) < viewport {
		bottom += m.composerPaddingY()
	}
	maximum := max(0, bottom-viewport)
	scroll := max(0, min(c.Scroll, maximum))
	offset := min(scroll, start-keep)
	first := scroll - offset
	if first > 0 && m.focus == focusComposer && c.Scroll == session.Latest {
		first = min(first, max(0, c.cursorRow(rows)-(viewport-keep)/2))
	}
	return chatScroll{
		offset: offset, end: min(len(lines), offset+m.transcriptHeight()), maximum: maximum,
		first: first, inputY: m.transcriptTop() + start - offset,
	}
}

func reviewMode(mode session.ApprovalMode) string {
	switch mode {
	case session.NoApprovals:
		return "No approvals"
	case session.AutoReview:
		return "Auto"
	}
	return "Ask"
}

func (m model) reviewLabel() string {
	if m.approvalHint == nil || (m.focus != focusComposer && m.focus != focusChat) || m.dialogOpen() {
		return ""
	}
	if s := m.completion; s != nil && (s.loading || len(s.matches) > 0) {
		return ""
	}
	c := m.chat()
	if m.approvalHint.chatID != c.ID {
		return ""
	}
	selected := m.selectedApprovalMode()
	mode := reviewMode(selected)
	if c.Status == "working" && c.RunApprovalMode != selected {
		if m.narrow() {
			return mode + " next"
		}
		return reviewMode(c.RunApprovalMode) + " → " + mode + " next"
	}
	return mode
}

// Return the exact update link hit target, including when hit-testing a tap.
func (m model) statusBar(c *canvas) rect {
	y, inset := m.statusY(), 2
	if m.width < 40 {
		inset = 1
	}
	width := max(0, m.width-2*inset)
	if c != nil {
		c.put(y, 0, "", "text", m.width, 0)
	}
	if d := m.activeQuestion(); d != nil {
		if c != nil {
			hint, role := d.hint(width, m.narrow()), "muted"
			if d.notice != "" {
				role = "notice"
			} else if f := m.copyFeedback; f != nil && f.chatID == m.chat().ID && f.notice != "" {
				hint, role = f.notice, "notice"
			}
			c.put(y, inset, fit(hint, width, true), role, width, 0)
		}
		return rect{}
	}
	if m.form.open || m.form.chatID != 0 {
		if hint := m.sessionUpdateHint(); hint != "" && m.notice == "" {
			x := max(inset, (m.width-runewidth.StringWidth(hint))/2)
			if c != nil {
				c.put(y, x, fit(hint, width, true), "accent", width, 0)
			}
			return rect{0, y, m.width, 1}
		}
		if c != nil {
			c.put(y, inset, fit(m.notice, width, true), "notice", width, 0)
		}
		return rect{}
	}
	unread := len(m.unreadChats())
	updates := ""
	if unread > 0 {
		updates = fmt.Sprintf("   ● %d unread", unread)
	}
	title := `\m/ ` + m.displayTitle(m.chat())
	mode := m.reviewLabel()
	label := ""
	link := m.updatesLink()
	// The mobile header already provides a touch target for All chats.
	send, chats := "Enter Send", "   Tab Chats"
	if m.narrow() {
		send, chats = "", ""
	}
	hint := "/ Search   p Pin   d Delete   " + link + "   ? Help"
	switch m.focus {
	case focusChat:
		hint = "Enter Write" + chats + "   ? Help"
	case focusComposer:
		hint = send + chats
		if m.chat().Status == "working" {
			hint = "Esc Cancel" + chats
			if m.chat().Draft != "" {
				hint = "Enter Queue   Esc Cancel"
				if session.SupportsSteering(m.chat().Agent) {
					hint = "Enter Queue   Alt+Enter Steer   Esc Cancel"
				}
			} else if m.chat().Mailbox != nil {
				hint = "Ctrl+X Drop last   Esc Cancel run" + chats
			}
		} else if m.chat().Status == "waiting" {
			hint = "Esc Stop waiting" + chats
		} else if m.chat().Draft != "" {
			hint = strings.TrimSpace(send + "   Esc Clear" + chats)
		}
	case focusSearch:
		hint = "Enter Open   Esc Cancel"
	}
	if m.narrow() && unread > 0 {
		label = fmt.Sprintf("● %d", unread)
	}
	room := width - runewidth.StringWidth(label) - 1
	available := room
	if mode != "" {
		available -= runewidth.StringWidth(mode) + 2
	}
	if m.narrow() {
		hints := []string{hint, "/ Search   d Delete   " + link + "   ? Help", "d Delete   " + link + "   ? Help", link + "   ? Help", link, "? Help"}
		switch m.focus {
		case focusChat:
			hints = []string{hint, "Enter Write", "↵ Write"}
		case focusComposer:
			hints = []string{hint, ""}
			if m.chat().Status == "waiting" {
				hints = []string{hint, "Esc Stop"}
			} else if m.chat().Status == "working" && m.chat().Draft != "" {
				hints = []string{hint, "↵ Queue"}
				if session.SupportsSteering(m.chat().Agent) {
					hints = []string{hint, "↵ Queue   Alt+↵ Steer", "↵ Queue"}
				}
			} else if m.chat().Mailbox != nil {
				hints = []string{hint, "Ctrl+X Drop last", "^X Drop"}
			} else if m.chat().Status == "working" {
				hints = []string{hint, "Esc"}
			}
		case focusSearch:
			hints = []string{"Enter Open   Esc Cancel", "↵ Open   Esc Cancel"}
		}
		hint = fittingHint(available, hints...)
		if m.notice != "" {
			hint = m.notice
		}
		hint = fit(hint, max(0, available), true)
	} else if m.notice != "" {
		hint = m.notice
	}
	if m.replySuffix() != "" {
		hint = fittingHint(available, "→ Accept   Esc Clear"+chats, "→ Accept"+chats, "→ Accept")
	}
	bar := m.layout().StatusBar
	if !bar.Hints && m.notice == "" && m.focus != focusSearch {
		hint = ""
	}
	if m.focus == focusComposer && m.completion == nil {
		if m.pendingFast[m.chat().ID] {
			hint = "Checking Fast mode…"
		}
		if cmd, arg := m.chat().slashCommand(); cmd == "/loop" {
			hint = fittingHint(available, loopUsage, "/loop 5m Check CI", "/loop 5m …")
		} else if cmd == "/approval" {
			hint = m.chat().approvalCommandHint(arg, available)
		} else if cmd == "/fast" {
			switch {
			case m.pendingFast[m.chat().ID]:
				hint = "Enter Cancel /fast"
			case m.chat().Speed == session.Fast:
				hint = fittingHint(available, "Enter Disable Fast mode", "Enter Fast off", "Fast off")
			default:
				hint = fittingHint(available, "Enter Enable Fast mode · Higher usage", "Enter Fast on", "Fast on")
			}
		} else if isPinCommand(cmd) {
			if i := m.pinIndex(cmd[1:]); i >= 0 {
				hint = fit("Enter Open "+m.chats[i].Title, available, true)
			} else {
				hint = "No chat pinned to " + cmd
			}
		} else if cmd != "" {
			hint = fittingHint(available, "Enter Run "+cmd+chats, "Enter Run "+cmd, "Enter Run")
		}
	}
	if m.waitingSlash != nil {
		hint = "Loading " + session.Agents[m.chat().Agent].Name + " commands…"
	}
	if s := m.completion; s != nil {
		if s.approvals != nil {
			hint = fittingHint(width, "↑↓ Move   Enter Apply   Esc Cancel", "↵ Apply  Esc Cancel", "↵ Apply")
		} else if s.loading {
			hint = "Loading skills…"
		} else if len(s.matches) > 0 {
			count := fmt.Sprintf("%d/%d  ", s.selected+1, len(s.matches))
			hint = count + fittingHint(width-len(count), "↑↓ Move   Tab/Enter Insert   Esc Close", "↑↓ Move  ↵ Insert  Esc Close", "↵ Insert  Esc Close", "↵ Insert")
		}
	}
	if f := m.copyFeedback; f != nil && f.chatID == m.chat().ID && f.notice != "" {
		hint = f.notice
	}
	if m.chat().Approval != nil && (m.focus == focusComposer || m.focus == focusChat) {
		hint = fittingHint(room, "Ctrl+Y Allow once   Ctrl+N Deny", "^Y Allow once  ^N Deny", "^Y Yes  ^N No")
		if q := m.chat().Mailbox; q != nil {
			count := fmt.Sprintf("%d queued   ", q.Count)
			if m.focus == focusComposer {
				hint = fittingHint(room, count+"Ctrl+X Drop last   "+hint, count+hint, hint)
			} else {
				hint = fittingHint(room, count+hint, hint)
			}
		}
	} else if m.chat().Question != nil && (m.focus == focusComposer || m.focus == focusChat) {
		hint = fittingHint(room, "Ctrl+O Answer question   Esc Cancel run"+chats, "Ctrl+O Answer   Esc Cancel run", "Ctrl+O Answer")
		mode = ""
	}
	if mode != "" {
		fallback := mode
		if m.chat().Approval != nil {
			fallback = hint
		}
		hint = strings.TrimSpace(fittingHint(room, mode+" (Shift+Tab)   "+hint, mode+"  "+hint, fallback))
	}
	hintWidth := min(width, runewidth.StringWidth(hint))
	labelWidth := max(0, width-hintWidth-1)
	if bar.Fields != nil {
		if m.narrow() {
			updates = label
			if updates != "" {
				updates = "  " + updates
			}
		}
		label = strings.TrimSpace(m.footerFields(bar.Fields, labelWidth-runewidth.StringWidth(updates)) + updates)
	} else if !m.narrow() {
		// Keep the update count and shorten the title when space runs out.
		label = fit(title, labelWidth-runewidth.StringWidth(updates), true) + updates
	}
	if c != nil {
		c.put(y, inset, fit(label, labelWidth, true), "title", labelWidth, 0)
		c.put(y, inset+width-hintWidth, fit(hint, hintWidth, true), "notice", hintWidth, 0)
	}
	if i := strings.Index(hint, link); i >= 0 && m.focus == focusSidebar && m.notice == "" {
		return rect{inset + width - hintWidth + runewidth.StringWidth(hint[:i]), y, runewidth.StringWidth(link), 1}
	}
	return rect{}
}

type rect struct{ x, y, width, height int }

func (r rect) contains(x, y int) bool {
	return x >= r.x && x < r.x+r.width && y >= r.y && y < r.y+r.height
}

// Global dialogs span the terminal. Session setup dialogs stay beside the chat list.
func (m model) dialogRect(height int) rect {
	left, right := 0, m.width
	if m.form.open {
		left, right = m.conversationX(), m.conversationRight()
	}
	height = max(0, min(height, m.height-2))
	return rect{left, (m.height - height) / 2, right - left, height}
}

func (m model) notificationsRect() rect {
	return m.dialogRect(max(9, len(m.unreadChats())+6))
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
		c.put(y+2, x+3, fit("No unread chats.", width-6, true), "muted", width-6, 0)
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
		} else if chat.Question != nil {
			prefix = " ? Question  "
		}
		if chat.Status == "error" {
			prefix = " × Failed  "
		}
		if chat.Status == "cancelled" {
			prefix = " Cancelled  "
		}
		label := prefix + session.Agents[chat.Agent].Name + "  /  " + m.displayTitle(&chat)
		c.band(y+2+i, x, x+2, fit(label, width-4, true), role)
	}
	hint := "Enter Open   j/k Navigate   Esc Close"
	if runewidth.StringWidth(hint) > width-6 {
		hint = "↵ Open  j/k Move  Esc"
	}
	c.put(y+height-2, x+3, fit(hint, width-6, true), "muted", width-6, 0)
	m.dialogFrame(c, r, " Unread chats ")
}

func (m model) deleteRect() rect { return m.dialogRect(7) }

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

func (m model) quitRect() rect { return m.dialogRect(7) }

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
	for row := 1; row < r.height-1; row++ {
		c.put(r.y+row, r.x, "", "text", r.width, 0)
	}
}

func (m model) dialogFrame(c *canvas, r rect, title string) {
	x, y, width, height := r.x, r.y, r.width, r.height
	rule := strings.Repeat("─", width)
	c.put(y, x, rule, "muted", width, 0)
	c.put(y+height-1, x, rule, "muted", width, 0)
	if title != "" {
		title = fit(title, max(0, width-4), true)
		titleWidth := runewidth.StringWidth(title)
		c.put(y, x+2, title, "title", titleWidth, 0)
	}
}

func fittingHint(width int, hints ...string) string {
	for _, hint := range hints {
		if runewidth.StringWidth(hint) <= width {
			return hint
		}
	}
	return hints[len(hints)-1]
}

// dialogFooter draws the first hint that fits in the dialog's bottom border.
func (m model) dialogFooter(c *canvas, r rect, hints ...string) {
	hint := fit(fittingHint(r.width-4, hints...), max(0, r.width-4), true)
	hintWidth := runewidth.StringWidth(hint)
	c.put(r.y+r.height-1, r.x+max(2, (r.width-hintWidth)/2), hint, "muted", hintWidth, 0)
}

type helpEntry struct{ key, description string }

var helpEntries = []helpEntry{
	{"/new", "New chat"}, {"/", "Search chats and messages"},
	{"n (sidebar)", "New chat"}, {"N", "Unread chats"}, {"u", "Harness updates"},
	{"↑/↓ (new chat)", "Move between settings"}, {"← / →", "Change setting"},
	{"Enter (row)", "Next setting, then Apply or Start"},
	{"Space (setting)", "Open choices or toggle Fast / Worktree"}, {"Enter (Start)", "Start chat"},
	{"+ (new chat)", "Set harness, model and thinking level"},
	{"Type or /", "Search models in Moshpit / Harness"},
	{"Tab (new chat)", "Return to the chat list"}, {"Esc (new chat)", "Go back one level"},
	{"Tab (path)", "Complete the directory path"},
	{"d (sidebar)", "Delete selected chat"}, {"p", "Pin or unpin selected chat"},
	{"/1, /2, …", "Open a pinned chat by number"},
	{"Tab", "Switch between chat list and message input"}, {"j / k / arrows", "Select a chat"},
	{"Enter", "Open the selected chat"}, {"[ / ]", "Resize the sidebar"},
	{"i / Enter", "Edit the composer"}, {"Enter", "Send now or queue while working"},
	{"Alt+Enter", "Steer the current run"}, {"Ctrl+X", "Remove the last queued message"},
	{"Shift+Enter", "Insert a new line (also Ctrl+J)"},
	{"Paste", "Attach screenshots or long text"},
	{"Backspace", "Remove the preceding attachment or character"},
	{"→ at end", "Fill in the suggested reply"},
	{"Esc (composer)", "Clear the draft and suggestion when idle"},
	{"Shift+Tab", "Switch approval mode for this chat"},
	{"$ in composer", "Find skills, then Tab or Enter to insert"},
	{"Ctrl+O", "Review the full approval request"},
	{"Ctrl+O", "Open a pending question while writing a draft"},
	{"Enter / Esc", "Send an answer or skip the question set"},
	{"Ctrl+Y / Ctrl+N", "Allow once or deny a tool request"}, {"Esc", "Cancel the active run"},
	{"e", "Expand tool activity"}, {"g", "Show the newest message"},
	{"Ctrl+G / Ctrl+R", "Keep or revert a UI preview"},
	{"Cmd+C / Ctrl+C", "Copy selected text. Esc clears the selection."},
	{"/copy", "Copy the latest agent reply as Markdown"},
	{"/chats", "Focus the chat list"},
	{"/model", "Choose a model for the next turn"},
	{"/approval", "Choose the approval mode for this chat"},
	{"/fast", "Toggle Fast mode for Claude or Codex"},
	{"/usage", "Show token usage and cost for this chat"},
	{"/loop 5m <prompt>", "Repeat a prompt every 5 minutes"},
	{"/stop", "Stop the current run and loop"},
	{"Ctrl+K", "Copy the last code block at or above the viewport"},
	{"Ctrl+C", "Clear the draft, then press twice to exit"},
	{"Ctrl+D", "Press twice to exit and keep the draft"},
	{"/exit", "Detach this UI and keep agents running"},
	{"/quit-all", "Stop all agents, the server and every UI"},
	{"Esc", "Close a dialog"}, {"q / Esc (list)", "Quit"},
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
	lines := m.helpLines(m.dialogRect(0).width - 4)
	return m.dialogRect(len(lines) + 4), lines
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

func (m model) conversationLayout() (int, int) {
	width := max(0, m.conversationRight()-m.conversationX())
	margin := 2
	if width >= 76 {
		margin = 4
	}
	t := m.layout().Transcript
	if t.Margin != nil {
		margin = max(0, min(*t.Margin, (width-24)/2))
		if m.framed() {
			margin = max(1, margin)
		}
	}
	inner := max(1, width-margin*2)
	if t.MaxWidth != 0 && inner > t.MaxWidth {
		margin += (inner - t.MaxWidth) / 2
		inner = t.MaxWidth
	}
	return margin, inner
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

// Keep the distinguishing end of long paths and provider/model IDs.
func fitEnd(text string, width int) string {
	if n := ansi.StringWidth(text); n > width {
		return ansi.TruncateLeft(text, n-width+1, "…")
	}
	return text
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
	offset := 0
	for cell > 0 && offset < len(text) {
		cluster, width := ansi.FirstGraphemeCluster(text[offset:], ansi.GraphemeWidth)
		offset += len(cluster)
		cell -= width
	}
	return offset
}
