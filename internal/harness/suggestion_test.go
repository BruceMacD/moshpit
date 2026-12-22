package harness

import (
	"strings"
	"testing"

	"moshpit/internal/session"
)

func TestClaudeSuggestion(t *testing.T) {
	dir := fixtureCLI(t, "claude", `
read -r prompt
echo '{"type":"result","session_id":"s","subtype":"success","result":"Done"}'
if read -r another; then exit 1; fi
echo '{"type":"prompt_suggestion","session_id":"other","suggestion":"wrong chat"}'
echo '{"type":"prompt_suggestion","session_id":"s","parent_tool_use_id":"sub","suggestion":"wrong agent"}'
echo '{"type":"prompt_suggestion","session_id":"s","suggestion":"Run the tests"}'
`)
	var reply, suggestion string
	req := Request{Agent: session.Claude, Directory: dir, Prompt: "hello", Suggest: func(read func() string) {
		if reply != "Done" {
			t.Fatal("suggestion before the final response")
		}
		suggestion = read()
	}}
	err := (Local{}).Run(t.Context(), req, func(e Event) {
		if e.Kind == "text" {
			reply += e.Text
		}
	})
	if err != nil || reply != "Done" || suggestion != "Run the tests" || !strings.Contains(readFixture(t, dir, "args"), "--prompt-suggestions") {
		t.Fatalf("reply=%q suggestion=%q err=%v", reply, suggestion, err)
	}
}

func TestClaudeWithoutSuggestionFlag(t *testing.T) {
	dir := fixtureCLI(t, "claude", `
case " $* " in
  *' --prompt-suggestions '*) echo "error: unknown option '--prompt-suggestions'" >&2; exit 1 ;;
esac
read -r prompt
echo '{"type":"result","subtype":"success","result":"Done"}'
`)
	req := Request{Agent: session.Claude, Directory: dir, Prompt: "hi", Suggest: func(func() string) {
		t.Fatal("unsupported CLI attempted to read a prediction")
	}}
	if err := (Local{}).Run(t.Context(), req, func(Event) {}); err != nil {
		t.Fatal(err)
	}
}

func TestCodexSuggestion(t *testing.T) {
	dir := fixtureCLI(t, "codex", `
read -r init
printf '%s' "$init" > init
echo '{"id":0,"result":{}}'
read -r initialized
read -r thread
echo '{"id":1,"result":{"thread":{"id":"thread1"}}}'
read -r turn
echo '{"id":2,"result":{"turn":{"id":"turn1"}}}'
echo '{"method":"turn/completed","params":{"threadId":"thread1","turn":{"id":"turn1","status":"completed"}}}'
read -r predict
printf '%s' "$predict" > predict
case "$turn" in
  *unsupported*) echo '{"id":3,"error":{"code":-32601,"message":"not implemented yet"}}'; exit ;;
esac
cat <<'EVENTS'
{"id":3,"result":{}}
{"method":"thread/prediction/updated","params":{"threadId":"thread2","sourceTurnId":"turn1","result":{"type":"completed","text":"wrong thread"}}}
{"method":"thread/prediction/updated","params":{"threadId":"thread1","sourceTurnId":"turn0","result":{"type":"completed","text":"stale turn"}}}
{"method":"thread/prediction/updated","params":{"threadId":"thread1","sourceTurnId":"turn1","result":{"type":"completed","text":"Run tests"}}}
EVENTS
`)
	for prompt, want := range map[string]string{"supported": "Run tests", "unsupported": ""} {
		got := "no callback"
		req := Request{Agent: session.Codex, Directory: dir, Prompt: prompt, Suggest: func(read func() string) { got = read() }}
		err := (Local{}).Run(t.Context(), req, func(Event) {})
		if err != nil || got != want {
			t.Fatalf("%s: suggestion=%q err=%v", prompt, got, err)
		}
		if !strings.Contains(readFixture(t, dir, "init"), `"experimentalApi":true`) {
			t.Fatal("missing experimental capability for prediction request")
		}
		predict := readFixture(t, dir, "predict")
		for _, field := range []string{`"thread/prediction/request"`, `"threadId":"thread1"`, `"sourceTurnId":"turn1"`} {
			if !strings.Contains(predict, field) {
				t.Fatalf("bad prediction request: %s", predict)
			}
		}
	}
}
