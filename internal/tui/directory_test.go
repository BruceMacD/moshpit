package tui

import (
	"strings"
	"testing"

	"moshpit/internal/session"

	tea "charm.land/bubbletea/v2"
)

func TestAddProjectWithTab(t *testing.T) {
	m := resized(welcome("/repo"), 80, 24)
	press(&m, "space")
	if !strings.Contains(strings.Join(plainRows(m), "\n"), "+ Add project") {
		t.Fatal("project picker lacks Add project")
	}
	press(&m, "up")
	press(&m, "enter")
	if m.form.dir == nil || m.View().Cursor == nil {
		t.Fatal("missing path editor")
	}
	press(&m, "~")
	press(&m, "tab")
	press(&m, "w")
	press(&m, "tab") // completion before the response arrives
	m.apply(session.Event{Kind: session.Directories, Path: "", Dirs: []string{"wrong/"}})
	m.apply(session.Event{Kind: session.Directories, Path: "~/", Dirs: []string{".work/", "work/", "workspace/"}})
	if got := m.form.dir.path; got != "~/work" {
		t.Fatalf("ambiguous completion = %q", got)
	}
	press(&m, "down")
	press(&m, "tab")
	if req := m.outbox[len(m.outbox)-1]; req.Kind != session.ListDirs || req.Path != "~/work/" {
		t.Fatalf("not browsing next level: %+v", req)
	}
	m.apply(session.Event{Kind: session.Directories, Path: "~/work/", Dirs: []string{".cache/", "my repo/"}})
	press(&m, "tab")
	press(&m, "enter")
	req := m.outbox[len(m.outbox)-1]
	if req.Kind != session.AddProject || req.Path != "~/work/my repo/" {
		t.Fatalf("wrong registration: %+v", req)
	}
	m.apply(session.Event{Kind: session.ProjectAdded, Self: true, Project: &session.Project{Name: "my repo", Path: "/home/user/work/my repo"}})
	if m.form.picking || m.form.dir != nil || sent(m, session.Create, 0) {
		t.Fatal("adding a project should only select it")
	}
	pressStart(&m)
	acceptCreation(t, &m, session.Codex, "gpt-test", "/home/user/work/my repo")
}

func TestEnterOpensHighlightedDirectoryBeforeAdding(t *testing.T) {
	m := resized(welcome("/repo"), 80, 24)
	press(&m, "enter")
	press(&m, "a")
	press(&m, "~")
	press(&m, "tab")
	m.apply(session.Event{Kind: session.Directories, Path: "~/", Dirs: []string{".config/", ".work/"}})
	press(&m, ".")
	press(&m, "down")
	press(&m, "down")
	footer := m.welcomeLayout().footer
	if !strings.Contains(plainRows(m)[footer], "Enter Open") {
		t.Fatal("expected Enter to open the highlighted directory")
	}
	press(&m, "enter")
	if sent(m, session.AddProject, 0) || m.form.dir == nil || m.form.dir.path != "~/.work/" {
		t.Fatal("first Enter should complete the highlighted folder without adding a project")
	}
	if req := m.outbox[len(m.outbox)-1]; req.Kind != session.ListDirs || req.Path != "~/.work/" {
		t.Fatalf("expected to browse the highlighted folder, got %+v", req)
	}
	m.apply(session.Event{Kind: session.Directories, Path: "~/.work/", Dirs: []string{"child/"}})
	if !strings.Contains(plainRows(m)[footer], "Enter Add") {
		t.Fatal("expected Enter to add the current directory")
	}
	press(&m, "enter")
	if req := m.outbox[len(m.outbox)-1]; req.Kind != session.AddProject || req.Path != "~/.work/" {
		t.Fatalf("second Enter should add the current directory, got %+v", req)
	}
}

