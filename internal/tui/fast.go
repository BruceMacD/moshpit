package tui

import (
	"slices"

	"moshpit/internal/session"
)

func (m *model) modelSupportsFast(agent int, name string) bool {
	return session.SupportsFastMode(agent) && m.installed[agent] && m.catalog[agent] == catalogReady &&
		slices.Contains(m.fastModels[agent], m.recentModel(agent, name))
}

func (m *model) toggleFast() {
	c := m.chat()
	// Turning Fast off must work even if the CLI is no longer available.
	if c.Speed == session.Fast || m.catalog[c.Agent] == catalogReady {
		m.applyFastToggle(c)
		return
	}
	if !m.installed[c.Agent] {
		m.notice = session.Agents[c.Agent].Name + " is not installed"
		return
	}
	if m.pendingFast[c.ID] {
		delete(m.pendingFast, c.ID)
		m.notice = "Fast mode cancelled"
		return
	}
	if m.pendingFast == nil {
		m.pendingFast = make(map[int]bool)
	}
	m.pendingFast[c.ID] = true
	m.requestModels(c.Agent)
}

func (m *model) applyFastToggle(c *chat) {
	if c.Speed == session.Fast || m.modelSupportsFast(c.Agent, c.Model) {
		m.queue(session.Command{Kind: session.ToggleFast, ID: c.ID, Model: c.Model, RememberSpeed: true})
		return
	}
	if c.ID != m.chat().ID || !m.editingDraft() {
		return
	}
	switch {
	case m.catalog[c.Agent] != catalogReady:
		m.notice = "Couldn't check Fast mode. Try /fast again."
	case len(m.fastModels[c.Agent]) == 0:
		m.notice = "Fast unavailable for " + session.Agents[c.Agent].Name
	case m.narrow():
		m.notice = "Use /model for Fast"
	default:
		m.notice = "Fast unavailable for this model. Use /model to switch."
	}
}

func (m *model) finishFastChecks(agent int) {
	if m.form.waitingForFast && m.form.agent == agent {
		m.form.creating, m.form.waitingForFast = false, false
		m.confirmForm()
	}
	for id := range m.pendingFast {
		if i := m.index(id); i >= 0 && m.chats[i].Agent == agent {
			delete(m.pendingFast, id)
			m.applyFastToggle(&m.chats[i])
		}
	}
}
