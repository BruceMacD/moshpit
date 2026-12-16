package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

func localAgentPath(t *testing.T, names ...string) {
	t.Helper()
	dir := t.TempDir()
	for _, name := range names {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\nexit 1\n"), 0700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", dir)
}

func TestWelcomeDoesNotCreateSessions(t *testing.T) {
	localAgentPath(t, "codex", "pi")
	s := openTestStore(t)
	for range 2 {
		m, err := newPersistentModel(t.Context(), "/work/score", s)
		if err != nil {
			t.Fatal(err)
		}
		if len(m.chats) != 0 || m.welcomeAgent != codex {
			t.Fatal("expected welcome with Codex selected")
		}
		for _, msg := range []tea.Msg{
			tea.WindowSizeMsg{Width: 80, Height: 24}, keyPress("p"), keyPress("/"), keyPress("f"), tea.PasteMsg{Content: "ignore"},
			keyPress("?"), keyPress("esc"), keyPress("n"), keyPress("f"), keyPress("esc"), keyPress("esc"),
			keyPress("esc"), keyPress("n"),
		} {
			updated, _ := m.Update(msg)
			m = updated.(persistentModel)
			m.View()
		}
		if len(m.chats) != 0 || m.form.open || m.showQuit || m.showFavorites {
			t.Fatal("expected a clean return to welcome")
		}
		if err := m.Close(); err != nil {
			t.Fatal(err)
		}
		var count int
		if err := s.db.QueryRow(`SELECT (SELECT count(*) FROM chats)+(SELECT count(*) FROM app_state WHERE key='selected_chat')`).Scan(&count); err != nil || count != 0 {
			t.Fatalf("welcome saved chat state: %d %v", count, err)
		}
	}
}

func TestWelcomeSelectionAndLayout(t *testing.T) {
	localAgentPath(t, "codex", "pi")
	for _, size := range [][2]int{{120, 38}, {80, 24}, {44, 20}, {32, 14}, {26, 10}} {
		m := resized(newModel("/work/score"), size[0], size[1])
		rows := plainRows(m)
		for _, row := range rows {
			if ansi.StringWidth(row) != m.width {
				t.Fatalf("width at %v: %q", size, row)
			}
		}
		screen := strings.Join(rows, "\n")
		for _, want := range []string{"Pit", "Claude", "Not found", "Codex", "Pi", "Installed"} {
			if !strings.Contains(screen, want) {
				t.Fatalf("missing %q at %v\n%s", want, size, screen)
			}
		}
		if size[1] >= 18 && (!strings.Contains(screen, "Manage your agents") || !strings.Contains(screen, "projects.")) {
			t.Fatalf("missing product description at %v\n%s", size, screen)
		}
		if strings.Contains(screen, "New session") || m.View().Cursor != nil {
			t.Fatal("unexpected placeholder session")
		}
		press(&m, "up")
		if m.welcomeAgent != pi {
			t.Fatal("selection did not wrap past a missing agent")
		}
		press(&m, "n")
		if !m.form.open || m.form.agent != pi {
			t.Fatal("options lost the selection")
		}
		press(&m, "esc")
		press(&m, "enter")
		if len(m.chats) != 1 || m.chat().agent != pi || m.chat().projectPath != "/work/score" || m.focus != focusComposer || m.View().Cursor == nil {
			t.Fatalf("missing Pi composer at %v", size)
		}
	}
}

