package harness

import (
	"moshpit/internal/session"

	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func fixtureCLI(t *testing.T, name, script string) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\nset -eu\nprintf '%s\\n' \"$@\" > args\n"+script), 0700); err != nil {
		t.Fatal(err)
	}
	return dir
}

func readFixture(t *testing.T, dir, file string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, file))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestClaudeSlashCommands(t *testing.T) {
	dir := fixtureCLI(t, "claude", `
read -r request
printf '%s' "$request" > request
cat <<'EVENTS'
{"type":"control_response","response":{"request_id":"moshpit-models","subtype":"success","response":{"commands":[
  {"name":"loop","description":"Check\n repeatedly","aliases":["proactive","review"]},
  {"name":"review","description":"Check a PR"},
  {"name":"review","description":"Duplicate"},
  {"name":"__remote-workflow","builtin":true},{"name":"agents","builtin":true,"description":"(removed) Use /other"},
  {"name":"bad command"},{"name":"path/name"},{"name":"bad\u001b"},{"name":""},
  {"name":"local:build","description":"bad\u001b[31m"}
]}}}
EVENTS
`)
	got, err := SlashCommands(t.Context(), session.Claude, dir)
	want := []session.SlashCommand{
		{Name: "local:build"},
		{Name: "loop", Description: "Check repeatedly"},
		{Name: "proactive", Description: "Check repeatedly"},
		{Name: "review", Description: "Check a PR"},
	}
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("commands: %+v, error: %v", got, err)
	}
	if !strings.Contains(readFixture(t, dir, "request"), `"subtype":"initialize"`) {
		t.Fatal("command discovery should only send initialize")
	}
}

func TestPiSlashCommands(t *testing.T) {
	dir := fixtureCLI(t, "pi", `
read -r request
printf '%s' "$request" > request
echo '{"type":"response","id":"get_commands","success":true,"data":{"commands":[{"name":"skill:review","description":"Review a change","source":"skill"},{"name":"deploy","source":"extension"}]}}'
`)
	got, err := SlashCommands(t.Context(), session.Pi, dir)
	want := []session.SlashCommand{{Name: "deploy"}, {Name: "skill:review", Description: "Review a change"}}
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("commands: %+v, error: %v", got, err)
	}
	if !strings.Contains(readFixture(t, dir, "request"), `"type":"get_commands"`) ||
		!strings.Contains(readFixture(t, dir, "args"), "--no-session") {
		t.Fatal("expected a sessionless get_commands request")
	}
}

func TestCodexFastModels(t *testing.T) {
	dir := fixtureCLI(t, "codex", `
read -r init
echo '{"id":0,"result":{}}'
read -r initialized
read -r models
echo '{"id":1,"result":{"data":[{"model":"legacy","additionalSpeedTiers":["fast"]},{"model":"hidden","hidden":true,"serviceTiers":[{"id":"priority"}]}],"nextCursor":"next"}}'
read -r models
echo '{"id":2,"result":{"data":[{"model":"standard"},{"model":"modern","serviceTiers":[{"id":"priority"},{"id":"ultrafast"}]},{"model":"other","serviceTiers":[{"id":"ultrafast"}]}]}}'
read -r config
echo '{"id":-1,"result":{"config":{"model":"modern"}}}'
`)
	got, err := DiscoverModels(t.Context(), session.Codex, dir)
	if err != nil || !slices.Equal(got.IDs, []string{"modern", "legacy", "standard", "other"}) || !slices.Equal(got.FastModels, []string{"legacy", "modern"}) {
		t.Fatalf("catalog: %+v, err: %v", got, err)
	}
}

