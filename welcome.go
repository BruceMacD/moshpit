package main

import (
	"strings"

	"github.com/mattn/go-runewidth"
)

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
	return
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
	put(r.y, "◇  Pit", "title")
	c.put(r.y, r.x, "◇", "accent", 1, 0)
	if r.height >= 13 {
		for i, text := range wrap("Manage your agents in one place across projects.", r.width) {
			put(r.y+1+i, text, "muted")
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
