package harness

import (
	"strings"
	"testing"

	"moshpit/internal/session"
)

func TestAntigravityModelAndEffort(t *testing.T) {
	dir := fixtureCLI(t, "agy", acpInit+`
echo '{"id":2,"result":{"sessionId":"conversation","models":{"currentModelId":"gemini-high","availableModels":[{"modelId":"gemini-high"}]},"configOptions":[{"id":"model","category":"model","currentValue":"gemini","options":[{"value":"gemini"}]},{"id":"thought_level","category":"thought_level","currentValue":"high","options":[{"value":"high"},{"value":"low"}]}]}}'
read -r effort
echo '{"id":3,"result":{}}'
read -r prompt
echo "$effort $prompt" >> input
echo '{"method":"session/update","params":{"sessionId":"conversation","update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"ok"}}}}'
echo '{"id":4,"result":{"stopReason":"end_turn"}}'
`)
	req := Request{Agent: session.Antigravity, Directory: dir, Model: "gemini", Thinking: "low", Prompt: "hello"}
	var response string
	err := (Local{}).Run(t.Context(), req, func(e Event) {
		if e.Kind == "text" {
			response += e.Text
		}
	})
	input := readFixture(t, dir, "input")
	if err != nil || response != "ok" || !strings.Contains(input, "thought_level") || !strings.Contains(input, "session/prompt") {
		t.Fatal(err, response, input)
	}
}

func TestAntigravityLegacyLoad(t *testing.T) {
	dir := fixtureCLI(t, "agy_acp_server", `
test "$#" = 0
read -r init
echo '{"id":1,"result":{"protocolVersion":1,"agentCapabilities":{"loadSession":true}}}'
read -r load
echo "$load" > input
echo '{"method":"session/update","params":{"sessionId":"note","update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"old response"}}}}'
echo '{"id":2,"result":{}}'
read -r prompt
echo '{"id":3,"error":{"code":-32000,"message":"Authentication required"}}'
`)
	t.Setenv("PATH", dir)
	if !Installed(session.Antigravity) {
		t.Fatal("missing agy_acp_server")
	}
	var got string
	req := Request{Agent: session.Antigravity, Directory: dir, SessionID: "note", Prompt: "hello"}
	err := (Local{}).Run(t.Context(), req, func(e Event) { got += e.Text })
	if err == nil || !strings.Contains(err.Error(), "Authentication required") || got != "" || !strings.Contains(readFixture(t, dir, "input"), "session/load") {
		t.Fatal(err, got)
	}
}
