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
				m.queue(session.Command{Kind: session.SetModel, ID: m.form.chatID, Agent: m.form.agent, Model: name})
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
	first, rows int
}

// A picker's first control is one row below its top. Line it up with
// the Harness field and keep the same footer on both project screens.
func (m model) projectLayout(count, choice int) pickerLayout {
	l := m.welcomeLayout()
	top := l.project - 1
	return layoutPicker(rect{l.x, top, l.width, l.footer - top + 1}, count, choice)
}

// The catalog may grow while open. Keep the highlighted index in view
// without keeping a second copy of the projects or model names.
func layoutPicker(r rect, count, choice int) pickerLayout {
	rows := min(count, max(1, r.height-5))
	first := max(0, min(count-rows, choice-rows/2))
	return pickerLayout{r, first, rows}
}

func (m model) pickerLayout() pickerLayout {
	count := m.choiceCount()
	if m.form.field == projectField {
		return m.projectLayout(count, m.form.choice)
	}
	height := count + 5
	if m.form.field == modelField {
		// Filtering shouldn't move the search box or the mouse targets.
		height = len(m.models[m.form.agent]) + 5
	}
	return layoutPicker(m.dialogRect(min(19, max(8, height))), count, m.form.choice)
}

func (m *model) clickPicker(x, y int) {
	l := m.pickerLayout()
	if !l.contains(x, y) {
		if !m.form.choosingProject() {
			m.form.closePicker()
		}
		return
	}
	if y == l.y+1 {
		switch m.form.field {
		case projectField:
			m.choose(-1)
		case modelField:
			m.form.browsing = false
		}
	} else if row := y - l.y - 2; row >= 0 && row < l.rows {
		m.choose(l.first + row)
	} else if y == l.y+l.height-2 && m.choiceCount() > l.rows && m.form.choice >= 0 {
		if x < l.x+l.width/2 {
			m.moveChoice(-l.rows)
		} else {
			m.moveChoice(l.rows)
		}
	}
}

func (l pickerLayout) choiceRow(c *canvas, y int, label, role string, focused bool) {
	prefix := "  "
	if focused {
		prefix, role = "› ", "focus"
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
		l.choiceRow(c, l.y+2+row, m.projects[i].Name, "text", i == choice)
	}
	if choice >= 0 {
		path := m.projects[choice].Path
		y := min(l.y+3+l.rows, l.y+l.height-3)
		c.put(y, l.x+2, fitEnd(path, l.width-2), "muted", l.width-2, 0)
	}
	m.pickerStatus(c, l)
}

func (m model) pickerStatus(c *canvas, l pickerLayout) {
	if count := m.choiceCount(); count > l.rows && m.form.choice >= 0 {
		status := fmt.Sprintf("‹  %d / %d  ›", m.form.choice+1, count)
		c.put(l.y+l.height-2, l.x+max(2, (l.width-ansi.StringWidth(status))/2), status, "accent", l.width-4, 0)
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
		if m.catalog[f.agent] == catalogLoading && l.rows < l.height-5 {
			c.put(y+1+l.rows, x, fit("Loading models…", width, true), "muted", width, 0)
		} else if l.rows == 0 {
			status := "No matching models"
			if len(m.models[f.agent]) == 0 {
				status = m.modelStatus(f.agent)
			}
			c.put(y+1, x, fit(status, width, true), "muted", width, 0)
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
		}
		prefix, role := "  ", "text"
		if i == f.choice {
			prefix, role = "› ", "focus"
		}
		if f.field == agentField {
			role = m.harnessRole(agents[i], i == f.choice)
		}
		c.band(l.y+2+row, l.x, l.x+2, fit(prefix+label, width, true), role)
		if f.field == agentField {
			c.agentIcon(l.y+2+row, l.x+4)
		}
	}
	// Keep the distinguishing end of long provider/model IDs.
	if f.field == modelField && l.rows > 0 {
		if name := m.models[f.agent][f.modelIndex(f.choice)]; ansi.StringWidth(name) > width-4 {
			c.put(l.y+l.height-3, l.x+2, fitEnd(name, width), "muted", width, 0)
		}
	}
	m.pickerStatus(c, l)
	m.dialogFrame(c, l.rect, title)
	if m.narrow() && f.browsing {
		m.dialogFooter(c, l.rect, " Tap outside to cancel ", " Tap outside ")
		return
	}
	m.dialogFooter(c, l.rect, " ↑↓ Move   Enter Select   Esc Cancel ", " ↵ Select  Esc Back ", " ↵ Pick  Esc ")
}
