package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"moshpit/internal/session"
	"moshpit/internal/uiconfig"
)

func updateFromFile(m *model, path string) {
	updated, _ := m.Update(uiStat(path).load(defaultPalette))
	*m = updated.(model)
}

func TestUIPreviewActions(t *testing.T) {
	for _, tc := range []struct {
		name          string
		keep, tap     bool
		width, height int
	}{
		{"keep via key", true, false, 114, 35},
		{"revert via key", false, false, 114, 35},
		{"keep via tap", true, true, 36, 16},
		{"revert via tap", false, true, 27, 11},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "ui.json")
			saved := `{"composer":{"placeholder":"Original"}}`
			candidate := `{"composer":{"placeholder":"New draft"},"colors":{"accent":"#000000"},"statusBar":{"hints":false,"fields":["model"]}}`
			if err := os.WriteFile(path, []byte(saved), 0600); err != nil {
				t.Fatal(err)
			}
			m := resized(testModel(), tc.width, tc.height)
			m.focus = focusComposer
			m.chat().Scroll = session.Latest
			m.outbox = nil
			updateFromFile(&m, path)
			if err := uiconfig.Preview(path, []byte(candidate)); err != nil {
				t.Fatal(err)
			}
			updateFromFile(&m, path)
			rows := plainRows(m)
			if !strings.Contains(rows[m.height-1], "Keep") || !strings.Contains(rows[m.height-1], "Revert") || !strings.Contains(rows[m.composerInputY()], "New draft") {
				t.Fatalf("missing live preview\n%s", strings.Join(rows, "\n"))
			}
			if m.height >= 13 && !strings.Contains(rows[m.statusY()], "gpt-test") {
				t.Fatal("cannot see footer in preview")
			}
			m.chat().insert("do not submit this")
			if tc.tap {
				a, b := m.uiBanner(nil)
				if !tc.keep {
					a = b
				}
				click(&m, a.x+1, a.y)
			} else if tc.keep {
				press(&m, "ctrl+g")
			} else {
				press(&m, "ctrl+r")
			}
			updateFromFile(&m, path)
			want, label := saved, "Original"
			if tc.keep {
				want, label = candidate, "New draft"
			}
			if data, err := os.ReadFile(path); err != nil || string(data) != want {
				t.Fatalf("saved file changed: %s, %v", data, err)
			}
			if m.preview != nil || m.uiError != "" || m.layout().Composer.Placeholder != label || m.chat().Draft != "do not submit this" || m.focus != focusComposer || len(m.outbox) != 0 {
				t.Fatalf("preview action changed chat or failed: %+v, %v", m.outbox, m.uiError)
			}
		})
	}
}

func TestUIPreviewConflicts(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ui.json")
	candidate := []byte(`{"borders":false}`)
	if err := uiconfig.Preview(path, candidate); err != nil {
		t.Fatal(err)
	}
	m := testModel()
	updateFromFile(&m, path)
	other := []byte(`{"sidebar":{"width":46}}`)
	if err := os.WriteFile(path, other, 0600); err != nil {
		t.Fatal(err)
	}
	later := time.Now().Add(time.Hour)
	if err := os.Chtimes(path, later, later); err != nil {
		t.Fatal(err)
	}
	press(&m, "ctrl+g")
	updateFromFile(&m, path)
	press(&m, "ctrl+g")
	if !strings.Contains(m.uiError, "changed") || !strings.Contains(plainRows(m)[m.height-1], "Revert") {
		t.Fatal("missing conflict action")
	}
	press(&m, "ctrl+r")
	updateFromFile(&m, path)
	if m.preview != nil || m.uiError != "" || m.sidebarPaneWidth() != 46 {
		t.Fatal("stale preview overwrote direct edit")
	}

	if err := uiconfig.Preview(path, candidate); err != nil {
		t.Fatal(err)
	}
	updateFromFile(&m, path)
	if err := uiconfig.Revert(path); err != nil {
		t.Fatal(err)
	}
	if err := uiconfig.Preview(path, []byte("{}")); err != nil {
		t.Fatal(err)
	}
	press(&m, "ctrl+r")
	if data, err := os.ReadFile(uiconfig.PreviewPath(path)); err != nil || string(data) != "{}" {
		t.Fatal("stale revert dismissed another preview")
	}
}

