package tui

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"moshpit/internal/session"
	"moshpit/internal/uiconfig"
)

type uiFiles struct {
	path           string
	saved, preview os.FileInfo
}

func uiStat(path string) uiFiles {
	saved, _ := os.Stat(path)
	preview, _ := os.Stat(uiconfig.PreviewPath(path))
	return uiFiles{path, saved, preview}
}

func (f uiFiles) unchanged(other uiFiles) bool {
	same := func(a, b os.FileInfo) bool {
		if a == nil || b == nil {
			return a == b
		}
		return os.SameFile(a, b) && a.Size() == b.Size() && a.ModTime().Equal(b.ModTime()) && a.Mode() == b.Mode()
	}
	return same(f.saved, other.saved) && same(f.preview, other.preview)
}

type uiChange struct {
	config  *uiConfig
	preview *uiFiles
	err     error
}

func (f uiFiles) load(colors palette) uiChange {
	path := f.path
	var change uiChange
	if f.preview != nil {
		path = uiconfig.PreviewPath(path)
		change.preview = &f
		if f.saved != nil && f.saved.ModTime().After(f.preview.ModTime()) {
			change.err = errors.New("ui.json changed during preview")
			return change
		}
	}
	data, err := uiconfig.ReadFile(path)
	if f.preview == nil && errors.Is(err, os.ErrNotExist) {
		data, err = []byte("{}"), nil
	}
	if err == nil {
		change.config, err = parseUI(data, colors)
	}
	if err != nil {
		change.err = fmt.Errorf("%s: %w", filepath.Base(path), err)
	}
	return change
}

type uiWatcher struct {
	files  uiFiles
	colors palette
	done   chan struct{}
}

// Keep the idle TUI asleep. A stat catches editor renames as well as in-place
// edits, and no Bubble Tea message is delivered unless a file changes.
func (w *uiWatcher) next() tea.Msg {
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-w.done:
			return nil
		case <-ticker.C:
			files := uiStat(w.files.path)
			if !w.files.unchanged(files) {
				w.files = files
				return files.load(w.colors)
			}
		}
	}
}

func (m *model) changeUI(change uiChange) tea.Cmd {
	m.preview = change.preview
	m.uiError = ""
	if change.err != nil {
		m.uiError = strings.Join(strings.Fields(cleanContent(change.err.Error())), " ")
		// An invalid direct edit during a preview must not make Revert
		// fall back to the unconfirmed proposal.
		if m.ui != m.savedUI {
			m.ui = m.savedUI
			return m.applyLayout()
		}
		return nil
	}
	if change.preview == nil {
		m.savedUI = change.config
	}
	m.customWidth = 0
	m.ui = change.config
	return m.applyLayout()
}

// Theme IDs, wrapped spans, hit boxes and selections refer to the old canvas.
// The run, chat selection, pending prompts, draft and focus stay intact.
func (m *model) applyLayout() tea.Cmd {
	l := m.layout()
	old := m.theme
	m.theme = newTheme(palette(l.Colors), settings{ColorfulMarkdown: old.colorfulMarkdown})
	if m.ui != nil {
		m.theme.light = m.ui.desktopLight
		if m.narrow() {
			m.theme.light = m.ui.mobileLight
		}
	}
	m.theme.userStyle = l.Transcript.UserStyle
	if old.background != nil {
		m.theme.setBackground(old.background)
	}
	m.lines = &lineCache{}
	m.selection, m.draggingSidebar, m.sidebarScroll = textSelection{}, false, sidebarScroll{}
	if l.ReducedMotion {
		m.glow, m.typingTitles = nil, nil
	}
	if m.form.open {
		m.fitRecents()
		if m.form.previous != nil {
			m.fitModels()
		}
	}
	if p := m.images; p != nil {
		return p.refreshIcons(old.colors, m.theme, m.installed)
	}
	return nil
}

func (m model) showUIBanner() bool {
	if m.preview == nil && m.uiError == "" {
		return false
	}
	if m.showHelp || m.showNotifications || m.showDelete || m.showQuit || m.review != nil || m.updateDialog != nil || m.completion != nil || m.form.picking || m.selection.active() {
		return false
	}
	if m.statusY() < m.height-1 {
		return true
	}
	if m.form.open {
		return m.notice == "" && m.sessionUpdateHint() == ""
	}
	return m.chat().Approval == nil && m.chat().Question == nil && m.approvalHint == nil && m.copyFeedback == nil && m.notice == ""
}

func (m model) uiBanner(c *canvas) (rect, rect) {
	y := m.height - 1
	if m.preview == nil {
		if c != nil {
			c.put(y, 0, fit(" "+m.uiError, m.width, true), "notice", m.width, 0)
		}
		return rect{}, rect{}
	}
	keep, revert := " Ctrl+G Keep ", " Ctrl+R Revert "
	if m.width < 32 {
		keep, revert = " Keep ", " Revert "
	}
	if m.uiError != "" {
		keep = ""
	}
	buttons := len(keep) + 2 + len(revert)
	label := fittingHint(m.width-buttons-2, "UI preview   ", "")
	if m.uiError != "" {
		label = fit(m.uiError, m.width-buttons-2, true)
	}
	w := ansi.StringWidth(label)
	x := max(0, (m.width-buttons-w)/2)
	left, right := rect{x + w, y, len(keep), 1}, rect{x + w + len(keep) + 2, y, len(revert), 1}
	if c != nil {
		c.put(y, 0, "", "text", m.width, 0)
		c.put(y, x, label, "title", w, 0)
		c.put(y, left.x, keep, "uiAction", left.width, 0)
		c.put(y, right.x, revert, "uiAction", right.width, 0)
	}
	return left, right
}

func (m *model) finishPreview(keep bool) {
	f := m.preview
	if f == nil || keep && m.uiError != "" || !f.unchanged(uiStat(f.path)) {
		return
	}
	var err error
	if keep {
		err = os.Rename(uiconfig.PreviewPath(f.path), f.path)
	} else {
		err = uiconfig.Revert(f.path)
	}
	if err != nil {
		m.uiError = err.Error()
		return
	}
	m.preview, m.uiError = nil, ""
}

// Only the precolored artwork needs a new upload. Reply image placements
// belong to their own cache and should survive a palette edit.
func (p *imagePreviews) refreshIcons(old palette, t *theme, installed [session.AgentCount]bool) tea.Cmd {
	next := t.colors
	var out strings.Builder
	remove := func(id int) {
		if id != 0 {
			out.WriteString(ansi.KittyGraphics(nil, "a=d", "d=I", "q=2", fmt.Sprintf("i=%d", id)))
		}
	}
	if old.Agents != next.Agents || old.Subtle != next.Subtle {
		for _, logo := range p.logos {
			remove(logo.onDark)
			remove(logo.onLight)
			remove(logo.disabled)
		}
		out.WriteString(p.uploadLogos(t, installed))
	}
	if old.Accent != next.Accent || old.Activity != next.Activity {
		remove(p.spinnerID)
		out.WriteString(p.uploadSpinner(next))
	}
	if out.Len() > 0 {
		return tea.Raw(out.String())
	}
	return nil
}
