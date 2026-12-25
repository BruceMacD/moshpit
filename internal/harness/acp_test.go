package harness

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"moshpit/internal/session"
)

const acpInit = `
test "$1" = acp
read -r init
echo '{"jsonrpc":"2.0","id":1,"result":{"protocolVersion":1,"agentCapabilities":{"loadSession":true,"promptCapabilities":{"image":true},"sessionCapabilities":{"resume":{},"delete":{}}}}}'
read -r setup
echo "$setup" > input
`

func TestOpenCodeCatalog(t *testing.T) {
	dir := fixtureCLI(t, "opencode", acpInit+`
echo '{"id":2,"result":{"sessionId":"temp","configOptions":[{"category":"model","id":"model","currentValue":"p/b","options":[{"group":"p","options":[{"value":"p/a"},{"value":"p/b"}]}]}]}}'
read -r cleanup
echo "$cleanup" >> input
echo '{"id":3,"result":{}}'
`)
	ids, err := Models(t.Context(), session.OpenCode, dir)
	if err != nil || !slices.Equal(ids, []string{"p/b", "p/a"}) {
		t.Fatal(ids, err)
	}
	data := readFixture(t, dir, "input")
	if !strings.Contains(data, "session/new") || !strings.Contains(data, "session/delete") || !strings.Contains(data, `"mcpServers":[]`) {
		t.Fatal(data)
	}
}

func TestOpenCodeTurn(t *testing.T) {
	dir := fixtureCLI(t, "opencode", acpInit+`
echo '{"method":"session/update","params":{"sessionId":"saved","update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"old"}}}}'
echo '{"id":2,"result":{"configOptions":[{"category":"model","id":"model","currentValue":"a","options":[{"value":"a"},{"value":"b"}]}]}}'
read -r model
echo '{"id":3,"result":{"configOptions":[{"category":"thought_level","id":"effort","currentValue":"low","options":[{"value":"high"}]}]}}'
read -r effort
echo '{"id":4,"result":{}}'
read -r prompt
echo '{"method":"session/update","params":{"sessionId":"other","update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"unrelated"}}}}'
echo '{"method":"session/update","params":{"sessionId":"saved","update":{"sessionUpdate":"agent_thought_chunk","content":{"type":"text","text":"thinking"}}}}'
echo '{"method":"session/update","params":{"sessionId":"saved","update":{"sessionUpdate":"tool_call","toolCallId":"t","title":"Read","rawInput":{"path":"file"}}}}'
echo '{"id":"ask","method":"session/request_permission","params":{"sessionId":"saved","toolCall":{"title":"Read file","rawInput":{"path":"file"}},"options":[{"kind":"allow_always","optionId":"all"},{"kind":"allow_once","optionId":"once"}]}}'
read -r approval
echo "$model $effort $prompt $approval" >> input
echo '{"method":"session/update","params":{"sessionId":"saved","update":{"sessionUpdate":"tool_call_update","toolCallId":"t","status":"completed","content":[{"type":"content","content":{"type":"text","text":"ok"}}]}}}'
echo '{"method":"session/update","params":{"sessionId":"saved","update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"answer"}}}}'
echo '{"id":5,"result":{"stopReason":"end_turn"}}'
`)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	r := Request{Agent: session.OpenCode, Directory: dir, Model: "b", Thinking: "high", SessionID: "saved", Prompt: "hello", MCP: &MCP{Token: "test-grant", Socket: "test-socket"},
		Images: []session.Image{{MimeType: "image/png", Data: []byte("abc")}}, Approve: func(a session.Approval) bool { return a.Title == "Read file" && strings.Contains(a.Text, "file") }}
	var got []string
	err := (Local{}).Run(ctx, r, func(e Event) { got = append(got, e.Kind+":"+e.Text+e.SessionID) })
	if err != nil || !slices.Equal(got, []string{"session:saved", "thinking:thinking", "tool:Read file", "result:ok", "text:answer"}) {
		t.Fatal(got, err)
	}
	data := readFixture(t, dir, "input")
	for _, want := range []string{"session/resume", dir, "test-grant", "PIT_MCP_SOCKET", `"configId":"model"`, `"value":"b"`, `"configId":"effort"`, `"value":"high"`, "hello", "YWJj", `"id":"ask"`, `"optionId":"once"`} {
		if !strings.Contains(data, want) {
			t.Fatalf("missing %s in %s", want, data)
		}
	}
}

func TestACPCancellation(t *testing.T) {
	dir := fixtureCLI(t, "opencode", acpInit+`
echo '{"id":2,"result":{"sessionId":"active"}}'
read -r prompt
echo '{"method":"session/update","params":{"sessionId":"active","update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"start"}}}}'
read -r cancel
echo "$cancel" >> input
echo '{"id":3,"result":{"stopReason":"cancelled"}}'
`)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	err := (Local{}).Run(ctx, Request{Agent: session.OpenCode, Directory: dir, Prompt: "go"}, func(e Event) {
		if e.Kind == "text" {
			cancel()
		}
	})
	if !errors.Is(err, context.Canceled) || !strings.Contains(readFixture(t, dir, "input"), "session/cancel") {
		t.Fatal(err)
	}
}

func TestOpenCodeFallback(t *testing.T) {
	home := t.TempDir()
	t.Setenv("PATH", t.TempDir())
	t.Setenv("HOME", home)
	dir := filepath.Join(home, ".opencode", "bin")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "opencode"), []byte("#!/bin/sh\n"), 0700); err != nil {
		t.Fatal(err)
	}
	if !Installed(session.OpenCode) {
		t.Fatal("missing user-local OpenCode installation")
	}
}
