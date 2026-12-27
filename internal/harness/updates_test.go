package harness

import (
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"moshpit/internal/session"
)

type releaseTransport func(*http.Request) (*http.Response, error)

func (f releaseTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func releaseFixture(t *testing.T, suffix, body string) Updater {
	t.Helper()
	return Updater{client: &http.Client{Transport: releaseTransport(func(r *http.Request) (*http.Response, error) {
		if r.Method != http.MethodGet || r.URL.Scheme != "https" || !strings.HasSuffix(r.URL.String(), suffix) {
			t.Errorf("unexpected release request %s %s", r.Method, r.URL)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}}
}

// All CLI and installer calls in these tests are confined to a temporary PATH.
func updateFixture(t *testing.T, name, target string) string {
	t.Helper()
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(home, "bin")
	t.Setenv("HOME", home)
	t.Setenv("PATH", bin)
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	t.Setenv("VERSION", "1.2.9")
	t.Setenv("AFTER", "1.2.10")
	if err := os.MkdirAll(bin, 0755); err != nil {
		t.Fatal(err)
	}
	full := filepath.Join(home, target)
	writeUpdateFile(t, full, `#!/bin/sh
if [ "$1" = "--version" ]; then
  if [ -e "$HOME/ran" ]; then echo "$AFTER"; else echo "$VERSION"; fi
  exit 0
fi
echo "$*" > "$HOME/ran"
`)
	if err := os.Symlink(full, filepath.Join(bin, name)); err != nil {
		t.Fatal(err)
	}
	return home
}

func writeUpdateFile(t *testing.T, path, contents string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(contents), 0755); err != nil {
		t.Fatal(err)
	}
}

func TestNativeUpdateRechecksAndVerifies(t *testing.T) {
	home := updateFixture(t, "claude", ".local/share/claude/versions/1.2.9")
	t.Setenv("VERSION", "1.2.9 (Claude Code)")
	writeUpdateFile(t, filepath.Join(home, ".claude/settings.json"), `{"autoUpdatesChannel":"stable"}`)
	u := releaseFixture(t, "/claude-code-releases/stable", "1.2.10\n")
	ctx := t.Context()
	row, err := u.Check(ctx, session.Claude)
	if err != nil || row.Status != session.Available || row.Command != "claude update" || row.Version != "1.2.9" {
		t.Fatal(row, err)
	}
	for _, v := range []string{"1.2.9", "1.2.11", "1.2.10 && echo invalid"} {
		changed := releaseFixture(t, "/stable", v)
		result, err := changed.Apply(ctx, session.Claude, row)
		if err == nil && result.Status != session.Current {
			t.Fatal(result)
		}
		if _, err := os.Stat(filepath.Join(home, "ran")); !os.IsNotExist(err) {
			t.Fatal("installed without a matching release")
		}
	}
	got, err := u.Apply(ctx, session.Claude, row)
	if err != nil || got.Status != session.Updated || got.Version != "1.2.10" || strings.TrimSpace(readFixture(t, home, "ran")) != "update" {
		t.Fatal(got, err)
	}
}

func TestHomebrewAndNpmUpdates(t *testing.T) {
	for _, tc := range []struct {
		agent                                       int
		name, target, tap, manager, url, body, args string
	}{
		{session.Codex, "codex", "Caskroom/codex/1.2.9/bin/codex", "", "brew", "/cask/codex.json", `{"version":"1.2.10"}`, "upgrade --cask codex"},
		{session.Pi, "pi", "Cellar/pi-coding-agent/1.2.9/bin/pi", "homebrew/core", "brew", "/formula/pi-coding-agent.json", `{"versions":{"stable":"1.2.10"}}`, "upgrade --formula pi-coding-agent"},
		{session.OMP, "omp", "Cellar/omp/1.2.9/bin/omp", "can1357/tap", "brew", "/Formula/omp.rb", `  version "1.2.10"`, "upgrade --formula can1357/tap/omp"},
		{session.OpenCode, "opencode", "lib/node_modules/opencode-ai/bin/opencode", "", "npm", "/opencode-ai/latest", `{"version":"1.2.10"}`, "install --global --prefix HOME opencode-ai@1.2.10"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home := updateFixture(t, tc.name, tc.target)
			if tc.tap != "" {
				keg := filepath.Dir(filepath.Dir(tc.target))
				writeUpdateFile(t, filepath.Join(home, keg, "INSTALL_RECEIPT.json"), `{"source":{"tap":"`+tc.tap+`"}}`)
			}
			writeUpdateFile(t, filepath.Join(home, "bin", tc.manager), "#!/bin/sh\necho \"$*\" > \"$HOME/ran\"\n")
			if tc.name == "omp" {
				t.Setenv("VERSION", "omp/1.2.9")
			}
			if tc.name == "codex" {
				t.Setenv("VERSION", "codex-cli 1.2.9")
			}
			u := releaseFixture(t, tc.url, tc.body)
			got, err := u.Check(t.Context(), tc.agent)
			args := strings.ReplaceAll(tc.args, "HOME", home)
			if err != nil || got.Status != session.Available || got.Command != tc.manager+" "+args {
				t.Fatal(got, err)
			}
			updated, err := u.Apply(t.Context(), tc.agent, got)
			if err != nil || updated.Status != session.Updated || strings.TrimSpace(readFixture(t, home, "ran")) != args {
				t.Fatal(updated, err)
			}
		})
	}
}

func TestUpdateDoesNotAssumeSuccessfulInstall(t *testing.T) {
	home := updateFixture(t, "agy", ".local/bin/agy")
	u := releaseFixture(t, ".json", `{"version":"1.2.10"}`)
	row, err := u.Check(t.Context(), session.Antigravity)
	if err != nil || row.Command != "agy update" {
		t.Fatal(row, err)
	}
	t.Setenv("AFTER", "1.2.9")
	got, err := u.Apply(t.Context(), session.Antigravity, row)
	if err == nil || got.Status == session.Updated || strings.TrimSpace(readFixture(t, home, "ran")) != "update" {
		t.Fatal("unverified update", got, err)
	}
}

func TestUnknownInstallIsManualAndPreviewIsNeverExecuted(t *testing.T) {
	home := updateFixture(t, "pi", "wrapped/pi")
	u := releaseFixture(t, "pi-coding-agent/latest", `{"version":"1.2.10"}`)
	row, err := u.Check(t.Context(), session.Pi)
	if err != nil || row.Status != session.Available || row.Command != "" || row.Detail == "" {
		t.Fatal(row, err)
	}
	row.Command = "pi update --self"
	if _, err := u.Apply(t.Context(), session.Pi, row); err == nil {
		t.Fatal("accepted unrecognized install")
	}
	if _, err := os.Stat(filepath.Join(home, "ran")); !os.IsNotExist(err) {
		t.Fatal("ran command from preview")
	}
}

func TestOpenCodeReleaseLine(t *testing.T) {
	updateFixture(t, "opencode", ".opencode/bin/opencode")
	for _, tc := range []struct {
		current, url, latest string
		want                 session.UpdateStatus
	}{
		{"1.2.9", "/opencode-ai/latest", "1.2.8", session.Current},
		{"1.2.9-rc.1", "/opencode-ai/latest", "1.2.9", session.Available},
		{"2.0.1", "/@opencode%2Fcli/latest", "2.0.1", session.Current},
	} {
		t.Setenv("VERSION", tc.current)
		got, err := releaseFixture(t, tc.url, `{"version":"`+tc.latest+`"}`).Check(t.Context(), session.OpenCode)
		if err != nil || got.Status != tc.want || got.Command != "opencode upgrade" {
			t.Fatal(got, err)
		}
	}
}

func TestHermesCheckCanUpdateWithoutAVersionChange(t *testing.T) {
	home := updateFixture(t, "hermes", "native/hermes")
	writeUpdateFile(t, filepath.Join(home, "native/hermes"), `#!/bin/sh
case "$*" in
 "--version") echo "Hermes Agent v1.1.1+21.gd6d2733 (2026.9.24)";;
 "update --check")
  if [ -e "$HOME/ran" ]; then echo "No newer release: stable v1.1.1."; else echo "Update available: 2 commits behind origin/main."; fi;;
 "update --yes") echo ok > "$HOME/ran";;
 *) exit 1;;
esac
`)
	u := Updater{}
	row, err := u.Check(t.Context(), session.Hermes)
	if err != nil || row.Status != session.Available || row.Latest != "new commits" {
		t.Fatal(row, err)
	}
	got, err := u.Apply(t.Context(), session.Hermes, row)
	if err != nil || got.Version != row.Version || got.Status != session.Updated {
		t.Fatal(got, err)
	}
}
