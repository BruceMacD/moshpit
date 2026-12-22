package harness

import (
	"strings"
	"testing"

	"moshpit/internal/session"

	"github.com/charmbracelet/x/ansi"
)

func TestFencedTitle(t *testing.T) {
	for _, fence := range []string{"```json", "```"} {
		raw := fence + "\n" + `{"title":"Show active Git branch"}` + "\n```\n"
		if got := parseTitle([]byte(raw)); got != "Show active Git branch" {
			t.Fatalf("title = %q", got)
		}
	}
}

func TestClaudeTitle(t *testing.T) {
	fixtureCLI(t, "claude", `
case " $* " in *' --model haiku '*' --tools  --strict-mcp-config '*) ;; *) exit 1 ;; esac
read -r input
case "$input" in
  *invalid*) echo '{"type":"result","subtype":"success","result":"{\"title\":\"one\\ntwo\"}"}' ;;
  *failure*) echo '{"type":"result","subtype":"error","result":"authentication failed"}' ;;
  *long*) echo '{"type":"result","subtype":"success","result":"{\"title\":\"界界界界界界界界界界界界界界界界界界界界界界界界界界界界界界界界\"}"}' ;;
  *) echo '{"type":"result","subtype":"success","result":"{\"title\":\"Fix login timeout\"}"}' ;;
esac
`)
	for prompt, want := range map[string]string{"why did login fail?": "Fix login timeout", "invalid": "", "failure": "", "long": strings.Repeat("界", 30)} {
		got := (Local{}).Title(t.Context(), session.Claude, "Opus", prompt)
		if got != want || ansi.StringWidth(got) > 60 {
			t.Fatalf("title for %q = %q, want %q", prompt, got, want)
		}
	}
}

func TestCodexTitleUsesVisibleSmallModel(t *testing.T) {
	fixtureCLI(t, "codex", `
read -r init
echo '{"id":0,"result":{}}'
read -r initialized
read -r list
echo '{"id":1,"result":{"data":[{"model":"hidden-mini","hidden":true},{"model":"gemini-pro"}],"nextCursor":"next"}}'
read -r next
echo '{"id":2,"result":{"data":[{"model":"gpt-6-luna"}]}}'
read -r thread
case "$thread" in *'"ephemeral":true'*'"model":"gpt-6-luna"'*'"sandbox":"read-only"'*) ;; *) exit 1 ;; esac
echo '{"id":1,"result":{"thread":{"id":"new"}}}'
read -r turn
cat <<'EVENTS'
{"id":2,"result":{"turn":{"id":"turn1"}}}
{"method":"item/agentMessage/delta","params":{"itemId":"a","delta":"{\"title\":\"Fix"}}
{"method":"item/completed","params":{"item":{"type":"agentMessage","id":"a","text":"{\"title\":\"Fix API pagination\"}"}}}
{"method":"turn/completed","params":{"turn":{"id":"turn1","status":"completed"}}}
EVENTS
`)
	if got := (Local{}).Title(t.Context(), session.Codex, session.DefaultModel, "The API shows one page"); got != "Fix API pagination" {
		t.Fatalf("title = %q", got)
	}
}

func TestPiTitleStaysWithChatProvider(t *testing.T) {
	fixtureCLI(t, "pi", `
read -r request
case " $* " in
  *' --no-extensions '*) echo '{"type":"response","id":"get_available_models","success":true,"data":{"models":[{"provider":"other","id":"mini"}]}}' ;;
  *) echo '{"type":"response","id":"get_available_models","success":true,"data":{"models":[{"provider":"other","id":"mini"},{"provider":"mine","id":"large"},{"provider":"mine","id":"flash"}]}}' ;;
esac
read -r model
case "$model" in *'"modelId":"flash"'*'"provider":"mine"'*) ;; *) exit 1 ;; esac
echo '{"type":"response","id":"set_model","success":true}'
read -r prompt
echo '{"type":"response","id":"prompt","success":true}'
read -r state
cat <<'EVENTS'
{"type":"message_end","message":{"role":"assistant","content":[{"type":"text","text":"{\"title\":\"Fix app startup\"}"}]}}
{"type":"response","id":"accepted","success":true,"data":{"isStreaming":false}}
EVENTS
`)
	for provider, want := range map[string]string{"mine": "Fix app startup", "absent": "", "": ""} {
		if got := (Local{}).Title(t.Context(), session.Pi, provider, "My app doesn't start"); got != want {
			t.Fatalf("title for %q = %q, want %q", provider, got, want)
		}
	}
}
