package tui

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"github.com/charmbracelet/x/ansi"
)

type questionLine struct {
	text, role string
	option     int // One-based. Zero is a non-interactive row.
	input      *draftRow
}

type questionButton struct {
	rect
	label string
}

type questionLayout struct {
	rect
	top                int // Includes the heading when there's room for one.
	rows               []questionLine
	first, last        int
	cursorX, cursorRow int
	back, skip, send   questionButton
}

func (m model) questionInputWidth() int {
	_, width := m.conversationLayout()
	return max(1, width-4)
}

func (d *questionForm) optionRows(width int) [][]questionLine {
	q, f := d.current()
	var options [][]questionLine
	option := func(i int, label, description string, checked bool) {
		var rows []questionLine
		mark := "○"
		if q.Multiple {
			mark = "□"
		}
		if checked {
			mark = "●"
			if q.Multiple {
				mark = "✓"
			}
		}
		prefix := fmt.Sprintf(" %d  %s  ", i+1, mark)
		indent := strings.Repeat(" ", ansi.StringWidth(prefix))
		add := func(text, role string) {
			rows = append(rows, questionLine{text: text, role: role, option: i + 1})
		}
		for _, line := range hanging(prefix, indent, approvalText(label), width-1) {
			add(line, "text")
		}
		if description != "" {
			for _, line := range hanging(indent, indent, approvalText(description), width-1) {
				add(line, "muted")
			}
		}
		options = append(options, rows)
	}
	for i, o := range q.Options {
		option(i, o.Label, o.Description, slices.Contains(f.selected, i))
	}
	if q.AllowOther && len(q.Options) != 0 {
		option(len(q.Options), "Other…", "", f.input.Draft != "" && (q.Multiple || f.choice == len(q.Options)))
	}
	return options
}

// Rendering and hit testing use the same wrapped text and scroll window.
func (m model) questionLayout(d *questionForm) questionLayout {
	margin, width := m.conversationLayout()
	l := questionLayout{rect: rect{x: m.conversationX() + margin, width: width}, cursorRow: -1}
	q, f := d.current()
	// Measure the full prompt, choices, descriptions and answer before
	// spending any spare rows on spacing or larger touch targets.
	for _, line := range wrap(approvalText(q.Text), width) {
		l.rows = append(l.rows, questionLine{text: line, role: "title"})
	}
	content := len(l.rows)
	options := d.optionRows(width)
	for _, option := range options {
		content += len(option)
	}
	var rows []draftRow
	if f.choice == len(q.Options) || q.Multiple && f.input.Draft != "" {
		rows = f.input.wrapDraft(m.questionInputWidth())
		content += len(rows)
	}

	// Let the input grow up to the last two lines of conversation. On a
	// phone the action buttons can also use the row above the status bar.
	history, available := len(m.transcriptLines()), m.transcriptHeight()
	space := available - min(history, 2)
	if m.narrow() && content+2 > space {
		available++
		space++
	}
	heading, buttonHeight := 0, 1
	// Prefer showing one more answer to scrolling for a single line.
	// For longer lists the heading also shows the visible row range.
	if content+2 <= space || content+1 > space && space >= 6 {
		heading = 1
	}
	// Don't squeeze the conversation down to two lines just for padding.
	extra := available - min(history, 6) - heading - buttonHeight - content
	if m.narrow() && available >= 18 && extra >= 2 {
		buttonHeight = 3
		extra -= 2
	}
	if available >= 15 && extra > 0 {
		l.rows = append(l.rows, questionLine{})
		extra--
	}
	optionHeight := 1
	if m.narrow() {
		for h := 2; h <= mobileRowHeight; h++ {
			padding := 0
			for _, option := range options {
				padding += max(0, h-len(option))
			}
			if padding > extra {
				break
			}
			optionHeight = h
		}
	}
	focus, end := 0, 0
	for i, option := range options {
		start := len(l.rows)
		pad := questionLine{option: i + 1, role: "text"}
		if optionHeight == 3 && len(option) == 1 {
			l.rows = append(l.rows, pad)
		}
		l.rows = append(l.rows, option...)
		if len(l.rows)-start < optionHeight {
			l.rows = append(l.rows, pad)
		}
		if i == f.choice {
			focus, end = start, len(l.rows)
		}
	}
	if len(rows) > 0 {
		if f.choice == len(q.Options) {
			i := f.input.cursorRow(rows)
			l.cursorRow = len(l.rows) + i
			l.cursorX = l.x + 2 + ansi.StringWidth(f.input.Draft[rows[i].start:f.input.Cursor])
			focus, end = l.cursorRow, l.cursorRow+1
		}
		for i, r := range rows {
			row := questionLine{text: "  " + r.text, role: "input", input: &rows[i]}
			if f.input.Draft == "" {
				row.text, row.role = "  "+approvalText(cmp.Or(q.Placeholder, "Type your answer…")), "inputMuted"
			}
			l.rows = append(l.rows, row)
		}
	}
	// Like a short draft, follow the last message until the input reaches
	// the bottom. Scrolling older messages keeps the controls in place.
	l.height = min(len(l.rows), max(1, space-heading-buttonHeight))
	l.top = m.transcriptTop() + min(history, max(0, available-heading-l.height-buttonHeight))
	l.y = l.top + heading
	l.last = len(l.rows) - l.height
	l.first = min(l.last, d.scroll)
	if d.scroll < 0 {
		l.first = max(0, min(l.last, focus, end-l.height))
	}
	l.buttons(d, buttonHeight, m.conversationRight()-m.conversationX())
	return l
}

func (d *questionForm) action() string {
	if d.page+1 < len(d.fields) {
		return "Next"
	}
	return "Send"
}

