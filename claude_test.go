package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestReadClaudeStreamNormalizesEvents(t *testing.T) {
	stream := strings.Join([]string{
		`{"type":"system","subtype":"init","session_id":"claude-123"}`,
		`{"type":"stream_event","session_id":"claude-123","event":{"type":"content_block_delta","delta":{"type":"text_delta","text":"Hello"}}}`,
		`{"type":"stream_event","session_id":"claude-123","event":{"type":"content_block_delta","delta":{"type":"thinking_delta","thinking":"Considering"}}}`,
		`{"type":"assistant","uuid":"tool-event","session_id":"claude-123","message":{"content":[{"type":"tool_use","name":"Read","input":{"file_path":"main.go"}}]}}`,
		`{"type":"result","subtype":"success","is_error":false,"session_id":"claude-123"}`,
	}, "\n")
	var events []harnessEvent
	if err := readClaudeStream(strings.NewReader(stream), func(event harnessEvent) {
		events = append(events, event)
	}); err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, event := range events {
		if event.kind != "session" {
			got = append(got, event.kind+":"+event.text)
		}
	}
	want := []string{"text:Hello", "thinking:Considering", "tool:Read main.go"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("events = %v, want %v", got, want)
	}
}

func TestReadClaudeStreamReturnsResultError(t *testing.T) {
	err := readClaudeStream(strings.NewReader(`{"type":"result","subtype":"error","is_error":true,"result":"permission denied"}`), func(harnessEvent) {})
	if err == nil || err.Error() != "permission denied" {
		t.Fatalf("error = %v", err)
	}
}

func TestClaudeModelAliases(t *testing.T) {
	for name, want := range map[string]string{"Sonnet 4.6": "sonnet", "Opus 4.6": "opus", "Haiku 4.5": "haiku", "custom": "custom"} {
		if got := claudeModel(name); got != want {
			t.Errorf("claudeModel(%q) = %q, want %q", name, got, want)
		}
	}
}

func TestClaudeEventsPersistAndFinish(t *testing.T) {
	ctx := context.Background()
	s := openTestStore(t)
	persistent, err := newPersistentModel(ctx, "/repo", s)
	if err != nil {
		t.Fatal(err)
	}
	m := persistent.model
	m.selected = 1
	m.chat().status = "ready"
	m.chat().runID = 42
	m.chat().messages = append(m.chat().messages, message{role: "agent"})
	m.agentStream = &agentStream{process: harnessRequest{runID: 42}}
	m.agentRunning = true
	updated, _ := m.Update(agentEventMsg{runID: 42, event: harnessEvent{kind: "session", sessionID: "resume-me"}})
	m = updated.(model)
	updated, _ = m.Update(agentEventMsg{runID: 42, event: harnessEvent{kind: "text", text: "Hello"}})
	m = updated.(model)
	updated, _ = m.Update(agentEventMsg{runID: 42, event: harnessEvent{kind: "text", text: " world"}})
	m = updated.(model)
	m.agentStream = &agentStream{process: harnessRequest{runID: 42}}
	m.agentRunning = true
	updated, _ = m.Update(agentFinishedMsg{runID: 42})
	m = updated.(model)
	persistent.model = m
	if err := s.save(ctx, m); err != nil {
		t.Fatal(err)
	}
	if m.chat().sessionID != "resume-me" || m.chat().status != "done" || m.agentRunning {
		t.Fatalf("wrong completed chat: %+v", m.chat())
	}
	messages := m.chat().messages
	if got := messages[len(messages)-1]; got.role != "agent" || got.text != "Hello world" {
		t.Fatalf("stream text = %+v", got)
	}
}

func TestClaudeHarnessWithFakeExecutable(t *testing.T) {
	dir := t.TempDir()
	argsPath := filepath.Join(dir, "args.json")
	script := "#!/bin/sh\nprintf '%s\\n' \"$@\" | jq -R -s -c 'split(\"\\n\")[:-1]' > " + argsPath + "\n" +
		"jq -nc '{type:\"system\",subtype:\"init\",session_id:\"claude-test\"}'\n" +
		"jq -nc '{type:\"stream_event\",event:{type:\"content_block_delta\",delta:{type:\"text_delta\",text:\"OK\"}}}'\n" +
		"jq -nc '{type:\"result\",subtype:\"success\",is_error:false}'\n"
	path := filepath.Join(dir, "claude")
	if err := os.WriteFile(path, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	var events []harnessEvent
	h := newClaudeHarness()
	err := h.run(context.Background(), harnessRequest{
		runID: 7, prompt: "hello", model: "Sonnet 4.6", directory: dir, sessionID: "claude-test",
	}, func(event harnessEvent) { events = append(events, event) })
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(argsPath)
	if err != nil {
		t.Fatal(err)
	}
	var args []string
	if err := json.Unmarshal(data, &args); err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(args, " ")
	for _, want := range []string{"--resume claude-test", "--model sonnet", "--permission-prompts none", "hello"} {
		if !strings.Contains(joined, want) {
			t.Errorf("arguments %q do not include %q", joined, want)
		}
	}
	if len(events) == 0 || events[len(events)-1].text != "OK" {
		t.Fatalf("events = %+v", events)
	}
}

func TestRunProcessesCancellation(t *testing.T) {
	processes := newRunProcesses()
	if _, err := os.Stat("/bin/sleep"); err != nil {
		t.Skip("sleep executable unavailable")
	}
	command := exec.Command("/bin/sleep", "5")
	if err := command.Start(); err != nil {
		t.Fatal(err)
	}
	processes.add(9, command)
	processes.cancel(9)
	done := make(chan error, 1)
	go func() { done <- command.Wait() }()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("cancelled process exited successfully")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("cancelled process did not exit")
	}
	processes.remove(9)
	if len(processes.commands) != 0 {
		t.Fatal("cancelled process remains registered")
	}
}

func TestAgentFinishPreservesFailure(t *testing.T) {
	m := testModel()
	m.chat().runID = 88
	m.agentRunning = true
	m.agentStream = &agentStream{process: harnessRequest{runID: 88}}
	m.finishAgent(agentFinishedMsg{runID: 88, err: errors.New("authentication required")})
	if m.chat().status != "error" || !strings.Contains(m.chat().messages[len(m.chat().messages)-1].text, "authentication required") {
		t.Fatal("agent failure was not shown")
	}
}
