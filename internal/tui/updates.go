package tui

import (
	"fmt"
	"slices"
	"strings"

	"github.com/charmbracelet/x/ansi"
	"moshpit/internal/session"
)

type updateDialog struct {
	agent   int   // -1 while the list is empty
	confirm []int // Only install the releases shown for review.
	notice  string
}

func (m *model) receiveUpdates(e session.Event) {
	if e.Updates == nil {
		return
	}
	// A CLI can appear or disappear on refresh. Preserve the highlighted
	// harness even if its position in the installed-first picker changes.
	picking := m.form.picking && m.form.field == agentField
	choice := 0
	if picking {
		choice = m.harnesses()[m.form.choice]
	}
	previous, installed := m.updates, m.installed
	m.installed, m.updates = e.Installed, e.Updates
	for agent, row := range e.Updates {
		updated := row.Status == session.Updated && (previous == nil || previous[agent].Status != session.Updated)
		if installed[agent] != e.Installed[agent] || updated {
			m.catalog[agent] = catalogIdle
			m.fastModels[agent] = nil
			if agent == m.form.agent {
				m.requestFastModels()
			}
			for i := range m.chats {
				if m.chats[i].Agent == agent {
					delete(m.commands, m.chats[i].ID)
				}
			}
		}
	}
	if picking {
		m.form.choice = slices.Index(m.harnesses(), choice)
	}
	if d := m.updateDialog; d != nil {
		for _, agent := range d.confirm {
			if previous == nil || !m.hasUpdate(agent) || previous[agent] != m.updates[agent] {
				d.confirm = nil
				d.notice = "Updates changed. Review again."
				break
			}
		}
		if previous != nil {
			for agent, row := range m.updates {
				if previous[agent].Status == session.Installing && row.Status == session.CheckFailed {
					d.notice = session.Agents[agent].Name + " · " + row.Detail
				}
			}
		}
		d.selectAgent(m.updateAgents())
	}
}

func (m model) hasUpdate(agent int) bool {
	return m.updates != nil && m.installed[agent] && m.updates[agent].Pending()
}

func (m model) updateBadge(agent int) string {
	if m.hasUpdate(agent) {
		return " ↑"
	}
	return ""
}

// Keep the update marker visible even when recent pairs share a short row.
func (m model) fitHarness(label string, agent, room int) string {
	badge := m.updateBadge(agent)
	return fit(strings.TrimSuffix(label, badge), room-ansi.StringWidth(badge), true) + badge
}

func (m model) updatesLink() string {
	if count := len(m.updateAgents()); count > 0 {
		return fmt.Sprintf("u Updates (%d)", count)
	}
	return "u Updates"
}

// This line is also a touch target. It never replaces a form action or error.
func (m model) sessionUpdateHint() string {
	f := m.form
	if !f.open || f.creating || f.picking || !m.hasUpdate(f.agent) || m.welcomeLayout().footer >= m.statusY() {
		return ""
	}
	name, row := session.Agents[f.agent].Name, m.updates[f.agent]
	text := name + " " + row.Latest + " available"
	switch row.Status {
	case session.WaitingForIdle:
		text = name + " update queued"
	case session.Installing:
		text = "Updating " + name + "…"
	}
	return fittingHint(m.width-4, "↑ "+text+"   [ u Updates ]", "↑ "+text+"  [ u ]", "↑ "+name+" "+row.Latest+"  [ u ]", "↑ "+name+"  [ u ]", "[ u Updates ]")
}

func (m model) updateAgents() []int {
	var agents []int
	for agent := range session.Agents {
		if m.hasUpdate(agent) {
			agents = append(agents, agent)
		}
	}
	return agents
}

func (m model) installableUpdates() []int {
	return slices.DeleteFunc(m.updateAgents(), func(agent int) bool {
		u := m.updates[agent]
		return u.Status != session.Available || u.Command == ""
	})
}

func (d *updateDialog) selectAgent(agents []int) {
	if len(agents) == 0 {
		d.agent = -1
	} else if !slices.Contains(agents, d.agent) {
		d.agent = agents[0]
	}
}

func (m *model) openUpdates() {
	d := &updateDialog{agent: -1}
	m.updateDialog = d
	if m.form.open {
		d.agent = m.form.agent
		if m.form.picking && m.form.field == agentField {
			d.agent = m.harnesses()[m.form.choice]
		}
	}
	d.selectAgent(m.updateAgents())
}

