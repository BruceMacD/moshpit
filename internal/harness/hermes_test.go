package harness

import (
	"strings"
	"testing"

	"moshpit/internal/session"
)

func TestHermesSession(t *testing.T) {
	dir := fixtureCLI(t, "hermes", acpInit+`
echo '{"id":2,"result":{"sessionId":"task","configOptions":[{"id":"model","category":"model","currentValue":"custom:test","options":[{"value":"custom:test"}]},{"id":"reasoning_effort","category":"thought_level","currentValue":"low","options":[{"value":"low"},{"value":"medium"}]}]}}'
read -r effort
echo '{"id":3,"result":{}}'
read -r prompt
echo '{"id":11,"method":"session/request_permission","params":{"sessionId":"task","toolCall":{"title":"Edit"},"options":[{"kind":"allow_always","optionId":"always"},{"kind":"reject_once","optionId":"deny"},{"kind":"allow_once","optionId":"once"}]}}'
read -r answer
echo "$effort $prompt $answer" >> input
echo '{"id":4,"result":{"stopReason":"end_turn"}}'
`)
	var id string
	req := Request{Directory: dir, Agent: session.Hermes, Prompt: "change", Model: "custom:test", Thinking: "medium", AskApproval: func(a session.Approval) bool { return false }}
	err := (Local{}).Run(t.Context(), req, func(e Event) {
		if e.Kind == "session" {
			id = e.SessionID
		}
	})
	if err != nil || id != "task" {
		t.Fatal(err, id)
	}
	got := readFixture(t, dir, "input")
	for _, want := range []string{"session/new", "reasoning_effort", "medium", "session/prompt", `"optionId":"deny"`} {
		if !strings.Contains(got, want) {
			t.Fatal(got)
		}
	}
}

func TestHermesLegacyCatalog(t *testing.T) {
	dir := fixtureCLI(t, "hermes", acpInit+`
echo '{"id":2,"result":{"sessionId":"test","models":{"availableModels":[{"modelId":"auto:first"},{"modelId":"custom:chosen"}],"currentModelId":"custom:chosen"}}}'
read -r cleanup
echo '{"id":3,"result":{}}'
`)
	models, err := Models(t.Context(), session.Hermes, dir)
	if err != nil || len(models) != 2 || models[0] != "custom:chosen" {
		t.Fatal(err, models)
	}
}