func TestUIRevertAfterInvalidEdit(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ui.json")
	m := withUI(t, testModel(), `{"sidebar":{"width":45}}`)
	if err := uiconfig.Preview(path, []byte(`{"sidebar":{"width":56}}`)); err != nil {
		t.Fatal(err)
	}
	updateFromFile(&m, path)
	if m.sidebarPaneWidth() != 56 {
		t.Fatal("preview not active")
	}
	if err := os.WriteFile(path, []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := uiconfig.Revert(path); err != nil {
		t.Fatal(err)
	}
	updateFromFile(&m, path)
	if m.uiError == "" || m.sidebarPaneWidth() != 45 {
		t.Fatal("unconfirmed layout stayed active after revert")
	}
}

func TestUIPreviewPreservesPrompts(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ui.json")
	if err := uiconfig.Preview(path, []byte(`{"sidebar":{"position":"right"},"chat":{"header":[]},"statusBar":{"hints":false,"fields":[]},"composer":{"compact":true,"style":{"color":"#123456"}}}`)); err != nil {
		t.Fatal(err)
	}
	for _, size := range [][2]int{{120, 38}, {48, 11}} {
		m := resized(approvalModel(), size[0], size[1])
		updateFromFile(&m, path)
		footer := plainRows(m)[m.statusY()]
		if !strings.Contains(footer, "Allow") && !strings.Contains(footer, "Yes") {
			t.Fatalf("lost approval command: %q", footer)
		}
		press(&m, "ctrl+o")
		if m.review == nil || !strings.Contains(strings.Join(plainRows(m), "\n"), "Esc Back") {
			t.Fatal("cannot review during preview")
		}
		press(&m, "esc")
		press(&m, "ctrl+n")
		if !sent(m, session.Decide, m.chat().ID) {
			t.Fatal("cannot deny during preview")
		}

		m = resized(testModel(), size[0], size[1])
		m.openSelectedChat()
		showQuestions(&m, 5, session.Question{Text: "What name?"})
		updateFromFile(&m, path)
		view := strings.Join(plainRows(m), "\n")
		if !strings.Contains(view, "What name?") || !strings.Contains(view, "Send") || !strings.Contains(view, "Skip") {
			t.Fatalf("missing question controls:\n%s", view)
		}
		if size[1] < 13 && m.showUIBanner() {
			t.Fatal("banner covered question on short terminal")
		}
		c := m.renderCanvas()
		if !c.hasInput || m.theme.styles[c.rows[c.inputY][c.inputX].style].key.custom != nil {
			t.Fatal("composer style leaked into question")
		}
	}
}

func TestUIWatcher(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "ui.json")
		w := &uiWatcher{files: uiStat(path), colors: defaultPalette, done: make(chan struct{})}
		changes := make(chan uiChange, 1)
		go func() {
			for {
				msg := w.next()
				if msg == nil {
					return
				}
				changes <- msg.(uiChange)
			}
		}()
		defer close(w.done)
		time.Sleep(2 * time.Second)
		if len(changes) != 0 {
			t.Fatal("unchanged layout causes idle redraws")
		}
		for _, data := range []string{`{"borders":false}`, `{"sidebar":`, `{"borders":true}`} {
			// Replace the file the way an editor does on save.
			if err := os.WriteFile(path+".tmp", []byte(data), 0600); err != nil {
				t.Fatal(err)
			}
			if err := os.Rename(path+".tmp", path); err != nil {
				t.Fatal(err)
			}
			select {
			case change := <-changes:
				if strings.HasSuffix(data, ":") != (change.err != nil) {
					t.Fatalf("unexpected reload: %v", change.err)
				}
			case <-time.After(time.Second):
				t.Fatal("missed a change")
			}
		}
	})
}
