package harness

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"moshpit/internal/session"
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

func TestClaudeLoginCommand(t *testing.T) {
	t.Setenv("PATH", t.TempDir()) // Signing in can't be done by the headless CLI.
	req := Request{Agent: session.Claude, Prompt: " /login\n"}
	err := (Local{}).Run(t.Context(), req, func(e Event) { t.Errorf("unexpected event: %+v", e) })
	if err == nil || !strings.Contains(err.Error(), "claude auth login") || !strings.Contains(err.Error(), "terminal") {
		t.Fatalf("login error = %v", err)
	}
}

func TestClaudeSignedOut(t *testing.T) {
	for _, stream := range []string{
		`{"type":"system","subtype":"ui_invalidate","event":"ui.render"}
{"type":"assistant","error":"authentication_failed","message":{"content":[{"type":"text","text":"Not logged in · Please run /login"}]}}
{"type":"result","subtype":"success","is_error":true,"result":"Not logged in · Please run /login"}`,
		`{"type":"result","subtype":"error_during_execution","errors":["Not logged in · Please run /login"]}`,
	} {
		w := wire{Decoder: json.NewDecoder(strings.NewReader(stream))}
		err := w.claudeStream(func(e Event) { t.Errorf("unexpected event: %+v", e) })
		if err == nil || !strings.Contains(err.Error(), "claude auth login") || strings.Contains(err.Error(), "/login") {
			t.Fatalf("sign-in error = %v", err)
		}
	}
}

func TestClaudeLoginMentionIsOrdinaryText(t *testing.T) {
	dir := fixtureCLI(t, "claude", `
read -r prompt
echo '{"type":"assistant","message":{"content":[{"type":"text","text":"Please run /login"}]}}'
echo '{"type":"result","subtype":"success","result":"Please run /login"}'
`)
	req := Request{Agent: session.Claude, Directory: dir, Prompt: "What does /login mean?"}
	var reply string
	err := (Local{}).Run(t.Context(), req, func(e Event) { reply += e.Text })
	if err != nil || reply != "Please run /login" {
		t.Fatalf("reply = %q, error = %v", reply, err)
	}
}

func TestClaudeModelAliases(t *testing.T) {
	for name, want := range map[string]string{"Sonnet 4.6": "sonnet", "Opus 4.6": "opus", "Haiku 4.5": "haiku", "custom": "custom"} {
		if got := claudeModel(name); got != want {
			t.Errorf("claudeModel(%q) = %q, want %q", name, got, want)
		}
	}
	for _, id := range []string{"claude-opus-5-5[1m]", "Opus 5.5", "Haiku-custom", "SonnetCustom"} {
		if got := claudeModel(id); got != id {
			t.Errorf("rewrote model %q as %q", id, got)
		}
	}
}

func TestClaudeCatalog(t *testing.T) {
	dir := fixtureCLI(t, "claude", `
test "$CLAUDE_CODE_AUTO_CONNECT_IDE" = 0
read -r request
printf '%s' "$request" > request
cat <<'EVENTS'
{"type":"system","subtype":"init"}
{"type":"control_response","response":{"request_id":"unrelated","subtype":"error","error":"skip this"}}
{"type":"control_response","response":{"request_id":"moshpit-models","subtype":"success","response":{"models":[{"value":"sonnet","resolvedModel":"claude-sonnet-5-5","displayName":"Sonnet 5.5"},{"value":"default","resolvedModel":"claude-opus-5-5[1m]","displayName":"Default (recommended)","supportsFastMode":true},{"value":"opus[1m]","resolvedModel":"claude-opus-5-5[1m]","displayName":"Opus 5.5 (1M)","supportsFastMode":true},{"value":"vendor/custom"},{"value":""}]}}}
EVENTS
`)
	got, err := DiscoverModels(t.Context(), session.Claude, dir)
	want := []string{"claude-opus-5-5[1m]", "claude-sonnet-5-5", "vendor/custom"}
	if err != nil || !slices.Equal(got.IDs, want) || got.Labels[want[0]] != "Opus 5.5 (1M)" || got.Aliases["sonnet"] != want[1] {
		t.Fatalf("catalog: %+v, err: %v", got, err)
	}
	args := readFixture(t, dir, "args")
	if !slices.Equal(got.FastModels, []string{want[0]}) {
		t.Fatalf("fast models = %q", got.FastModels)
	}
	for _, flag := range []string{"--no-session-persistence", "--strict-mcp-config", `{"disableAllHooks":true,"fastMode":true}`} {
		if !strings.Contains(args, flag) {
			t.Errorf("missing %q in %s", flag, args)
		}
	}
	var request struct {
		Type    string
		Request struct{ Subtype string }
	}
	if json.Unmarshal([]byte(readFixture(t, dir, "request")), &request) != nil || request.Type != "control_request" || request.Request.Subtype != "initialize" {
		t.Fatal("model discovery should only send initialize")
	}
}

