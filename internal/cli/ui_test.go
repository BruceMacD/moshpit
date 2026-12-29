package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"moshpit/internal/uiconfig"
)

func TestUICommands(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("PIT_DATA_DIR", filepath.Join(home, "unused"))
	path, _ := uiconfig.Path()
	run := func(in, wantErr string, args ...string) string {
		t.Helper()
		var out bytes.Buffer
		err := runUI(args, strings.NewReader(in), &out)
		if wantErr == "" && err != nil || wantErr != "" && (err == nil || !strings.Contains(err.Error(), wantErr) || out.Len() != 0) {
			t.Fatalf("ui %v: got %v, %q, want error containing %q", args, err, out.String(), wantErr)
		}
		return out.String()
	}
	if got := run("", ""); !strings.Contains(got, "sidebar.row") || !strings.Contains(got, "pit ui preview") {
		t.Fatal("guide missing")
	}
	if got := run("", "", "show"); strings.TrimSpace(got) != "{}" {
		t.Fatal("empty layout not reported")
	}
	run("", "", "check")
	example := run("", "", "example")
	run(example, "", "check", "-")
	run("", "usage", "preview")
	run("", "usage", "reset", "extra")
	run("", "usage", "save")
	run("", "no pending", "revert")
	run(`{"mobile":{"sidebar":{"width":1}}}`, "mobile: sidebar.width", "preview", "-")
	if _, err := os.Stat(filepath.Dir(path)); !os.IsNotExist(err) {
		t.Fatal("discovery or invalid configuration created a file")
	}
	run(example, "", "preview", "-")
	data, err := os.ReadFile(uiconfig.PreviewPath(path))
	if err != nil || string(data) != example {
		t.Fatal("preview missing")
	}
	if got := run("", "", "show"); strings.TrimSpace(got) != "{}" {
		t.Fatal("preview persisted")
	}
	run("", "already open", "reset")
	run("", "", "revert")
	if err := os.WriteFile(path, []byte(`{"reducedMotion":true}`), 0600); err != nil {
		t.Fatal(err)
	}
	run("", "", "check", path)
	run("", "", "preview", path)
	run("", "", "revert")
	run("", "", "reset")
	if data, err := os.ReadFile(uiconfig.PreviewPath(path)); err != nil || strings.TrimSpace(string(data)) != "{}" {
		t.Fatal("reset did not preview defaults")
	}
	if got := run("", "", "show"); got != `{"reducedMotion":true}` {
		t.Fatalf("reset destroyed existing settings: %s", got)
	}
	if _, err := os.Stat(os.Getenv("PIT_DATA_DIR")); !os.IsNotExist(err) {
		t.Fatal("UI commands started a server")
	}
}