func (m model) updateRow() session.HarnessUpdate {
	if m.updateDialog.agent < 0 {
		return session.HarnessUpdate{}
	}
	return m.updates[m.updateDialog.agent]
}

func (m model) updateList() []int {
	if targets := m.updateDialog.confirm; len(targets) > 0 {
		if len(targets) == 1 {
			return nil // A single confirmation shows the version below its title.
		}
		return targets
	}
	return m.updateAgents()
}

func (m *model) moveUpdate(by int) {
	d := m.updateDialog
	if agents := m.updateList(); len(agents) > 0 {
		d.agent = agents[max(0, min(len(agents)-1, slices.Index(agents, d.agent)+by))]
	}
}

func (m *model) updateKey(key string) {
	d, row := m.updateDialog, m.updateRow()
	if key == "esc" || key == "q" || key == "ctrl+c" {
		if len(d.confirm) > 0 {
			d.confirm = nil
		} else {
			m.updateDialog = nil
			m.requestFastModels()
		}
		return
	}
	if m.updates == nil {
		return
	}
	switch key {
	case "j", "down", "tab":
		m.moveUpdate(1)
	case "k", "up", "shift+tab":
		m.moveUpdate(-1)
	case "r":
		if len(d.confirm) == 0 {
			d.notice = ""
			m.queue(session.Command{Kind: session.CheckUpdates})
		}
	case "a":
		if len(d.confirm) == 0 {
			if targets := m.installableUpdates(); len(targets) > 0 {
				d.notice, d.confirm = "", targets
				d.selectAgent(targets)
			}
		}
	case "enter":
		switch {
		case len(d.confirm) > 0:
			// Reuse single-update validation, serialization and idle checks.
			for _, agent := range d.confirm {
				m.queue(session.Command{Kind: session.ApplyUpdate, Agent: agent, Text: m.updates[agent].Latest})
			}
			d.confirm = nil
		case row.Status == session.WaitingForIdle:
			m.queue(session.Command{Kind: session.CancelUpdate, Agent: d.agent})
		case row.Status == session.Available && row.Command != "":
			d.notice, d.confirm = "", []int{d.agent}
		}
	}
}

func (m model) updateLayout() pickerLayout {
	d := m.updateDialog
	agents := m.updateList()
	count, choice := len(agents), slices.Index(agents, d.agent)
	step := 1
	if m.narrow() && count > 0 {
		step = min(3, max(1, (m.height-5)/count))
	}
	width := min(68, m.width)
	height := min(m.height, max(7, count*step+5))
	r := rect{(m.width - width) / 2, (m.height - height) / 2, width, height}
	rows := min(count, max(1, (height-5)/step))
	first := max(0, min(count-rows, choice-rows/2))
	return pickerLayout{rect: r, listY: r.y + 1, rows: rows, rowHeight: step, first: first}
}

type updateAction struct {
	key, label string
}

func (m model) updateActions() []updateAction {
	d, row := m.updateDialog, m.updateRow()
	if m.updates == nil {
		return nil
	}
	if len(d.confirm) > 1 {
		return []updateAction{{"esc", "Cancel"}, {"enter", "Install all"}}
	}
	if len(d.confirm) == 1 {
		return []updateAction{{"esc", "Cancel"}, {"enter", "Install"}}
	}
	actions := []updateAction{{"r", "Recheck"}}
	if len(m.installableUpdates()) > 0 {
		actions = append(actions, updateAction{"a", "Update all"})
	}
	if row.Status == session.Available && row.Command != "" {
		actions = append(actions, updateAction{"enter", "Update"})
	} else if row.Status == session.WaitingForIdle {
		actions = append(actions, updateAction{"enter", "Cancel"})
	}
	return actions
}

func (m *model) clickUpdate(x, y int) {
	l, d := m.updateLayout(), m.updateDialog
	if !l.contains(x, y) || y == l.y && x >= l.x+l.width-l.updateCloseWidth() {
		m.updateKey("esc")
		return
	}
	if i, ok := l.rowAt(y); ok {
		d.agent = m.updateList()[i]
		return
	}
	if actions := m.updateActions(); len(actions) > 0 && y >= l.y+l.height-3 && y < l.y+l.height-1 {
		m.updateKey(actions[((x-l.x+1)*len(actions)-1)/l.width].key)
	}
}

func (l pickerLayout) updateCloseWidth() int {
	if l.width < 31 {
		return 5
	}
	return 10
}

