package tui

import (
	"strings"

	"github.com/charmbracelet/x/ansi"
	"moshpit/internal/session"
)

type completion struct{ value, description string }

var slashCommands = []completion{
	{"/new", "Start a new session"},
	{"/copy", "Copy the latest reply as Markdown"},
	{"/chats", "Focus the chat list"},
	{"/model", "Choose a model for the next turn"},
	{"/stop", "Stop the current run"},
	{"/exit", "Detach this UI and keep agents running"},
	{"/quit-all", "Stop all agents and close Moshpit"},
}

func (c *chat) slashCommand() string {
	draft := strings.TrimSpace(c.Draft)
	for _, cmd := range slashCommands {
		if draft == cmd.value {
			return draft
		}
	}
	return ""
}

type completionMenu struct {
	id, start, end int
	matches        []completion
	selected       int
	slash          bool

	// Keep the skill catalog for the current token while the query changes.
	query           string
	loading, accept bool
	skills          []session.Skill
}

// Commands occupy the entire draft. Leave paths, arguments and completed
// commands alone so Enter retains its normal meaning in those cases.
func (c *chat) slashMenu() *completionMenu {
	if c.Cursor != len(c.Draft) {
		return nil
	}
	q := strings.TrimLeft(c.Draft, " \t")
	if !strings.HasPrefix(q, "/") {
		return nil
	}
	var matches []completion
	for _, cmd := range slashCommands {
		if cmd.value == q {
			return nil
		}
		if strings.HasPrefix(cmd.value, q) {
			matches = append(matches, cmd)
		}
	}
	if len(matches) == 0 {
		return nil
	}
	return &completionMenu{id: c.ID, start: c.Cursor - len(q), end: c.Cursor, matches: matches, slash: true}
}

func (m *model) matchCompletions() {
	c := m.chat()
	start, end, ok := session.SkillToken(c.Draft, c.Cursor)
	if !ok {
		m.completion = c.slashMenu()
		return
	}
	if m.completion == nil || m.completion.slash {
		m.completion = &completionMenu{id: c.ID, loading: true}
		m.queue(session.Command{Kind: session.ListSkills, ID: c.ID})
	}
	s := m.completion
	s.start, s.end = start, end
	s.accept = false
	s.query = strings.ToLower(c.Draft[start+1 : c.Cursor])
	s.filterSkills()
}

func (s *completionMenu) filterSkills() {
	s.matches, s.selected = s.matches[:0], 0
	var partial []completion
	for _, skill := range s.skills {
		at := strings.Index(strings.ToLower(skill.Name), s.query)
		if at < 0 {
			continue
		}
		item := completion{"$" + skill.Name, skill.Description}
		if at == 0 {
			s.matches = append(s.matches, item)
		} else {
			partial = append(partial, item)
		}
	}
	s.matches = append(s.matches, partial...)
}

func (s *completionMenu) move(direction int) {
	if len(s.matches) > 0 {
		s.selected = wrapIndex(s.selected+direction, len(s.matches))
	}
}

func (m *model) handleCompletionKey(key string) bool {
	s := m.completion
	if !s.loading && len(s.matches) == 0 {
		return false
	}
	switch key {
	case "esc":
		m.completion = nil
	case "up", "shift+tab":
		s.move(-1)
	case "down":
		s.move(1)
	case "tab", "enter":
		if s.loading {
			s.accept = true
		} else {
			m.insertCompletion(s.selected)
		}
	default:
		return false
	}
	return true
}

func (m *model) insertCompletion(index int) {
	s, c := m.completion, m.chat()
	after := c.Draft[s.end:]
	value := s.matches[index].value
	if !s.slash && after == "" {
		value += " "
	}
	c.replace(s.start, s.end, value)
	if strings.HasPrefix(after, " ") {
		c.Cursor++
	}
	m.completion = nil
}

// Use the room below a short conversation, or overlay the transcript above
// the composer. Leave the input, activity row and pane borders untouched.
func (m model) completionLayout() pickerLayout {
	s := m.completion
	margin, width := m.conversationLayout()
	y := m.composerInputY()
	_, height := m.composerWindow()
	above, below := y-2-transcriptTop, m.paneBottom()-y-height
	rows := min(len(s.matches), max(0, above, below))
	if !s.slash {
		rows = min(6, rows)
	}
	r := rect{x: m.conversationX() + margin, y: y + height + 1, width: width, height: rows}
	if below < rows {
		r.y = y - 2 - rows
	}
	first := max(0, min(len(s.matches)-rows, s.selected-rows/2))
	return pickerLayout{r, first, rows}
}

func (m model) completionView(c *canvas) {
	s, l := m.completion, m.completionLayout()
	visible := s.matches[l.first : l.first+l.rows]
	nameWidth := 0
	for _, item := range visible {
		nameWidth = max(nameWidth, 2+ansi.StringWidth(item.value))
	}
	for i, item := range visible {
		row, prefix, role := c.on(inputBG), "  ", "text"
		if l.first+i == s.selected {
			row, prefix, role = c.on(selectionBG), "› ", "accent"
		}
		row.put(l.y+i, l.x, fit(prefix+item.value, l.width, true), role, l.width, 0)
		if w := l.width - nameWidth - 2; w >= 12 {
			row.put(l.y+i, l.x+nameWidth+2, fit(item.description, w, true), "muted", w, 0)
		}
	}
}
