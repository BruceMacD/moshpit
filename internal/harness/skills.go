package harness

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"

	"go.yaml.in/yaml/v3"
	"moshpit/internal/session"
)

// Skills returns one entry per name, even when several tools link to the
// same skill. The closest project wins, then the active tool within a scope.
func Skills(agent int, dir string) []session.Skill {
	home, _ := os.UserHomeDir()
	var list []session.Skill
	seen := make(map[string]bool)
	add := func(path string, native bool) {
		s, ok := readSkill(path)
		if !ok {
			return
		}
		key := strings.ToLower(s.Name)
		if !seen[key] {
			seen[key] = true
			s.Native = native
			list = append(list, s)
		}
	}
	scan := func(base string, user bool) {
		roots := [session.AgentCount]string{
			session.Claude:      filepath.Join(base, ".claude"),
			session.Codex:       filepath.Join(base, ".codex"),
			session.Pi:          filepath.Join(base, ".pi"),
			session.OMP:         filepath.Join(base, ".omp"),
			session.OpenCode:    filepath.Join(base, ".opencode"),
			session.Hermes:      filepath.Join(base, ".hermes"),
			session.Antigravity: filepath.Join(base, ".agents"),
		}
		if user {
			roots[session.Claude] = configDir("CLAUDE_CONFIG_DIR", roots[session.Claude])
			roots[session.Codex] = configDir("CODEX_HOME", roots[session.Codex])
			roots[session.Pi] = configDir("PI_CODING_AGENT_DIR", filepath.Join(roots[session.Pi], "agent"))
			roots[session.OMP] = configDir("OMP_AGENT_DIR", filepath.Join(roots[session.OMP], "agent"))
			roots[session.OpenCode] = filepath.Join(configDir("XDG_CONFIG_HOME", filepath.Join(base, ".config")), "opencode")
			roots[session.Hermes] = configDir("HERMES_HOME", roots[session.Hermes])
			roots[session.Antigravity] = filepath.Join(base, ".gemini", "config")
		}
		scanSkillDir(filepath.Join(roots[agent], "skills"), true, add)
		shared := filepath.Join(base, ".agents")
		if roots[agent] != shared {
			scanSkillDir(filepath.Join(shared, "skills"), agent == session.Codex || agent == session.Pi || agent == session.Antigravity, add)
		}
		for i, root := range roots {
			if i != agent && root != shared {
				scanSkillDir(filepath.Join(root, "skills"), false, add)
			}
		}
		scanSkillDir(filepath.Join(base, ".agent", "skills"), false, add)
		if user {
			scanSkillDir(filepath.Join(roots[session.OMP], "managed-skills"), false, add)
		}
	}
	for filepath.IsAbs(dir) && dir != home {
		scan(dir, false)
		if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil || filepath.Dir(dir) == dir {
			break
		}
		dir = filepath.Dir(dir)
	}
	if home != "" {
		scan(home, true)
	}
	slices.SortFunc(list, func(a, b session.Skill) int {
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	return list
}

func configDir(key, fallback string) string {
	if dir := os.Getenv(key); filepath.IsAbs(dir) {
		return dir
	}
	return fallback
}

// A symlink may be a skill (common in shared dotfiles). Don't recursively
// follow symlinks into arbitrary directory trees or cycles.
func scanSkillDir(root string, native bool, add func(string, bool)) {
	entries, _ := os.ReadDir(root)
	for _, entry := range entries {
		name := entry.Name()
		if strings.HasPrefix(name, ".") && name != ".system" {
			continue
		}
		if !entry.IsDir() && entry.Type()&os.ModeSymlink == 0 {
			continue
		}
		dir := filepath.Join(root, name)
		path := filepath.Join(dir, "SKILL.md")
		if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() {
			add(path, native)
		} else if entry.IsDir() {
			scanSkillDir(dir, native, add)
		}
	}
}

// Only read the front matter. Skill instructions stay on disk until invoked.
func readSkill(path string) (session.Skill, bool) {
	f, err := os.Open(path)
	if err != nil {
		return session.Skill{}, false
	}
	defer f.Close()
	var meta struct {
		Name, Description string
		Invocable         *bool `yaml:"user-invocable"`
	}
	lines := bufio.NewScanner(io.LimitReader(f, 64<<10))
	if lines.Scan() && strings.TrimSpace(lines.Text()) == "---" {
		var header strings.Builder
		for lines.Scan() {
			if strings.TrimRight(lines.Text(), " \t") == "---" {
				break
			}
			header.WriteString(lines.Text())
			header.WriteByte('\n')
		}
		if yaml.Unmarshal([]byte(header.String()), &meta) != nil {
			return session.Skill{}, false
		}
	}
	if lines.Err() != nil || (meta.Invocable != nil && !*meta.Invocable) {
		return session.Skill{}, false
	}
	name := strings.TrimSpace(meta.Name)
	if name == "" {
		name = filepath.Base(filepath.Dir(path))
	}
	if _, end, ok := session.SkillToken("$"+name, 1); !ok || end != len(name)+1 {
		return session.Skill{}, false
	}
	desc := strings.Join(strings.Fields(meta.Description), " ")
	if strings.IndexFunc(desc, unicode.IsControl) >= 0 {
		desc = ""
	}
	return session.Skill{Name: name, Description: desc, Path: path}, true
}

// Resolve a name once, in mention order. Ordinary prompts don't need a scan.
func (req Request) referencedSkills() []session.Skill {
	var catalog map[string]session.Skill
	var refs []session.Skill
	for pos := 0; pos < len(req.Prompt); {
		i := strings.IndexByte(req.Prompt[pos:], '$')
		if i < 0 {
			break
		}
		pos += i + 1
		_, end, ok := session.SkillToken(req.Prompt, pos)
		if !ok || pos == end {
			continue
		}
		if catalog == nil {
			catalog = make(map[string]session.Skill)
			for _, s := range Skills(req.Agent, req.Directory) {
				catalog[s.Name] = s
			}
		}
		if s, found := catalog[req.Prompt[pos:end]]; found {
			refs = append(refs, s)
			delete(catalog, s.Name)
		}
		pos = end
	}
	return refs
}

// A slash command can only target one leading skill. For inline or foreign
// references, give the agent the exact file, keeping relative resources usable.
func (req Request) textPrompt() string {
	refs := req.referencedSkills()
	if len(refs) == 1 && refs[0].Native && (req.Agent == session.Claude || req.Agent == session.Pi || req.Agent == session.OMP) {
		ref := "$" + refs[0].Name
		if req.Prompt == ref || strings.HasPrefix(req.Prompt, ref+" ") {
			prefix := "/"
			if req.Agent == session.Pi || req.Agent == session.OMP {
				prefix = "/skill:"
			}
			return prefix + req.Prompt[1:]
		}
	}
	return withSkillPaths(req.Prompt, refs)
}

func withSkillPaths(prompt string, refs []session.Skill) string {
	if len(refs) == 0 {
		return prompt
	}
	var b strings.Builder
	b.WriteString(prompt)
	b.WriteString("\n\nRead and follow the referenced skills for this request:")
	for _, s := range refs {
		fmt.Fprintf(&b, "\n- $%s: %q", s.Name, s.Path)
	}
	return b.String()
}
