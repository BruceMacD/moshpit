package tui

import (
	"math"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/mattn/go-runewidth"
	"pit/internal/session"
)

type welcomeFrameMsg struct{}

func welcomeTick() tea.Cmd {
	return tea.Tick(40*time.Millisecond, func(time.Time) tea.Msg { return welcomeFrameMsg{} })
}

const (
	projectField = iota
	agentField
	modelField
	worktreeField
	startField
	fieldCount
)

func (m *model) openForm() {
	m.form = sessionForm{open: true}
	m.notice = ""
	for i, installed := range m.installed {
		if installed {
			m.form.agent = i
			break
		}
	}
	for _, i := range []int{session.Codex, session.Pi} {
		if m.installed[i] && !m.catalogRequested[i] {
			m.catalogRequested[i] = true
			m.queue(session.Command{Kind: session.Discover, Agent: i, Path: m.projects[0].Path})
		}
	}
}

func (m *model) selectAgent(i int) {
	if m.installed[i] && i != m.form.agent {
		m.form.agent, m.form.model = i, 0
	}
}

func (m *model) moveWelcomeRow(direction int) {
	f := &m.form
	if f.field == agentField {
		for i := f.agent + direction; i >= 0 && i < session.AgentCount; i += direction {
			if m.installed[i] {
				m.selectAgent(i)
				return
			}
		}
	}
	f.field = wrapIndex(f.field+direction, fieldCount)
}

func (m *model) changeForm(direction int) {
	f := &m.form
	switch f.field {
	case agentField:
		for step := 1; step <= session.AgentCount; step++ {
			i := wrapIndex(f.agent+direction*step, session.AgentCount)
			if m.installed[i] {
				m.selectAgent(i)
				break
			}
		}
	case projectField:
		f.project = wrapIndex(f.project+direction, len(m.projects))
	case modelField:
		f.model = wrapIndex(f.model+direction, len(m.models[f.agent]))
	case worktreeField:
		f.worktree = !f.worktree
	}
}

func (m *model) requestChat() {
	f := &m.form
	if !m.installed[f.agent] {
		return
	}
	f.creating = true
	m.queue(session.Command{Kind: session.Create, Agent: f.agent, Model: m.models[f.agent][f.model], Path: m.projects[f.project].Path, Worktree: f.worktree})
}

func (m *model) handleWelcomeKey(key string) bool {
	if m.form.picking {
		return m.handlePickerKey(key)
	}
	m.notice = ""
	switch key {
	case "ctrl+c":
		return true
	case "esc", "q":
		if len(m.chats) > 0 {
			m.form.open = false
		} else if key == "q" {
			return true
		} else {
			m.showQuit = true
		}
	case "?":
		m.showHelp = true
		m.helpScroll = 0
	case "f":
		m.openFavorites(true)
	case "n":
		m.form.field = projectField
	case "tab":
		m.form.field = (m.form.field + 1) % fieldCount
	case "shift+tab":
		m.form.field = wrapIndex(m.form.field-1, fieldCount)
	case "j", "down":
		m.moveWelcomeRow(1)
	case "k", "up":
		m.moveWelcomeRow(-1)
	case "left":
		m.changeForm(-1)
	case "right":
		m.changeForm(1)
	case "space":
		if m.form.field == startField {
			m.requestChat()
		} else {
			m.changeForm(1)
		}
	case "enter":
		switch m.form.field {
		case projectField, modelField:
			m.openPicker()
		case agentField:
			m.form.field = modelField
		case worktreeField:
			m.changeForm(1)
		case startField:
			m.requestChat()
		}
	}
	return false
}

const welcomeWidth = 56

// Use the same rows for drawing and hit testing. Reserve the controls first;
// extra height goes to the project path, spacing and the mosh pit.
type welcomeLayout struct {
	rect
	title, project, harness, first, step, model, worktree, footer int
}

