package main

import (
	"context"
	"fmt"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
)

type catalogMsg struct {
	agent  int
	models []string
	err    error
}

// The CLI default is always usable. Populate additional choices on demand
// without blocking the form or changing the current selection.
func (m *model) discoverModels() tea.Cmd {
	var commands []tea.Cmd
	dir, parent := m.projects[m.form.project].path, m.ctx
	for _, agent := range []int{codex, pi} {
		if m.catalogRequested[agent] {
			continue
		}
		m.catalogRequested[agent] = true
		commands = append(commands, func() tea.Msg {
			ctx, cancel := context.WithTimeout(parent, 10*time.Second)
			defer cancel()
			msg := catalogMsg{agent: agent}
			if agent == codex {
				msg.models, msg.err = codexModels(ctx, dir)
			} else {
				msg.models, msg.err = piModels(ctx, dir)
			}
			return msg
		})
	}
	return tea.Batch(commands...)
}

func (m *model) addModels(msg catalogMsg) {
	if msg.err != nil {
		m.catalogRequested[msg.agent] = false
		return
	}
	for _, name := range msg.models {
		if !slices.Contains(m.models[msg.agent], name) {
			m.models[msg.agent] = append(m.models[msg.agent], name)
		}
	}
}

type worktreeMsg struct {
	path string
	err  error
}

func (m model) prepareWorktree() tea.Cmd {
	return func() tea.Msg {
		dir := m.projects[m.form.project].path
		slug := fmt.Sprintf("session-%d", m.nextChatID+1)
		path := filepath.Join(filepath.Dir(dir), "."+filepath.Base(dir)+"-worktrees", slug)
		cmd := exec.CommandContext(m.ctx, "git", "worktree", "add", "-b", "orchestra/"+slug, path, "HEAD")
		cmd.Dir = dir
		if output, err := cmd.CombinedOutput(); err != nil {
			detail := strings.TrimSpace(string(output))
			if detail == "" {
				detail = err.Error()
			}
			return worktreeMsg{err: fmt.Errorf("Worktree: %s", detail)}
		}
		return worktreeMsg{path: path}
	}
}
