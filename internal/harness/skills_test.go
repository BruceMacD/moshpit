package harness

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"moshpit/internal/session"
)

func skillHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	for _, key := range []string{"CLAUDE_CONFIG_DIR", "CODEX_HOME", "PI_CODING_AGENT_DIR", "OMP_AGENT_DIR", "XDG_CONFIG_HOME", "HERMES_HOME"} {
		t.Setenv(key, "")
	}
	return home
}

func writeSkill(t *testing.T, dir, header string) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "SKILL.md")
	if err := os.WriteFile(path, []byte("---\n"+header+"\n---\nPrivate instructions"), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestSkillDiscovery(t *testing.T) {
	home := skillHome(t)
	project := filepath.Join(home, "repo")
	if err := os.MkdirAll(filepath.Join(project, ".git"), 0700); err != nil {
		t.Fatal(err)
	}
	roots := []string{".claude/skills", ".codex/skills", ".pi/agent/skills", ".omp/agent/skills", ".config/opencode/skills", ".hermes/skills", ".gemini/config/skills"}
	for _, root := range roots {
		writeSkill(t, filepath.Join(home, root, "review"), "name: review\ndescription: "+root)
	}
	for agent := range session.AgentCount {
		got := Skills(agent, project)
		if len(got) != 1 || got[0].Name != "review" || !got[0].Native || got[0].Description != roots[agent] {
			t.Fatalf("expected one native review for %d, got %+v", agent, got)
		}
	}
	writeSkill(t, filepath.Join(project, ".agents/skills/review"), "name: Review\ndescription: >-\n  Project\n  version")
	writeSkill(t, filepath.Join(project, ".omp/skills/nested/check"), "description: Check it")
	writeSkill(t, filepath.Join(home, ".codex/skills/.system/create"), "name: create")
	writeSkill(t, filepath.Join(home, ".claude/skills/.trash/ignored"), "name: ignored")
	writeSkill(t, filepath.Join(home, ".claude/skills/hidden"), "user-invocable: false")
	target := filepath.Join(home, "shared")
	writeSkill(t, target, "name: 'linked'")
	if err := os.Symlink(target, filepath.Join(home, ".pi/agent/skills/alias")); err != nil {
		t.Fatal(err)
	}
	got := Skills(session.Codex, filepath.Join(project, "subdir"))
	if len(got) != 4 || got[0].Name != "check" || got[1].Name != "create" || got[2].Name != "linked" ||
		got[3].Name != "Review" || got[3].Description != "Project version" {
		t.Fatalf("wrong skills or precedence: %+v", got)
	}
}

func TestSkillPrompts(t *testing.T) {
	home := skillHome(t)
	dir := filepath.Join(home, "repo")
	for _, root := range []string{".claude", ".pi"} {
		writeSkill(t, filepath.Join(dir, root, "skills/review"), "name: review")
	}
	codexDir := filepath.Join(dir, ".codex", "skills")
	if err := os.MkdirAll(codexDir, 0700); err != nil {
		t.Fatal(err)
	}
	path := writeSkill(t, filepath.Join(home, "shared", "review"), "name: review")
	if err := os.Symlink(filepath.Dir(path), filepath.Join(codexDir, "review")); err != nil {
		t.Fatal(err)
	}
	canonical, err := filepath.EvalSymlinks(path)
	if err != nil {
		t.Fatal(err)
	}
	omp := writeSkill(t, filepath.Join(home, ".omp/agent/skills/other"), "name: other")
	req := Request{Agent: session.Claude, Directory: dir, Prompt: "$review this file"}
	if got := req.textPrompt(); got != "/review this file" {
		t.Fatalf("Claude prompt = %q", got)
	}
	req.Agent = session.Pi
	if got := req.textPrompt(); got != "/skill:review this file" {
		t.Fatalf("Pi prompt = %q", got)
	}
	req.Prompt = "Use $review and $other, then $other."
	if got := req.textPrompt(); !strings.HasPrefix(got, req.Prompt) || !strings.Contains(got, ".pi/skills/review/SKILL.md") ||
		strings.Count(got, omp) != 1 || strings.Contains(got, "Private instructions") {
		t.Fatalf("missing inline or cross-tool skill: %q", got)
	}
	req.Agent = session.Codex
	input := req.codexInput()
	if len(input) != 2 || !strings.Contains(input[0]["text"].(string), omp) || input[1]["type"] != "skill" ||
		input[1]["name"] != "review" || input[1]["path"] != canonical {
		t.Fatalf("Codex input = %+v", input)
	}
	req.Prompt = "echo $PATH $unknown $review/path prefix$review \\$review $$review `$review` $5"
	if got := req.codexInput(); len(got) != 1 || got[0]["text"] != req.Prompt {
		t.Fatalf("changed literal references: %+v", got)
	}
}
