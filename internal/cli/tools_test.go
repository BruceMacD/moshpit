package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"moshpit/internal/ipc"
	"moshpit/internal/session"
)

func TestToolsStandalone(t *testing.T) {
	t.Setenv("PIT_RUN_FILE", "")
	t.Setenv("PIT_MCP_SOCKET", "")
	t.Setenv("PIT_MCP_TOKEN", "")
	data := filepath.Join(t.TempDir(), "unused")
	t.Setenv("PIT_DATA_DIR", data)
	run := func(stdin, wantErr string, args ...string) string {
		t.Helper()
		var out bytes.Buffer
		err := runTools(t.Context(), "pit", args, strings.NewReader(stdin), &out)
		if wantErr == "" && err != nil {
			t.Fatal(err)
		}
		if wantErr != "" && (err == nil || !strings.Contains(err.Error(), wantErr) || out.Len() != 0) {
			t.Fatalf("%v: got %v, output %q, want error containing %q", args, err, out.String(), wantErr)
		}
		return out.String()
	}
	if list := run("", ""); !strings.Contains(list, "whoami") || !strings.Contains(list, "send_message") {
		t.Fatal(list)
	}
	var catalog struct{ Tools []mcp.Tool }
	if err := json.Unmarshal([]byte(run("", "", "list", "--json")), &catalog); err != nil || len(catalog.Tools) != 12 {
		t.Fatalf("tools: %v, %v", catalog.Tools, err)
	}
	if got := run("", "", "list", "--search", "INTERRUPT"); !strings.HasPrefix(got, "interrupt_session") || strings.Count(got, "\n") != 1 {
		t.Fatal(got)
	}
	schema := run("", "", "schema", "send_message", "--json")
	if !strings.Contains(schema, `"required":["session_id","text"]`) || !strings.Contains(schema, `"additionalProperties":false`) {
		t.Fatal(schema)
	}
	run("", "unknown tool", "schema", "missing")
	run("", "no calling session", "call", "whoami")
	run("", "no calling session", "call", "get_ui")
	run("", "no calling session", "call", "preview_ui", `{"layout":{}}`)
	run(`{"session_id":1}`, "no calling session", "call", "get_session", "--stdin")
	run("", "additional properties", "call", "whoami", `{"sender_id":42}`)
	for _, invalid := range []string{"", "null", "[]", "1", "{", "{}{}"} {
		run(invalid, "JSON object", "call", "send_message", "--stdin")
	}
	run("", "Usage", "call", "send_message", "{}", "--stdin")
	run("", "Usage", "call")
	run("", "Usage", "schema")
	run("", "Usage", "schema", "whoami", "extra")
	run("", "Usage", "call", "")
	run("", "requires a query", "list", "--search")
	run("", "unknown option", "list", "--stdin")
	run(strings.Repeat(" ", 1<<20+1), "exceeds", "call", "whoami", "--stdin")
	t.Setenv("PIT_RUN_FILE", filepath.Join(data, "missing"))
	run("", "run file", "call", "whoami")
	t.Setenv("PIT_MCP_TOKEN", "invalid")
	run("", "incomplete", "call", "whoami")
	if _, err := os.Stat(data); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("tool discovery or an unbound call touched the data directory")
	}
}

// Run the CLI from a real harness subprocess. No installed pit, provider or
// credentials are needed. Only the agent's temporary directory is on PATH.
func TestToolsFromAgent(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PIT_DATA_DIR", dir)
	t.Setenv("PIT_MCP_TOKEN", "")
	t.Setenv("PIT_MCP_SOCKET", "")
	t.Setenv("HOME", dir)
	t.Setenv("MOSHPIT_TEST_CLI", "1")
	t.Setenv("GORACE", "atexit_sleep_ms=0")
	t.Setenv("PATH", dir)
	const script = `#!/bin/sh
set -eu
read -r prompt
case "$*" in *--no-session-persistence*) exit 0 ;; esac
case "$prompt" in
  *"child task"*)
    if pit tools call create_session '{"prompt":"nested"}' 2>denied; then exit 1; fi
    echo '{"type":"result","subtype":"success","result":"child finished"}' ;;
  *"parent task"*)
    umask 077
    IFS= read -r grant < "$PIT_RUN_FILE" || :
    printf '%s' "$grant" > saved-grant
    pit tools call whoami >identity
    moshpit tool call create_session --stdin --json >child <<'EOF'
{"prompt":"child task","wait":true}
EOF
    echo '{"type":"result","subtype":"success","result":"parent finished"}' ;;
  *) exit 1 ;;
esac
`
	if err := os.WriteFile(filepath.Join(dir, "claude"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	conn, err := ipc.Connect(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer ipc.Stop(dir)
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(15 * time.Second))
	input, output := json.NewDecoder(conn), json.NewEncoder(conn)
	send := func(cmd session.Command) {
		t.Helper()
		if err := output.Encode(cmd); err != nil {
			t.Fatal(err)
		}
	}
	next := func() session.Event {
		t.Helper()
		var e session.Event
		if err := input.Decode(&e); err != nil {
			t.Fatal(err)
		}
		if e.Kind == session.Failure {
			t.Fatal(e.Notice)
		}
		return e
	}
	send(session.Command{Kind: session.Attach, Path: dir})
	if next().Kind != session.Snapshot {
		t.Fatal("missing snapshot")
	}
	send(session.Command{Kind: session.Create, Path: dir, Agent: session.Claude, Model: session.DefaultModel})
	created := next()
	if created.Kind != session.Created || created.Chat == nil {
		t.Fatalf("expected parent session, got %+v", created)
	}
	parent := created.Chat
	send(session.Command{Kind: session.Prompt, ID: parent.ID, Agent: parent.Agent, Model: parent.Model, Text: "parent task"})
	for {
		e := next()
		if e.Kind == session.Changed && e.Chat.ID == parent.ID && e.Chat.Status != "working" {
			if e.Chat.Status != "done" {
				t.Fatalf("agent failed: %+v", e)
			}
			break
		}
	}
	read := func(name string) []byte {
		t.Helper()
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	var self struct {
		ID int `json:"session_id"`
	}
	if err := json.Unmarshal(read("identity"), &self); err != nil || self.ID != parent.ID {
		t.Fatalf("wrong caller: %s", read("identity"))
	}
	var child struct {
		StructuredContent struct {
			Parent int `json:"parent_id"`
			Reply  string
		}
	}
	if err := json.Unmarshal(read("child"), &child); err != nil || child.StructuredContent.Parent != parent.ID || child.StructuredContent.Reply != "child finished" {
		t.Fatalf("child result: %s", read("child"))
	}
	if !strings.Contains(string(read("denied")), "child cannot create") {
		t.Fatalf("nested delegation: %s", read("denied"))
	}

	// Even a copy of the file loses access as soon as the run ends.
	t.Setenv("PIT_RUN_FILE", filepath.Join(dir, "saved-grant"))
	var out bytes.Buffer
	if err := runTools(t.Context(), "pit", []string{"call", "whoami"}, nil, &out); err == nil || out.Len() != 0 {
		t.Fatal("completed run still has access to session tools")
	}
}
