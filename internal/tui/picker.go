package tui

import (
	"fmt"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"moshpit/internal/session"
)

const modelSearchIcon = "🔍"

func (m model) choiceCount() int {
	switch m.form.field {
	case projectField:
		return len(m.projects)
	case agentField:
		return session.AgentCount
	case thinkingField:
		return len(session.ThinkingLevels[m.form.agent])
	default:
		if m.form.query != "" {
			return len(m.form.matches)
		}
		return len(m.models[m.form.agent])
	}
}

// Keep the catalog in its original order. Only filtered rows need a mapping
// from the visible choice to the model index used when starting a session.
func (f *sessionForm) modelIndex(choice int) int {
	if f.query != "" {
		return f.matches[choice]
	}
	return choice
}

func (m *model) matchModels(start int) {
	f := &m.form
	query := strings.ToLower(f.query)
	for i, name := range m.models[f.agent][start:] {
		if strings.Contains(strings.ToLower(name), query) || strings.Contains(strings.ToLower(m.modelLabel(f.agent, name)), query) {
			f.matches = append(f.matches, start+i)
		}
	}
}

func (m *model) filterModels(query string) {
	f := &m.form
	if query == f.query {
		return
	}
	f.query, f.matches = query, f.matches[:0]
	f.choice = f.model
	if query != "" {
		m.matchModels(0)
		f.choice = 0
	}
}

func (f *sessionForm) closePicker() {
	if f.chatID != 0 {
		*f = sessionForm{}
		return
	}
	f.picking, f.query, f.matches = false, "", nil
}

func (f *sessionForm) choosingProject() bool {
	return f.picking && f.field == projectField
}

func (f *sessionForm) acceptsModelSearch() bool {
	if f.picking {
		return f.field == modelField
	}
	return f.open && f.previous != nil
}

func thinkingLabel(level string) string {
	switch level {
	case "":
		return "Auto"
	case "xhigh":
		return "XHigh"
	default:
		return strings.ToUpper(level[:1]) + level[1:]
	}
}

// Reuse the searchable picker without opening the new-session screen.
func (m *model) openChatModels() {
	c := m.chat()
	if !m.installed[c.Agent] {
		m.notice = session.Agents[c.Agent].Name + " is not installed"
		return
	}
	name := m.recentModel(c.Agent, c.Model)
	m.addModel(c.Agent, name)
	m.form = sessionForm{
		chatID: c.ID,
		combo:  combo{agent: c.Agent, model: max(0, slices.Index(m.models[c.Agent], name))},
	}
	m.openModelSearch("")
}

// Keep the first keystroke even if the CLI hasn't returned its catalog yet.
func (m *model) openModelSearch(query string) {
	f := &m.form
	if !m.installed[f.agent] {
		return
	}
	m.requestModels(f.agent)
	f.field, f.choice, f.picking, f.more = modelField, f.model, true, false
	m.filterModels(query)
}

func (m *model) openPicker() {
	f := &m.form
	switch f.field {
	case projectField:
		f.choice = f.project
	case agentField:
		f.choice = slices.Index(m.harnesses(), f.agent)
	case modelField:
		if m.choiceCount() == 0 {
			m.requestModels(f.agent)
			return
		}
		m.openModelSearch("")
		return
	case thinkingField:
		f.choice = f.thinking
	}
	f.picking = true
}

func (m *model) choose(index int) {
	if m.form.field == projectField {
		if index == -1 {
			m.form.dir = &directoryInput{selected: -1}
			m.loadDirectory("")
			return
		}
		m.form.project = index
	} else if m.form.field == agentField {
		m.selectAgent(m.harnesses()[index])
	} else if m.form.field == thinkingField {
		m.form.thinking = index
	} else {
		m.form.model = m.form.modelIndex(index)
		if m.form.chatID != 0 {
			name := m.selectedModel()
			if name != m.chat().Model {
				cmd := session.Command{Kind: session.SetModel, ID: m.form.chatID, Agent: m.form.agent, Model: name}
				if m.chat().Speed == session.Fast && !m.fastAvailable() {
					cmd.Speed = session.Standard
				}
				m.queue(cmd)
			}
		} else if m.form.picking {
			m.fitModels()
		}
	}
	m.form.closePicker()
}

