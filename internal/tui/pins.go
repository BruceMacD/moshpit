package tui

import (
	"slices"
	"strconv"
)

func (c *chat) pinned() bool { return c.PinNumber > 0 }

// Reserve only whole numeric commands. Paths and prompts with arguments
// still go to the harness, but a missing shortcut must never start a turn.
func isPinCommand(value string) bool {
	if len(value) < 2 || value[0] != '/' {
		return false
	}
	for _, ch := range value[1:] {
		if ch < '0' || ch > '9' {
			return false
		}
	}
	return true
}

func (m model) pinIndex(digits string) int {
	if digits == "" || digits[0] < '0' || digits[0] > '9' {
		return -1
	}
	n, err := strconv.Atoi(digits)
	if err != nil || n < 1 {
		return -1
	}
	for i := range m.chats {
		if m.chats[i].PinNumber == n {
			return i
		}
	}
	return -1
}

func (m model) pinCommands() []completion {
	var pins []*chat
	for i := range m.chats {
		if m.chats[i].pinned() {
			pins = append(pins, &m.chats[i])
		}
	}
	slices.SortFunc(pins, func(a, b *chat) int { return a.PinNumber - b.PinNumber })
	commands := make([]completion, 0, len(pins))
	for _, c := range pins {
		commands = append(commands, completion{"/" + strconv.Itoa(c.PinNumber), c.Title})
	}
	return commands
}

// A second terminal can repin or rename a chat while the picker is open.
// Keep the highlighted command and any harness results already loaded.
func (m *model) refreshPinCommands() {
	s := m.completion
	if s == nil || !s.slash || s.query != "/" {
		return
	}
	selected := s.matches[s.selected].value
	pins := m.pinCommands()
	s.matches = slices.Replace(s.matches, len(slashCommands), s.localCount, pins...)
	s.localCount = len(slashCommands) + len(pins)
	s.selected = max(0, slices.IndexFunc(s.matches, func(c completion) bool { return c.value == selected }))
}