func (m model) welcomeLayout() welcomeLayout {
	art := 0
	if m.showMosh() {
		art = 8
	}
	left := m.conversationX()
	room := m.width - left
	inset := 2
	if room < 40 {
		inset = 1
	}
	width := max(0, min(welcomeWidth, room-2*inset))
	r := rect{x: left + (room-width)/2, width: width}
	header := m.mobileHeaderHeight()
	available := m.height - header
	if m.showSidebar() {
		available-- // The footer spans both panes.
	}
	minimum := 9 + art
	if header > 0 {
		minimum-- // The title is already in the mobile header.
	}
	// Put any odd row inside the form, not in one of its margins.
	padding := max(panePadding, (available-20-art)/2)
	r.y, r.height = header+padding, available-2*padding
	if r.height < minimum {
		r.y, r.height = header, min(available, minimum)
	}
	h := r.height - art
	l := welcomeLayout{rect: r, title: r.y + art, footer: r.y + r.height - 1, step: 1}
	if header > 0 {
		l.title = min(2, header-1)
		h++ // The title already has its own row in the header.
	}
	if h >= 17 {
		l.step = 2
	}
	l.worktree = l.footer - 1
	if h >= 10 {
		l.worktree--
	}
	l.model = l.worktree - 1
	if h >= 19 {
		l.model--
	}
	l.first = l.model - 1 - (session.AgentCount-1)*l.step
	if h >= 14 {
		l.first-- // Leave room for the introduction before spacing out the fields.
	}
	l.harness = l.first - 1
	if h >= 20 {
		l.harness--
	}
	l.project = l.harness - 1
	if h >= 12 {
		l.project-- // project path
	}
	if h >= 15 {
		l.project--
	}
	return l
}

func (m model) showMosh() bool { return m.height >= 22 && m.width >= 24 }

const (
	crowd = iota
	pit
	lime
	ember
	moshColors
)

// Braille gives each terminal cell two by four drawing positions.
var moshBits = [2][4]rune{{0x01, 0x02, 0x04, 0x40}, {0x08, 0x10, 0x20, 0x80}}

type moshCell struct {
	dots rune
	ink  int
}

type moshField [8][welcomeWidth]moshCell

func (f *moshField) dot(x, y, ink int) {
	cell := &f[y/4][x/2]
	cell.dots |= moshBits[x%2][y%4]
	// Keep the brighter color when two people share a cell.
	cell.ink = max(cell.ink, ink)
}

func (m model) welcomeMosh(c *canvas, r rect) {
	var field moshField
	t := float64(m.welcomeFrame%320) * (2 * math.Pi / 320)
	cx := r.width - 1
	count := 2 * r.width
	for i := range count {
		// The outer crowd sways in place. Inside it, a faster circle pit
		// opens and closes as small groups surge toward the middle.
		angle := float64(i) * 2.399963229728653 // golden angle
		phase := float64(i*37%101) * (2 * math.Pi / 101)
		bounce := math.Sin(6*t + phase)
		radius := .81 + .1*math.Cos(phase) + .06*bounce
		ink := crowd
		if i%3 == 0 {
			angle += t + .12*math.Sin(3*t+phase)
			radius = .56 + .09*bounce + .06*math.Sin(3*angle-2*t)
			ink = pit
			if i%12 == 0 {
				radius -= .42 * math.Pow(.5+.5*math.Cos(3*t+phase), 4)
				ink = lime
				if i%24 == 0 {
					ink = ember
				}
			}
		} else {
			angle += .04 * math.Sin(4*t+phase)
		}
		sin, cos := math.Sincos(angle)
		x := cx + int(math.Round(float64(cx)*radius*cos))
		y := 14 + int(math.Round(14*radius*sin))
		field.dot(x, y, ink)
		if ink >= lime {
			field.dot(x, y+1, ink)
		}
	}
	for y := range field {
		for x, cell := range field[y][:r.width] {
			if cell.dots != 0 {
				c.put(r.y+y, r.x+x, string(0x2800+cell.dots), "mosh", 1, cell.ink)
			}
		}
	}
}

