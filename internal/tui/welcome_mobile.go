package tui

import (
	"github.com/charmbracelet/x/ansi"
	"moshpit/internal/session"
)

func (m model) mobileSessionHeader(c *canvas, title string) {
	y := m.mobileTitleY()
	buttonWidth := m.mobileBackButton(c, y)
	x, room := 2, m.width-4
	if y == 0 {
		x = buttonWidth + 2
		room = m.width - x
	}
	c.put(y, x, fit(title, room, true), "title", room, 0)
}

// A phone shows all recent pairs at once. Give each up to three lines and
// leave space for the keyboard, a status message and the Start outline.
func (m model) mobileWelcomeLayout(r rect, art int) welcomeLayout {
	header := m.mobileHeaderHeight()
	n := max(1, len(m.recentChoices()))
	fastRows := 0
	if m.form.reserveFastRow() {
		fastRows = 1
	}
	available := m.statusY() - max(1, header) - art
	height := min(available, 11+3*n+3*fastRows)
	padding := max(0, (available-height)/2)
	r.y = header + padding
	top := max(1, header) + padding + art
	r.height = top + height - r.y
	l := welcomeLayout{rect: r, title: m.mobileTitleY(), project: top, footer: top + height - 1}
	if header == 0 {
		l.title = r.y + art
	}

	// Start with one line per control. Add the path, separation between
	// controls, and a taller Start button as space becomes available.
	extra := height - (4 + n + fastRows)
	l.combo = l.project + 1
	if height >= 7 {
		l.combo++
	}
	if extra >= 4 {
		l.combo++
	}
	l.worktree = l.footer - 1
	if extra >= 3 {
		l.worktree--
	}
	if extra >= 5 {
		l.footer--
		l.worktree = l.footer - 3
	}
	// Leave space for model names when the three recent choices share a
	// row. On the shortest screens put both checkboxes on a single line.
	room := l.worktree - l.combo - 1
	l.fast = l.worktree
	if fastRows != 0 && room > min(2, n) {
		l.fast -= max(1, min(3, room-2*n-1))
		room = l.fast - l.combo - 1
	}
	if room < n {
		// On very short screens the three choices share two lines.
		for i := range n {
			left, right := i*r.width/n, (i+1)*r.width/n
			l.recent[i] = rect{r.x + left, l.combo + 1, right - left, max(1, room)}
		}
	} else {
		step := min(3, room/n)
		start := l.combo + 1 + (room-step*n)/2
		for i := range n {
			l.recent[i] = rect{r.x, start + i*step, r.width, step}
		}
	}
	l.model = (l.project + l.worktree) / 2
	gap := min(4, (l.worktree-l.project)/2)
	l.harness, l.thinking = l.model-gap, l.model+gap
	return l
}

func (m *model) clickMobileWelcome(l welcomeLayout, x, y int) {
	// The animation and the gaps between footer actions are inert.
	if y < l.project || y >= l.footer || y == l.footer-1 && l.footer-l.worktree > 2 {
		return
	}
	f := &m.form
	f.more = false
	if f.previous != nil {
		switch {
		case y < l.harness-1 || y > l.thinking+1:
			return
		case y <= (l.harness+l.model)/2:
			f.field = agentField
		case !m.installed[f.agent]:
			return
		case y <= (l.model+l.thinking)/2:
			m.openModelSearch("")
			return
		default:
			f.field = thinkingField
		}
		m.openPicker()
		return
	}
	switch {
	case y < min(l.project+2, l.combo):
		f.field = projectField
		m.openPicker()
	case y < l.recent[0].y:
		m.customize()
	default:
		// Include the screen margins in the outermost targets.
		x = max(l.x, min(l.x+l.width-1, x))
		for i := range m.recentChoices() {
			if l.recent[i].contains(x, y) {
				f.field = comboField
				m.selectRecent(i)
				return
			}
		}
		if session.SupportsFastMode(f.agent) && l.fastTarget(x, y) {
			if m.fastAvailable() {
				f.field = fastField
				m.changeForm(1)
			}
		} else if y >= l.worktree-1 {
			f.field = worktreeField
			m.changeForm(1)
		}
	}
}

