package harness

import (
	"moshpit/internal/session"

	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"syscall"
	"time"

	"github.com/charmbracelet/x/ansi"
	"golang.org/x/mod/semver"
)

// Updater operates on the same executables used to start sessions.
type Updater struct {
	client *http.Client
}

type updatePlan struct {
	session.HarnessUpdate
	program string
	args    []string
}

func (p *updatePlan) installer(program string, args ...string) {
	if _, err := exec.LookPath(program); err != nil {
		return
	}
	p.program, p.args = program, args
	p.Command = filepath.Base(program) + " " + strings.Join(args, " ")
}

func (u Updater) Check(ctx context.Context, agent int) (session.HarnessUpdate, error) {
	p, err := u.plan(ctx, agent)
	return p.HarnessUpdate, err
}

// Re-discover the install locally. A user may have switched managers or
// updated the CLI while Moshpit waited for the last turn to finish.
func (u Updater) Apply(ctx context.Context, agent int, expected session.HarnessUpdate) (session.HarnessUpdate, error) {
	p, err := u.plan(ctx, agent)
	if err != nil || p.Status == session.Current {
		return p.HarnessUpdate, err
	}
	if p.program == "" || p.Status != session.Available || p.Command != expected.Command ||
		p.Source != expected.Source || p.Version != expected.Version || p.Latest != expected.Latest {
		return p.HarnessUpdate, errors.New("Release or installer changed. Check again.")
	}
	if _, err := updateCLI(ctx, p.program, p.args...); err != nil {
		return p.HarnessUpdate, fmt.Errorf("Update failed (%v). Check the installer.", err)
	}
	// Resolve PATH again after Homebrew or a native updater relinks the CLI.
	path, err := exec.LookPath(executable(agent))
	if err != nil {
		return p.HarnessUpdate, errors.New("CLI missing after update. Check PATH.")
	}
	version, err := cliVersion(ctx, path)
	if err != nil {
		return p.HarnessUpdate, err
	}
	p.Version = version
	if p.Source == "Hermes" {
		// A git update can advance HEAD without changing the version.
		err = p.hermes(ctx, path)
		if err == nil && p.Status != session.Current {
			err = errors.New("Hermes still reports an update.")
		}
	} else if semver.Compare("v"+version, "v"+p.Latest) < 0 {
		err = errors.New("New version not detected. Check the installer.")
	}
	if err == nil {
		p.Status, p.Latest, p.Command = session.Updated, "", ""
	}
	return p.HarnessUpdate, err
}

var cliRelease = regexp.MustCompile(`\b[vV]?([0-9]+\.[0-9]+\.[0-9]+(?:-[a-zA-Z0-9.-]+)?(?:\+[a-zA-Z0-9.-]+)?)\b`)

func cliVersion(ctx context.Context, path string) (string, error) {
	output, err := updateCLI(ctx, path, "--version")
	if err == nil {
		if v := cliRelease.FindStringSubmatch(output); v != nil && semver.IsValid("v"+v[1]) {
			return v[1], nil
		}
	}
	return "", errors.New("Could not read the installed version.")
}

func updateCLI(ctx context.Context, path string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.Dir, _ = os.UserHomeDir()
	cmd.Env = append(cmd.Environ(), "NO_COLOR=1", "GIT_TERMINAL_PROMPT=0", "HOMEBREW_NO_INSTALL_CLEANUP=1")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = time.Second
	var output strings.Builder
	cmd.Stdout = &limitedLog{&output}
	err := cmd.Run()
	return strings.TrimSpace(ansi.Strip(output.String())), err
}

var npmPackages = [session.AgentCount][]string{
	session.Claude:   {"@anthropic-ai/claude-code"},
	session.Codex:    {"@openai/codex"},
	session.Pi:       {"@earendil-works/pi-coding-agent", "@mariozechner/pi-coding-agent"},
	session.OMP:      {"@oh-my-pi/pi-coding-agent"},
	session.OpenCode: {"opencode-ai", "@opencode/cli"},
}