func TestWelcomeMosh(t *testing.T) {
	localAgentPath(t, "codex", "pi")
	m := resized(newModel("/project"), 80, 32)
	first := strings.Join(plainRows(m), "\n")
	r, _, _ := m.welcomeLayout()
	rows := plainRows(m)
	field := strings.Join(rows[r.y:r.y+8], "\n")
	hasParticles := false
	for _, char := range field {
		if char > 0x2800 && char <= 0x28ff {
			hasParticles = true
			break
		}
	}
	if !hasParticles {
		t.Fatalf("expected subcell particles\n%s", field)
	}
	for y, row := range rows[r.y : r.y+8] {
		for _, char := range row {
			if char >= 0x2800 && char <= 0x28ff {
				continue
			}
			if char != ' ' {
				t.Fatalf("non-particle content in row %d: %q", r.y+y, row)
			}
		}
	}
	if !strings.Contains(rows[r.y+8], "Pit") {
		t.Fatalf("title should follow the visualization\n%s", first)
	}
	if m.Init() == nil {
		t.Fatal("welcome animation did not start")
	}
	var updated tea.Model
	var tick tea.Cmd
	for range 12 {
		updated, tick = m.Update(welcomeFrameMsg{})
		m = updated.(model)
		if tick == nil || !m.welcomeTicking {
			t.Fatal("welcome animation did not advance")
		}
	}
	if m.welcomeFrame != 12 {
		t.Fatal("welcome animation lost frames")
	}
	m.welcomeFrame = 0
	before := plainRows(m)
	m.welcomeFrame = 1
	after := plainRows(m)
	changed, cells := 0, 0
	for y := r.y; y < r.y+8; y++ {
		for _, char := range before[y] {
			if char >= 0x2800 && char <= 0x28ff {
				cells++
			}
		}
		for x, char := range []rune(after[y]) {
			if char >= 0x2800 && char <= 0x28ff && []rune(before[y])[x] != char {
				changed++
			}
		}
	}
	if changed == 0 || changed >= cells {
		t.Fatalf("expected subcell movement without a full-field jump: %d changed, %d cells", changed, cells)
	}
	if second := strings.Join(plainRows(m), "\n"); first == second {
		t.Fatal("dots did not move")
	}
	m.createChat()
	updated, tick = m.Update(welcomeFrameMsg{})
	m = updated.(model)
	if tick != nil || m.welcomeTicking {
		t.Fatal("welcome animation continued in a chat")
	}
}

func TestWelcomeVisualBounds(t *testing.T) {
	for _, width := range []int{24, 37, 80, 600} {
		m := resized(newModel("/project"), width, 26)
		r, _, _ := m.welcomeLayout()
		left, right := strings.Repeat(" ", r.x), strings.Repeat(" ", width-r.x-r.width)
		for _, frame := range []int{0, 80, 160, 240, 319} {
			m.welcomeFrame = frame
			rows := plainRows(m)
			for _, row := range rows[r.y : r.y+8] {
				if ansi.StringWidth(row) != width || !strings.HasPrefix(row, left) || !strings.HasSuffix(row, right) {
					t.Fatalf("visual crossed the welcome bounds at %d columns, frame %d: %q", width, frame, row)
				}
			}
			if !strings.Contains(rows[r.y+8], "Pit") {
				t.Fatalf("visual covered the title at %d columns, frame %d", width, frame)
			}
		}
	}
}

func TestWelcomeMouseAndNoAgents(t *testing.T) {
	localAgentPath(t)
	m := resized(newModel("/project"), 80, 24)
	press(&m, "down")
	press(&m, "enter")
	if len(m.chats) != 0 || !strings.Contains(m.View().Content, "PATH") {
		t.Fatal("missing install guidance")
	}
	localAgentPath(t, "pi")
	m = resized(newModel("/project"), 80, 24)
	r, y, step := m.welcomeLayout()
	click(&m, r.x+r.width-3, r.y+r.height-1)
	if !m.form.open || m.form.agent != pi {
		t.Fatal("options shortcut did not open Pi settings")
	}
	press(&m, "esc")
	click(&m, r.x+5, y)
	if len(m.chats) != 0 {
		t.Fatal("started an unavailable agent")
	}
	click(&m, r.x+5, y+pi*step)
	if len(m.chats) != 1 || m.chat().agent != pi {
		t.Fatal("click did not open Pi")
	}
}

func TestWelcomeIgnoresOnlyUnusedLegacyPlaceholder(t *testing.T) {
	s := openTestStore(t)
	m := newModel("/repo")
	m.createChat()
	m.chat().title = "New session 1"
	for _, draft := range []string{"", "keep my work"} {
		m.chat().draft = draft
		if err := s.save(t.Context(), m); err != nil {
			t.Fatal(err)
		}
		restored, err := newPersistentModel(t.Context(), "/repo", s)
		if err != nil {
			t.Fatal(err)
		}
		if draft == "" {
			if len(restored.chats) != 0 {
				t.Fatal("legacy placeholder appeared")
			}
		} else if len(restored.chats) != 1 || restored.chat().draft != draft || restored.chat().title != "New chat" {
			t.Fatal("legacy draft lost")
		}
	}
}
