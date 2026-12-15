package main

import (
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

func TestCodexProtocol(t *testing.T) {
	dir := fixtureCLI(t, "codex", `
read -r init
echo '{"id":0,"result":{}}'
read -r initialized
read -r thread
echo '{"id":1,"result":{"thread":{"id":"thread1"}}}'
read -r turn
printf '%s\n' "$init" "$initialized" "$thread" "$turn" > requests
cat <<'EVENTS'
{"id":2,"result":{"turn":{"id":"turn1"}}}
{"method":"turn/completed","params":{"threadId":"child","turn":{"status":"completed"}}}
{"method":"turn/completed","params":{"threadId":"thread1","turn":{"id":"stale","status":"completed"}}}
{"method":"item/reasoning/summaryTextDelta","params":{"itemId":"r","delta":"Thinking"}}
{"method":"item/started","params":{"item":{"type":"commandExecution","command":"pwd"}}}
{"method":"item/completed","params":{"item":{"type":"commandExecution","aggregatedOutput":"/repo"}}}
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
	for _, id := range []string{"", "thread1"} {
		var got []string
		req := harnessRequest{agent: codex, prompt: "-test\n界", directory: dir, sessionID: id, model: "example"}
		err := (localHarness{}).run(t.Context(), req, func(e harnessEvent) { got = append(got, e.kind+":"+e.text+e.sessionID) })
		if err != nil {
			t.Fatal(err)
		}
		want := []string{"session:thread1", "thinking:Thinking", "tool:Run pwd", "result:/repo", "text:ok", "text:!"}
		if !slices.Equal(got, want) {
			t.Fatalf("events = %q", got)
		}
		method := "thread/start"
		if id != "" {
			method = "thread/resume"
		}
		requests := readFixture(t, dir, "requests")
		for _, field := range []string{"initialize", "initialized", method, "turn/start", dir, `"model":"example"`, `"text":"-test\n界"`} {
			if !strings.Contains(requests, field) {
				t.Errorf("missing %s in %s", field, requests)
			}
		}
		if !strings.Contains(readFixture(t, dir, "approval"), "decline") || readFixture(t, dir, "args") != "app-server\n" {
			t.Fatal("incorrect approval or command")
		}
	}
}

func TestPiProtocol(t *testing.T) {
	dir := fixtureCLI(t, "pi", `
read -r prompt
echo '{"type":"response","id":"prompt","command":"prompt","success":true}'
read -r accepted
echo '{"type":"response","id":"accepted","success":true,"data":{"isStreaming":true}}'
cat <<'EVENTS'
{"type":"message_end","message":{"role":"assistant","stopReason":"error","errorMessage":"retrying"}}
{"type":"agent_end"}
{"type":"tool_execution_start","toolName":"read","args":{"path":"main.go"}}
{"type":"tool_execution_end","result":{"content":[{"type":"text","text":"package main"}]}}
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
	req := harnessRequest{agent: pi, directory: dir, prompt: "read", model: "provider/model", sessionID: path}
	var got []string
	err := (localHarness{}).run(t.Context(), req, func(e harnessEvent) { got = append(got, e.kind+":"+e.text+e.sessionID) })
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"tool:read main.go", "result:package main", "text:Hello", "text: world", "session:" + path}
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
		{claude, `{"type":"system","session_id":"c"}`, "EOF"},
		{codex, `{"id":2,"error":{"message":"invalid model"}}`, "invalid model"},
		{codex, `{"method":"turn/completed","params":{"turn":{"status":"failed","error":{"message":"turn failed"}}}}`, "turn failed"},
		{pi, `{"type":"response","command":"prompt","success":false,"error":"not logged in"}`, "not logged in"},
		{pi, `{"type":"message_end","message":{"role":"assistant","stopReason":"error","errorMessage":"quota reached"}}
{"type":"agent_settled"}
{"type":"response","id":"settled","success":true,"data":{}}`, "quota reached"},
	} {
		w := wire{nil, json.NewEncoder(io.Discard), json.NewDecoder(strings.NewReader(tc.data))}
		emit := func(harnessEvent) {}
		var err error
		switch tc.agent {
		case claude:
			err = w.claudeStream(emit)
		case pi:
			err = w.piTurn(emit)
		case codex:
			err = w.codexTurn("t", emit)
		}
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: got %v, want %q", tc.data, err, tc.want)
		}
	}
}

func TestPiHandledPrompt(t *testing.T) {
	var out bytes.Buffer
	w := wire{nil, json.NewEncoder(&out), json.NewDecoder(strings.NewReader(`
{"type":"response","id":"prompt","success":true,"data":{"disposition":"handled"}}
{"type":"response","id":"accepted","success":true,"data":{"isStreaming":false,"isCompacting":false}}`))}
	if err := w.piTurn(func(harnessEvent) {}); err != nil || !strings.Contains(out.String(), "get_state") {
		t.Fatalf("barrier: %s %v", out.String(), err)
	}
}

func TestMissingExecutableAndEarlyExit(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	for i := range agents {
		err := (localHarness{}).run(t.Context(), harnessRequest{agent: i}, func(harnessEvent) {})
		if err == nil || !strings.Contains(err.Error(), "executable file not found") {
			t.Errorf("%d: %v", i, err)
		}
	}
	err := runCLI(context.Background(), t.TempDir(), "/bin/sh", []string{"-c", "echo 'sign in first' >&2; exit 1"}, func(w wire) error { return w.Decode(&struct{}{}) })
	if err == nil || errors.Is(err, io.EOF) || !strings.Contains(err.Error(), "sign in first") {
		t.Fatalf("early exit: %v", err)
	}
}
