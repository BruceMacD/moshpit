package tui

import (
	"strings"

	"github.com/charmbracelet/x/ansi"
	"moshpit/internal/session"
)

// Keep the catalog for the current token. Edits while the server is reading
// the skill directories change only the query, not the request.
type skillMenu struct {
	id, start, end  int
	query           string
	loading, accept bool
	all, matches    []session.Skill
	selected        int
}

func (m *model) matchSkills() {
	c := m.chat()
	start, end, ok := session.SkillToken(c.Draft, c.Cursor)
	if !ok {
		m.skills = nil
		return
	}
	if m.skills == nil {
		m.skills = &skillMenu{id: c.ID, loading: true}
		m.queue(session.Command{Kind: session.ListSkills, ID: c.ID})
	}
	s := m.skills
	s.start, s.end = start, end
	s.accept = false
	s.query = strings.ToLower(c.Draft[start+1 : c.Cursor])
	s.filter()
}

func (s *skillMenu) filter() {
	s.matches, s.selected = s.matches[:0], 0
	var partial []session.Skill
	for _, skill := range s.all {
		switch strings.Index(strings.ToLower(skill.Name), s.query) {
		case -1:
			continue
		case 0:
			s.matches = append(s.matches, skill)
		default:
			partial = append(partial, skill)
		}
	}
	s.matches = append(s.matches, partial...)
}

func (s *skillMenu) move(direction int) {
	if len(s.matches) > 0 {
		s.selected = wrapIndex(s.selected+direction, len(s.matches))
	}
}

func (m *model) handleSkillKey(key string) bool {
	s := m.skills
	if !s.loading && len(s.matches) == 0 {
		return false
	}
	switch key {
	case "esc":
		m.skills = nil
	case "up", "shift+tab":
		s.move(-1)
	case "down":
		s.move(1)
	case "tab", "enter":
		if s.loading {
			s.accept = true
		} else {
			m.insertSkill(s.selected)
		}
	default:
		return false
	}
	return true
}

func (m *model) insertSkill(index int) {
	s, c := m.skills, m.chat()
	before, after := c.Draft[:s.start], c.Draft[s.end:]
	before += "$" + s.matches[index].Name
	if after == "" {
		before += " "
	}
	c.Draft, c.Cursor = before+after, len(before)
	if strings.HasPrefix(after, " ") {
		c.Cursor++
	}
	m.skills = nil
}

// Use the room below a short conversation, or overlay the transcript above
// the composer. Leave the input, activity row and pane borders untouched.
func (m model) skillLayout() pickerLayout {
	s := m.skills
	margin, width := m.conversationLayout()
	y := m.composerInputY()
	_, height := m.composerWindow()
	above, below := y-2-transcriptTop, m.paneBottom()-y-height
	rows := min(6, len(s.matches), max(0, above, below))
	r := rect{x: m.conversationX() + margin, y: y + height + 1, width: width, height: rows}
	if below < rows {
		r.y = y - 2 - rows
	}
	first := max(0, min(len(s.matches)-rows, s.selected-rows/2))
	return pickerLayout{r, first, rows}
}

func (m model) skillView(c *canvas) {
	s, l := m.skills, m.skillLayout()
	visible := s.matches[l.first : l.first+l.rows]
	nameWidth := 0
	for _, skill := range visible {
		nameWidth = max(nameWidth, 3+ansi.StringWidth(skill.Name))
	}
	for i, skill := range visible {
		row, prefix, role := c.on(inputBG), "  $", "text"
		if l.first+i == s.selected {
			row, prefix, role = c.on(selectionBG), "› $", "accent"
		}
		row.put(l.y+i, l.x, fit(prefix+skill.Name, l.width, true), role, l.width, 0)
		if w := l.width - nameWidth - 2; w >= 12 {
			row.put(l.y+i, l.x+nameWidth+2, fit(skill.Description, w, true), "muted", w, 0)
		}
	}
}