func TestThinkingArgs(t *testing.T) {
	for _, tc := range []struct {
		agent                     int
		name, flag, level, script string
	}{
		{session.Claude, "claude", "--effort", "max", `
read -r prompt
echo '{"type":"result","subtype":"success","result":"OK"}'
`},
		{session.Pi, "pi", "--thinking", "off", `
read -r prompt
echo '{"type":"response","id":"prompt","success":true}'
read -r accepted
echo '{"type":"response","id":"accepted","success":true,"data":{"isStreaming":false}}'
`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := fixtureCLI(t, tc.name, tc.script)
			path := filepath.Join(dir, "history.jsonl")
			if err := os.WriteFile(path, nil, 0600); err != nil {
				t.Fatal(err)
			}
			for _, id := range []string{"", path} {
				for _, level := range []string{"", tc.level} {
					req := Request{Agent: tc.agent, Prompt: "test", Directory: dir, SessionID: id, Thinking: level}
					if err := (Local{}).Run(t.Context(), req, func(Event) {}); err != nil {
						t.Fatal(err)
					}
					args := strings.Split(readFixture(t, dir, "args"), "\n")
					i := slices.Index(args, tc.flag)
					if level == "" && i >= 0 || level != "" && (i < 0 || args[i+1] != level) {
						t.Errorf("session %q, thinking %q: args = %q", id, level, args)
					}
				}
			}
		})
	}
}

func TestCodexProtocol(t *testing.T) {
	dir := fixtureCLI(t, "codex", `
read -r init
echo '{"id":0,"result":{}}'
read -r initialized
read -r thread
echo '{"id":1,"result":{"thread":{"id":"thread1"}}}'
read -r turn
printf '%s\n' "$init" "$initialized" "$thread" "$turn" > requests
printf '%s' "$thread" > thread
printf '%s' "$turn" > turn
cat <<'EVENTS'
{"id":2,"result":{"turn":{"id":"turn1"}}}
{"method":"turn/completed","params":{"threadId":"child","turn":{"status":"completed"}}}
{"method":"turn/completed","params":{"threadId":"thread1","turn":{"id":"stale","status":"completed"}}}
{"method":"item/started","params":{"item":{"id":"r","type":"reasoning"}}}
{"method":"item/reasoning/summaryTextDelta","params":{"itemId":"r","delta":"Thinking"}}
{"method":"item/started","params":{"item":{"id":"cmd","type":"commandExecution","command":"cat main.go","commandActions":[{"type":"read","name":"main.go","path":"/repo/main.go"}]}}}
{"method":"item/completed","params":{"item":{"id":"cmd","type":"commandExecution","aggregatedOutput":"package main"}}}
{"id":"approval","method":"item/fileChange/requestApproval","params":{}}
EVENTS
read -r decision
printf '%s' "$decision" > approval
cat <<'EVENTS'
{"method":"item/agentMessage/delta","params":{"itemId":"item","delta":"ok"}}
{"method":"item/completed","params":{"item":{"id":"item","type":"agentMessage","text":"ok!"}}}
{"method":"turn/completed","params":{"threadId":"thread1","turn":{"id":"turn1","status":"completed"}}}
EVENTS
`)
	for _, tc := range []struct {
		id, thinking string
		mode         session.ApprovalMode
		policy       string
		reviewer     any
		speed        session.Speed
	}{
		{"", "", session.Ask, "on-request", "user", ""},
		{"", "high", session.AutoReview, "on-request", "auto_review", session.Fast},
		{"thread1", "", session.AutoReview, "on-request", "auto_review", session.Standard},
		{"thread1", "xhigh", session.Ask, "on-request", "user", session.Fast},
		{"", "", session.NoApprovals, "never", nil, session.Standard},
		{"thread1", "high", session.NoApprovals, "never", nil, ""},
	} {
		var got []string
		req := Request{Agent: session.Codex, Prompt: "-test\n界", Directory: dir, SessionID: tc.id, Model: "example", Thinking: tc.thinking}
		req.Speed = tc.speed
		req.ApprovalMode = tc.mode
		req.MCP = &MCP{Socket: "test-socket", Token: "test-grant"}
		err := (Local{}).Run(t.Context(), req, func(e Event) {
			got = append(got, e.Kind+":"+e.Text+e.SessionID)
			if e.Kind == "tool" && e.Step != "Reading main.go" {
				t.Errorf("missing read summary: %+v", e)
			}
			if (e.Kind == "tool" || e.Kind == "result") && e.ToolID != "cmd" {
				t.Errorf("lost command ID: %+v", e)
			}
		})
		if err != nil {
			t.Fatal(err)
		}
		want := []string{"session:thread1", "thinking:", "thinking:Thinking", "tool:Run cat main.go", "result:package main", "text:ok", "text:!"}
		if !slices.Equal(got, want) {
			t.Fatalf("events = %q", got)
		}
		method := "thread/start"
		if tc.id != "" {
			method = "thread/resume"
		}
		var turn struct{ Params object }
		if err := json.Unmarshal([]byte(readFixture(t, dir, "turn")), &turn); err != nil {
			t.Fatal(err)
		}
		if effort, ok := turn.Params["effort"]; ok != (tc.thinking != "") || ok && effort != tc.thinking {
			t.Errorf("%s, thinking %q: turn params = %v", method, tc.thinking, turn.Params)
		}
		requests := readFixture(t, dir, "requests")
		var thread struct{ Params object }
		if err := json.Unmarshal([]byte(readFixture(t, dir, "thread")), &thread); err != nil {
			t.Fatal(err)
		}
		tier, present := thread.Params["serviceTier"]
		if present != (tc.speed != "") || tc.speed == session.Fast && tier != "priority" || tc.speed == session.Standard && tier != nil {
			t.Errorf("%s, speed %q: thread params = %v", method, tc.speed, thread.Params)
		}
		if thread.Params["approvalsReviewer"] != tc.reviewer || thread.Params["approvalPolicy"] != tc.policy || thread.Params["sandbox"] != nil {
			t.Fatalf("wrong approval settings on %s: %v", method, thread.Params)
		}
		if !strings.Contains(requests, `"mcp_servers.moshpit"`) || !strings.Contains(requests, `"PIT_MCP_TOKEN":"test-grant"`) {
			t.Fatalf("missing MCP configuration on %s", method)
		}
		for _, field := range []string{"initialize", "initialized", method, "turn/start", dir, `"model":"example"`, `"text":"-test\n界"`} {
			if !strings.Contains(requests, field) {
				t.Errorf("missing %s in %s", field, requests)
			}
		}
		decision := "decline"
		if tc.mode == session.NoApprovals {
			decision = "accept"
		}
		if !strings.Contains(readFixture(t, dir, "approval"), decision) || readFixture(t, dir, "args") != "app-server\n" {
			t.Fatal("incorrect approval or command")
		}
	}
}

