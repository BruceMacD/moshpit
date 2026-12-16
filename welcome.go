package main

import (
	"math"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/mattn/go-runewidth"
)

type welcomeFrameMsg struct{}

func welcomeTick() tea.Cmd {
	return tea.Tick(40*time.Millisecond, func(time.Time) tea.Msg { return welcomeFrameMsg{} })
}

func (m *model) moveWelcome(direction int) {
	if m.welcomeAgent < 0 {
		return
	}
	for range agents {
		m.welcomeAgent = wrapIndex(m.welcomeAgent+direction, len(agents))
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
	m.createChat()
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

// The welcome replaces both panes until the user chooses a chat.
func (m model) welcomeLayout() (r rect, first, step int) {
	r = m.centered(56, 16)
	if r.height < 16 {
		r = m.centered(56, 13)
	}
	first = r.y + 4
	if r.height >= 13 {
		first += len(wrap("Manage your agents in one place across projects.", r.width))
	}
	step = 2
	if r.height < 13 {
		r = m.centered(56, 10)
		first, step = r.y+4, 1
	}
	if r.height < 9 {
		first = r.y + 2
	}
	if m.height >= 22 && m.width >= 24 {
		height := min(26, m.height-2)
		r = m.centered(56, height)
		first = r.y + 13
		if r.width < 47 {
			first++
		}
	}
	return
}

const (
	moshWidth  = 50
	moshHeight = 7
	moshCount  = 56
)

type moshParticle struct{ x, y, phase float64 }

var moshParticles = func() []moshParticle {
	particles := make([]moshParticle, moshCount)
	for i := range particles {
		shell := math.Sqrt((float64(i) + .5) / moshCount)
		angle := float64(i) * 2.399963229728653
		particles[i] = moshParticle{
			x:     math.Cos(angle) * shell * moshWidth / 2,
			y:     math.Sin(angle) * shell * moshHeight / 2,
			phase: float64(i*37%moshCount) / moshCount * 2 * math.Pi,
		}
	}
	return particles
}()

// Braille gives each terminal cell two by four drawing positions.
var moshBits = [2][4]rune{{0x01, 0x02, 0x04, 0x40}, {0x08, 0x10, 0x20, 0x80}}

// welcomeMosh draws subcell particles so motion does not jump a full terminal cell.
func (m model) welcomeMosh(c *canvas, r rect) {
	var field [8][256]rune
	var colors [8][256]uint8
	centerX, centerY := float64(c.width-1)/2, float64(14)/4
	scaleX := min(1, float64(r.width-4)/moshWidth)
	t := float64(m.welcomeFrame%120) / 120 * 2 * math.Pi
	for i, particle := range moshParticles {
		x := particle.x + 1.2*math.Sin(t*3+particle.phase) + .35*math.Sin(t*5+particle.phase)
		y := particle.y + .35*math.Sin(t*4+particle.phase*3)
		px := int(math.Round((centerX + x*scaleX) * 2))
		py := int(math.Round((centerY + y) * 4))
		if px < 0 || px >= c.width*2 || py < 0 || py >= 32 {
			continue
		}
		cellX, cellY := px/2, py/4
		field[cellY][cellX] |= moshBits[px%2][py%4]
		color := i % 2
		if i%3 == 0 && math.Sin(t*4+particle.phase) > -.1 {
			color = 2
		}
		colors[cellY][cellX] = uint8(color)
	}
	for y, row := range field {
		for x, dots := range row {
			if dots != 0 {
				c.put(r.y+y, x, string(0x2800+dots), "mosh", 1, int(colors[y][x]))
			}
		}
	}
}

func (m *model) clickWelcome(x, y int) {
	r, first, step := m.welcomeLayout()
	if !r.contains(x, y) {
		return
	}
	for i := range agents {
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
	if first > r.y+8 {
		m.welcomeMosh(c, r)
	}
	titleY := r.y
	if first > r.y+8 {
		titleY = r.y + 8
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
	for i, a := range agents {
		y := first + i*step
		label := a.name
		if i == claude && r.width >= 29 {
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
		c.put(y, r.x+2, a.mark, "agent", 1, i)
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
	if r.y+r.height-1 <= first+(agentCount-1)*step {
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
