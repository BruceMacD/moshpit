package tui

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	"moshpit/internal/session"
)

// A press is a pending click until the pointer moves. Keep the selected
// pane stable while new output arrives, including between release and copy.
type textSelection struct {
	down         bool
	anchor, head tea.Mouse
	bounds       rect
	frame        *canvas
	wraps        map[int]softWrap
	from, to     int // Byte range for a selection within the composer draft.
}

func (s textSelection) active() bool { return s.frame != nil }

func (m *model) mouseDown(mouse tea.Mouse) {
	if mouse.Button != tea.MouseLeft {
		return
	}
	m.selection = textSelection{}
	m.draggingSidebar = false
	if mouse.X < 0 || mouse.X >= m.width || mouse.Y < 0 || mouse.Y >= m.height {
		return
	}
	divider := rect{m.dividerX() - 1, 0, 3, m.statusY()}
	modal := m.updateDialog != nil || m.showHelp || m.showQuit || m.showDelete || m.showNotifications || (m.form.picking && m.form.field != projectField)
	busy := m.form.creating || (m.form.dir != nil && m.form.dir.saving)
	if !m.narrow() && m.showSidebar() && divider.contains(mouse.X, mouse.Y) && !modal && !busy {
		m.draggingSidebar = true
		return
	}
	m.selection = textSelection{down: true, anchor: mouse, bounds: m.selectionBounds(mouse)}
}

func (m *model) mouseUp(mouse tea.Mouse) tea.Cmd {
	if mouse.Button != tea.MouseLeft && mouse.Button != tea.MouseNone {
		return nil
	}
	m.draggingSidebar = false
	s := &m.selection
	if !s.down {
		return nil
	}
	m.extendSelection(mouse)
	s.down = false
	if !s.active() {
		anchor := s.anchor
		m.selection = textSelection{}
		return m.handleMouseClick(anchor)
	}
	draft := s.frame.draft
	a, b := s.endpoints()
	if !m.dialogOpen() && s.bounds.contains(draft.x, a.Y) && a.Y >= draft.y && b.Y < draft.y+len(draft.rows) {
		left, _ := s.columns(a.Y)
		_, right := s.columns(b.Y)
		s.from, s.to = draft.offset(left, a.Y), draft.offset(right, b.Y)
	}
	if s.from < s.to {
		if m.focus == focusSearch {
			m.closeSearch()
		}
		m.focus = focusComposer
	}
	return nil
}

// A drag belongs to the pane or overlay it starts in. In particular, copying
// multiple lines of a reply must never include the sidebar or its borders.
func (m model) selectionBounds(mouse tea.Mouse) rect {
	var overlay rect
	switch {
	case m.updateDialog != nil:
		overlay = m.updateLayout().rect
	case m.showDelete:
		overlay = m.deleteRect()
	case m.showQuit:
		overlay = m.quitRect()
	case m.showNotifications:
		overlay = m.notificationsRect()
	case m.showHelp:
		overlay, _ = m.helpRect()
	case m.form.picking:
		overlay = m.pickerLayout().rect
	case m.completion != nil:
		overlay = m.completionLayout().rect
	}
	if overlay.contains(mouse.X, mouse.Y) {
		// The new-session layout can extend past very short terminals.
		top, bottom := max(0, overlay.y), min(m.height, overlay.y+overlay.height)
		overlay.y, overlay.height = top, bottom-top
		return overlay
	}
	if mouse.Y >= m.statusY() {
		return rect{0, mouse.Y, m.width, 1}
	}
	r := rect{0, 0, m.width, m.statusY()}
	if !m.inConversation(mouse.X) {
		r.x, r.width = m.sidebarX(), m.sidebarRight()-m.sidebarX()
	} else {
		r.x, r.width = m.conversationX(), m.conversationRight()-m.conversationX()
	}
	if m.framed() {
		r = rect{r.x + 1, 1, r.width - 2, r.height - 2}
	}
	return r
}

func (m *model) extendSelection(mouse tea.Mouse) {
	s := &m.selection
	if !s.down || (!s.active() && mouse.X == s.anchor.X && mouse.Y == s.anchor.Y) {
		return
	}
	if !s.active() {
		s.frame = m.renderCanvas()
		s.wraps = m.selectionWraps()
	}
	s.head = mouse
}

// Freeze the visible wrap positions with the selection. Streaming can
// reflow the transcript before the pointer is released.
func (m model) selectionWraps() map[int]softWrap {
	if m.dialogOpen() || !m.showConversation() || !m.inConversation(m.selection.anchor.X) {
		return nil
	}
	var menu rect
	if m.completion != nil {
		menu = m.completionLayout().rect
	}
	margin, _ := m.conversationLayout()
	x := m.conversationX() + margin
	lines, pos := m.transcriptLines(), m.scrollPosition()
	wraps := make(map[int]softWrap)
	top := m.transcriptTop()
	for i := pos.offset + 1; i < pos.end; i++ {
		y := top + i - pos.offset
		if w := lines[i].wrap; w != nil && !menu.contains(x, y) && !menu.contains(x, y-1) {
			wraps[y] = softWrap{space: w.space, indent: x + w.indent}
		}
	}
	return wraps
}

