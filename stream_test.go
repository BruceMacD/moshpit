package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

func BenchmarkStreamingView(b *testing.B) {
	m := newModel("/repo")
	m.createChat()
	m.width, m.height = 120, 38
	m.focus = focusComposer
	for range 500 {
		m.chat().messages = append(m.chat().messages, message{"user", "Check the build."}, message{"agent", "The build passed. Here is the code.\n```go\nconst x = 1\n```"})
	}
	m.chat().messages = append(m.chat().messages, message{"agent", ""})
	m.View()
	text := strings.Repeat("A streamed response. ", 100)
	b.ReportAllocs()
	for i := 0; b.Loop(); i++ {
		m.chat().messages[1000].text = text[:1000+i%1000]
		m.View()
	}
}

func TestEmptyWorkspaceAndModelChoices(t *testing.T) {
	m := resized(newModel("/workspace/score"), 80, 24)
	if len(m.chats) != 0 || len(m.projects) != 1 || len(m.favorites) != 0 || m.projects[0].name != "score" || m.Init() == nil {
		t.Fatal("unexpected initial state")
	}

	m.openForm()
	m.form.agent = pi
	m.addModels(catalogMsg{agent: pi, models: []string{"a/b", "a/b", "c/d"}})
	m.form.field = 2
	press(&m, "right")
	m.addModels(catalogMsg{agent: pi, models: []string{"c/d", "e/f"}})
	press(&m, "ctrl+enter")
	if m.chat().model != "a/b" || len(m.models[pi]) != 4 || m.chat().projectPath != "/workspace/score" {
		t.Fatalf("wrong model: %+v", m.chat())
	}
}

type approvalHarness struct{}

func (approvalHarness) run(ctx context.Context, r harnessRequest, emit func(harnessEvent)) error {
	emit(harnessEvent{kind: "session", sessionID: fmt.Sprint(r.agent)})
	if !r.approve("Edit " + r.prompt) {
		return ctx.Err()
	}
	for range 300 {
		emit(harnessEvent{kind: "text", text: "x"})
	}
	return nil
}

func TestConcurrentStreamsAndApprovals(t *testing.T) {
	m := resized(newModel("/repo"), 90, 24)
	defer m.CloseAgents()
	m.harness = approvalHarness{}
	m.focus = focusComposer
	// Skip the independent spinner command.
	m.ticking = true
	var next [agentCount]tea.Cmd
	for i := range agents {
		m.form.agent = i
		m.createChat()
		m.chat().insert(agents[i].name)
		start := press(&m, "enter")
		next[i] = m.applyAgentEvent(start().(agentEventMsg))
		if m.chat().approval == nil || !strings.Contains(strings.Join(plainRows(m), "\n"), "Ctrl+Y Allow once") {
			t.Fatal("approval missing")
		}
	}
	if len(m.streams) != 3 {
		t.Fatal("did not start three agents")
	}
	m.chat().insert("preserve my draft")
	press(&m, "ctrl+y")
	m.selected = codex
	press(&m, "esc")
	m.selected = claude
	press(&m, "ctrl+n")
	for i, cmd := range next {
		for cmd != nil {
			updated, more := m.Update(cmd())
			m = updated.(model)
			cmd = more
		}
		c := m.chats[i]
		if c.sessionID != fmt.Sprint(i) || c.approval != nil {
			t.Fatalf("run routing failure: %+v", c)
		}
	}
	if m.chats[codex].status != "cancelled" || m.chats[claude].status != "done" || len(m.streams) != 0 {
		t.Fatal("incorrect completion state")
	}
	c := m.chats[pi]
	if c.draft != "preserve my draft" || !c.unread || c.messages[len(c.messages)-1].text != strings.Repeat("x", 300) {
		t.Fatalf("lost streamed content: %+v", c)
	}
}

func TestStreamPreservesScrollAndLayout(t *testing.T) {
	m := resized(testModel(), 78, 18)
	m.streams[1] = &agentStream{}
	m.focus = focusChat
	m.chat().scroll = latest
	m.scrollBy(-3)
	pos := m.scrollOffset()
	for _, event := range []harnessEvent{{kind: "tool", text: "Run git status"}, {kind: "result", text: "real output"}, {kind: "text", text: "More text"}, {kind: "text", text: " and more"}} {
		m.applyAgentEvent(agentEventMsg{1, []harnessEvent{event}})
		actual := m.View().Content
		m.lines = &lineCache{}
		if actual != m.View().Content || m.scrollOffset() != pos {
			t.Fatal("stream moved the viewport or reused stale lines")
		}
	}
	press(&m, "g")
	if strings.Contains(strings.Join(plainRows(m), "\n"), "real output") {
		t.Fatal("unexpanded output leaked into the transcript")
	}
	press(&m, "e")
	if !strings.Contains(strings.Join(plainRows(m), "\n"), "real output") {
		t.Fatal("missing tool output")
	}
}

func TestWorktree(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("requires Git")
	}
	dir := filepath.Join(t.TempDir(), "project")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	m := newModel(dir)
	defer m.CloseAgents()
	m.openForm()
	m.form.worktree = true
	run := func() {
		cmd := press(&m, "ctrl+enter")
		updated, _ := m.Update(cmd())
		m = updated.(model)
	}
	run()
	if !m.form.open || m.form.creating || len(m.chats) != 0 || !strings.Contains(m.notice, "Worktree") {
		t.Fatal("worktree failure created a session")
	}
	for _, args := range [][]string{{"init", "-q"}, {"-c", "user.name=test", "-c", "user.email=test@example.invalid", "-c", "commit.gpgSign=false", "commit", "--allow-empty", "-m", "initial"}} {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git: %s, %v", out, err)
		}
	}
	run()
	if _, err := os.Stat(filepath.Join(m.chat().worktree, ".git")); err != nil || m.form.open {
		t.Fatalf("worktree failed: %v %s", err, m.notice)
	}
}