func TestDirectoryRequestFailureAndRetry(t *testing.T) {
	m := resized(welcome("/repo"), 80, 24)
	press(&m, "space")
	press(&m, "a")
	status := func() string { return plainRows(m)[m.pathLayout().y+2] }
	first := m.form.dir.loading
	req := m.outbox[len(m.outbox)-1]
	press(&m, "tab")
	m.apply(session.Event{Kind: session.Failure, Failed: &req, Notice: "chat no longer exists"})
	press(&m, "w")
	if row := status(); !strings.Contains(row, "Restart Moshpit server") {
		t.Fatalf("legacy server rejection hidden: %q", row)
	}
	press(&m, "tab")
	updated, _ := m.Update(first)
	m = updated.(model)
	if row := status(); !strings.Contains(row, "Reading directory") {
		t.Fatalf("old timeout cancelled retry: %q", row)
	}
	m.apply(session.Event{Kind: session.Directories, Path: "", Notice: "open /repo: permission denied"})
	if row := status(); !strings.Contains(row, "permission denied") {
		t.Fatalf("permissions error hidden: %q", row)
	}
	press(&m, "tab")
	updated, _ = m.Update(m.form.dir.loading)
	m = updated.(model)
	if row := status(); !strings.Contains(row, "Tab to retry") {
		t.Fatalf("no recovery from stalled listing: %q", row)
	}
	press(&m, "tab")
	m.apply(session.Event{Kind: session.Directories, Path: "", Dirs: []string{"work/"}})
	if got := m.form.dir.path; got != "work/" {
		t.Fatalf("completion after retry: %q", got)
	}
}

func TestAddProjectPasteAndClick(t *testing.T) {
	m := resized(testModel(), 26, 10)
	press(&m, "n")
	press(&m, "space")
	r := m.pickerLayout()
	click(&m, r.x+3, r.y+1)
	updated, _ := m.Update(tea.PasteMsg{Content: "/srv/projects/é\r\n"})
	m = updated.(model)
	if m.View().Cursor == nil {
		t.Fatal("pasting a path should focus the editor")
	}
	m.apply(session.Event{Kind: session.Directories, Path: "/srv/projects/", Dirs: []string{"app/", "école/", "études/"}})
	l := m.pathLayout()
	if !strings.Contains(plainRows(m)[l.y+3], "école/") {
		t.Fatal("paste did not filter directory choices")
	}
	click(&m, l.x+3, l.y+4)
	click(&m, l.x+l.width-3, m.welcomeLayout().footer)
	req := m.outbox[len(m.outbox)-1]
	if req.Kind != session.AddProject || req.Path != "/srv/projects/études/" {
		t.Fatalf("wrong selection: %+v", req)
	}
	m.apply(session.Event{Kind: session.Failure, Failed: &req, Notice: "Not a directory"})
	if !strings.Contains(plainRows(m)[l.y+2], "Not a directory") || m.View().Cursor != nil {
		t.Fatal("failed tap should show the directory error without focusing the path")
	}
	click(&m, l.x+1, l.y+1)
	if m.View().Cursor == nil {
		t.Fatal("invalid path not editable on tap")
	}
	press(&m, "esc")
	m.apply(session.Event{Kind: session.Directories, Path: req.Path, Dirs: []string{"late/"}})
	if !m.form.picking || m.form.dir != nil || m.form.project != 0 || m.chat().Draft != "" {
		t.Fatal("cancel changed project or draft")
	}
}

func TestMobileFolderPages(t *testing.T) {
	m := resized(testModel(), 49, 23)
	m.openForm()
	l := m.welcomeLayout()
	click(&m, l.x, l.project)
	click(&m, l.x, l.project)
	dirs := []string{"a/", "b/", "c/", "d/", "e/", "f/", "g/", "h/", "i/", "j/", "k/", "l/", "m/", "n/"}
	m.apply(session.Event{Kind: session.Directories, Dirs: dirs})
	p := m.pathLayout()
	page := p.y + p.height - 2
	if p.rowHeight < 2 || !strings.Contains(plainRows(m)[page], "Next") {
		t.Fatal("long directory listing should offer Next and large tap targets")
	}
	click(&m, p.x+p.width-1, page)
	next := m.pathLayout()
	if next.first != p.rows || !strings.Contains(plainRows(m)[page], "Prev") || m.form.dir.path != "" || m.View().Cursor != nil {
		t.Fatal("paging opened a directory or focused the editor")
	}
	click(&m, p.x, page)
	if m.pathLayout().first != 0 {
		t.Fatal("Prev did not return to the first folders")
	}
	click(&m, p.x+p.width-1, page)
	click(&m, p.x+3, next.itemY(0)+1)
	if m.form.dir.path != dirs[next.first] || m.View().Cursor != nil || sent(m, session.AddProject, 0) {
		t.Fatal("tapping the second line of a folder should only open that folder")
	}
	m.apply(session.Event{Kind: session.Directories, Path: m.form.dir.path, Dirs: []string{"child/"}})
	if row := strings.TrimSpace(plainRows(m)[page]); row != "" {
		t.Fatalf("expected an empty paging row for a short folder list, got %q", row)
	}
}