func TestPiNoApprovals(t *testing.T) {
	dir := fixtureCLI(t, "pi", `
read -r prompt
echo '{"type":"extension_ui_request","id":"confirm","method":"confirm","title":"Allow edit?"}'
read -r approval
echo '{"type":"extension_ui_request","id":"choose","method":"select","title":"Pick a branch","options":["main","other"]}'
read -r question
printf '%s\n' "$approval" "$question" > decisions
echo '{"type":"response","id":"prompt","success":true}'
read -r accepted
echo '{"type":"response","id":"accepted","success":true,"data":{"isStreaming":false}}'
`)
	req := Request{Agent: session.Pi, Directory: dir, Prompt: "edit", ApprovalMode: session.NoApprovals}
	if err := (Local{}).Run(t.Context(), req, func(Event) {}); err != nil {
		t.Fatal(err)
	}
	decisions := readFixture(t, dir, "decisions")
	if !strings.Contains(decisions, `"confirmed":true`) || !strings.Contains(decisions, `"cancelled":true`) {
		t.Fatal(decisions)
	}
}

func TestPiProtocol(t *testing.T) {
	dir := fixtureCLI(t, "pi", `
read -r prompt
echo '{"type":"response","id":"prompt","command":"prompt","success":true}'
read -r accepted
echo '{"type":"response","id":"accepted","success":true,"data":{"isStreaming":true,"model":{"provider":"custom"}}}'
cat <<'EVENTS'
{"type":"message_end","message":{"role":"assistant","stopReason":"error","errorMessage":"retrying"}}
{"type":"agent_end"}
{"type":"tool_execution_start","toolCallId":"read1","toolName":"read","args":{"path":"main.go","i":"Checking startup flags"}}
{"type":"tool_execution_end","toolCallId":"read1","result":{"content":[{"type":"text","text":"package main"}]}}
{"type":"message_start"}
{"type":"message_update","assistantMessageEvent":{"type":"text_delta","delta":"Hello"}}
{"type":"message_end","message":{"role":"assistant","content":[{"type":"text","text":"Hello world"}]}}
{"type":"agent_settled"}
EVENTS
read -r settled
printf '%s\n' "$prompt" "$accepted" "$settled" > requests
printf '{"type":"response","id":"settled","success":true,"data":{"sessionFile":"%s"}}\n' "$PWD/history.jsonl"
`)
	path := filepath.Join(dir, "history.jsonl")
	if err := os.WriteFile(path, nil, 0600); err != nil {
		t.Fatal(err)
	}
	req := Request{Agent: session.Pi, Directory: dir, Prompt: "read", Model: "provider/model", SessionID: path}
	var got []string
	err := (Local{}).Run(t.Context(), req, func(e Event) {
		got = append(got, e.Kind+":"+e.Text+e.SessionID)
		if e.Kind == "tool" && e.Step != "Checking startup flags" {
			t.Errorf("missing tool intent: %+v", e)
		}
		if (e.Kind == "tool" || e.Kind == "result") && e.ToolID != "read1" {
			t.Errorf("lost read ID: %+v", e)
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"provider:custom", "tool:read main.go", "result:package main", "text:Hello", "text: world", "session:" + path}
	if !slices.Equal(got, want) {
		t.Fatalf("events = %q", got)
	}
	args := readFixture(t, dir, "args")
	if !strings.Contains(args, "--mode\nrpc\n--session\n"+path+"\n--model\nprovider/model") {
		t.Fatalf("args = %s", args)
	}
	if strings.Count(readFixture(t, dir, "requests"), "get_state") != 2 {
		t.Fatal("missing state barrier")
	}
}

func TestProtocolFailure(t *testing.T) {
	for _, tc := range []struct {
		agent      int
		data, want string
	}{
		{session.Claude, `{"type":"system","session_id":"c"}`, "EOF"},
		{session.Codex, `{"id":2,"error":{"message":"invalid model"}}`, "invalid model"},
		{session.Codex, `{"method":"turn/completed","params":{"turn":{"status":"failed","error":{"message":"turn failed"}}}}`, "turn failed"},
		{session.Pi, `{"type":"response","command":"prompt","success":false,"error":"not logged in"}`, "not logged in"},
		{session.Pi, `{"type":"message_end","message":{"role":"assistant","stopReason":"error","errorMessage":"quota reached"}}
{"type":"agent_settled"}
{"type":"response","id":"settled","success":true,"data":{}}`, "quota reached"},
	} {
		w := wire{Encoder: json.NewEncoder(io.Discard), Decoder: json.NewDecoder(strings.NewReader(tc.data))}
		emit := func(Event) {}
		var err error
		switch tc.agent {
		case session.Claude:
			err = w.claudeStream(emit)
		case session.Pi:
			err = w.piTurn(emit)
		case session.Codex:
			err = w.codexTurn("t", emit)
		}
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: got %v, want %q", tc.data, err, tc.want)
		}
	}
}

func TestModelCatalogPreference(t *testing.T) {
	t.Run("Codex", func(t *testing.T) {
		dir := fixtureCLI(t, "codex", `
read -r init
echo '{"id":0,"result":{}}'
read -r initialized
read -r page
echo '{"id":1,"result":{"data":[{"model":"first"},{"model":"hidden","hidden":true}],"nextCursor":"more"}}'
read -r page
echo '{"id":2,"result":{"data":[{"model":"preferred","isDefault":true},{"model":"project"}]}}'
read -r config
printf '{"id":-1,"result":{"config":{"model":"%s"}}}\n' "$PROJECT_MODEL"
`)
		for configured, first := range map[string]string{"project": "project", "hidden": "preferred", "": "preferred"} {
			t.Setenv("PROJECT_MODEL", configured)
			models, err := Models(t.Context(), session.Codex, dir)
			if err != nil || len(models) != 3 || models[0] != first || slices.Contains(models, "hidden") {
				t.Fatalf("configured %q: %v, %v", configured, models, err)
			}
		}
	})
	t.Run("Pi", func(t *testing.T) {
		dir := fixtureCLI(t, "pi", `
read -r list
echo '{"id":"get_available_models","type":"response","success":true,"data":{"models":[{"provider":"other","id":"small"},{"provider":"mine","id":"small"}]}}'
read -r state
echo '{"id":"get_state","type":"response","success":true,"data":{"model":{"provider":"mine","id":"small"}}}'
`)
		models, err := Models(t.Context(), session.Pi, dir)
		if err != nil || !slices.Equal(models, []string{"mine/small", "other/small"}) {
			t.Fatalf("active provider not first: %v, %v", models, err)
		}
	})
}

func TestPiHandledPrompt(t *testing.T) {
	var out bytes.Buffer
	w := wire{Encoder: json.NewEncoder(&out), Decoder: json.NewDecoder(strings.NewReader(`
{"type":"response","id":"prompt","success":true,"data":{"disposition":"handled"}}
{"type":"response","id":"accepted","success":true,"data":{"isStreaming":false,"isCompacting":false}}`))}
	if err := w.piTurn(func(Event) {}); err != nil || !strings.Contains(out.String(), "get_state") {
		t.Fatalf("barrier: %s %v", out.String(), err)
	}
}

func TestMissingExecutableAndEarlyExit(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	for i := range session.Agents {
		err := (Local{}).Run(t.Context(), Request{Agent: i}, func(Event) {})
		if err == nil || !strings.Contains(err.Error(), "executable file not found") {
			t.Errorf("%d: %v", i, err)
		}
	}
	err := runCLI(context.Background(), t.TempDir(), "/bin/sh", []string{"-c", "echo 'sign in first' >&2; exit 1"}, func(w wire) error { return w.Decode(&struct{}{}) })
	if err == nil || errors.Is(err, io.EOF) || !strings.Contains(err.Error(), "sign in first") {
		t.Fatalf("early exit: %v", err)
	}
}

func TestNativeImagePrompts(t *testing.T) {
	images := []session.Image{{MimeType: "image/png", Data: []byte("abc")}, {MimeType: "image/jpeg", Data: []byte("def")}}
	req := Request{Prompt: "describe", Images: images}
	codex := req.codexInput()
	if len(codex) != 3 || codex[0]["text"] != "describe" || codex[1]["type"] != "image" || codex[1]["url"] != "data:image/png;base64,YWJj" || codex[2]["url"] != "data:image/jpeg;base64,ZGVm" {
		t.Fatalf("Codex input = %+v", codex)
	}
	for _, agent := range []int{session.Claude, session.Pi} {
		var out bytes.Buffer
		var response string
		if agent == session.Claude {
			response = `{"type":"result","subtype":"success","result":"OK"}`
		} else {
			response = `{"type":"response","id":"accepted","success":true,"data":{"isStreaming":false}}`
		}
		w := wire{Encoder: json.NewEncoder(&out), Decoder: json.NewDecoder(strings.NewReader(response))}
		var err error
		if agent == session.Claude {
			err = w.claudePrompt(req.Prompt, func(Event) {}, images...)
		} else {
			err = w.piPrompt(req.Prompt, func(Event) {}, images...)
		}
		if err != nil {
			t.Fatal(err)
		}
		var body struct {
			Message json.RawMessage
			Images  []struct{ Type, Data, MimeType string }
		}
		if err := json.Unmarshal(out.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		if agent == session.Claude {
			var msg struct {
				Content []struct {
					Type, Text string
					Source     struct {
						Type, Data string
						Media      string `json:"media_type"`
					}
				}
			}
			if err := json.Unmarshal(body.Message, &msg); err != nil {
				t.Fatal(err)
			}
			if len(msg.Content) != 3 || msg.Content[0].Text != "describe" || msg.Content[1].Type != "image" || msg.Content[1].Source.Type != "base64" || msg.Content[1].Source.Media != "image/png" || msg.Content[1].Source.Data != "YWJj" || msg.Content[2].Source.Data != "ZGVm" {
				t.Fatal(out.String())
			}
		} else if string(body.Message) != `"describe"` || len(body.Images) != 2 || body.Images[0].Type != "image" || body.Images[0].MimeType != "image/png" || body.Images[0].Data != "YWJj" || body.Images[1].Data != "ZGVm" {
			t.Fatal(out.String())
		}
	}
}

func TestCodexGeneratedImage(t *testing.T) {
	const frames = `
{"id":2,"result":{"turn":{"id":"turn1"}}}
{"method":"item/completed","params":{"threadId":"other","item":{"type":"imageGeneration","status":"completed","savedPath":"/tmp/other.png"}}}
{"method":"item/completed","params":{"item":{"id":"tool","type":"mcpToolCall","result":{"content":[{"text":"original tool output"}]}}}}
{"method":"item/completed","params":{"item":{"id":"failed","type":"imageGeneration","status":"failed","savedPath":"/tmp/failed.png"}}}
{"method":"item/completed","params":{"item":{"id":"image","type":"imageGeneration","status":"completed","result":"iVBORw0KGgoAAAANSUhEUgAA","savedPath":"/tmp/seaside bike #1.png"}}}
{"method":"item/completed","params":{"item":{"id":"image","type":"imageGeneration","status":"completed","savedPath":"/tmp/seaside bike #1.png"}}}
{"method":"item/completed","params":{"item":{"id":"image2","type":"imageGeneration","status":"completed","fileId":"f","savedPath":"/tmp/another.png"}}}
{"method":"item/agentMessage/delta","params":{"itemId":"reply","delta":"Here is "}}
{"method":"item/completed","params":{"item":{"id":"reply","type":"agentMessage","text":"Here is your pelican!\n\n![Another](/tmp/another.png)"}}}
{"method":"turn/completed","params":{"threadId":"thread1","turn":{"id":"turn1","status":"completed"}}}
`
	w := wire{Decoder: json.NewDecoder(strings.NewReader(frames))}
	var chat session.Chat
	err := w.codexTurn("thread1", func(e Event) {
		role := e.Kind
		if role == "text" {
			role = "agent"
		}
		chat.Append(session.Message{Role: role, Text: e.Text})
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []session.Message{
		{Role: "result", Text: "original tool output"},
		{Role: "agent", Text: "Here is your pelican!\n\n![Another](/tmp/another.png)\n\n![Generated image](/tmp/seaside%20bike%20%231.png)"},
	}
	if !slices.Equal(chat.Messages, want) {
		t.Fatalf("got messages %+v, want %+v", chat.Messages, want)
	}
}

func TestCodexGeneratedImageWithCaption(t *testing.T) {
	// The model can send just a caption. The only image reference is on
	// the separate completed generation, whose result is a base64 string.
	w := wire{Decoder: json.NewDecoder(strings.NewReader(`
{"method":"item/completed","params":{"item":{"type":"imageGeneration","id":"exec-1","status":"completed","savedPath":"/home/me/.codex/generated_images/thread/exec-1.png","result":"iVBORw0K"}}}
{"method":"item/completed","params":{"item":{"type":"agentMessage","id":"caption","text":"Here’s your pelican! 🚲"}}}
{"method":"turn/completed","params":{"threadId":"thread","turn":{"status":"completed"}}}
`))}
	var reply strings.Builder
	if err := w.codexTurn("thread", func(e Event) {
		if e.Kind == "text" {
			reply.WriteString(e.Text)
		}
	}); err != nil {
		t.Fatal(err)
	}
	if reply.String() != "Here’s your pelican! 🚲\n\n![Generated image](/home/me/.codex/generated_images/thread/exec-1.png)" {
		t.Fatalf("unexpected reply %q", reply.String())
	}
}
