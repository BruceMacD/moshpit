package harness

import (
	"context"
	"strings"
	"testing"
	"time"

	"moshpit/internal/session"
)

func runQuestions(t *testing.T, agent int, dir string, ask func(context.Context, []session.Question) []session.Answer, want ...string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	req := Request{Agent: agent, Directory: dir, Prompt: "question", ApprovalMode: session.NoApprovals, AskQuestions: ask, Steer: make(chan Input)}
	if err := (Local{}).Run(ctx, req, func(Event) {}); err != nil {
		t.Fatal(err)
	}
	data := readFixture(t, dir, "answers")
	for _, part := range want {
		if !strings.Contains(data, part) {
			t.Errorf("missing %q in %s", part, data)
		}
	}
}

func TestClaudeQuestions(t *testing.T) {
	dir := fixtureCLI(t, "claude", `
read -r prompt
cat <<'EVENTS'
{"type":"control_request","request_id":"q1","request":{"subtype":"can_use_tool","tool_name":"AskUserQuestion","input":{"questions":[{"header":"Storage","question":"Database?","options":[{"label":"SQLite","description":"Local","preview":"original"},{"label":"Postgres"}]},{"question":"Platforms?","multiSelect":true,"options":[{"label":"Mac"},{"label":"Linux"}]}],"metadata":{"source":"test"}}}}
EVENTS
read -r first
echo '{"type":"control_request","request_id":"q2","request":{"subtype":"can_use_tool","tool_name":"AskUserQuestion","input":{"questions":[{"question":"Skip?"}]}}}'
read -r skip
echo '{"type":"control_request","request_id":"q3","request":{"subtype":"can_use_tool","tool_name":"AskUserQuestion","input":{}}}'
read -r invalid
printf '%s\n' "$first" "$skip" "$invalid" > answers
echo '{"type":"result","subtype":"success","result":"Thanks."}'
`)
	runQuestions(t, session.Claude, dir, func(ctx context.Context, qs []session.Question) []session.Answer {
		if len(qs) == 1 && qs[0].Text == "Skip?" {
			return nil
		}
		if len(qs) != 2 || !qs[1].Multiple || !qs[0].AllowOther || qs[0].Options[0].Description != "Local" {
			t.Errorf("bad questions: %+v", qs)
			return nil
		}
		return []session.Answer{{Text: "DuckDB"}, {Selected: []int{0, 1}}}
	}, `"answers":{"Database?":"DuckDB","Platforms?":"Mac, Linux"}`, `"metadata":{"source":"test"}`, `"preview":"original"`, `"request_id":"q1","response":{"behavior":"allow"`, `"request_id":"q2","response":{"behavior":"deny"`, `"request_id":"q3","response":{"behavior":"deny"`)
}

func TestCodexQuestions(t *testing.T) {
	dir := fixtureCLI(t, "codex", `
read -r init
echo '{"id":0,"result":{}}'
read -r initialized
read -r start
echo '{"id":1,"result":{"thread":{"id":"thread1"}}}'
read -r turn
cat <<'EVENTS'
{"id":2,"result":{"turn":{"id":"t"}}}
{"id":7,"method":"item/tool/requestUserInput","params":{"threadId":"other","questions":[{"id":"hidden","question":"Wrong thread"}]}}
{"id":8,"method":"item/tool/requestUserInput","params":{"threadId":"thread1","turnId":"old","questions":[{"id":"hidden","question":"Stale turn"}]}}
{"id":9,"method":"item/tool/requestUserInput","params":{"threadId":"thread1","questions":[{"id":"password","question":"Secret","isSecret":true}]}}
{"id":"one","method":"item/tool/requestUserInput","params":{"threadId":"thread1","turnId":"t","isBlocking":false,"questions":[{"id":"db","question":"Which?","header":"Storage","isOther":true,"options":[{"label":"PostgreSQL"},{"label":"SQLite"}]},{"id":"name","question":"Name?"}]}}
EVENTS
read -r wrong; read -r stale; read -r secret; read -r reply
printf '%s\n' "$start" "$wrong" "$stale" "$secret" "$reply" > answers
echo '{"method":"turn/completed","params":{"threadId":"thread1","turn":{"id":"t","status":"completed"}}}'
`)
	runQuestions(t, session.Codex, dir, func(ctx context.Context, qs []session.Question) []session.Answer {
		if len(qs) != 2 || !qs[0].AllowOther || qs[0].Header != "Storage" {
			t.Errorf("unexpected questions %+v", qs)
			return nil
		}
		return []session.Answer{{Selected: []int{1}}, {Text: "example"}}
	}, `"features.default_mode_request_user_input":true`, `"id":7,"result":{"answers":{}}`, `"id":8,"result":{"answers":{}}`, `"id":9,"result":{"answers":{}}`, `"id":"one","result":{"answers":{"db":{"answers":["SQLite"]},"name":{"answers":["example"]}}}`)
}

