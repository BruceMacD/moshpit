package cli

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"testing"

	"moshpit/internal/ipc"
)

// The detached server re-executes the client binary with the serve argument.
func TestMain(m *testing.M) {
	if os.Getenv("MOSHPIT_TEST_CLI") == "1" {
		Main()
		return
	}
	os.Exit(m.Run())
}

func TestOpenClose(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PIT_DATA_DIR", dir)
	t.Setenv("MOSHPIT_TEST_CLI", "1")
	t.Setenv("GORACE", "atexit_sleep_ms=0")
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ipc.Stop(dir) })
	cli := func(command string) string {
		t.Helper()
		out, err := exec.CommandContext(t.Context(), exe, command).CombinedOutput()
		if err != nil {
			t.Fatalf("pit %s: %v: %s", command, err, out)
		}
		return string(out)
	}
	cli("close")
	if _, err := os.Stat(filepath.Join(dir, "pit.db")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("close started a server")
	}
	first := cli("open")
	if !regexp.MustCompile(`running \(PID [1-9][0-9]*\).*0 active agents`).MatchString(first) {
		t.Fatalf("missing server status: %q", first)
	}
	if again := cli("open"); first != again {
		t.Fatalf("open replaced the server: %q then %q", first, again)
	}
	cli("close")
	cli("close")
	ln, err := ipc.Listen(dir)
	if err != nil {
		t.Fatalf("close left the server running: %v", err)
	}
	ln.Close()
}

func TestRejectUnsupportedCommands(t *testing.T) {
	t.Setenv("PIT_DATA_DIR", t.TempDir())
	for _, args := range [][]string{{"status"}, {"restart"}, {"open", "extra"}, {"close", "extra"}, {"update", "extra"}, {"--restart-server", "update"}, {"--restart-server", "close"}} {
		if err := run("pit", args); err == nil {
			t.Errorf("accepted %v", args)
		}
	}
}
