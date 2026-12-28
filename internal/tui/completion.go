package tui

import (
	"errors"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/charmbracelet/x/ansi"
	"moshpit/internal/session"
)

type completion struct{ value, description string }

var slashCommands = []completion{
	{"/new", "Start a new session"},
	{"/copy", "Copy the latest reply as Markdown"},
	{"/chats", "Focus the chat list"},
	{"/model", "Choose a model for the next turn"},
	{"/approval", "Choose the approval mode for this chat"},
	{"/fast", "Toggle Fast mode and remember the choice"},
	{"/usage", "Show token usage and cost for this chat"},
	{"/loop", "Repeat a prompt, e.g. /loop 5m Check CI"},
	{"/stop", "Stop the current run and loop"},
	{"/exit", "Detach this UI and keep agents running"},
	{"/quit-all", "Stop all agents and close Moshpit"},
}

// Leave a harness's own /fast command available outside Claude and Codex.
var slashCommandsWithoutFast = slices.DeleteFunc(slices.Clone(slashCommands), func(cmd completion) bool {
	return cmd.value == "/fast"
})

func (c *chat) localCommands() []completion {
	if session.SupportsFastMode(c.Agent) {
		return slashCommands
	}
	return slashCommandsWithoutFast
}

const loopUsage = "/loop <interval> <prompt>  ·  /loop 5m Check CI"

// Parse the visible draft before expanding any pasted text. A command
// inside a text attachment must never start recurring turns.
func loopArgs(draft string) (interval time.Duration, start int, err error) {
	args, ok := strings.CutPrefix(strings.TrimLeftFunc(draft, unicode.IsSpace), "/loop")
	if !ok || (args != "" && strings.IndexFunc(args, unicode.IsSpace) != 0) {
		return 0, 0, nil
	}
	args = strings.TrimLeftFunc(args, unicode.IsSpace)
	end := strings.IndexFunc(args, unicode.IsSpace)
	if end < 0 || strings.TrimSpace(args[end:]) == "" {
		return 0, 0, errors.New(loopUsage)
	}
	interval, err = time.ParseDuration(args[:end])
	if err != nil || interval < time.Second {
		return 0, 0, errors.New("Use an interval of at least 1s, e.g. /loop 5m Check CI")
	}
	return interval, len(draft) - len(strings.TrimLeftFunc(args[end:], unicode.IsSpace)), nil
}

func (c *chat) slashCommand() (command, arg string) {
	draft := strings.TrimSpace(c.Draft)
	if rest, ok := strings.CutPrefix(draft, "/approval"); ok && strings.IndexFunc(rest, unicode.IsSpace) == 0 {
		return "/approval", strings.TrimSpace(rest)
	}
	if c.localCommand(draft) {
		return draft, ""
	}
	return "", ""
}

func (c *chat) localCommand(value string) bool {
	if isPinCommand(value) {
		return true
	}
	for _, cmd := range c.localCommands() {
		if value == cmd.value {
			return true
		}
	}
	return false
}

type commandCatalog struct {
	entries []completion
	expires time.Time // Zero while the lookup is in flight.
}

func (m *model) chatCommands(id int) commandCatalog {
	if catalog, ok := m.commands[id]; ok && (catalog.expires.IsZero() || time.Now().Before(catalog.expires)) {
		return catalog
	}
	if m.commands == nil {
		m.commands = make(map[int]commandCatalog)
	}
	m.commands[id] = commandCatalog{}
	m.queue(session.Command{Kind: session.ListCommands, ID: id})
	return m.commands[id]
}

type completionMenu struct {
	id, start, end       int
	matches              []completion
	selected             int
	slash                bool
	approvals            []approvalOption
	pinStart, localCount int

	query           string
	loading, accept bool
	// Keep the skill catalog for the current token while the query changes.
	skills []session.Skill
}

// Commands occupy the entire draft. Leave paths, arguments and completed
// commands alone so Enter retains its normal meaning in those cases.
func (m *model) slashMenu() *completionMenu {
	c := m.chat()
	if c.Cursor != len(c.Draft) {
		return nil
	}
	q := strings.TrimLeft(c.Draft, " \t")
	if !strings.HasPrefix(q, "/") || isPinCommand(q) || strings.Contains(q[1:], "/") || strings.IndexFunc(q, unicode.IsSpace) >= 0 {
		return nil
	}
	s := &completionMenu{id: c.ID, start: c.Cursor - len(q), end: c.Cursor, slash: true, query: q}
	if !s.matchCommands(c.localCommands()) {
		return nil
	}
	if q == "/" {
		s.pinStart = len(s.matches)
		s.matches = append(s.matches, m.pinCommands()...)
	}
	s.localCount = len(s.matches)
	if c.Agent == session.Claude || c.Agent == session.Pi || c.Agent == session.OMP {
		catalog := m.chatCommands(c.ID)
		if catalog.expires.IsZero() && len(s.matches) == 0 {
			// A prefix with no visible choices is still a normal prompt.
			// Remember it for the response without intercepting Enter.
			m.waitingSlash = s
		}
		if !s.matchCommands(catalog.entries) {
			return nil
		}
	}
	if len(s.matches) == 0 {
		return nil
	}
	return s
}