func (s textSelection) endpoints() (tea.Mouse, tea.Mouse) {
	a, b := s.anchor, s.head
	if a.Y > b.Y || (a.Y == b.Y && a.X > b.X) {
		return b, a
	}
	return a, b
}

// The pointer selects both endpoint cells. Expand any partial wide glyph
// to its complete grapheme, using the same cells for display and copying.
func (s textSelection) columns(y int) (int, int) {
	a, b := s.endpoints()
	left, right := s.bounds.x, s.bounds.x+s.bounds.width
	if y == a.Y {
		left = min(right, max(left, a.X))
	}
	if y == b.Y {
		right = max(left, min(right, b.X+1))
	}
	row := s.frame.rows[y]
	for left > s.bounds.x && left < len(row) && row[left].text == "" {
		left--
	}
	for right < s.bounds.x+s.bounds.width && row[right].text == "" {
		right++
	}
	return left, right
}

func (s textSelection) draw(c *canvas) {
	a, b := s.endpoints()
	r := s.bounds
	style := c.theme.id(styleKey{role: "textSelection"})
	for y := r.y; y < r.y+r.height; y++ {
		row := c.rows[y]
		copy(row[r.x:r.x+r.width], s.frame.rows[y][r.x:r.x+r.width])
		if y >= a.Y && y <= b.Y {
			left, right := s.columns(y)
			for x := left; x < right; x++ {
				if c.theme.styles[row[x].style].key.imageID == 0 {
					row[x].style = style
				}
			}
		}
	}
	if r.y+r.height < len(c.rows) {
		hint := fittingHint(c.width, " Cmd+C / Ctrl+C Copy   Esc Clear", " ⌘C / ^C Copy  Esc Clear", " ⌘C / ^C Copy")
		c.put(len(c.rows)-1, 0, hint, "notice", c.width, 0)
	}
}

func (s textSelection) text() string {
	a, b := s.endpoints()
	r := s.bounds
	first, last := max(a.Y, r.y), min(b.Y, r.y+r.height-1)
	// Strip the shared reading margin, retaining relative indentation.
	indent := r.width
	for y := first; y <= last; y++ {
		row := s.frame.rows[y]
		for x := r.x; x < r.x+indent; x++ {
			if row[x].text != " " {
				indent = x - r.x
				break
			}
		}
	}

	var out strings.Builder
	lastImage := 0
	for y := first; y <= last; y++ {
		left, right := s.columns(y)
		row := s.frame.rows[y]
		for right > left && row[right-1].text == " " {
			right--
		}
		// Copy a preview as one local path, never as terminal placeholders.
		imageID := 0
		for _, cell := range row[left:right] {
			if id := s.frame.theme.styles[cell.style].key.imageID; s.frame.imagePaths[id] != "" {
				imageID = id
				break
			}
		}
		if imageID != 0 && imageID == lastImage {
			continue
		}
		lastImage = imageID
		if y > first {
			if w, ok := s.wraps[y]; ok {
				// Skip display-only prefixes on list and quote continuations.
				left = min(right, w.indent)
				if out.Len() > 0 && left < right {
					out.WriteString(w.space)
				}
			} else {
				out.WriteByte('\n')
				left = min(right, left+indent)
			}
		}
		if imageID != 0 {
			out.WriteString(s.frame.imagePaths[imageID])
		} else {
			for _, cell := range row[left:right] {
				if s.frame.theme.styles[cell.style].key.imageID == 0 {
					out.WriteString(cell.text)
				}
			}
		}
	}
	return out.String()
}

func (s textSelection) deleteDraft(c *chat) {
	if s.from < s.to {
		c.replace(s.from, s.to, "")
	}
}

func (m *model) handleSelectionKey(key tea.KeyPressMsg) (bool, tea.Cmd) {
	// Some terminals report the modifier press separately from Ctrl+C.
	if key.Code >= tea.KeyLeftShift && key.Code <= tea.KeyIsoLevel5Shift {
		return true, nil
	}
	s := m.selection
	m.selection = textSelection{}
	if !s.active() {
		return false, nil
	}
	// Match the modifier even if the terminal also supplies printable text.
	switch key.Keystroke() {
	case "ctrl+c", "ctrl+shift+c", "super+c", "meta+c":
		text := s.text()
		if s.from < s.to && m.replySuffix() == "" {
			text = m.chat().expandedText(s.from, s.to)
		}
		if text == "" {
			return true, nil
		}
		return true, m.copyText(text, "Copied text")
	case "esc":
		return true, nil
	}
	if s.from >= s.to {
		return false, nil
	}
	c := m.chat()
	switch key.String() {
	case "backspace", "delete", "shift+backspace", "alt+backspace", "ctrl+backspace", "ctrl+w":
		s.deleteDraft(c)
	case "left":
		c.Cursor = c.snap(s.from, false)
	case "right":
		c.Cursor = c.snap(s.to, true)
	default:
		if key.Text != "" || key.String() == "shift+enter" || key.String() == "ctrl+j" {
			s.deleteDraft(c)
		}
		return false, nil
	}
	c.Scroll = session.Latest
	m.matchCompletions()
	return true, nil
}
