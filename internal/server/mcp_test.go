package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"moshpit/internal/harness"
	"moshpit/internal/ipc"
	"moshpit/internal/session"
)

// Start the real stdio transport as a child, using the grant a harness received.
func TestBridgeProcess(t *testing.T) {
	if os.Getenv("MOSHPIT_TEST_BRIDGE") != "1" {
		return
	}
	if err := Bridge(os.Stdin, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	os.Exit(0)
}

func connectTools(t *testing.T, grant *harness.MCP) *mcp.ClientSession {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=^TestBridgeProcess$")
	cmd.Env = append(os.Environ(), "MOSHPIT_TEST_BRIDGE=1", "PIT_MCP_SOCKET="+grant.Socket, "PIT_MCP_TOKEN="+grant.Token)
	cmd.Stderr = os.Stderr
	client := mcp.NewClient(&mcp.Implementation{Name: "fixture", Version: "1"}, nil)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	conn, err := client.Connect(ctx, &mcp.CommandTransport{Command: cmd}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	return conn
}

func invoke(t *testing.T, client *mcp.ClientSession, tool string, args result, wantError string) result {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	r, err := client.CallTool(ctx, &mcp.CallToolParams{Name: tool, Arguments: args})
	if err != nil {
		t.Fatalf("%s: %v", tool, err)
	}
	body := r.Content[0].(*mcp.TextContent).Text
	if wantError != "" {
		if !r.IsError || !strings.Contains(body, wantError) {
			t.Fatalf("%s: wanted %q, got %s", tool, wantError, body)
		}
		return nil
	}
	var out result
	if r.IsError || json.Unmarshal([]byte(body), &out) != nil {
		t.Fatalf("%s: %s", tool, body)
	}
	return out
}

func TestSessionTools(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	// No provider login or API call is needed.
	const models = `#!/bin/sh
read -r init
echo '{"type":"control_response","response":{"request_id":"moshpit-models","subtype":"success","response":{"models":[{"value":"Sonnet"},{"value":"Opus","supportsFastMode":true}]}}}'
`
	if err := os.WriteFile(filepath.Join(dir, "claude"), []byte(models), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	grants := make(chan *harness.MCP, 4)
	runner := testRunner(func(ctx context.Context, r harness.Request, emit func(harness.Event)) error {
		switch {
		case strings.HasSuffix(r.Prompt, "host"):
			if r.Agent == session.Claude && r.Speed != session.Fast {
				t.Errorf("child speed = %q, want fast", r.Speed)
			}
			if r.ApprovalMode != session.NoApprovals || !r.Approve(session.Approval{Text: "Edit"}) {
				t.Errorf("expected No approvals on the first turn of the %s session", session.Agents[r.Agent].Name)
			}
			grants <- r.MCP
			<-ctx.Done()
			return ctx.Err()
		case strings.HasSuffix(r.Prompt, "slow"):
			<-ctx.Done()
			return ctx.Err()
		case strings.HasSuffix(r.Prompt, "approval"):
			r.Approve(session.Approval{Text: "example"})
		}
		emit(harness.Event{Kind: "thinking", Text: "private"})
		emit(harness.Event{Kind: "text", Text: "answer: " + r.Prompt})
		return nil
	})
	startHost := func(c *terminal, chat *session.Chat) *mcp.ClientSession {
		t.Helper()
		c.send(prompt(chat, "host"))
		c.expect(session.Changed)
		select {
		case grant := <-grants:
			return connectTools(t, grant)
		case <-time.After(3 * time.Second):
			t.Fatal("host never started")
			return nil
		}
	}
	s := start(t, dir, runner)
	ui := s.attach(t, dir)
	peer := ui.create(session.Claude)
	ui.send(session.Command{Kind: session.SetApprovalMode, ID: peer.ID, ApprovalMode: session.Ask})
	ui.expect(session.Changed)
	ui.send(prompt(peer, "earlier"))
	for {
		peer = ui.expect(session.Changed).Chat
		if peer.Status == "done" {
			break
		}
	}
	ui.send(session.Command{Kind: session.Preferences, ID: peer.ID, Draft: &session.Draft{Text: "unsent"}})
	parent := ui.create(session.Codex)
	client := startHost(ui, parent)
	call := func(name string, args result) result {
		t.Helper()
		return invoke(t, client, name, args, "")
	}
	tools, err := client.ListTools(t.Context(), nil)
	if err != nil || len(tools.Tools) != 12 {
		t.Fatalf("tools: %v %v", tools, err)
	}
	identity := call("whoami", result{})
	if identity["session_id"] != float64(parent.ID) || identity["harness"] != "codex" {
		t.Fatal(identity)
	}
	if got := call("list_sessions", result{}); len(got["sessions"].([]any)) != 2 {
		t.Fatal(got)
	}
	if got := call("list_harnesses", result{}); len(got["harnesses"].([]any)) == 0 {
		t.Fatal(got)
	}
	if got := call("list_models", result{"harness": "claude"}); got["models"].([]any)[0] != "Sonnet" || got["fast_models"].([]any)[0] != "Opus" {
		t.Fatal(got)
	}
	if got := call("get_ui", result{}); got["preview_pending"] != false || len(got["layout"].(result)) != 0 || !strings.Contains(got["guide"].(string), "sidebar.row") {
		t.Fatalf("invalid UI description: %v", got)
	}
	invoke(t, client, "preview_ui", result{"layout": result{"sidebar": result{"width": -1}}}, "sidebar.width")
	invoke(t, client, "preview_ui", result{"layout": result{"command": "echo"}}, "unknown field")
	layout := result{"sidebar": result{"position": "right"}, "mobile": result{"newChat": result{"animation": false}}}
	if got := call("preview_ui", result{"layout": layout}); got["preview_pending"] != true {
		t.Fatalf("preview not staged: %v", got)
	}
	if got := call("get_ui", result{}); got["preview_pending"] != true || len(got["layout"].(result)) != 0 {
		t.Fatalf("agent changed saved preferences: %v", got)
	}
	invoke(t, client, "preview_ui", result{"layout": result{}}, "already open")
	if _, err := os.Stat(filepath.Join(dir, ".moshpit", "ui.json")); !os.IsNotExist(err) {
		t.Fatal("agent preview replaced saved settings")
	}
	invoke(t, client, "send_message", result{"session_id": parent.ID, "text": "loop"}, "your own")
	invoke(t, client, "create_session", result{"prompt": "test", "parent_id": peer.ID}, "parent_id")
	invoke(t, client, "create_session", result{"prompt": "test", "project": "/elsewhere"}, "unknown")
	first := call("send_message", result{"session_id": peer.ID, "text": "first", "wait": true})
	if first["status"] != "done" || first["reply"] != fmt.Sprintf("answer: [From Moshpit session %d]\n\nfirst", parent.ID) {
		t.Fatalf("wrong turn %v", first)
	}
	if got := s.attach(t, dir).state.Chats[0]; got.Draft != "unsent" {
		t.Fatal("lost draft")
	}
	old := result{"session_id": peer.ID, "run_id": first["run_id"]}
	slow := call("send_message", result{"session_id": peer.ID, "text": "slow"})
	active := result{"session_id": peer.ID, "run_id": slow["run_id"]}
	queued := call("send_message", result{"session_id": peer.ID, "text": "busy"})
	if queued["status"] != "queued" || queued["run_id"] == slow["run_id"] {
		t.Fatal(queued)
	}
	pending := result{"session_id": peer.ID, "run_id": queued["run_id"]}
	if got := call("interrupt_session", pending); got["status"] != "cancelled" {
		t.Fatal(got)
	}
	if got := call("wait_for_turn", pending); got["status"] != "cancelled" {
		t.Fatal(got)
	}
	invoke(t, client, "interrupt_session", old, "no longer active")
	if got := call("wait_for_turn", old); got["reply"] != first["reply"] {
		t.Fatal(got)
	}
	if got := call("wait_for_turn", result{"session_id": peer.ID, "run_id": slow["run_id"], "timeout_secs": 1}); got["status"] != "timed_out" {
		t.Fatal(got)
	}
	call("interrupt_session", active)
	if got := call("wait_for_turn", active); got["status"] != "cancelled" {
		t.Fatal(got)
	}
	invoke(t, client, "create_session", result{"speed": "invalid", "prompt": "test"}, "speed")
	child := call("create_session", result{"harness": "claude", "model": "Opus", "speed": "fast", "prompt": "host"})
	if child["parent_id"] != float64(parent.ID) || child["harness"] != "claude" || child["speed"] != "fast" {
		t.Fatal(child)
	}
	var other *mcp.ClientSession
	select {
	case grant := <-grants:
		other = connectTools(t, grant)
	case <-time.After(2 * time.Second):
		t.Fatal("missing child grant")
	}
	invoke(t, other, "create_session", result{"prompt": "nested"}, "child")
	invoke(t, other, "wait_for_turn", old, "no matching")
	invoke(t, other, "send_message", result{"session_id": parent.ID, "run_id": identity["run_id"], "mode": "steer", "text": "cycle"}, "no matching")
	call("interrupt_session", result{"session_id": child["session_id"], "run_id": child["run_id"]})
	if got := call("get_session", result{"session_id": child["session_id"]}); got["parent_id"] != child["parent_id"] {
		t.Fatal(got)
	}
	page := call("read_session", result{"session_id": peer.ID, "limit": 2, "offset": 1})
	rows := page["messages"].([]any)
	if len(rows) != 2 || rows[0].(result)["sender_id"] != float64(parent.ID) || strings.Contains(fmt.Sprint(page), "private") {
		t.Fatal(page)
	}
	approval := call("send_message", result{"session_id": peer.ID, "text": "approval", "wait": true})
	if approval["status"] != "awaiting_approval" {
		t.Fatal(approval)
	}
	invoke(t, client, "send_message", result{"session_id": peer.ID, "mode": "steer", "run_id": approval["run_id"], "text": "hi"}, "approval")
	held := call("send_message", result{"session_id": peer.ID, "mode": "queue", "text": "hi", "wait": true})
	if held["status"] != "awaiting_approval" {
		t.Fatal(held)
	}
	if err := ipc.Stop(dir); err != nil {
		t.Fatal(err)
	}
	s.wait(t)
	next := start(t, dir, runner)
	ui = next.attach(t, dir)
	p := slices.IndexFunc(ui.state.Chats, func(c session.Chat) bool { return c.ID == parent.ID })
	client = startHost(ui, &ui.state.Chats[p])
	if got := call("wait_for_turn", result{"session_id": peer.ID, "run_id": held["run_id"]}); got["status"] != "cancelled" {
		t.Fatal(got)
	}
	if got := call("wait_for_turn", old); got["reply"] != first["reply"] {
		t.Fatalf("lost receipt after restart: %v", got)
	}
	if got := call("get_session", result{"session_id": child["session_id"]}); got["parent_id"] != child["parent_id"] {
		t.Fatalf("lost child: %v", got)
	}
}

func TestMCPWorktreeAndScope(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	dir := t.TempDir()
	project := filepath.Join(dir, "repo")
	if err := os.Mkdir(project, 0700); err != nil {
		t.Fatal(err)
	}
	initTestRepo(t, project)
	grants := make(chan *harness.MCP, 1)
	s := start(t, dir, testRunner(func(ctx context.Context, r harness.Request, emit func(harness.Event)) error {
		if r.Prompt == "host" {
			grants <- r.MCP
			<-ctx.Done()
			return ctx.Err()
		}
		emit(harness.Event{Kind: "text", Text: r.Directory})
		return nil
	}))
	foreign := s.attach(t, t.TempDir())
	private := foreign.create(session.Pi)
	foreign.send(prompt(private, "private"))
	for foreign.expect(session.Changed).Chat.Status != "done" {
	}
	ui := s.attach(t, project)
	ui.send(session.Command{Kind: session.Create, Path: project, Model: "test", Agent: session.Pi})
	parent := ui.expect(session.Created).Chat
	ui.send(prompt(parent, "host"))
	ui.expect(session.Changed)
	var client *mcp.ClientSession
	select {
	case g := <-grants:
		client = connectTools(t, g)
	case <-time.After(3 * time.Second):
		t.Fatal("host never started")
	}
	invoke(t, client, "read_session", result{"session_id": private.ID}, "unknown session")
	invoke(t, client, "send_message", result{"session_id": private.ID, "text": "test"}, "unknown session")
	child := invoke(t, client, "create_session", result{"prompt": "directory", "worktree": true, "branch": "child-branch", "wait": true}, "")
	path := child["directory"].(string)
	if path == project || child["reply"] != path || testGit(t, path, "branch", "--show-current") != "child-branch" {
		t.Fatal(child)
	}
	checkWorktreePath(t, project, path)
	event := ui.expect(session.Created)
	if event.Self || event.Chat.ParentID != parent.ID || len(event.Chat.Messages) != 1 {
		t.Fatalf("incorrect UI event: %+v", event)
	}
	invoke(t, client, "create_session", result{"prompt": "duplicate", "worktree": true, "branch": "child-branch"}, "Worktree")
	if state := s.attach(t, project).state; len(state.Chats) != 3 || state.SelectedID != parent.ID {
		t.Fatal("duplicate session or changed selection")
	}
}

func TestInvalidMCPGrant(t *testing.T) {
	s := start(t, t.TempDir(), harness.Local{})
	conn, err := net.Dial("unix", s.addr)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(2 * time.Second))
	if err := json.NewEncoder(conn).Encode(session.Command{Kind: session.MCP, Text: "invalid"}); err != nil {
		t.Fatal(err)
	}
	var b [1]byte
	if n, err := conn.Read(b[:]); n != 0 || err == nil || os.IsTimeout(err) {
		t.Fatalf("invalid grant was not closed: %d %v", n, err)
	}
}