// Return false on an exact match so Enter submits the completed command,
// even when another command starts with the same name.
func (s *completionMenu) matchCommands(commands []completion) bool {
	for _, cmd := range commands {
		if cmd.value == s.query {
			return false
		}
		if strings.HasPrefix(cmd.value, s.query) {
			s.matches = append(s.matches, cmd)
		}
	}
	return true
}

func (m *model) receiveCommands(e session.Event) {
	catalog, ok := m.commands[e.ID]
	i := m.index(e.ID)
	if !ok || !catalog.expires.IsZero() || i < 0 {
		return
	}
	for _, cmd := range e.Commands {
		if value := "/" + cmd.Name; !m.chats[i].localCommand(value) {
			catalog.entries = append(catalog.entries, completion{value, cmd.Description})
		}
	}
	catalog.expires = time.Now().Add(time.Minute)
	if e.Notice != "" {
		catalog.expires = time.Now().Add(5 * time.Second)
	}
	m.commands[e.ID] = catalog
	// Keep the local selection and never reopen a dismissed menu.
	s := m.completion
	if p := m.waitingSlash; p != nil && p.id == e.ID {
		s, m.waitingSlash = p, nil
	}
	if s == nil || !s.slash || s.approvals != nil || s.id != e.ID {
		return
	}
	c := m.chat()
	if c.ID != s.id || c.Cursor != s.end || c.Cursor != len(c.Draft) || c.Draft[s.start:] != s.query ||
		!s.matchCommands(catalog.entries) || len(s.matches) == 0 {
		m.completion = nil
		return
	}
	m.completion = s
	if s.accept {
		m.insertCompletion(s.selected)
	}
}

func (m *model) matchCompletions() {
	m.waitingSlash = nil
	c := m.chat()
	start, end, ok := session.SkillToken(c.Draft, c.Cursor)
	if !ok {
		m.completion = m.slashMenu()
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
		if key == "tab" && s.approvals != nil {
			s.move(1)
		} else if s.loading {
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
	if s.approvals != nil {
		m.setApprovalMode(s.approvals[index].mode)
		m.completion = nil
		return
	}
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

// Prefer space outside the composer. When a draft fills the pane, show
// results beside the current line without covering the caret.
func (m model) completionLayout() pickerLayout {
	s := m.completion
	margin, width := m.conversationLayout()
	y := m.composerInputY()
	top, bottom := y-2, y+m.composerHeight()+1
	if top <= m.transcriptTop() && bottom > m.paneBottom() {
		cursor := m.composerLayout().cursorY
		top, bottom = cursor, cursor+1
	}
	above, below := top-m.transcriptTop(), m.paneBottom()-bottom+1
	rows := min(len(s.matches), max(0, above, below))
	if s.slash {
		rows = min(len(slashCommands)+1, rows)
	} else {
		rows = min(6, rows)
	}
	r := rect{x: m.conversationX() + margin, y: bottom, width: width, height: rows}
	if below < rows {
		r.y = top - rows
	}
	first := max(0, min(len(s.matches)-rows, s.selected-rows/2))
	return pickerLayout{rect: r, first: first, rows: rows, rowHeight: 1}
}

func (m model) completionView(c *canvas) {
	s, l := m.completion, m.completionLayout()
	visible := s.matches[l.first : l.first+l.rows]
	nameWidth := 0
	for _, item := range visible {
		nameWidth = max(nameWidth, 2+ansi.StringWidth(item.value))
	}
	if s.approvals != nil {
		nameWidth += 2 // Allow for the check mark on the current mode.
	}
	for i, item := range visible {
		row, prefix, role := c.on(inputBG), "  ", "text"
		if l.first+i == s.selected {
			row, prefix, role = c.on(selectionBG), "› ", "accent"
		}
		if s.approvals != nil && s.approvals[l.first+i].mode == m.chat().ApprovalMode {
			item.value += " ✓"
		}
		row.put(l.y+i, l.x, fit(prefix+item.value, l.width, true), role, l.width, 0)
		x, w := l.x+nameWidth+2, l.width-nameWidth-2
		if s.slash && l.first+i >= s.localCount && w >= 2 {
			agent := m.chat().Agent
			row.put(l.y+i, x, session.Agents[agent].Mark, "agent", 2, agent)
			row.agentIcon(l.y+i, x)
			x, w = x+3, w-3
		}
		if w >= 12 {
			row.put(l.y+i, x, fit(item.description, w, true), "muted", w, 0)
		}
	}
}