func (m *model) moveChoice(delta int) {
	first := 0
	if m.form.field == projectField {
		first = -1 // Pinned Add project action above the list.
	}
	m.form.choice = max(first, min(m.choiceCount()-1, m.form.choice+delta))
}

func (m *model) handlePickerKey(key tea.KeyPressMsg) bool {
	if m.form.field == modelField {
		query := m.form.query
		switch key.String() {
		case "backspace":
			query = query[:previousRune(query, len(query))]
		case "ctrl+w", "ctrl+backspace", "alt+backspace", "shift+backspace":
			query = query[:previousWord(query, len(query))]
		case "ctrl+u":
			query = ""
		case "space":
			query += " "
		default:
			if key.Text != "" && (key.Text != "/" || query != "") {
				query += key.Text
			}
		}
		if query != m.form.query {
			m.filterModels(query)
			return false
		}
	}
	switch key.String() {
	case "ctrl+c":
		return true
	case "esc", "q":
		m.form.closePicker()
	case "enter":
		if m.choiceCount() > 0 {
			m.choose(m.form.choice)
		}
	case "a", "+":
		if m.form.field == projectField {
			m.choose(-1)
		}
	case "up", "k", "shift+tab":
		m.moveChoice(-1)
	case "down", "j", "tab":
		m.moveChoice(1)
	case "pgup":
		m.moveChoice(-m.pickerLayout().rows)
	case "pgdown":
		m.moveChoice(m.pickerLayout().rows)
	case "home":
		m.form.choice = 0
	case "end":
		m.form.choice = max(0, m.choiceCount()-1)
	}
	return false
}

type pickerLayout struct {
	rect
	first, rows      int
	listY, rowHeight int
	mobile           bool
}

// A picker's first control is one row below its top. Line it up with
// the Project field and keep the same footer on both project screens.
func (m model) projectLayout(count, choice int) pickerLayout {
	l := m.welcomeLayout()
	top := l.project - 1
	return m.layoutPicker(rect{l.x, top, l.width, l.footer - top + 1}, count, choice)
}

// The catalog may grow while open. Keep the highlighted index in view
// without keeping a second copy of the projects or model names.
func (m model) layoutPicker(r rect, count, choice int) pickerLayout {
	room, rowHeight := max(1, r.height-5), 1
	listY := r.y + 2
	mobile := m.form.open && m.narrow()
	if m.form.dir != nil {
		// The folder status goes above the list in place of a preview below.
		listY++
	} else if mobile && room >= 9 && (m.form.field == projectField || m.form.field == modelField) {
		// Let taps just below Add project or Search reach that control.
		listY++
		room--
	}
	if mobile {
		// Keep the same touch targets as the catalog or search results change.
		if room >= 21 {
			rowHeight = 3
		} else if room >= 8 {
			rowHeight = 2
		}
	}
	rows := min(count, room/rowHeight)
	first := max(0, min(count-rows, choice-rows/2))
	return pickerLayout{rect: r, first: first, rows: rows, listY: listY, rowHeight: rowHeight, mobile: mobile}
}

func (l pickerLayout) rowAt(y int) (int, bool) {
	offset := y - l.listY
	return l.first + offset/l.rowHeight, offset >= 0 && offset < l.rows*l.rowHeight
}

func (l pickerLayout) itemY(row int) int {
	return l.listY + row*l.rowHeight + (l.rowHeight-1)/2
}

func (l pickerLayout) marker() string {
	if l.mobile {
		return "● "
	}
	return "› "
}

func (m model) pickerLayout() pickerLayout {
	count := m.choiceCount()
	if m.form.field == projectField {
		return m.projectLayout(count, m.form.choice)
	}
	if m.form.open && m.narrow() {
		top := m.mobileHeaderHeight() - 1
		return m.layoutPicker(rect{0, top, m.width, m.height - top}, count, m.form.choice)
	}
	total := count
	if m.form.field == modelField {
		// Filtering shouldn't move the search box or the mouse targets.
		total = len(m.models[m.form.agent])
	}
	height := min(19, max(8, total+5))
	return m.layoutPicker(m.dialogRect(height), count, m.form.choice)
}