func (m *model) clickWelcome(x, y int) {
	if y < m.mobileHeaderHeight() {
		m.handleWelcomeKey("esc")
		return
	}
	l := m.welcomeLayout()
	if y < l.y || y >= l.y+l.height {
		return
	}
	m.notice = ""
	switch {
	case !m.narrow() && y == l.title && len(m.chats) > 0 && x >= l.x+l.width-10 && x < l.x+l.width:
		m.handleWelcomeKey("esc")
	case y >= l.first && y < l.first+session.AgentCount*l.step:
		m.form.field = agentField
		m.selectAgent((y - l.first) / l.step)
	case (y >= l.project && y < l.harness) || y == l.model || y == l.worktree:
		switch {
		case y >= l.worktree:
			m.form.field = worktreeField
		case y >= l.model:
			m.form.field = modelField
		default:
			m.form.field = projectField
		}
		if !m.form.canPick() {
			m.changeForm(1)
			return
		}
		// Only the two chevrons cycle inline. The rest of the row
		// opens the same list as Enter, including the project path.
		if y == l.project || y == l.model {
			if col := x - l.x; m.choiceCount() > 1 && col >= l.width-6 && col < l.width {
				if col < l.width-3 {
					m.changeForm(-1)
				} else {
					m.changeForm(1)
				}
				return
			}
		}
		m.openPicker()
	case y == l.footer && m.installed[m.form.agent]:
		for _, action := range m.form.welcomeActions(l.width) {
			if x >= l.x+action.x && x < l.x+action.x+runewidth.StringWidth(action.label) {
				if action.key == "start" {
					m.form.field = startField
					m.requestChat()
				} else {
					m.handleWelcomeKey(action.key)
				}
				return
			}
		}
	}
}

func (m model) welcomeView(c *canvas) {
	l := m.welcomeLayout()
	put := func(y int, text, role string) {
		c.put(y, l.x, fit(text, l.width, true), role, l.width, 0)
	}
	if m.showMosh() {
		m.welcomeMosh(c, l.rect)
	}
	if m.mobileHeaderHeight() > 0 {
		m.mobileHeader(c, "New session")
	} else {
		put(l.title, "◇  Pit  /  New session", "title")
		c.put(l.title, l.x, "◇", "accent", 1, 0)
		if len(m.chats) > 0 {
			c.put(l.title, l.x+l.width-8, "Esc Back", "muted", 8, 0)
		}
		const description = "Manage your agents in one place across projects."
		if l.project-l.title >= 3 {
			if l.width >= len(description) {
				put(l.title+1, description, "muted")
			} else if lines := wrap(description, l.width); len(lines) < l.project-l.title {
				for i, text := range lines {
					put(l.title+1+i, text, "muted")
				}
			}
		}
	}

	f := m.form
	project := m.projects[f.project]
	m.welcomeOption(c, l, l.project, projectField, "Project", project.Name, len(m.projects) > 1)
	if l.harness-l.project >= 2 {
		c.put(l.project+1, l.x+2, fit(project.Path, l.width-2, true), "muted", l.width-2, 0)
	}

	harnessFocus := m.welcomeFocus(agentField)
	headerRole := "muted"
	if harnessFocus && !m.installed[f.agent] {
		headerRole = "focus"
		c.band(l.harness, m.conversationX(), l.x, "❯", headerRole)
	}
	c.put(l.harness, l.x+2, "Harness", headerRole, 7, 0)
	c.put(l.harness, l.x+11, strings.Repeat("─", max(0, l.width-11)), headerRole, max(0, l.width-11), 0)
	for i, a := range session.Agents {
		y := l.first + i*l.step
		label := a.Name
		if i == session.Claude && l.width >= 29 {
			label = "Claude Code"
		}
		state, role := "Installed", "accent"
		if !m.installed[i] {
			state, role = "Not found", "muted"
		}
		nameRole, markRole := "text", "agent"
		if i == f.agent && m.installed[i] {
			if harnessFocus {
				c.band(y, m.conversationX(), l.x, "❯", "focus")
				nameRole, markRole, role = "focus", "focus", "focus"
			} else {
				put(y, "•", "accent")
				nameRole = "title"
			}
		}
		c.put(y, l.x+2, a.Mark, markRole, 1, i)
		if l.width < 22 {
			state = "✓"
			if !m.installed[i] {
				state = "–"
			}
		}
		w := runewidth.StringWidth(state)
		c.put(y, l.x+5, label, nameRole, max(0, l.width-6-w), 0)
		c.put(y, l.x+l.width-w, state, role, w, 0)
	}

	name := m.models[f.agent][f.model]
	if m.isFavorite(f.agent, name) {
		name = "★ " + name
	}
	if !m.installed[f.agent] {
		name = "–"
	} else if f.agent != session.Claude && !m.catalogRequested[f.agent] && f.model == 0 {
		name += " · list unavailable"
	}
	m.welcomeOption(c, l, l.model, modelField, "Model", name, len(m.models[f.agent]) > 1)
	check := "[ ] Create"
	if f.worktree {
		check = "[x] Create"
	}
	m.welcomeOption(c, l, l.worktree, worktreeField, "Worktree", check, false)
	if !m.installed[f.agent] {
		put(l.footer, "Add an agent to PATH.", "notice")
		return
	}
	if f.creating {
		label := "Creating session…"
		if f.worktree {
			label = "Creating worktree…"
		}
		put(l.footer, label, "accent")
		return
	}
	for _, a := range f.welcomeActions(l.width) {
		role := "muted"
		if a.key == "start" {
			role = "accent"
			if m.welcomeFocus(startField) {
				role = "focus"
				if a.x >= len(favoritesAction)+3 {
					c.put(l.footer, l.x+a.x-2, "❯", role, 2, 0)
				}
			}
		}
		c.put(l.footer, l.x+a.x, a.label, role, runewidth.StringWidth(a.label), 0)
	}
}

