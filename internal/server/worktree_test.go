package server

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func testGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v %s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func initTestRepo(t *testing.T, dir string) {
	t.Helper()
	testGit(t, dir, "init", "-q")
	testGit(t, dir, "-c", "user.name=Test", "-c", "user.email=test@example.invalid", "-c", "commit.gpgSign=false", "commit", "--allow-empty", "-m", "initial")
}

func checkWorktreePath(t *testing.T, project, path string) {
	t.Helper()
	root := filepath.Join(filepath.Dir(project), "."+filepath.Base(project)+"-worktrees")
	if filepath.Dir(path) != root || !regexp.MustCompile("^[a-z]+-[a-z]+-[0-9a-f]{6}$").MatchString(filepath.Base(path)) {
		t.Fatalf("unexpected worktree path %q", path)
	}
}

func TestWorktreeNameCollisions(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	base := t.TempDir()
	dir := filepath.Join(base, "project")
	root := filepath.Join(base, ".project-worktrees")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	initTestRepo(t, dir)
	if err := os.MkdirAll(filepath.Join(root, "occupied"), 0700); err != nil {
		t.Fatal(err)
	}
	testGit(t, dir, "branch", "moshpit/taken")
	names := []string{"occupied", "taken", "free"}
	path, err := createWorktree(t.Context(), dir, "", func() string {
		name := names[0]
		names = names[1:]
		return name
	})
	if err != nil {
		t.Fatal(err)
	}
	if path != filepath.Join(root, "free") || testGit(t, path, "branch", "--show-current") != "moshpit/free" {
		t.Fatalf("unexpected worktree %q", path)
	}
	if _, err := createWorktree(t.Context(), dir, "", func() string { return "occupied" }); err == nil {
		t.Fatal("reused an occupied directory")
	}
}
