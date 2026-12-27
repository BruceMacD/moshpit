package harness

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"moshpit/internal/session"
)

func TestOMPRun(t *testing.T) {
	dir := fixtureCLI(t, "omp", `
test "$1 $2 $3 $4 $5 $6 $7" = "--mode rpc --model demo/test --thinking high --session"
test "$9" = "--plugin-dir"
plugin="${10}"
echo "$plugin" > plugin
grep -q PIT_MCP_TOKEN "$plugin/.mcp.json"
echo '{"type":"ready"}'
read -r state
echo '{"type":"response","id":"get_state","success":true,"data":{"sessionFile":"'"$8"'"}}'
read -r prompt
echo "$prompt" > input
echo '{"type":"response","id":"prompt","success":true}'
read -r steer
echo "$steer" >> input
echo '{"type":"response","id":"steer","success":true}'
printf '%s\n' '{"type":"extension_ui_request","id":"u","method":"select","title":"Allow tool: bash\nCommand: pwd","approval":true,"options":["Approve","Approve bash for this session","Deny"]}'
read -r answer
echo "$answer" >> input
echo '{"type":"message_update","assistantMessageEvent":{"type":"text_delta","delta":"fir"}}'
echo '{"type":"message_end","message":{"role":"assistant","content":[{"type":"text","text":"first"}]}}'
echo '{"type":"prompt_result","id":"unrelated","status":"error"}'
echo '{"type":"prompt_result","id":"prompt","status":"completed","sessionSettled":false}'
echo '{"type":"message_start"}'
echo '{"type":"message_update","assistantMessageEvent":{"type":"text_delta","delta":"later"}}'
echo '{"type":"session_settled"}'
`)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	input := make(chan Input, 1)
	input <- Input{Text: "redirect"}
	file := filepath.Join(dir, "omp")
	r := Request{Agent: session.OMP, Directory: dir, Prompt: "initial", Model: "demo/test", Thinking: "high", SessionID: file, Steer: input, MCP: &MCP{Token: "test"},
		ApprovalMode: session.Ask,
		AskApproval:  func(a session.Approval) bool { return a.Title == "Allow tool: bash" && a.Text == "Command: pwd" }}
	var got []string
	err := (Local{}).Run(ctx, r, func(e Event) { got = append(got, e.Kind+":"+e.Text+e.SessionID) })
	if err != nil || !slices.Equal(got, []string{"session:" + file, "steered:", "text:fir", "text:st", "text:later"}) {
		t.Fatal(err, got)
	}
	for _, want := range []string{"initial", "redirect", `"value":"Approve"`} {
		if !strings.Contains(readFixture(t, dir, "input"), want) {
			t.Fatal(want)
		}
	}
	if _, err := os.Stat(strings.TrimSpace(readFixture(t, dir, "plugin"))); !os.IsNotExist(err) {
		t.Fatal("plugin was not cleaned up", err)
	}
	args := readFixture(t, dir, "args")
	if strings.Contains(args, "--approval-mode") || strings.Contains(args, "--auto-approve") || strings.Contains(args, "--yolo") {
		t.Fatalf("Ask should preserve Omp's configured policy on resume, got %s", args)
	}
}

func TestOMPNoApprovals(t *testing.T) {
	dir := fixtureCLI(t, "omp", `
echo '{"type":"ready"}'
read -r state
echo '{"type":"response","id":"get_state","success":true,"data":{"sessionFile":"test.jsonl"}}'
read -r prompt
echo '{"type":"response","id":"prompt","success":true}'
echo '{"type":"extension_ui_request","id":"u","method":"select","title":"Edit","approval":true,"options":["Approve for all sessions","Approve","Deny"]}'
read -r decision
echo "$decision" > decision
echo '{"type":"prompt_result","id":"prompt","status":"completed","sessionSettled":true}'
echo '{"type":"session_settled"}'
`)
	r := Request{Agent: session.OMP, Directory: dir, Prompt: "edit", ApprovalMode: session.NoApprovals}
	if err := (Local{}).Run(t.Context(), r, func(Event) {}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(readFixture(t, dir, "args"), "--auto-approve") || !strings.Contains(readFixture(t, dir, "decision"), `"value":"Approve"`) {
		t.Fatal("expected Omp to allow a single action without prompting")
	}
}

func TestOMPDiscovery(t *testing.T) {
	dir := fixtureCLI(t, "omp", `
echo '{"type":"ready"}'
read -r models
echo '{"type":"response","id":"get_available_models","success":true,"data":{"models":[{"provider":"p","id":"a"},{"provider":"p","id":"b"}]}}'
read -r state
echo '{"type":"response","id":"get_state","success":true,"data":{"model":{"provider":"p","id":"b"}}}'
`)
	ids, err := Models(t.Context(), session.OMP, dir)
	if err != nil || !slices.Equal(ids, []string{"p/b", "p/a"}) {
		t.Fatal(ids, err)
	}
}
