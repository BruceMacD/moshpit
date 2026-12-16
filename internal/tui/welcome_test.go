package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"pit/internal/session"
)

func welcome(path string) model {
	return newModel(path, session.Event{State: &session.State{Projects: []session.Project{{Name: "score", Path: path}}, SidebarWidth: 34}, Installed: [session.AgentCount]bool{session.Codex: true, session.Pi: true}})
}

func TestWelcomeDoesNotCreateSessions(t *testing.T) {
	m := welcome("/work/score")
	for _, msg := range []tea.Msg{
		tea.WindowSizeMsg{Width: 80, Height: 24}, keyPress("p"), keyPress("/"), keyPress("f"), tea.PasteMsg{Content: "ignore"},
		keyPress("?"), keyPress("esc"), keyPress("n"), keyPress("f"), keyPress("esc"), keyPress("esc"), keyPress("esc"), keyPress("n"),
	} {
		updated, _ := m.Update(msg)
		m = updated.(model)
		m.View()
	}
	if len(m.chats) != 0 || m.form.open || m.showQuit || m.showFavorites || sent(m, session.Create, 0) {
		t.Fatal("expected clean return to welcome without requesting a chat")
	}
}

func TestWelcomeSelectionAndLayout(t *testing.T) {
	for _, size := range [][2]int{{120, 38}, {80, 24}, {44, 20}, {32, 14}, {26, 10}} {
		m := resized(welcome("/work/score"), size[0], size[1])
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
		if m.welcomeAgent != session.Pi {
			t.Fatal("selection did not wrap past a missing agent")
		}
		press(&m, "n")
		if !m.form.open || m.form.agent != session.Pi {
			t.Fatal("options lost the selection")
		}
		press(&m, "esc")
		press(&m, "enter")
		acceptCreation(t, &m, session.Pi, session.DefaultModel, "/work/score")
		if len(m.chats) != 1 || m.chat().Agent != session.Pi || m.chat().ProjectPath != "/work/score" || m.focus != focusComposer || m.View().Cursor == nil {
			t.Fatalf("missing Pi composer at %v", size)
		}
	}
}

func TestWelcomeMosh(t *testing.T) {
	m := resized(welcome("/project"), 80, 32)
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
	press(&m, "enter")
	acceptCreation(t, &m, session.Codex, session.DefaultModel, "/project")
	updated, tick = m.Update(welcomeFrameMsg{})
	m = updated.(model)
	if tick != nil || m.welcomeTicking {
		t.Fatal("welcome animation continued in a chat")
	}
}

func TestWelcomeVisualBounds(t *testing.T) {
	for _, width := range []int{24, 37, 80, 600} {
		m := resized(welcome("/project"), width, 26)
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
	m := resized(newModel("/project", session.Event{State: &session.State{Projects: []session.Project{{Name: "project", Path: "/project"}}}}), 80, 24)
	press(&m, "down")
	press(&m, "enter")
	if len(m.chats) != 0 || !strings.Contains(m.View().Content, "PATH") {
		t.Fatal("missing install guidance")
	}
	m = resized(welcome("/project"), 80, 24)
	press(&m, "down")
	r, y, step := m.welcomeLayout()
	click(&m, r.x+r.width-3, r.y+r.height-1)
	if !m.form.open || m.form.agent != session.Pi {
		t.Fatal("options shortcut did not open Pi settings")
	}
	press(&m, "esc")
	click(&m, r.x+5, y)
	if len(m.chats) != 0 {
		t.Fatal("started an unavailable agent")
	}
	click(&m, r.x+5, y+session.Pi*step)
	acceptCreation(t, &m, session.Pi, session.DefaultModel, "/project")
	if len(m.chats) != 1 || m.chat().Agent != session.Pi {
		t.Fatal("click did not open Pi")
	}
}
