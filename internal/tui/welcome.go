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

func (m *model) moveWelcome(direction int) {
	if m.welcomeAgent < 0 {
		return
	}
	for range session.Agents {
		m.welcomeAgent = wrapIndex(m.welcomeAgent+direction, len(session.Agents))
		if m.installed[m.welcomeAgent] {
			return
		}
	}
}

func (m *model) startWelcomeChat(agent int) {
	if agent < 0 || !m.installed[agent] {
		return
	}
	m.form = sessionForm{agent: agent}
	m.requestChat()
}

func (m *model) handleWelcomeKey(key string) bool {
	m.notice = ""
	switch key {
	case "q", "ctrl+c":
		return true
	case "esc":
		m.showQuit = true
	case "?":
		m.showHelp = true
		m.helpScroll = 0
	case "j", "down", "tab":
		m.moveWelcome(1)
	case "k", "up", "shift+tab":
		m.moveWelcome(-1)
	case "enter":
		m.startWelcomeChat(m.welcomeAgent)
	case "n":
		m.openForm()
	}
	return false
}

const welcomeWidth = 56

// The welcome replaces both panes until the user chooses a chat.
func (m model) welcomeLayout() (r rect, first, step int) {
	r = m.centered(welcomeWidth, 16)
	if r.height < 16 {
		r = m.centered(welcomeWidth, 13)
	}
	first = r.y + 4
	if r.height >= 13 {
		first += len(wrap("Manage your agents in one place across projects.", r.width))
	}
	step = 2
	if r.height < 13 {
		r = m.centered(welcomeWidth, 10)
		first, step = r.y+4, 1
	}
	if r.height < 9 {
		first = r.y + 2
	}
	if m.showMosh() {
		height := min(26, m.height-2)
		r = m.centered(welcomeWidth, height)
		first = r.y + 13
		if r.width < 47 {
			first++
		}
	}
	return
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
	r, first, step := m.welcomeLayout()
	if !r.contains(x, y) {
		return
	}
	for i := range session.Agents {
		if y == first+i*step {
			m.startWelcomeChat(i)
			return
		}
	}
	if y == r.y+r.height-1 && m.welcomeAgent >= 0 {
		for _, action := range welcomeActions(r.width) {
			if x >= r.x+action.x && x < r.x+action.x+runewidth.StringWidth(action.label) {
				m.handleWelcomeKey(action.key)
				return
			}
		}
	}
}

func (m model) welcomeView(c *canvas) {
	r, first, step := m.welcomeLayout()
	put := func(y int, text, role string) {
		c.put(y, r.x, fit(text, r.width, true), role, r.width, 0)
	}
	titleY := r.y
	if m.showMosh() {
		m.welcomeMosh(c, r)
		titleY += 8
	}
	put(titleY, "◇  Pit", "title")
	c.put(titleY, r.x, "◇", "accent", 1, 0)
	descriptionY := titleY + 1
	if r.height >= 13 {
		for i, text := range wrap("Manage your agents in one place across projects.", r.width) {
			put(descriptionY+i, text, "muted")
		}
	}
	if r.height >= 9 {
		put(first-2, "Agents  "+strings.Repeat("─", max(0, r.width-8)), "muted")
	}
	for i, a := range session.Agents {
		y := first + i*step
		label := a.Name
		if i == session.Claude && r.width >= 29 {
			label = "Claude Code"
		}
		state, role := "Installed", "accent"
		if !m.installed[i] {
			state, role = "Not found", "muted"
		}
		nameRole := "text"
		if i == m.welcomeAgent {
			put(y, "›", "accent")
			nameRole = "title"
		}
		c.put(y, r.x+2, a.Mark, "agent", 1, i)
		if r.width < 22 {
			state = "✓"
			if !m.installed[i] {
				state = "–"
			}
		}
		w := runewidth.StringWidth(state)
		c.put(y, r.x+5, label, nameRole, max(0, r.width-6-w), 0)
		c.put(y, r.x+r.width-w, state, role, w, 0)
	}
	if r.y+r.height-1 <= first+(session.AgentCount-1)*step {
		return
	}
	if m.welcomeAgent < 0 {
		hint := "Add claude, codex or pi to PATH."
		if r.width < 32 {
			hint = "Install an agent on PATH."
		}
		put(r.y+r.height-1, hint, "muted")
		return
	}
	for _, action := range welcomeActions(r.width) {
		key, _, _ := strings.Cut(action.label, " ")
		c.put(r.y+r.height-1, r.x+action.x, action.label, "muted", r.width-action.x, 0,
			styleSpan{0, runewidth.StringWidth(key), styleID("title", 0)})
	}
}

type welcomeAction struct {
	x          int
	label, key string
}

func welcomeActions(width int) []welcomeAction {
	if width < 18 {
		return []welcomeAction{{0, "↵ Start", "enter"}}
	}
	left, center, right := "↑↓ Select", "Enter Start", "n Options"
	if width < 39 {
		left, center = "↑↓ Pick", "↵ Start"
	}
	if width < 27 {
		left, center, right = "↑↓", "↵ Start", "n More"
	}
	return []welcomeAction{
		{0, left, "down"},
		{(width - runewidth.StringWidth(center)) / 2, center, "enter"},
		{width - len(right), right, "n"},
	}
}
