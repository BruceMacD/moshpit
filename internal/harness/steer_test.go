package harness

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"moshpit/internal/session"
)

// Each fixture blocks on stdin during a live turn. A second CLI invocation
// or a write that waits for another provider event would time out.
func TestLiveSteeringProtocols(t *testing.T) {
	for _, tc := range []struct {
		name   string
		agent  int
		script string
		fields []string
	}{
		{"codex", session.Codex, `
read -r init
echo '{"id":0,"result":{}}'
read -r initialized
read -r thread
echo '{"id":1,"result":{"thread":{"id":"thread1"}}}'
read -r turn
echo '{"id":2,"result":{"turn":{"id":"turn1"}}}'
read -r input
printf '%s' "$input" > steer
echo '{"id":4,"result":{"turnId":"turn1"}}'
echo '{"method":"item/agentMessage/delta","params":{"itemId":"a","delta":"ok"}}'
echo '{"method":"turn/completed","params":{"threadId":"thread1","turn":{"id":"turn1","status":"completed"}}}'
`, []string{`"method":"turn/steer"`, `"expectedTurnId":"turn1"`, `"threadId":"thread1"`, "data:image/png;base64,"}},
		{"pi", session.Pi, `
read -r prompt
echo '{"type":"response","id":"prompt","success":true}'
read -r accepted
echo '{"type":"response","id":"accepted","success":true,"data":{"isStreaming":true}}'
read -r input
printf '%s' "$input" > steer
echo '{"type":"response","id":"steer","command":"steer","success":true,"data":{"disposition":"queued"}}'
echo '{"type":"message_update","assistantMessageEvent":{"type":"text_delta","delta":"ok"}}'
echo '{"type":"agent_settled"}'
read -r settled
echo '{"type":"response","id":"settled","success":true,"data":{}}'
`, []string{`"type":"steer"`, `"images"`}},
		{"claude", session.Claude, `
read -r prompt
echo '{"type":"user","uuid":"initial","message":{"role":"user","content":"first"}}'
read -r input
printf '%s' "$input" > steer
printf '%s\n' "$input"
echo '{"type":"result","subtype":"success","result":"ok"}'
`, []string{`"type":"user"`, `"uuid"`, `"media_type":"image/png"`}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := fixtureCLI(t, tc.name, tc.script)
			input := make(chan Input, 1)
			input <- Input{Text: "change direction", Images: []session.Image{{MimeType: "image/png", Data: []byte("pic")}}}
			ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
			defer cancel()
			var got []string
			err := (Local{}).Run(ctx, Request{Agent: tc.agent, Directory: dir, Prompt: "first", Steer: input}, func(e Event) {
				if e.Kind != "session" && e.Kind != "provider" {
					got = append(got, e.Kind+":"+e.Text)
				}
			})
			if err != nil || !slices.Equal(got, []string{"steered:", "text:ok"}) {
				t.Fatalf("%v, %v", got, err)
			}
			wire := readFixture(t, dir, "steer")
			for _, field := range append(tc.fields, "change direction") {
				if !strings.Contains(wire, field) {
					t.Fatalf("missing %s in %s", field, wire)
				}
			}
		})
	}
}

func TestSteerRejectionKeepsTurnAlive(t *testing.T) {
	dir := fixtureCLI(t, "codex", `
read -r init
echo '{"id":0,"result":{}}'
read -r initialized
read -r thread
echo '{"id":1,"result":{"thread":{"id":"t"}}}'
read -r turn
echo '{"id":2,"result":{"turn":{"id":"r"}}}'
read -r steer
echo '{"id":4,"error":{"message":"too late"}}'
echo '{"method":"item/agentMessage/delta","params":{"itemId":"a","delta":"original answer"}}'
echo '{"method":"turn/completed","params":{"turn":{"id":"r","status":"completed"}}}'
`)
	input := make(chan Input, 1)
	input <- Input{Text: "late"}
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	defer cancel()
	var got []string
	err := (Local{}).Run(ctx, Request{Agent: session.Codex, Directory: dir, Prompt: "first", Steer: input}, func(e Event) {
		if e.Kind != "session" {
			got = append(got, e.Kind+":"+e.Text)
		}
	})
	if err != nil || !slices.Equal(got, []string{"steer_error:too late", "text:original answer"}) {
		t.Fatalf("%v, %v", got, err)
	}
}
