package main

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/mattn/go-runewidth"
)

type styles struct {
	text     lipgloss.Style
	muted    lipgloss.Style
	accent   lipgloss.Style
	title    lipgloss.Style
	selected lipgloss.Style
	subtle   lipgloss.Style
	notice   lipgloss.Style
	agents   [4]lipgloss.Style
}

func newStyles() styles {
	return styles{
		text:     lipgloss.NewStyle().Foreground(lipgloss.Color("252")),
		muted:    lipgloss.NewStyle().Foreground(lipgloss.Color("245")),
		accent:   lipgloss.NewStyle().Foreground(lipgloss.Color("114")),
		title:    lipgloss.NewStyle().Foreground(lipgloss.Color("255")).Bold(true),
		selected: lipgloss.NewStyle().Foreground(lipgloss.Color("255")).Reverse(true),
		subtle:   lipgloss.NewStyle().Foreground(lipgloss.Color("242")).Faint(true),
		notice:   lipgloss.NewStyle().Foreground(lipgloss.Color("223")),
		agents: [4]lipgloss.Style{
			lipgloss.NewStyle().Foreground(lipgloss.Color("215")),
			lipgloss.NewStyle().Foreground(lipgloss.Color("116")),
			lipgloss.NewStyle().Foreground(lipgloss.Color("111")),
			lipgloss.NewStyle().Foreground(lipgloss.Color("183")),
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
	case "agent":
		return s.agents[agentIndex]
	default:
		return s.text
	}
}

type cell struct {
	text     string
	rendered string
}

type canvas struct {
	rows     [][]cell
	width    int
	styles   styles
	inputX   int
	inputY   int
	hasInput bool
}

func newCanvas(width, height int) *canvas {
	width, height = max(0, width), max(0, height)
	rows := make([][]cell, height)
	for i := range rows {
		rows[i] = make([]cell, width)
		for x := range width {
			rows[i][x].text = " "
		}
	}
	return &canvas{rows: rows, width: width, styles: newStyles(), inputX: -1, inputY: -1}
}

func (c *canvas) put(y, x int, text, role string, width int, agentIndex int) {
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
	text = ansi.Truncate(text, available, "")
	text += strings.Repeat(" ", available-runewidth.StringWidth(text))
	style := c.styles.role(role, agentIndex)
	column := 0
	for _, r := range text {
		charWidth := runewidth.RuneWidth(r)
		if charWidth == 0 && column > 0 {
			index := left + column - 1
			c.rows[y][index].text += string(r)
			c.rows[y][index].rendered = style.Render(c.rows[y][index].text)
			continue
		}
		if column+max(1, charWidth) > available {
			break
		}
		index := left + column
		c.rows[y][index] = cell{text: string(r), rendered: style.Render(string(r))}
		for offset := 1; offset < charWidth; offset++ {
			c.rows[y][index+offset] = cell{rendered: style.Render("")}
		}
		column += max(1, charWidth)
	}
}

func (c *canvas) String() string {
	var out strings.Builder
	for y, row := range c.rows {
		if y > 0 {
			out.WriteByte('\n')
		}
		for _, cell := range row {
			out.WriteString(cell.rendered)
		}
	}
	return out.String()
}

func (m model) View() tea.View {
	if m.width == 0 || m.height == 0 {
		return tea.View{AltScreen: true, MouseMode: tea.MouseModeCellMotion}
	}
	c := newCanvas(m.width, m.height)
	m.sidebar(c)
	m.transcript(c)
	m.composer(c)
	m.statusBar(c)
	if m.form.open {
		m.formView(c)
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
	view := tea.NewView(c.String())
	view.AltScreen = true
	view.MouseMode = tea.MouseModeCellMotion
	view.WindowTitle = "Orchestra"
	if m.focus == focusSearch {
		view.Cursor = tea.NewCursor(min(m.sidebarWidth-2, 4+runewidth.StringWidth(m.searchQuery)), 3)
	} else if m.focus == focusComposer && !m.form.open && !m.showHelp && c.hasInput {
		view.Cursor = tea.NewCursor(c.inputX, c.inputY)
	}
	return view
}

func (m model) sidebar(c *canvas) {
	width := m.sidebarWidth
	for y := 0; y < m.height-1; y++ {
		c.put(y, 0, "", "subtle", width, 0)
	}
	c.put(1, 2, "◇ orchestra", "title", width-2, 0)
	if running := m.runningCount(); running > 0 {
		label := fmt.Sprintf("%s %d running", spinnerFrames[m.spinner], running)
		c.put(1, max(13, width-runewidth.StringWidth(label)-2), label, "agent", width-13, 1)
	}
	search := m.searchQuery
	role := "muted"
	if search == "" {
		search = "Search chats"
	}
	if m.focus == focusSearch {
		role = "text"
	}
	c.put(3, 2, "/ "+fit(search, width-5, true), role, width-3, 0)
	rows := m.sidebarRows()
	if len(rows) == 0 {
		c.put(6, 2, "No matching chats", "muted", width-3, 0)
	}
	previousPinned := false
	for rowPosition, row := range rows {
		chat := m.chats[row.chatIndex]
		if m.searchQuery == "" {
			switch {
			case rowPosition == 0 && chat.pinned:
				c.put(row.y-2, 2, "PINNED", "muted", width-3, 0)
			case rowPosition > 0 && previousPinned && !chat.pinned:
				c.put(row.y-2, 2, "RECENT", "muted", width-3, 0)
			}
		}
		previousPinned = chat.pinned
		selectionRole := "text"
		if row.chatIndex == m.selected {
			selectionRole = "selected"
		}
		pin := " "
		if chat.pinned {
			pin = "⌖"
		}
		c.put(row.y, 1, " "+agents[chat.agent].mark+pin+fit(chat.title, width-5-runewidth.StringWidth(agents[chat.agent].mark), true), selectionRole, width-1, 0)
		c.put(row.y, 2, agents[chat.agent].mark, "agent", 2, chat.agent)
		c.put(row.y, 2+runewidth.StringWidth(agents[chat.agent].mark), pin, "muted", 1, 0)
		statusRole := "muted"
		status := chat.age
		switch chat.status {
		case "working":
			statusRole = "agent"
			status = spinnerFrames[m.spinner] + " " + chat.age
		}
		c.put(row.y+1, 4, agents[chat.agent].name, "muted", 9, chat.agent)
		c.put(row.y+1, 13, "· "+status, statusRole, width-16, chat.agent)
		if chat.unread {
			c.put(row.y, width-3, "●", "accent", 1, 0)
		}
	}
	shortcut := "/new"
	shortcutWidth := 4
	if m.focus == focusSidebar {
		shortcut = "n"
		shortcutWidth = 2
	}
	c.put(m.height-4, 2, "+ New chat", "accent", width-6-shortcutWidth, 0)
	c.put(m.height-4, width-2-shortcutWidth, shortcut, "muted", shortcutWidth, 0)
	role = "muted"
	if m.draggingSidebar {
		role = "accent"
	}
	for y := 0; y < m.height-1; y++ {
		c.put(y, width-1, "│", role, 1, 0)
	}
}

func (m *model) transcript(c *canvas) {
	chat := m.chat()
	x := m.sidebarWidth
	margin, inner := m.conversationLayout()
	c.put(1, x+margin, chat.title, "title", inner, 0)
	c.put(2, x+margin, agents[chat.agent].mark, "agent", inner, chat.agent)
	modelLabel := agents[chat.agent].name + "  /  " + chat.model
	if m.isFavorite(chat.agent, chat.model) {
		modelLabel += "  ★"
	}
	c.put(2, x+margin+2, modelLabel, "muted", inner-2, 0)
	status := "○ Ready"
	if chat.status == "done" {
		status = "Done"
	} else if chat.status == "error" {
		status = "Error"
	} else if chat.status == "working" {
		status = spinnerFrames[m.spinner] + " Working"
	}
	role := "success"
	if chat.status == "working" {
		role = "agent"
	}
	c.put(3, x+margin, status, role, inner, chat.agent)
	c.put(3, x+margin+runewidth.StringWidth(status)+3, "Runs independently of this view", "muted", inner-runewidth.StringWidth(status)-3, 0)
	c.put(4, x+margin, strings.Repeat("─", inner), "muted", inner, 0)

	var lines []struct {
		text string
		role string
	}
	add := func(text, role string) {
		lines = append(lines, struct {
			text string
			role string
		}{text, role})
	}
	if len(chat.messages) == 0 {
		add("", "text")
		if chat.agent == 0 {
			add("Write a prompt below. Claude Code will run in this project.", "muted")
		} else {
			add("Write a prompt below. No agent runs in this mock.", "muted")
		}
	}
	for _, message := range chat.messages {
		switch message.role {
		case "user":
			for i, row := range wrap(message.text, max(1, inner-5)) {
				prefix := "     "
				if i == 0 {
					prefix = "You  "
				}
				add(prefix+row, "title")
			}
		case "thinking":
			for i, row := range wrap(message.text, max(1, inner-19)) {
				prefix := "     "
				if i == 0 {
					prefix = "Thought process  ·  "
				}
				add(prefix+row, "subtle")
			}
		case "tool":
			add("› "+message.text, "muted")
			if m.expanded {
				add("  Tool activity · read, edit, shell", "subtle")
			}
		default:
			for _, row := range wrap(message.text, max(1, inner)) {
				add(row, "text")
			}
		}
		add("", "text")
	}
	available := max(1, m.height-11)
	m.clampScrollTo(m.maxScroll(len(lines), available))
	for i := chat.scroll; i < min(len(lines), chat.scroll+available); i++ {
		c.put(5+i-chat.scroll, x+margin, lines[i].text, lines[i].role, inner, 0)
	}
}

func (m model) composer(c *canvas) {
	chat := m.chat()
	x := m.sidebarWidth
	margin, inner := m.conversationLayout()
	y := m.composerScreenY()
	status := "●"
	if chat.status == "working" {
		status = spinnerFrames[m.spinner]
	} else if chat.status == "error" {
		status = "×"
	}
	modelLabel := agents[chat.agent].mark + " " + agents[chat.agent].name + " · " + chat.model
	if m.isFavorite(chat.agent, chat.model) {
		modelLabel = "★ " + modelLabel
	}
	workspace := chat.branch
	if chat.worktree != "Current directory" {
		workspace = chat.worktree
	}
	left := fit(status+" "+modelLabel, max(1, inner-3), true)
	leftWidth := runewidth.StringWidth(left)
	workspaceWidth := min(runewidth.StringWidth(workspace), max(0, inner-leftWidth-5))
	right := " " + fit(workspace, workspaceWidth, true) + " "
	remaining := max(1, inner-leftWidth-runewidth.StringWidth(right))
	c.put(y, x+margin, left, "muted", inner, 0)
	c.put(y, x+margin, status, "agent", 1, chat.agent)
	c.put(y, x+margin+leftWidth, strings.Repeat("─", remaining), "muted", remaining, 0)
	c.put(y, x+margin+leftWidth+remaining, right, "muted", inner-leftWidth-remaining, 0)
	placeholder := chat.draft
	role := "text"
	if placeholder == "" {
		placeholder = "Ask anything…   /new chat   /fav pairing"
		role = "muted"
	}
	available := max(1, inner-2)
	start := byteOffsetForCell(chat.draft, max(0, runewidth.StringWidth(chat.draft[:chat.cursor])-available+1))
	visible := placeholder
	if chat.draft != "" {
		visible = chat.draft[start:]
	}
	inputX := m.composerInputX()
	c.put(y+1, inputX, fit(visible, available, true), role, available, 0)
	c.inputX = inputX + runewidth.StringWidth(chat.draft[start:chat.cursor])
	c.inputY = y + 1
	c.hasInput = true
}

func (m model) composerInputX() int {
	margin, _ := m.conversationLayout()
	return m.sidebarWidth + margin + 2
}

func (m model) composerScreenY() int {
	return m.composerY() - m.chat().scroll
}

func (m *model) clampScrollTo(maximum int) {
	chat := m.chat()
	chat.scroll = max(0, min(chat.scroll, maximum))
}

func (m model) maxScroll(lines, available int) int {
	return max(0, max(lines-available, m.composerY()+4-(m.height-2)))
}

func (m model) composerY() int {
	chat := m.chat()
	_, inner := m.conversationLayout()
	y := 5
	for i, message := range chat.messages {
		width := inner
		if message.role == "user" {
			width = max(1, inner-5)
		} else if message.role == "thinking" {
			width = max(1, inner-19)
		}
		y += len(wrap(message.text, width)) + 1
		if message.role == "user" && i == len(chat.messages)-1 && chat.status == "working" {
			return y
		}
	}
	if len(chat.messages) == 0 {
		y++
	}
	return y
}

func (m model) statusBar(c *canvas) {
	label := " ORCHESTRA  /  " + m.chat().title
	if unread := len(m.unreadChats()); unread > 0 {
		label += fmt.Sprintf("   ● %d update", unread)
		if unread > 1 {
			label += "s"
		}
	}
	hint := "/ Search   p Pin   n Updates   ? Help"
	if m.focus != focusSidebar {
		hint = "Type to write   Enter Send   Esc Done"
	}
	if m.notice != "" {
		hint = m.notice
	}
	hintWidth := min(m.width-2, runewidth.StringWidth(hint))
	c.put(m.height-1, 0, fit(label, max(0, m.width-hintWidth-3), true), "title", max(0, m.width-hintWidth-2), 0)
	c.put(m.height-1, max(0, m.width-hintWidth-2), hint, "notice", hintWidth+2, 0)
}

func (m model) formView(c *canvas) {
	width := min(64, m.width-4)
	height := min(22, m.height-2)
	if width < 2 || height < 2 {
		return
	}
	x, y := max(0, (m.width-width)/2), max(0, (m.height-height)/2)
	m.dialog(c, x, y, width, height, " New session ")
	c.put(y+2, x+3, "Choose a project, harness, and workspace.", "muted", width-3, 0)
	project := m.projects[m.form.project]
	c.put(y+4, x+3, "Project", "title", width-3, 0)
	c.put(y+5, x+3, " "+project.name+"  ‹ ›", formRole(m.form.field, 0), width-6, 0)
	c.put(y+6, x+4, project.path, "muted", width-4, 0)
	c.put(y+8, x+3, "Harness", "title", width-3, 0)
	xx := x + 4
	for i, agent := range agents {
		label := "○ " + agent.name
		role := "agent"
		if i == m.form.agent {
			label = "● " + agent.name
			if m.form.field == 1 {
				role = "focus"
			}
		}
		c.put(y+9, xx, label, role, m.width-xx, i)
		xx += runewidth.StringWidth(label) + 4
	}
	selectedModel := agents[m.form.agent].models[m.form.model]
	if m.isFavorite(m.form.agent, selectedModel) {
		selectedModel = "★ " + selectedModel
	}
	c.put(y+11, x+3, "Model", "title", width-3, 0)
	c.put(y+12, x+3, " "+selectedModel+"  ‹ ›", formRole(m.form.field, 2), width-6, 0)
	c.put(y+14, x+3, "Workspace", "title", width-3, 0)
	label := "[ ] Use the current directory"
	if m.form.worktree {
		label = "[x] Create a Git worktree"
	}
	c.put(y+15, x+3, " "+label, formRole(m.form.field, 3), width-6, 0)
	c.put(y+17, x+3, " Create session  ↵", formRole(m.form.field, 4), width-6, 0)
	c.put(y+19, x+3, "A worktree gets its own branch and directory.", "muted", width-3, 0)
	c.put(y+height-1, x+max(0, (width-49)/2), " Tab Next   ← → Change   f Favorites   Esc ", "muted", width, 0)
}

func formRole(field, target int) string {
	if field == target {
		return "focus"
	}
	if target == 4 {
		return "accent"
	}
	return "text"
}

func (m model) favoritesView(c *canvas) {
	width := min(60, m.width-4)
	height := min(max(9, len(m.favorites)+6), m.height-2)
	if width < 1 || height < 1 {
		return
	}
	x, y := max(0, (m.width-width)/2), max(0, (m.height-height)/2)
	m.dialog(c, x, y, width, height, " Starred pairings ")
	if len(m.favorites) == 0 {
		c.put(y+2, x+3, "No starred pairings.", "muted", width-6, 0)
		c.put(y+3, x+3, "Use /fav in a chat to add one.", "muted", width-6, 0)
	}
	for i, favorite := range m.favorites {
		if i+5 >= height-1 {
			break
		}
		role := "text"
		if i == m.favoriteIndex {
			role = "focus"
		}
		label := agents[favorite.agent].mark + "  " + agents[favorite.agent].name + "  /  " + favorite.model
		c.put(y+2+i, x+2, label, role, width-4, 0)
	}
	c.put(y+height-2, x+3, "Enter Apply   d Remove   Esc Close", "muted", width-6, 0)
}

func (m model) notificationsView(c *canvas) {
	updates := m.unreadChats()
	width := min(60, m.width-4)
	height := min(max(9, len(updates)+6), m.height-2)
	if width < 1 || height < 1 {
		return
	}
	x, y := max(0, (m.width-width)/2), max(0, (m.height-height)/2)
	m.dialog(c, x, y, width, height, " Agent updates ")
	if len(updates) == 0 {
		c.put(y+2, x+3, "No unread updates.", "muted", width-6, 0)
		c.put(y+3, x+3, "Finished agents will appear here.", "muted", width-6, 0)
	}
	for i, chatIndex := range updates {
		if i+5 >= height-1 {
			break
		}
		role := "text"
		if i == m.notificationIndex {
			role = "focus"
		}
		chat := m.chats[chatIndex]
		label := "✓ Done  " + agents[chat.agent].name + "  /  " + chat.title
		c.put(y+2+i, x+2, label, role, width-4, 0)
	}
	c.put(y+height-2, x+3, "Enter Open   j/k Navigate   Esc Close", "muted", width-6, 0)
}

func (m model) dialog(c *canvas, x, y, width, height int, title string) {
	for row := 0; row < height; row++ {
		c.put(y+row, x, "", "text", width, 0)
	}
	c.put(y, x, "╭"+strings.Repeat("─", max(0, width-2))+"╮", "muted", width, 0)
	for row := 1; row < height-1; row++ {
		c.put(y+row, x, "│", "muted", 1, 0)
		c.put(y+row, x+width-1, "│", "muted", 1, 0)
	}
	c.put(y+height-1, x, "╰"+strings.Repeat("─", max(0, width-2))+"╯", "muted", width, 0)
	c.put(y, x+max(0, (width-runewidth.StringWidth(title))/2), title, "title", width, 0)
}

func (m model) helpView(c *canvas) {
	lines := []string{
		"Keyboard controls", "",
		"/new             New session", "/fav             Star harness/model pairing",
		"f                Open starred pairings", "/                Search chats and messages",
		"n (sidebar)      New chat", "n / u            Open agent updates",
		"Tab              Switch chats and conversation", "j / k / arrows   Select a chat",
		"Enter            Open the selected chat", "[ / ]            Resize the sidebar",
		"i / Enter        Edit the composer", "Enter            Run a mock prompt",
		"e                Expand tool activity", "g                Show the newest message",
		"Esc              Leave editing or close a dialog", "q                Quit",
		"", "Press Esc to close.",
	}
	width, height := min(60, m.width-4), min(len(lines)+2, m.height-2)
	if width < 1 || height < 1 {
		return
	}
	x, y := max(0, (m.width-width)/2), max(0, (m.height-height)/2)
	m.dialog(c, x, y, width, height, "")
	for i, text := range lines[:max(0, height-2)] {
		role := "text"
		if i == 0 {
			role = "title"
		} else if i == 1 || i == len(lines)-2 {
			role = "muted"
		}
		c.put(y+i+1, x+2, text, role, width-2, 0)
	}
}

func (m model) isFavorite(agentIndex int, modelName string) bool {
	for _, favorite := range m.favorites {
		if favorite.agent == agentIndex && favorite.model == modelName {
			return true
		}
	}
	return false
}

func (m model) conversationLayout() (int, int) {
	width := max(0, m.width-m.sidebarWidth)
	margin := 2
	if width >= 76 {
		margin = 4
	}
	return margin, max(24, width-margin*2)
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
	var rows []string
	for paragraph := range strings.SplitSeq(text, "\n") {
		if paragraph == "" {
			rows = append(rows, "")
			continue
		}
		rows = append(rows, strings.Split(ansi.Hardwrap(paragraph, width, false), "\n")...)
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