func TestPiDialogs(t *testing.T) {
	dir := fixtureCLI(t, "pi", `
read -r prompt
cat <<'EVENTS'
{"type":"extension_ui_request","id":"a","method":"select","title":"Color?","options":["red","blue"]}
{"type":"extension_ui_request","id":"b","method":"input","title":"Name?","placeholder":"New name"}
{"type":"extension_ui_request","id":"c","method":"editor","title":"Edit?","prefill":"notes"}
EVENTS
read -r selected; read -r name; read -r edit
echo '{"type":"extension_ui_request","id":"d","method":"input","title":"Secret","secret":true}'
read -r secret
printf '%s\n' "$selected" "$name" "$edit" "$secret" > answers
echo '{"type":"response","id":"prompt","success":true}'
read -r state
echo '{"type":"response","id":"accepted","success":true,"data":{}}'
`)
	runQuestions(t, session.Pi, dir, func(ctx context.Context, qs []session.Question) []session.Answer {
		q := qs[0]
		switch {
		case q.Text == "Color?" && !q.AllowOther:
			return []session.Answer{{Selected: []int{1}}}
		case q.Placeholder == "New name":
			return []session.Answer{{Text: "Project"}}
		case q.Prefill == "notes":
			return []session.Answer{{Text: "two\nlines"}}
		}
		t.Errorf("unexpected question %+v", q)
		return nil
	}, `"value":"blue"`, `"value":"Project"`, `"value":"two\nlines"`, `"cancelled":true,"id":"d"`)
}

func TestCodexResolvedRequestAndTurnEnd(t *testing.T) {
	dir := fixtureCLI(t, "codex", `
read -r init
echo '{"id":0,"result":{}}'
read -r initialized
read -r start
echo '{"id":1,"result":{"thread":{"id":"thread1"}}}'
read -r turn
cat <<'EVENTS'
{"id":2,"result":{"turn":{"id":"t"}}}
{"id":8,"method":"item/tool/requestUserInput","params":{"threadId":"thread1","turnId":"t","questions":[{"id":"old","question":"Resolved?"}]}}
{"method":"serverRequest/resolved","params":{"threadId":"thread1","requestId":8}}
{"id":9,"method":"mcpServer/elicitation/request","params":{"threadId":"thread1","mode":"form","message":"Branch?","requestedSchema":{"type":"object","properties":{"branch":{"type":"string"}},"required":["branch"]}}}
EVENTS
read -r reply
printf '%s' "$reply" > answers
cat <<'EVENTS'
{"id":10,"method":"item/tool/requestUserInput","params":{"threadId":"thread1","turnId":"t","questions":[{"id":"last","question":"Expired?"}]}}
{"method":"turn/completed","params":{"threadId":"thread1","turn":{"id":"t","status":"completed"}}}
EVENTS
`)
	runQuestions(t, session.Codex, dir, func(ctx context.Context, qs []session.Question) []session.Answer {
		if qs[0].Text == "Branch?" {
			return []session.Answer{{Text: "main"}}
		}
		<-ctx.Done()
		return nil
	}, `"id":9`, `"action":"accept"`, `"branch":"main"`)
}

func TestPiWithdrawAndTimeout(t *testing.T) {
	dir := fixtureCLI(t, "pi", `
read -r prompt
cat <<'EVENTS'
{"type":"extension_ui_request","id":"expired","method":"input","title":"Too late","timeout":5}
EVENTS
read -r expired
cat <<'EVENTS'
{"type":"extension_ui_request","id":"gone","method":"input","title":"Withdrawn"}
{"type":"extension_ui_request","id":"next","method":"input","title":"Still there?"}
{"type":"extension_ui_request","id":"cancel","method":"cancel","targetId":"gone"}
EVENTS
read -r reply
printf '%s\n' "$expired" "$reply" > answers
echo '{"type":"response","id":"prompt","success":true}'
read -r state
echo '{"type":"response","id":"accepted","success":true,"data":{}}'
`)
	runQuestions(t, session.Pi, dir, func(ctx context.Context, qs []session.Question) []session.Answer {
		if qs[0].Text == "Still there?" {
			return []session.Answer{{Text: "yes"}}
		}
		<-ctx.Done()
		return nil
	}, `"cancelled":true,"id":"expired"`, `"id":"next"`, `"value":"yes"`)
}