func (l *questionLayout) buttons(d *questionForm, height, paneWidth int) {
	// Use the phone's side margins before shortening a shortcut.
	skip, send := "Esc Skip", "Enter "+d.action()
	required := len(skip) + len(send) + len("[] []")
	if d.page > 0 {
		required += len("[Back] ")
	}
	if len(d.fields) > 1 && required+len(" all") <= l.width {
		skip += " all"
		required += len(" all")
	}
	if required > paneWidth {
		send = "↵ " + d.action()
		required -= len("Enter") - 1
	}
	width := min(paneWidth, max(l.width, required))
	left, y := l.x-(width-l.width)/2, l.y+l.height
	right := left + width
	room := width - 1
	if d.page > 0 {
		back := min(8, max(4, len("[Back]")+width-required))
		back -= back % 2
		l.back = questionButton{rect{left, y, back, height}, "Back"}
		room -= back + 1
	}
	a, b := ansi.StringWidth(skip), ansi.StringWidth(send)
	if room < a+b {
		skip, send = "Skip", d.action()
		a, b = len(skip), len(send)
	}
	padding := 2 * min(2, max(0, (room-a-b)/4))
	a, b = a+padding, b+padding
	l.skip = questionButton{rect{right - b - 1 - a, y, a, height}, skip}
	l.send = questionButton{rect{right - b, y, b, height}, send}
}

func (m model) questionView(c *canvas, d *questionForm, l *questionLayout) {
	if l.top < l.y {
		l.heading(c, d)
	}
	_, f := d.current()
	box := c.on(inputBG)
	x := m.conversationX()
	for y := l.y; y < l.send.y+l.send.height; y++ {
		box.put(y, x, "", "text", m.width-x, 0)
	}
	for i, row := range l.rows[l.first : l.first+l.height] {
		out, role := box, row.role
		if row.option == f.choice+1 {
			out = c.on(selectionBG)
			if m.lowColor {
				role = "selected"
			} else if role == "text" {
				role = "title"
			}
		}
		out.put(l.y+i, l.x, row.text, role, l.width, 0)
	}
	if l.top == l.y {
		if l.first > 0 {
			box.put(l.y, l.x+l.width, "↑", "accent", 1, 0)
		}
		if l.first < l.last {
			box.put(l.y+l.height-1, l.x+l.width, "↓", "accent", 1, 0)
		}
	}
	if l.cursorRow >= l.first && l.cursorRow < l.first+l.height && !d.sent {
		c.inputX, c.inputY, c.hasInput = min(l.x+l.width-1, l.cursorX), l.y+l.cursorRow-l.first, true
	}
	for _, b := range []questionButton{l.back, l.skip, l.send} {
		if b.width > 0 {
			box.mobileButton(b.x, b.y+b.height/2, b.width, b.label, b.height == 3)
		}
	}
}

func (l *questionLayout) heading(c *canvas, d *questionForm) {
	q, _ := d.current()
	title := "Question"
	if len(d.fields) > 1 {
		title += fmt.Sprintf(" %d/%d", d.page+1, len(d.fields))
	}
	if q.Multiple {
		title += " · Select any"
	}
	if q.Optional {
		title += " · Optional"
	}
	if q.Header != "" {
		title += " · " + approvalText(q.Header)
	}
	space := l.width
	if l.last > 0 {
		page := fmt.Sprintf("%d–%d/%d", l.first+1, l.first+l.height, len(l.rows))
		space -= ansi.StringWidth(page) + 1
		c.put(l.top, l.x+space+1, page, "muted", l.width-space-1, 0)
	}
	c.put(l.top, l.x, fit(title, space, true), "accent", max(0, space), 0)
}

func (l questionLayout) scroll(d *questionForm, by int) {
	d.scroll = max(0, min(l.last, l.first+by))
}

func (m *model) clickQuestion(d *questionForm, x, y int) {
	if d.sent {
		return
	}
	l := m.questionLayout(d)
	switch {
	case l.back.contains(x, y):
		d.back()
	case l.skip.contains(x, y):
		m.submitQuestion(d, true)
	case l.send.contains(x, y):
		m.submitQuestion(d, false)
	case l.contains(x, y):
		row := l.rows[l.first+y-l.y]
		if row.input != nil {
			q, f := d.current()
			f.choice = len(q.Options)
			f.input.Cursor = min(row.input.last, row.input.start+byteOffsetForCell(row.input.text, x-l.x-2))
			d.scroll = -1
		} else if row.option > 0 {
			d.choose(row.option-1, true)
			if row.option <= len(d.Questions[d.page].Options) {
				d.scroll = l.first
			}
		}
	}
}

func (d *questionForm) hint(width int, mobile bool) string {
	if d.notice != "" {
		return d.notice
	}
	q, f := d.current()
	action := d.action()
	mode := "↑↓ Choose"
	if f.choice == len(q.Options) {
		mode = "Shift+Enter New line"
	} else if q.Multiple {
		mode = "Space Toggle"
	}
	back := ""
	if d.page > 0 {
		back = "   Shift+Tab Back"
	}
	chats := "   Tab Chats"
	if mobile && action == "Send" {
		// The answer buttons already carry their own shortcuts.
		return fittingHint(width, mode+"   Esc Skip"+back, mode+"   Esc Skip", "Esc Skip")
	}
	if mobile {
		chats = ""
	}
	actions := "Enter " + action + "   Esc Skip"
	return fittingHint(width, mode+"   "+actions+back+chats,
		mode+"   "+actions+back, mode+"   "+actions, actions, "↵ "+action+"  Esc Skip")
}
