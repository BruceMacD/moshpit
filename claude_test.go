package main

import (
	"context"
	"encoding/json"
	"errors"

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
	if err := (wire{Decoder: json.NewDecoder(strings.NewReader(stream))}).claudeStream(func(event harnessEvent) {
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
	err := (wire{Decoder: json.NewDecoder(strings.NewReader(`{"type":"result","subtype":"error","is_error":true,"result":"permission denied"}`))}).claudeStream(func(harnessEvent) {})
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
	m.createChat()
	m.chat().status = "ready"
	m.chat().runID = 42
	m.chat().messages = append(m.chat().messages, message{role: "agent"})
	m.streams[42] = &agentStream{cancel: func() {}}

	updated, _ := m.Update(agentEventMsg{runID: 42, events: []harnessEvent{{kind: "session", sessionID: "resume-me"}}})
	m = updated.(model)
	updated, _ = m.Update(agentEventMsg{runID: 42, events: []harnessEvent{{kind: "text", text: "Hello"}}})
	m = updated.(model)
	updated, _ = m.Update(agentEventMsg{runID: 42, events: []harnessEvent{{kind: "text", text: " world"}}})
	m = updated.(model)
	m.streams[42] = &agentStream{cancel: func() {}}

	updated, _ = m.Update(agentFinishedMsg{runID: 42})
	m = updated.(model)
	persistent.model = m
	if err := s.save(ctx, m); err != nil {
		t.Fatal(err)
	}
	if m.chat().sessionID != "resume-me" || m.chat().status != "done" || len(m.streams) != 0 {
		t.Fatalf("wrong completed chat: %+v", m.chat())
	}
	messages := m.chat().messages
	if got := messages[len(messages)-1]; got.role != "agent" || got.text != "Hello world" {
		t.Fatalf("stream text = %+v", got)
	}
}

func TestClaudePermissions(t *testing.T) {
	dir := fixtureCLI(t, "claude", `
read -r prompt
printf '%s' "$prompt" > prompt
cat <<'EVENTS'
{"type":"system","subtype":"init","session_id":"claude-test"}
{"type":"control_request","request_id":"r","request":{"subtype":"can_use_tool","tool_name":"Write","input":{"file_path":"ok.txt","content":"Hi"}}}
EVENTS
read -r decision
printf '%s' "$decision" > approval
echo '{"type":"result","subtype":"success","result":"OK"}'
`)
	for _, yes := range []bool{true, false} {
		var events []harnessEvent
		req := harnessRequest{prompt: "--help", model: "Sonnet 4.6", directory: dir, sessionID: "claude-test",
			approve: func(detail string) bool { return yes && strings.Contains(detail, "ok.txt") }}
		err := (localHarness{}).run(t.Context(), req, func(event harnessEvent) { events = append(events, event) })
		if err != nil {
			t.Fatal(err)
		}
		args := strings.Join(strings.Fields(readFixture(t, dir, "args")), " ")
		for _, want := range []string{"--resume claude-test", "--model sonnet", "--permission-prompt-tool stdio", "--input-format stream-json"} {
			if !strings.Contains(args, want) {
				t.Errorf("arguments %q do not include %q", args, want)
			}
		}
		approval := readFixture(t, dir, "approval")
		if strings.Contains(approval, "updatedInput") != yes || !strings.Contains(approval, `"request_id":"r"`) {
			t.Fatalf("approval = %s", approval)
		}
		if !strings.Contains(readFixture(t, dir, "prompt"), "--help") || len(events) != 2 || events[1].text != "OK" {
			t.Fatalf("events: %+v", events)
		}
	}
}

func TestCancelCLI(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	start := time.Now()
	err := runCLI(ctx, t.TempDir(), "/bin/sleep", []string{"5"}, func(w wire) error {
		cancel()
		return w.Decode(&struct{}{})
	})
	if !errors.Is(err, context.Canceled) || time.Since(start) > 2*time.Second {
		t.Fatalf("cancel: %v", err)
	}
}

func TestAgentFinishPreservesFailure(t *testing.T) {
	m := testModel()
	m.chat().runID = 88

	m.streams[88] = &agentStream{cancel: func() {}}
	m.finishAgent(agentFinishedMsg{runID: 88, err: errors.New("authentication required")})
	if m.chat().status != "error" || !strings.Contains(m.chat().messages[len(m.chat().messages)-1].text, "authentication required") {
		t.Fatal("agent failure was not shown")
	}
}
