package harness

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
		`{"type":"assistant","message":{"content":[{"type":"tool_use","id":"test","name":"Bash","input":{"command":"go test","description":"Checking the build"}}]}}`,
		`{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"test","content":""}]}}`,
		`{"type":"result","subtype":"success","is_error":false,"session_id":"claude-123"}`,
	}, "\n")
	var events []Event
	if err := (wire{Decoder: json.NewDecoder(strings.NewReader(stream))}).claudeStream(func(event Event) {
		events = append(events, event)
	}); err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, event := range events {
		if event.Kind != "session" {
			got = append(got, event.Kind+":"+event.Text)
		}
	}
	want := []string{"text:Hello", "thinking:Considering", "tool:Read main.go", "tool:Bash Checking the build", "result:"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("events = %v, want %v", got, want)
	}
	call, result := events[len(events)-2], events[len(events)-1]
	if call.Step != "Checking the build" || call.ToolID != "test" || result.ToolID != call.ToolID {
		t.Fatalf("lost tool activity: %+v, %+v", call, result)
	}
}

func TestReadClaudeStreamReturnsResultError(t *testing.T) {
	err := (wire{Decoder: json.NewDecoder(strings.NewReader(`{"type":"result","subtype":"error","is_error":true,"result":"permission denied"}`))}).claudeStream(func(Event) {})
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
		var events []Event
		req := Request{Prompt: "--help", Model: "Sonnet 4.6", Directory: dir, SessionID: "claude-test",
			Approve: func(detail string) bool { return yes && strings.Contains(detail, "ok.txt") }}
		err := (Local{}).Run(t.Context(), req, func(event Event) { events = append(events, event) })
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
		if !strings.Contains(readFixture(t, dir, "prompt"), "--help") || len(events) != 2 || events[1].Text != "OK" {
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