func updateSummary(row session.HarnessUpdate, room int) string {
	label := "Queued"
	switch row.Status {
	case session.Available:
		return fittingHint(room, row.Version+" → "+row.Latest, "↑ "+row.Latest, "↑ Update")
	case session.Installing:
		label = "Updating…"
	}
	return fittingHint(room, row.Version+"  "+label, label)
}

func (m model) emptyUpdateMessage() string {
	if m.updates == nil {
		return "Restart the Moshpit server to check updates."
	}
	if !slices.Contains(m.installed[:], true) {
		return "No harnesses installed."
	}
	failed := false
	for _, row := range m.updates {
		switch row.Status {
		case session.Checking:
			return "Checking for updates…"
		case session.CheckFailed, session.ManualUpdate:
			failed = true
		}
	}
	if failed {
		return "Some versions could not be checked."
	}
	return "No updates available"
}

func (m model) updatesView(c *canvas) {
	l, d := m.updateLayout(), m.updateDialog
	if l.height < 6 || l.width < 10 {
		return
	}
	for _, cells := range c.rows {
		for i := range cells {
			cells[i].style = c.theme.faded(cells[i].style, 76)
		}
	}
	m.dialogBackground(c, l.rect)
	x, w := l.x+2, l.width-4
	bottom := l.y + l.height - 1
	agents, row := m.updateList(), m.updateRow()
	title, close := "Harness updates", "[ Close ]"
	detail := row.Detail
	switch {
	case len(d.confirm) > 1:
		title, close = fmt.Sprintf("Update all (%d)?", len(d.confirm)), "[ Back ]"
		detail = "Installs when idle."
	case len(d.confirm) == 1:
		name := session.Agents[d.agent].Name
		title, close = "Update "+name+"?", "[ Back ]"
		detail = fittingHint(w, "Installs when "+name+" is idle.", "Installs when idle.")
		c.put(l.listY, x, fit(row.Version+" → "+row.Latest, w, true), "title", w, 0)
	case len(agents) == 0:
		msg := m.emptyUpdateMessage()
		for i, line := range wrap(msg, w) {
			if l.listY+i >= bottom-3 {
				break
			}
			c.put(l.listY+i, x, line, "muted", w, 0)
		}
	case row.Status == session.WaitingForIdle:
		detail = "Will install when idle."
	case row.Status == session.Installing:
		detail = "New " + session.Agents[d.agent].Name + " turns will wait."
	}
	if d.notice != "" {
		detail = d.notice
	}
	if l.updateCloseWidth() == 5 {
		close = "[×]"
	}
	m.dialogFrame(c, l.rect, " "+fit(title, l.width-l.updateCloseWidth()-4, true)+" ")
	c.put(l.y, l.x+l.width-l.updateCloseWidth(), close, "muted", ansi.StringWidth(close), 0)
	for n := range l.rows {
		agent := agents[l.first+n]
		selected := agent == d.agent
		text := session.Agents[agent].Name
		state := updateSummary(m.updates[agent], w-3-ansi.StringWidth(text))
		y := l.itemY(n)
		tile, prefix, role := c, "  ", "text"
		if selected {
			tile, prefix, role = c.on(selectionBG), "› ", "focus"
			pad := (l.rowHeight - 1) / 2
			for j := y - pad; j <= y+pad; j++ {
				tile.put(j, l.x, "", role, l.width, 0)
			}
		}
		left := min(w-1, max(ansi.StringWidth(text)+3, min(16, w-ansi.StringWidth(state))))
		tile.put(y, x, fit(prefix+text, left, true), role, left, 0)
		if !selected {
			role = "accent"
		}
		tile.put(y, x+left, fit(state, w-left, true), role, w-left, 0)
	}
	if detail != "" {
		c.put(bottom-3, x, fit(detail, w, true), "notice", w, 0)
	}
	actions := m.updateActions()
	for i, action := range actions {
		left, right := i*l.width/len(actions), (i+1)*l.width/len(actions)
		room := right - left
		key := action.key
		if key == "enter" {
			key = "Enter"
		} else if key == "esc" {
			key = "Esc"
		}
		short := action.label
		if action.key == "a" {
			short = "[All]"
		}
		label := fittingHint(room-1, "[ "+key+" "+action.label+" ]", "["+key+" "+action.label+"]", "[ "+action.label+" ]", "["+action.label+"]", action.label, short)
		label = fit(label, room, true)
		c.put(bottom-1, l.x+left+(room-ansi.StringWidth(label))/2, label, "accent", ansi.StringWidth(label), 0)
	}
}