func npmRelease(pkg string) string {
	return "https://registry.npmjs.org/" + strings.ReplaceAll(pkg, "/", "%2F") + "/latest"
}

func (u Updater) plan(ctx context.Context, agent int) (p updatePlan, err error) {
	path, err := exec.LookPath(executable(agent))
	if err != nil {
		return p, errors.New("CLI not installed.")
	}
	target, err := filepath.EvalSymlinks(path)
	if err != nil {
		return p, errors.New("Cannot resolve the CLI path.")
	}
	p.Version, err = cliVersion(ctx, path)
	if err != nil {
		return p, err
	}
	// Resolve package managers before considering a CLI's built-in updater.
	// Only known package names and installation layouts can produce a command.
	url, brew := p.homebrew(agent, target)
	var npmPrefix, npmPackage string
	if !brew {
		for _, pkg := range npmPackages[agent] {
			if prefix, _, ok := strings.Cut(target, "/lib/node_modules/"+pkg+"/"); ok {
				p.Source = "npm"
				url = npmRelease(pkg)
				npmPrefix, npmPackage = prefix, pkg
				break
			}
		}
		if url == "" {
			if agent == session.Hermes {
				err = p.hermes(ctx, path)
				return p, err
			}
			url = p.native(agent, path, target)
		}
	}
	if url == "" {
		p.Status, p.Detail = session.ManualUpdate, "Check with the original installer."
		return p, nil
	}
	p.Latest, err = u.release(ctx, url)
	if err != nil {
		return p, err
	}
	if npmPackage != "" && filepath.IsAbs(npmPrefix) && !strings.ContainsAny(npmPrefix, "\n\r\t\x1b") {
		// Pin the checked version, and target the existing global installation.
		p.installer("npm", "install", "--global", "--prefix", npmPrefix, npmPackage+"@"+p.Latest)
	}
	if p.Source == "Native" && p.Command == "" {
		p.Source = "Original installer"
	}
	p.Status = session.Current
	if semver.Compare("v"+p.Latest, "v"+p.Version) > 0 {
		p.Status = session.Available
		if p.Command == "" {
			p.Detail = "Update with the original installer."
		}
	}
	return p, nil
}

func (p *updatePlan) native(agent int, path, target string) string {
	home, _ := os.UserHomeDir()
	if real, err := filepath.EvalSymlinks(home); err == nil {
		home = real
	}
	local := filepath.Join(home, ".local", "bin")
	p.Source = "Native"
	switch agent {
	case session.Claude:
		var cfg struct{ AutoUpdatesChannel string }
		dir := os.Getenv("CLAUDE_CONFIG_DIR")
		if dir == "" {
			dir = filepath.Join(home, ".claude")
		}
		data, _ := os.ReadFile(filepath.Join(dir, "settings.json"))
		_ = json.Unmarshal(data, &cfg)
		channel := "latest"
		if cfg.AutoUpdatesChannel == "stable" {
			channel = "stable"
			p.Source = "Native (stable)"
		}
		if strings.HasPrefix(target, filepath.Join(home, ".local/share/claude/versions")+"/") {
			p.installer(path, "update")
		}
		return "https://downloads.claude.ai/claude-code-releases/" + channel
	case session.Codex:
		if strings.HasPrefix(target, filepath.Join(home, ".local/share/codex")+"/") {
			p.installer(path, "update")
		}
	case session.Pi:
		if target == filepath.Join(local, "pi") {
			p.installer(path, "update", "--self")
		}
	case session.OMP:
		if target == filepath.Join(local, "omp") || target == filepath.Join(home, ".omp/bin/omp") {
			p.installer(path, "update")
		}
	case session.OpenCode:
		if target == filepath.Join(home, ".opencode/bin/opencode") {
			p.installer(path, "upgrade")
		}
		if semver.Compare("v"+p.Version, "v2.0.0") >= 0 {
			return npmRelease("@opencode/cli")
		}
	case session.Antigravity:
		if filepath.Base(path) != "agy" {
			return ""
		}
		if target == filepath.Join(local, "agy") {
			p.installer(path, "update")
		}
		return "https://antigravity-cli-auto-updater-974169037036.us-central1.run.app/manifests/" + runtime.GOOS + "_" + runtime.GOARCH + ".json"
	}
	return npmRelease(npmPackages[agent][0])
}

