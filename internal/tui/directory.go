package tui

import (
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"moshpit/internal/session"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// Filter the current directory locally. Only crossing a slash needs a
// server round trip; the server owns home and working-directory resolution.
type directoryInput struct {
	path, parent       string
	cursor             int
	dirs, matches      []string
	selected           int
	loading            *directoryRead
	pendingTab, saving bool
	notice, readError  string
}

// A request, not just a path, identifies the timer. The user can return
// to the same directory before an earlier timer fires.
type directoryRead struct{ parent string }

func (r *directoryRead) timeout() tea.Cmd {
	return tea.Tick(5*time.Second, func(time.Time) tea.Msg { return r })
}

func (m *model) loadDirectory(parent string) {
	d := m.form.dir
	d.parent, d.loading, d.readError = parent, &directoryRead{parent}, ""
	d.dirs, d.matches = nil, nil
	m.queue(session.Command{Kind: session.ListDirs, Path: parent})
}

func (m *model) receiveDirectories(e session.Event) {
	d := m.form.dir
	if d == nil || d.loading == nil || e.Path != d.parent {
		return
	}
	complete := d.pendingTab
	d.loading, d.pendingTab, d.dirs, d.readError = nil, false, e.Dirs, e.Notice
	d.filter()
	if complete && !d.saving && d.readError == "" {
		m.completeDir()
	}
}

func (d *directoryInput) filter() {
	prefix := d.path[len(d.parent):]
	d.matches = d.matches[:0]
	for _, name := range d.dirs {
		if prefix == "" && strings.HasPrefix(name, ".") {
			continue
		}
		if strings.HasPrefix(name, prefix) {
			d.matches = append(d.matches, name)
		}
	}
}

func (m *model) setPath(path string, cursor int) {
	d := m.form.dir
	d.path, d.cursor = path, cursor
	d.selected, d.pendingTab, d.notice = -1, false, ""
	parent := path[:strings.LastIndexByte(path, '/')+1]
	if parent != d.parent {
		m.loadDirectory(parent)
	} else {
		d.filter()
	}
}

func (m *model) insertPath(text string) {
	d := m.form.dir
	if strings.IndexFunc(text, unicode.IsControl) >= 0 {
		d.notice = "Paste a single path"
		return
	}
	m.setPath(d.path[:d.cursor]+text+d.path[d.cursor:], d.cursor+len(text))
}

func (d *directoryInput) move(delta int) {
	if !d.saving && len(d.matches) > 0 {
		d.selected = max(-1, min(len(d.matches)-1, d.selected+delta))
	}
}

func (m *model) completeDir() {
	d := m.form.dir
	var path string
	switch {
	case d.selected >= 0:
		path = d.parent + d.matches[d.selected]
	case d.path == "~" || d.path == "." || strings.HasSuffix(d.path, "/.") || d.path == ".." || strings.HasSuffix(d.path, "/.."):
		path = d.path + "/"
	case d.readError != "":
		d.pendingTab = true
		m.loadDirectory(d.parent)
		return
	case d.loading != nil:
		d.pendingTab = true
		return
	case len(d.matches) == 0:
		return
	default:
		// ReadDir sorts by name. The first and last matches bound the
		// common prefix; compare by rune to avoid splitting UTF-8.
		first, last := d.matches[0], d.matches[len(d.matches)-1]
		for i, r := range first {
			if next, _ := utf8.DecodeRuneInString(last[i:]); r != next {
				first = first[:i]
				break
			}
		}
		path = d.parent + first
		if path == d.path {
			d.selected = 0
			return
		}
	}
	m.setPath(path, len(path))
}

func (m *model) confirmPath() {
	d := m.form.dir
	if d.selected >= 0 {
		m.completeDir()
		return
	}
	if d.path == "" {
		d.notice = "Enter a directory path"
		return
	}
	d.saving = true
	m.queue(session.Command{Kind: session.AddProject, Path: d.path})
}

func (m *model) handlePathKey(key tea.KeyPressMsg) bool {
	d := m.form.dir
	if d.saving {
		return key.String() == "ctrl+c"
	}
	switch key.String() {
	case "ctrl+c":
		return true
	case "esc":
		m.form.dir = nil
	case "enter":
		m.confirmPath()
	case "tab":
		m.completeDir()
	case "down":
		d.move(1)
	case "up", "shift+tab":
		d.move(-1)
	case "left":
		d.cursor = previousRune(d.path, d.cursor)
	case "right":
		d.cursor = nextRune(d.path, d.cursor)
	case "ctrl+a", "home":
		d.cursor = 0
	case "ctrl+e", "end":
		d.cursor = len(d.path)
	case "ctrl+u":
		m.setPath("", 0)
	case "ctrl+w", "backspace":
		start := previousRune(d.path, d.cursor)
		if key.String() == "ctrl+w" {
			start = strings.LastIndexByte(d.path[:start], '/') + 1
		}
		m.setPath(d.path[:start]+d.path[d.cursor:], start)
	case "delete":
		m.setPath(d.path[:d.cursor]+d.path[nextRune(d.path, d.cursor):], d.cursor)
	default:
		if key.Text != "" {
			m.insertPath(key.Text)
		}
	}
	return false
}

func (m model) pathLayout() pickerLayout {
	d := m.form.dir
	r := m.dialogRect(15)
	rows := min(len(d.matches), max(0, r.height-5))
	first := max(0, min(len(d.matches)-rows, d.selected-rows/2))
	return pickerLayout{r, first, rows}
}

func (m *model) clickPath(x, y int) {
	d := m.form.dir
	if d.saving {
		return
	}
	l := m.pathLayout()
	switch {
	case !l.contains(x, y):
		m.form.dir = nil
	case y == l.y+l.height-2:
		if x < l.x+l.width/2 {
			m.form.dir = nil
		} else {
			m.confirmPath()
		}
	case y >= l.y+3 && y < l.y+3+l.rows:
		d.selected = l.first + y - l.y - 3
		m.completeDir()
	}
}

func (m model) pathView(c *canvas) {
	l := m.pathLayout()
	if l.width < 8 || l.height < 6 {
		return
	}
	m.dialogBackground(c, l.rect)
	d := m.form.dir
	x, w := l.x+2, l.width-4
	start := byteOffsetForCell(d.path, max(0, ansi.StringWidth(d.path[:d.cursor])-w+1))
	text, role := d.path[start:], "input"
	if d.path == "" {
		text, role = "Type or paste a path…", "inputMuted"
	}
	c.band(l.y+1, l.x, x, fit(text, w, false), role)
	c.hasInput, c.inputX, c.inputY = !d.saving, x+ansi.StringWidth(d.path[start:d.cursor]), l.y+1
	status, role := "Directories", "muted"
	switch {
	case d.saving:
		status = "Adding project…"
	case d.notice != "":
		status, role = d.notice, "notice"
	case d.readError != "":
		status, role = d.readError, "notice"
	case d.loading != nil:
		status = "Reading directory…"
	case len(d.matches) == 0:
		status = "No matching folders"
	}
	if n := ansi.StringWidth(status); n > w {
		status = ansi.TruncateLeft(status, n-w+1, "…")
	}
	c.put(l.y+2, x, status, role, w, 0)
	for row := range l.rows {
		i := l.first + row
		prefix, role := "  ", "text"
		if i == d.selected {
			prefix, role = "› ", "focus"
		}
		c.band(l.y+3+row, l.x, x, fit(prefix+d.matches[i], w, true), role)
	}
	bottom := l.y + l.height - 2
	c.put(bottom, x, "Esc Back", "muted", 8, 0)
	action := "Enter Add"
	if d.selected >= 0 {
		action = "Enter Open"
	}
	c.put(bottom, x+w-len(action), action, "accent", len(action), 0)
	m.dialogFrame(c, l.rect, " Add project ")
	m.dialogFooter(c, l.rect, " ↑↓ Select   Tab Complete   ~ Home ", " Tab Complete ")
}
