package tui

import (
	"fmt"

	"github.com/charmbracelet/x/ansi"
)

func (f sessionForm) canPick() bool {
	return f.field == projectField || f.field == modelField
}

func (m model) choiceCount() int {
	if m.form.field == projectField {
		return len(m.projects)
	}
	return len(m.models[m.form.agent])
}

func (m *model) openPicker() {
	f := &m.form
	f.picking = true
	f.choice = f.model
	if f.field == projectField {
		f.choice = f.project
	}
}

func (m *model) choose(index int) {
	if m.form.field == projectField {
		if index == -1 {
			m.form.dir = &directoryInput{selected: -1}
			m.loadDirectory("")
			return
		}
		m.form.project = index
	} else {
		m.form.model = index
	}
	m.form.picking = false
}

func (m *model) moveChoice(delta int) {
	first := 0
	if m.form.field == projectField {
		first = -1 // Pinned Add project action above the list.
	}
	m.form.choice = max(first, min(m.choiceCount()-1, m.form.choice+delta))
}

func (m *model) handlePickerKey(key string) bool {
	switch key {
	case "ctrl+c":
		return true
	case "esc", "q":
		m.form.picking = false
	case "enter":
		m.choose(m.form.choice)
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
		m.form.choice = m.choiceCount() - 1
	}
	return false
}

type pickerLayout struct {
	rect
	first, rows int
}

// The catalog may grow while open. Keep the highlighted index in view
// without keeping a second copy of the projects or model names.
func (m model) pickerLayout() pickerLayout {
	count := m.choiceCount()
	r := m.centered(64, min(19, max(8, count+5)))
	rows := min(count, max(1, r.height-5))
	first := max(0, min(count-rows, m.form.choice-rows/2))
	return pickerLayout{r, first, rows}
}

func (m *model) clickPicker(x, y int) {
	l := m.pickerLayout()
	if !l.contains(x, y) {
		m.form.picking = false
		return
	}
	if y == l.y+1 && m.form.field == projectField {
		m.choose(-1)
	} else if row := y - l.y - 2; row >= 0 && row < l.rows {
		m.choose(l.first + row)
	} else if y == l.y+l.height-2 && m.choiceCount() > l.rows {
		if x < l.x+l.width/2 {
			m.moveChoice(-l.rows)
		} else {
			m.moveChoice(l.rows)
		}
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
	if f.field == projectField {
		title = " Choose project "
		role := "accent"
		if f.choice == -1 {
			role = "focus"
		}
		label := "  + Add project"
		if f.choice == -1 {
			label = "› + Add project"
		}
		c.put(l.y+1, l.x+2, fit(label, width, true), role, width, 0)
		if width >= 24 {
			c.put(l.y+1, l.x+l.width-4, "a", role, 2, 0)
		}
	}
	for row := range l.rows {
		i := l.first + row
		var label string
		if f.field == projectField {
			label = m.projects[i].Name
		} else {
			label = m.models[f.agent][i]
			if m.isFavorite(f.agent, label) {
				label = "★ " + label
			}
		}
		prefix, role := "  ", "text"
		if i == f.choice {
			prefix, role = "› ", "focus"
		}
		c.put(l.y+2+row, l.x+2, fit(prefix+label, width, true), role, width, 0)
	}
	// Keep the distinguishing end of long paths and provider/model IDs.
	var detail string
	if f.field == projectField {
		if f.choice >= 0 {
			detail = m.projects[f.choice].Path
		}
	} else if name := m.models[f.agent][f.choice]; ansi.StringWidth(name) > width-4 {
		detail = name
	}
	if n := ansi.StringWidth(detail); n > width {
		detail = ansi.TruncateLeft(detail, n-width+1, "…")
	}
	c.put(l.y+l.height-3, l.x+2, detail, "muted", width, 0)
	if count := m.choiceCount(); count > l.rows && f.choice >= 0 {
		status := fmt.Sprintf("‹  %d / %d  ›", f.choice+1, count)
		c.put(l.y+l.height-2, l.x+max(2, (l.width-ansi.StringWidth(status))/2), status, "accent", width, 0)
	}
	m.dialogFrame(c, l.rect, title)
	m.dialogFooter(c, l.rect, " ↑↓ Move   Enter Select   Esc Cancel ", " ↵ Select  Esc Back ", " ↵ Pick  Esc ")
}