func (m *model) clickPicker(x, y int) {
	l := m.pickerLayout()
	if !l.contains(x, y) || l.mobile && y == l.y {
		if !m.form.choosingProject() {
			m.form.closePicker()
		}
		return
	}
	if y > l.y && y < l.listY {
		switch m.form.field {
		case projectField:
			m.choose(-1)
		case modelField:
			m.form.browsing = false
		}
	} else if i, ok := l.rowAt(y); ok {
		m.choose(i)
	} else if y == l.y+l.height-2 || l.mobile && !m.form.choosingProject() && y == l.y+l.height-1 {
		if l.mobile {
			m.form.choice = l.pageChoice(x, m.choiceCount(), m.form.choice)
		} else if m.choiceCount() > l.rows && m.form.choice >= 0 {
			if x < l.x+l.width/2 {
				m.moveChoice(-l.rows)
			} else {
				m.moveChoice(l.rows)
			}
		}
	}
}

// The left and right halves of the paging row move by a full screen
// of choices. Keep the highlighted item unchanged at either boundary.
func (l pickerLayout) pageChoice(x, count, current int) int {
	if x < l.x+l.width/2 {
		if l.first > 0 {
			return max(0, l.first-l.rows+l.rows/2)
		}
	} else if l.first+l.rows < count {
		return min(count-1, l.first+l.rows+l.rows/2)
	}
	return current
}

func (l pickerLayout) choiceRow(c *canvas, y int, label, role string, focused bool) {
	prefix := "  "
	if focused {
		prefix, role = l.marker(), "focus"
	}
	c.put(y, l.x, fit(prefix+label, l.width, true), role, l.width, 0)
}

func (m model) projectView(c *canvas) {
	l := m.pickerLayout()
	choice := m.form.choice
	label := "+ Add project"
	if l.width >= 20 && !m.narrow() {
		label += strings.Repeat(" ", l.width-len(label)-3) + "a"
	}
	l.choiceRow(c, l.y+1, label, "accent", choice == -1)
	for row := range l.rows {
		i := l.first + row
		l.choiceRow(c, l.itemY(row), m.projects[i].Name, "text", i == choice)
	}
	if choice >= 0 {
		path := m.projects[choice].Path
		y := min(l.listY+1+l.rows*l.rowHeight, l.y+l.height-3)
		c.put(y, l.x+2, fitEnd(path, l.width-2), "muted", l.width-2, 0)
	}
	m.pickerStatus(c, l)
}

func (m model) pickerStatus(c *canvas, l pickerLayout) {
	count := m.choiceCount()
	if count <= l.rows {
		return
	}
	if l.mobile {
		l.pageButtons(c, count)
	} else if m.form.choice >= 0 {
		status := fmt.Sprintf("‹  %d / %d  ›", m.form.choice+1, count)
		c.put(l.y+l.height-2, l.x+max(2, (l.width-ansi.StringWidth(status))/2), status, "accent", l.width-4, 0)
	}
}

func (l pickerLayout) pageButtons(c *canvas, count int) {
	y := l.y + l.height - 2
	pad := min(2, max(0, (l.width-18)/2))
	if l.first > 0 {
		c.mobileButton(l.x+pad, y, 8, "Prev", false)
	}
	if l.first+l.rows < count {
		c.mobileButton(l.x+l.width-8-pad, y, 8, "Next", false)
	}
	label := fmt.Sprintf("%d–%d / %d", l.first+1, l.first+l.rows, count)
	if w := ansi.StringWidth(label); w+18+2*pad <= l.width {
		c.put(y, l.x+(l.width-w)/2, label, "muted", w, 0)
	}
}

