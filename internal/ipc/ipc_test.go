package ipc

import (
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDataDirResolvesRelativeSymlink(t *testing.T) {
	base := t.TempDir()
	t.Chdir(base)
	if err := os.Symlink(".", "alias"); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PIT_DATA_DIR", "alias/new")
	dir, err := DataDir()
	if err != nil {
		t.Fatal(err)
	}
	resolved, err := filepath.EvalSymlinks(base)
	if err != nil {
		t.Fatal(err)
	}
	if dir != filepath.Join(resolved, "new") {
		t.Fatalf("wrong data directory %q", dir)
	}
	checkMode(t, dir, 0o700)
}

func TestExclusiveServerAcrossLongPathAndAlias(t *testing.T) {
	base := t.TempDir()
	dir := filepath.Join(base, strings.Repeat("a", 120))
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	alias := filepath.Join(base, "alias")
	if err := os.Symlink(dir, alias); err != nil {
		t.Fatal(err)
	}
	ln, err := Listen(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	path := ln.Addr().String()
	checkMode(t, filepath.Dir(path), 0o700)
	checkMode(t, path, 0o600)
	checkMode(t, dir, 0o755)
	if second, err := Listen(alias); err == nil {
		second.Close()
		t.Fatal("second server took over live endpoint")
	}
	conn, err := Connect(alias)
	if err != nil {
		t.Fatal(err)
	}
	conn.Close()
	if err := ln.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("socket not removed on close: %v", err)
	}
	next, err := Listen(alias)
	if err != nil {
		t.Fatal(err)
	}
	defer next.Close()
	ln.Close()
	checkMode(t, path, 0o600)
}

func TestRecoverStaleSocketOnly(t *testing.T) {
	dir := t.TempDir()
	path, err := socketPath(dir)
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer os.Remove(path)
	if _, err := f.WriteString("unrelated"); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	if ln, err := Listen(dir); err == nil {
		ln.Close()
		t.Fatal("overwrote a regular file")
	}
	if b, err := os.ReadFile(path); err != nil || string(b) != "unrelated" {
		t.Fatalf("regular file changed: %q, %v", b, err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	stale, err := net.ListenUnix("unix", &net.UnixAddr{Net: "unix", Name: path})
	if err != nil {
		t.Fatal(err)
	}
	stale.SetUnlinkOnClose(false)
	if err := stale.Close(); err != nil {
		t.Fatal(err)
	}
	ln, err := Listen(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	conn, err := net.Dial("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	conn.Close()
}

func checkMode(t *testing.T, path string, want os.FileMode) {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := info.Mode().Perm(); got != want {
		t.Fatalf("%s: mode %o, want %o", path, got, want)
	}
}