func (p *updatePlan) homebrew(agent int, target string) (string, bool) {
	prefix, rest, formula := strings.Cut(target, "/Cellar/")
	kind := "formula"
	if !formula {
		var cask bool
		prefix, rest, cask = strings.Cut(target, "/Caskroom/")
		if !cask {
			return "", false
		}
		kind = "cask"
	}
	p.Source = "Homebrew"
	parts := strings.SplitN(rest, "/", 3)
	pkg := parts[0]
	names := [session.AgentCount]string{"claude-code", "codex", "pi-coding-agent", "omp", "opencode", "hermes-agent", "antigravity-cli"}
	if len(parts) != 3 || pkg != names[agent] {
		return "", true
	}
	url := "https://formulae.brew.sh/api/" + kind + "/" + pkg + ".json"
	if formula {
		var receipt struct{ Source struct{ Tap string } }
		data, err := os.ReadFile(filepath.Join(prefix, "Cellar", pkg, parts[1], "INSTALL_RECEIPT.json"))
		if err != nil || json.Unmarshal(data, &receipt) != nil {
			return "", true
		}
		switch {
		case receipt.Source.Tap == "homebrew/core":
		case agent == session.OMP && receipt.Source.Tap == "can1357/tap":
			pkg = "can1357/tap/omp"
			url = "https://raw.githubusercontent.com/can1357/homebrew-tap/main/Formula/omp.rb"
		default:
			return "", true
		}
	}
	p.installer(filepath.Join(prefix, "bin", "brew"), "upgrade", "--"+kind, pkg)
	return url, true
}

func (p *updatePlan) hermes(ctx context.Context, path string) error {
	p.Source = "Hermes"
	result, err := updateCLI(ctx, path, "update", "--check")
	result = strings.ToLower(result)
	switch {
	case err != nil:
	case strings.Contains(result, "no newer release"), strings.Contains(result, "up to date"),
		strings.Contains(result, "holding at this build"), strings.Contains(result, "checkout is newer"):
		p.Status = session.Current
		return nil
	case strings.Contains(result, "update available"), strings.Contains(result, "release available"):
		p.Status, p.Latest = session.Available, "new commits"
		if v := cliRelease.FindStringSubmatch(result); v != nil {
			p.Latest = v[1]
		}
		p.installer(path, "update", "--yes")
		return nil
	}
	return errors.New("Hermes could not check for updates.")
}

var formulaVersion = regexp.MustCompile("(?m)^\\s*version\\s+\"([^\"]+)\"")

func (u Updater) release(ctx context.Context, url string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", err
	}
	client := u.client
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second}
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", errors.New("Could not reach the release server.")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("Release server returned HTTP %d.", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", errors.New("Could not read the release.")
	}
	var raw string
	switch {
	case strings.HasPrefix(url, "https://downloads.claude.ai/"):
		raw = strings.TrimSpace(string(body))
	case strings.HasSuffix(url, ".rb"):
		if v := formulaVersion.FindSubmatch(body); v != nil {
			raw = string(v[1])
		}
	default:
		var info struct {
			Version  string
			Versions struct{ Stable string }
		}
		if json.Unmarshal(body, &info) == nil {
			raw = info.Version
			if raw == "" {
				raw = info.Versions.Stable
			}
		}
	}
	version := strings.TrimPrefix(raw, "v")
	if len(version) > 80 || !semver.IsValid("v"+version) {
		return "", errors.New("Unrecognized release version.")
	}
	return version, nil
}
