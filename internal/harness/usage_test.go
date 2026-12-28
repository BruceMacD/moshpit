package harness

import (
	"encoding/json"
	"io"
	"reflect"
	"strings"
	"testing"

	"moshpit/internal/session"
)

func TestUsageStreams(t *testing.T) {
	// Treat snapshots, per-prompt counts and individual model calls as
	// different scopes. Ignore stream previews and other sessions.
	for _, tc := range []struct {
		name, frames string
		want         UsageUpdate
	}{
		{"codex", `
{"id":2,"result":{"turn":{"id":"turn"}}}
{"method":"thread/tokenUsage/updated","params":{"threadId":"child","turnId":"turn","tokenUsage":{"total":{"totalTokens":999}}}}
{"method":"thread/tokenUsage/updated","params":{"threadId":"main","turnId":"old","tokenUsage":{"total":{"totalTokens":999}}}}
{"method":"thread/tokenUsage/updated","params":{"threadId":"main","turnId":"turn","tokenUsage":{"total":{"totalTokens":980,"inputTokens":900,"cachedInputTokens":700,"cacheWriteInputTokens":20,"outputTokens":80,"reasoningOutputTokens":40},"last":{"totalTokens":175},"modelContextWindow":200000}}}
{"method":"turn/completed","params":{"threadId":"main","turn":{"id":"turn","status":"completed"}}}`,
			UsageUpdate{Total: &session.Tokens{Total: 980, Input: new(int64(900)), Output: new(int64(80)), CacheRead: new(int64(700)), CacheWrite: new(int64(20)), Reasoning: new(int64(40))}, Context: &session.ContextUsage{Used: 175, Size: 200000}},
		},
		{"claude", `
{"type":"assistant","message":{"usage":{"input_tokens":999,"output_tokens":1}}}
{"type":"result","parent_tool_use_id":"subagent","usage":{"input_tokens":999,"output_tokens":1}}
{"type":"result","subtype":"success","usage":{"input_tokens":12,"cache_creation_input_tokens":2,"cache_read_input_tokens":120,"output_tokens":8},"total_cost_usd":0.063}`,
			UsageUpdate{Turn: &session.Tokens{Total: 142, Input: new(int64(134)), Output: new(int64(8)), CacheRead: new(int64(120)), CacheWrite: new(int64(2))}, Cost: &session.Cost{Currency: "USD", Amount: 0.063}},
		},
		{"pi", `
{"type":"message_end","message":{"role":"user","usage":{"totalTokens":999}}}
{"type":"message_update","message":{"role":"assistant","usage":{"totalTokens":999}}}
{"type":"message_end","message":{"role":"assistant","usage":{"input":100,"output":30,"cacheRead":210,"cacheWrite":15,"reasoning":23,"totalTokens":355,"cost":{"total":0.0001}}}}
{"type":"agent_end","messages":[{"role":"assistant","usage":{"totalTokens":999}}]}
{"type":"response","id":"accepted","success":true,"data":{"isStreaming":false}}`,
			UsageUpdate{Call: &session.Tokens{Total: 355, Input: new(int64(325)), Output: new(int64(30)), CacheRead: new(int64(210)), CacheWrite: new(int64(15)), Reasoning: new(int64(23))}, CallCost: &session.Cost{Currency: "USD", Amount: 0.0001}},
		},
		{"omp", `
{"type":"message_end","message":{"role":"assistant","usage":{"input":10,"output":7,"cost":{"total":0}}}}
{"type":"prompt_result","id":"prompt","status":"completed"}
{"type":"session_settled"}`,
			UsageUpdate{Call: &session.Tokens{Total: 17, Input: new(int64(10)), Output: new(int64(7))}, CallCost: &session.Cost{Currency: "USD"}},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := wire{Decoder: json.NewDecoder(strings.NewReader(tc.frames)), Encoder: json.NewEncoder(io.Discard)}
			var got []*UsageUpdate
			emit := func(e Event) {
				if e.Kind == "usage" {
					got = append(got, e.Usage)
				}
			}
			var err error
			switch tc.name {
			case "claude":
				err = w.claudeStream(emit)
			case "codex":
				err = w.codexTurn("main", emit)
			case "pi":
				err = w.piTurn(emit)
			case "omp":
				err = w.ompTurn("", emit)
			}
			if err != nil || !reflect.DeepEqual(got, []*UsageUpdate{&tc.want}) {
				raw, _ := json.Marshal(got)
				t.Fatalf("reports %s, error %v", raw, err)
			}
		})
	}
}