func (m model) welcomeFocus(field int) bool {
	return m.form.field == field && !m.form.picking && !m.form.creating &&
		!m.showFavorites && !m.showHelp && !m.showQuit
}

func (m model) welcomeOption(c *canvas, l welcomeLayout, y, field int, label, value string, cycle bool) {
	labelRole, valueRole := "muted", "text"
	if m.welcomeFocus(field) {
		c.band(y, m.conversationX(), l.x, "❯", "focus")
		labelRole, valueRole = "focus", "focus"
	}
	c.put(y, l.x+2, label, labelRole, 8, 0)
	right := l.x + l.width
	available := max(0, l.width-11)
	if cycle {
		available = max(0, available-6)
	}
	value = fit(value, available, true)
	if cycle {
		value += "  ‹  ›"
	}
	w := runewidth.StringWidth(value)
	c.put(y, right-w, value, valueRole, w, 0)
}

type welcomeAction struct {
	x          int
	label, key string
}

const favoritesAction = "f Favorites"

func (f sessionForm) welcomeActions(width int) []welcomeAction {
	start := "[ Start ]"
	if width < len(favoritesAction)+len(start)+1 {
		start = "Start"
	}
	if f.field == startField && width >= 30 {
		start = "[ Enter Start ]"
	}
	actions := []welcomeAction{{0, favoritesAction, "f"}, {width - len(start), start, "start"}}
	if width >= 50 {
		actions = append(actions, welcomeAction{14, "Tab Next", "tab"})
		if f.field != startField {
			hint := "Enter Select"
			switch f.field {
			case agentField:
				hint = "Enter Next"
			case worktreeField:
				hint = "Enter Toggle"
			}
			actions = append(actions, welcomeAction{25, hint, "enter"})
		}
	} else if width >= 34 {
		actions = append(actions, welcomeAction{14, "Tab", "tab"})
	}
	return actions
}
