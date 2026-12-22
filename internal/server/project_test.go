package server

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"moshpit/internal/harness"
	"moshpit/internal/session"
)

func TestProjectDirectoriesAndRegistration(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	work := filepath.Join(home, "work")
	repo := filepath.Join(work, "my repo")
	if err := os.MkdirAll(repo, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(work, "file"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(repo, filepath.Join(work, "linked")); err != nil {
		t.Fatal(err)
	}
	data := t.TempDir()
	s := start(t, data, harness.Local{})
	other := s.attach(t, home)
	c := s.attach(t, work)
	for _, path := range []string{"", "~/work/", work + "/"} {
		c.send(session.Command{Kind: session.ListDirs, Path: path})
		e := c.expect(session.Directories)
		if e.Path != path || !slices.Equal(e.Dirs, []string{"linked/", "my repo/"}) {
			t.Fatalf("wrong directory suggestions for %q: %+v", path, e)
		}
	}
	for _, path := range []string{"", "file", "missing"} {
		c.send(session.Command{Kind: session.AddProject, Path: path})
		e := c.expect(session.Failure)
		if e.Failed.Path != path || e.Notice == "" {
			t.Fatalf("missing path error: %+v", e)
		}
	}
	for _, path := range []string{"~/work/my repo/", "my repo", repo} {
		c.send(session.Command{Kind: session.AddProject, Path: path})
		e := c.expect(session.ProjectAdded)
		if !e.Self || e.Project.Path != repo || e.Project.Name != "my repo" {
			t.Fatalf("wrong project for %q: %+v", path, e)
		}
	}
	if e := other.expect(session.ProjectAdded); e.Self || e.Project.Path != repo {
		t.Fatalf("incorrect peer selection: %+v", e)
	}
	c.send(session.Command{Kind: session.QuitAll})
	other.expect(session.Stopped)
	s.wait(t)
	s = start(t, data, harness.Local{})
	c = s.attach(t, work)
	if len(c.state.Projects) != 3 || len(c.state.Chats) != 0 {
		t.Fatalf("invalid or duplicated projects: %+v", c.state)
	}
	c.send(session.Command{Kind: session.Create, Path: repo, Agent: session.Claude, Model: session.DefaultModel})
	if e := c.expect(session.Created); e.Chat.ProjectPath != repo {
		t.Fatalf("created chat in wrong project: %+v", e)
	}
}
