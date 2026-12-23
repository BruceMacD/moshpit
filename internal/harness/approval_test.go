package harness

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"moshpit/internal/session"
)

func TestCodexCommandApproval(t *testing.T) {
	// An execution request can repeat a script in every proposed persistent
	// decision. Only the command field describes the one-time operation.
	const script = "/bin/zsh -lc 'python3 - <<PY\nprint(1)\nPY'"
	params := object{
		"kind": "command", "command": script, "reason": "Check the launch sequence?",
		"environmentId": "local", "cwd": "/tmp/a b", "startedAtMs": 123,
		"commandActions":              []object{{"type": "unknown", "command": script}},
		"proposedExecpolicyAmendment": []string{script},
		"availableDecisions":          []any{"accept", object{"acceptWithExecpolicyAmendment": []string{script}}, "decline"},
	}
	for _, allow := range []bool{true, false} {
		var in, out bytes.Buffer
		enc := json.NewEncoder(&in)
		if err := enc.Encode(object{"id": 5, "method": "item/commandExecution/requestApproval", "params": params}); err != nil {
			t.Fatal(err)
		}
		in.WriteString("{\"id\":6,\"result\":{}}\n")
		var got session.Approval
		w := wire{Decoder: json.NewDecoder(&in), Encoder: json.NewEncoder(&out), approve: func(a session.Approval) bool {
			got = a
			return allow
		}}
		if _, err := w.nextCodex(); err != nil {
			t.Fatal(err)
		}
		want := session.Approval{Title: "Run this command?", Reason: "Check the launch sequence?", Context: "In /tmp/a b", Text: script, IsCommand: true}
		if got != want {
			t.Fatalf("unexpected approval %+v", got)
		}
		wantDecision := "decline"
		if allow {
			wantDecision = "accept"
		}
		var resp struct {
			ID     int
			Result struct{ Decision string }
		}
		if err := json.Unmarshal(out.Bytes(), &resp); err != nil || resp.ID != 5 || resp.Result.Decision != wantDecision {
			t.Fatalf("bad decision %s", out.String())
		}
	}
}

func TestApprovalScope(t *testing.T) {
	const command = "item/commandExecution/requestApproval"
	check := func(a session.Approval, want ...string) {
		t.Helper()
		for _, s := range want {
			if !strings.Contains(a.Title+a.Reason+a.Context+a.Text, s) {
				t.Errorf("missing %q in %+v", s, a)
			}
		}
	}
	check(codexApproval(command, []byte(`{"networkApprovalContext":{"protocol":"https","host":"example.test"}}`)), "network", "https://example.test")
	check(codexApproval(command, []byte(`{"command":"run", "environmentId":"remote", "additionalPermissions":{"fileSystem":{"write":["/dest"]}}}`)), "remote", "write", "/dest")
	check(codexApproval(command, []byte(`{"kind":"writeStdin","command":"input text"}`)), "terminal", "input text")
	check(codexApproval("item/fileChange/requestApproval", []byte(`{"grantRoot":"/project","reason":"Save output"}`)), "file changes", "/project", "Save output")
	check(claudeApproval("Bash", []byte(`{"command":"git status","description":"Inspect files","timeout":3000}`)), "git status", "Inspect files", "3000")
	check(claudeApproval("Edit", []byte(`{"file_path":"test.txt","old_string":"before","new_string":"after"}`)), "test.txt", "before", "after")
}