// The label and current value are one picker target, including the padding.
func (m model) mobilePickerRow(c *canvas, l welcomeLayout, y, field int, label, value string) {
	role, valueRole := "muted", "accent"
	if m.welcomeFocus(field) {
		role, valueRole = "focus", "focus"
	}
	if field == agentField && !m.installed[m.form.agent] {
		valueRole = "disabledSelected"
	}
	room := l.width - len(label) - 3
	if field == agentField && ansi.StringWidth(value)+4 > room {
		value = session.Agents[m.form.agent].Name + m.updateBadge(m.form.agent)
	}
	left, right := "[ ", " ]"
	if ansi.StringWidth(value)+4 > room {
		left, right = "[", "]"
	}
	if ansi.StringWidth(value)+2 > room {
		room += 2
	} else {
		label = "  " + label
	}
	c.put(y, l.x, label, role, l.width, 0)
	value = fitEnd(value, max(1, room-len(left)-len(right)))
	width := ansi.StringWidth(value) + len(left) + len(right)
	x := l.x + l.width - width
	c.put(y, x, left+value+right, valueRole, width, 0)
	if field == agentField {
		c.agentIcon(y, x+len(left))
	}
}

func (m *model) mobileSessionFields(c *canvas, l welcomeLayout) {
	f := m.form
	if f.previous != nil {
		m.mobilePickerRow(c, l, l.harness, agentField, "Harness", m.harnessChoice(f.agent))
		if !m.installed[f.agent] {
			m.unavailableHarness(c, l)
			return
		}
		value := m.modelStatus(f.agent)
		if name := m.selectedModel(); name != "" {
			value = m.modelLabel(f.agent, name)
		}
		m.mobilePickerRow(c, l, l.model, modelField, "Model", value)
		m.mobilePickerRow(c, l, l.thinking, thinkingField, "Thinking", thinkingLabel(f.thinkingLevel()))
		return
	}

	project := m.projects[f.project]
	m.mobilePickerRow(c, l, l.project, projectField, "Project", project.Name)
	if l.combo-l.project >= 2 {
		c.put(l.project+1, l.x+2, fitEnd(project.Path, l.width-2), "muted", l.width-2, 0)
	}
	c.put(l.combo, l.x+2, "Harness", "muted", 7, 0)
	moreRole := "accent"
	if (f.more || len(f.recent) == 0) && m.welcomeFocus(comboField) {
		moreRole = "selected"
	}
	c.put(l.combo, l.x+l.width-8, "[ More ]", moreRole, 8, 0)
	current := f.pairIndex(f.combo)
	for i, pair := range m.recentChoices() {
		r := l.recent[i]
		selected := current == i
		tile, nameRole, descriptionRole := c, "text", "muted"
		if selected {
			tile, nameRole, descriptionRole = c.on(selectionBG), "title", "accent"
		}
		y := r.y + (r.height-1)/2
		for row := range r.height {
			tile.put(r.y+row, r.x, "", "text", r.width, 0)
		}
		prefix := "  "
		if selected {
			prefix = "✓ "
			if m.welcomeFocus(comboField) && !f.more {
				nameRole = "focus"
			}
		}
		if r.width < l.width {
			detail := m.recentDetail(pair, r.width-1)
			name := m.fitHarness(prefix+session.Agents[pair.agent].Name, pair.agent, r.width)
			tile.put(y, r.x, name, nameRole, r.width, 0)
			if r.height > 1 {
				tile.put(y+1, r.x, fitEnd(detail, r.width-1), descriptionRole, r.width, 0)
			}
			continue
		}
		name := m.harnessChoice(pair.agent)
		nameWidth := ansi.StringWidth(name) + 2
		room := max(1, r.width-nameWidth-2)
		detail := m.recentDetail(pair, room)
		tile.put(y, r.x, prefix+name, nameRole, nameWidth, 0)
		tile.agentIcon(y, r.x+2)
		if r.height > 1 && ansi.StringWidth(detail) > room {
			tile.put(y+1, r.x+2, fitEnd(detail, r.width-3), descriptionRole, r.width-3, 0)
			continue
		}
		detail = fitEnd(detail, room)
		w := ansi.StringWidth(detail)
		tile.put(y, r.x+r.width-w-1, detail, descriptionRole, w, 0)
	}
}