func TestClaudeCatalogFallback(t *testing.T) {
	for _, output := range []string{
		`{"type":"control_response","response":{"request_id":"moshpit-models","subtype":"error","error":"not available"}}`,
		`{"type":"control_response","response":{"request_id":"moshpit-models","subtype":"success","response":{"models":[{"value":"default"}]}}}`,
		"unexpected output",
	} {
		dir := fixtureCLI(t, "claude", "read -r request\necho '"+output+"'")
		ids, err := Models(t.Context(), session.Claude, dir)
		if err != nil || !slices.Equal(ids, []string{"Sonnet", "Opus", "Haiku"}) {
			t.Fatalf("fallback: %q, %v", ids, err)
		}
	}
}

func TestClaudeSessionSpeed(t *testing.T) {
	dir := fixtureCLI(t, "claude", `
read -r prompt
echo '{"type":"result","subtype":"success","result":"OK"}'
`)
	for _, id := range []string{"", "saved"} {
		for speed, settings := range map[session.Speed]string{"": "", session.Fast: `{"fastMode":true}`, session.Standard: `{"fastMode":false}`} {
			req := Request{Agent: session.Claude, Directory: dir, Prompt: "test", SessionID: id, Speed: speed, Thinking: "high"}
			if err := (Local{}).Run(t.Context(), req, func(Event) {}); err != nil {
				t.Fatal(err)
			}
			args := strings.Split(readFixture(t, dir, "args"), "\n")
			i := slices.Index(args, "--settings")
			if (i >= 0) != (settings != "") || i >= 0 && args[i+1] != settings || !slices.Contains(args, "high") {
				t.Errorf("session %q speed %q: %q", id, speed, args)
			}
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
	for _, tc := range []struct {
		mode  session.ApprovalMode
		flag  string
		allow bool
	}{
		{session.Ask, "default", true}, {session.Ask, "default", false},
		{session.AutoReview, "auto", true}, {session.AutoReview, "auto", false},
		{session.NoApprovals, "bypassPermissions", true},
	} {
		var events []Event
		req := Request{Prompt: "--help", Model: "Sonnet 4.6", Directory: dir, SessionID: "claude-test", ApprovalMode: tc.mode,
			AskApproval: func(detail session.Approval) bool {
				if tc.mode == session.NoApprovals {
					t.Fatal("unexpected Claude approval prompt")
				}
				return tc.allow && strings.Contains(detail.Text, "ok.txt")
			}}
		err := (Local{}).Run(t.Context(), req, func(event Event) { events = append(events, event) })
		if err != nil {
			t.Fatal(err)
		}
		args := strings.Join(strings.Fields(readFixture(t, dir, "args")), " ")
		for _, want := range []string{"--resume claude-test", "--model sonnet", "--permission-prompt-tool stdio", "--input-format stream-json", "--permission-mode " + tc.flag} {
			if !strings.Contains(args, want) {
				t.Errorf("arguments %q do not include %q", args, want)
			}
		}
		approval := readFixture(t, dir, "approval")
		if strings.Contains(approval, "updatedInput") != tc.allow || !strings.Contains(approval, `"request_id":"r"`) {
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