func TestACPUsage(t *testing.T) {
	for _, agent := range []int{session.OpenCode, session.Hermes, session.Antigravity} {
		t.Run(session.Agents[agent].Name, func(t *testing.T) {
			dir := fixtureCLI(t, executable(agent), acpInit+`
echo '{"method":"session/update","params":{"sessionId":"saved","update":{"sessionUpdate":"token_usage","usage":{"totalTokens":999}}}}'
echo '{"id":2,"result":{"sessionId":"saved"}}'
read -r prompt
echo '{"method":"session/update","params":{"sessionId":"other","update":{"sessionUpdate":"token_usage","usage":{"totalTokens":999}}}}'
echo '{"method":"session/update","params":{"sessionId":"saved","update":{"sessionUpdate":"token_usage","usage":{"totalTokens":40,"inputTokens":30,"cachedReadTokens":20,"outputTokens":10,"thoughtTokens":3}}}}'
echo '{"method":"session/update","params":{"sessionId":"saved","update":{"sessionUpdate":"usage_update","size":128000,"used":321,"cost":{"currency":"EUR","amount":0.02},"cumulativeUsage":{"totalTokens":1500}}}}'
echo '{"id":3,"result":{"stopReason":"end_turn","usage":{"inputTokens":40,"outputTokens":10,"totalTokens":50}}}'
`)
			var got []*UsageUpdate
			err := (Local{}).Run(t.Context(), Request{Agent: agent, Directory: dir, Prompt: "hello", SessionID: "saved"}, func(e Event) {
				if e.Kind == "usage" {
					got = append(got, e.Usage)
				}
			})
			result := &session.Tokens{Total: 50, Input: new(int64(40)), Output: new(int64(10))}
			want := []*UsageUpdate{
				{Call: &session.Tokens{Total: 40, Input: new(int64(30)), CacheRead: new(int64(20)), Output: new(int64(10)), Reasoning: new(int64(3))}},
				{Total: &session.Tokens{Total: 1500}, Context: &session.ContextUsage{Used: 321, Size: 128000}, Cost: &session.Cost{Currency: "EUR", Amount: 0.02}},
				{Turn: result},
			}
			if agent == session.Hermes {
				want[2] = &UsageUpdate{Total: result}
			}
			if err != nil || !reflect.DeepEqual(got, want) {
				raw, _ := json.Marshal(got)
				t.Fatalf("reports %s, error %v", raw, err)
			}
		})
	}
}

func TestInvalidUsageDoesNotBreakTurn(t *testing.T) {
	w := wire{Decoder: json.NewDecoder(strings.NewReader(`{"type":"result","subtype":"success","usage":{"input_tokens":-1,"output_tokens":20},"total_cost_usd":"unknown"}`))}
	if err := w.claudeStream(func(e Event) { t.Errorf("unexpected event %+v", e) }); err != nil {
		t.Fatal(err)
	}
}

func TestCodexReplaysPreviousUsageOnResume(t *testing.T) {
	frames := `
{"method":"thread/tokenUsage/updated","params":{"threadId":"main","turnId":"previous","tokenUsage":{"total":{"totalTokens":112}}}}
{"id":2,"result":{"turn":{"id":"current"}}}
{"method":"thread/tokenUsage/updated","params":{"threadId":"main","turnId":"current","tokenUsage":{"total":{"totalTokens":324}}}}
{"method":"turn/completed","params":{"threadId":"main","turn":{"id":"current","status":"completed"}}}`
	w := wire{live: &Request{SessionID: "main"}, Decoder: json.NewDecoder(strings.NewReader(frames))}
	var reports []*UsageUpdate
	err := w.codexTurn("main", func(e Event) { reports = append(reports, e.Usage) })
	want := []*UsageUpdate{{Before: &session.Tokens{Total: 112}}, {Total: &session.Tokens{Total: 324}}}
	if err != nil || !reflect.DeepEqual(reports, want) {
		t.Fatalf("wrong resume reports: %v, %v", reports, err)
	}
}

func TestClaudeSessionUsageIncludesAllModels(t *testing.T) {
	frame := `{"type":"result","subtype":"success","usage":{"input_tokens":10,"output_tokens":4},"modelUsage":{
		"a":{"inputTokens":31,"cacheReadInputTokens":90,"cacheCreationInputTokens":13,"outputTokens":7,"thinkingTokens":2},
		"b":{"inputTokens":10,"cacheReadInputTokens":0,"cacheCreationInputTokens":0,"outputTokens":4,"thinkingTokens":0}
	},"total_cost_usd":0.25}`
	w := wire{Decoder: json.NewDecoder(strings.NewReader(frame))}
	var u *UsageUpdate
	err := w.claudeStream(func(e Event) { u = e.Usage })
	if err != nil || u == nil || u.Total.Total != 155 || *u.Total.Input != 144 || *u.Total.Reasoning != 2 || u.Turn.Total != 14 || u.Cost.Amount != .25 {
		t.Fatalf("wrong session usage: %+v, %v", u, err)
	}
}