func (m model) pickerView(c *canvas) {
	l := m.pickerLayout()
	if l.width < 8 || l.height < 6 {
		return
	}
	m.dialogBackground(c, l.rect)
	width := l.width - 4
	f := m.form
	title := " Choose model "
	if f.chatID != 0 {
		title = " Choose model for next turn "
	}
	var agents []int
	if f.field == modelField {
		x, y := l.x+2, l.y+1
		inset := ansi.StringWidth(modelSearchIcon) + 1
		room := width - inset
		start := byteOffsetForCell(f.query, ansi.StringWidth(f.query)-room+1)
		visible := f.query[start:]
		c.hasInput, c.inputX, c.inputY = true, x+inset+ansi.StringWidth(visible), y
		c.put(y, x, modelSearchIcon, "accent", inset, 0)
		if f.query == "" {
			c.put(y, x+inset, fit("Search models", room, true), "muted", room, 0)
		} else {
			c.put(y, x+inset, visible, "text", room, 0)
		}
		if bottom := l.listY + l.rows*l.rowHeight; m.catalog[f.agent] == catalogLoading && bottom < l.y+l.height-3 {
			c.put(bottom, x, fit("Loading models…", width, true), "muted", width, 0)
		} else if l.rows == 0 {
			status := "No matching models"
			if len(m.models[f.agent]) == 0 {
				status = m.modelStatus(f.agent)
			}
			c.put(l.listY, x, fit(status, width, true), "muted", width, 0)
		}
	} else if f.field == agentField {
		title = " Choose harness "
		agents = m.harnesses()
	} else if f.field == thinkingField {
		title = " Thinking level "
	}
	for row := range l.rows {
		i := l.first + row
		var label string
		if f.field == agentField {
			label = harnessLabel(agents[i], l.width)
			if badge := m.updateBadge(agents[i]); badge != "" {
				label += fittingHint(width-2-ansi.StringWidth(label), badge+" "+m.updates[agents[i]].Latest, badge)
			}
		} else if f.field == thinkingField {
			label = thinkingLabel(session.ThinkingLevels[f.agent][i])
		} else {
			id := m.models[f.agent][f.modelIndex(i)]
			label = m.modelLabel(f.agent, id)
			if label != id && ansi.StringWidth(label)+ansi.StringWidth(id)+4 <= width {
				label += "  " + id
			}
			if f.chatID != 0 && id == m.recentModel(f.agent, m.chat().Model) && ansi.StringWidth(label)+12 <= width {
				label += " (current)"
			}
			if slices.Contains(m.fastModels[f.agent], id) && len(m.fastModels[f.agent]) < len(m.models[f.agent]) {
				label += fittingHint(width-2-ansi.StringWidth(label), " · Fast available", " · Fast", "")
			}
		}
		prefix, role := "  ", "text"
		if i == f.choice {
			prefix, role = l.marker(), "focus"
		}
		if f.field == agentField {
			role = m.harnessRole(agents[i], i == f.choice)
		}
		y := l.itemY(row)
		if i == f.choice && l.rowHeight == 3 {
			c.band(y-1, l.x, l.x, "", role)
			c.band(y+1, l.x, l.x, "", role)
		}
		c.band(y, l.x, l.x+2, fit(prefix+label, width, true), role)
		if f.field == agentField {
			c.agentIcon(y, l.x+4)
		}
	}
	// Keep the distinguishing end of long provider/model IDs.
	if f.field == modelField && l.rows > 0 {
		if name := m.models[f.agent][f.modelIndex(f.choice)]; ansi.StringWidth(name) > width-4 {
			c.put(l.y+l.height-3, l.x+2, fitEnd(name, width), "muted", width, 0)
		}
	}
	m.pickerStatus(c, l)
	if l.mobile {
		m.mobileSessionHeader(c, strings.TrimSpace(title))
		return
	}
	m.dialogFrame(c, l.rect, title)
	if m.narrow() && f.browsing {
		m.dialogFooter(c, l.rect, " Tap outside to cancel ", " Tap outside ")
		return
	}
	m.dialogFooter(c, l.rect, " ↑↓ Move   Enter Select   Esc Cancel ", " ↵ Select  Esc Back ", " ↵ Pick  Esc ")
}
