package harness

import (
	"encoding/json"
	"strings"

	"moshpit/internal/session"
)

// Call is one completed model request. Turn and Total are replacement
// snapshots for the current prompt and native session, respectively.
type UsageUpdate struct {
	Before            *session.Tokens // Snapshot replayed when resuming, before the new turn.
	Call, Turn, Total *session.Tokens
	CallCost, Cost    *session.Cost
	Context           *session.ContextUsage
}

func (u UsageUpdate) send(emit func(Event)) {
	if u != (UsageUpdate{}) {
		emit(Event{Kind: "usage", Usage: &u})
	}
}

// Parse optional telemetry separately so an unexpected field cannot abort
// a turn. Some protocols give only a total, others omit the total entirely.
func tokens(total, input, output, read, write, reasoning *int64) *session.Tokens {
	for _, n := range []*int64{total, input, output, read, write, reasoning} {
		if n != nil && *n < 0 {
			return nil
		}
	}
	if total == nil {
		if input == nil || output == nil {
			return nil
		}
		total = new(*input + *output)
	}
	if *total < 0 {
		return nil
	}
	return &session.Tokens{Total: *total, Input: input, Output: output, CacheRead: read, CacheWrite: write, Reasoning: reasoning}
}

// Claude and Pi report uncached input separately from cache activity.
func inclusiveInput(input, read, write *int64) *int64 {
	if input == nil || *input < 0 {
		return nil
	}
	n := *input
	for _, cached := range []*int64{read, write} {
		if cached != nil {
			n += *cached
			if n < 0 {
				return nil
			}
		}
	}
	return new(n)
}

func usageCost(raw json.RawMessage, currency string) *session.Cost {
	var amount *float64
	currency = strings.ToUpper(currency)
	if len(currency) != 3 || json.Unmarshal(raw, &amount) != nil || amount == nil || *amount < 0 {
		return nil
	}
	for _, r := range currency {
		if r < 'A' || r > 'Z' {
			return nil
		}
	}
	return &session.Cost{Amount: *amount, Currency: currency}
}

func claudeUsage(raw, models, cost json.RawMessage) UsageUpdate {
	// Only the result covers the entire turn. Assistant blocks can share
	// an ID and contain provisional counts. Cost carries over on resume.
	u := UsageUpdate{Total: claudeSessionTokens(models), Cost: usageCost(cost, "USD")}
	var v struct {
		Input  *int64 `json:"input_tokens"`
		Output *int64 `json:"output_tokens"`
		Read   *int64 `json:"cache_read_input_tokens"`
		Write  *int64 `json:"cache_creation_input_tokens"`
	}
	if json.Unmarshal(raw, &v) == nil {
		u.Turn = tokens(nil, inclusiveInput(v.Input, v.Read, v.Write), v.Output, v.Read, v.Write, nil)
	}
	return u
}

// Claude's per-model counters include the resumed session and subagents.
// Keep the turn's own usage as a fallback on older CLI versions.
func claudeSessionTokens(raw json.RawMessage) *session.Tokens {
	var models map[string]struct {
		InputTokens, OutputTokens, ThinkingTokens      *int64
		CacheReadInputTokens, CacheCreationInputTokens *int64
	}
	if json.Unmarshal(raw, &models) != nil {
		return nil
	}
	var total *session.Tokens
	for _, m := range models {
		input := inclusiveInput(m.InputTokens, m.CacheReadInputTokens, m.CacheCreationInputTokens)
		counts := tokens(nil, input, m.OutputTokens, m.CacheReadInputTokens, m.CacheCreationInputTokens, m.ThinkingTokens)
		if counts == nil {
			return nil
		}
		total = session.AddTokens(total, counts)
	}
	return total
}

func codexUsage(raw json.RawMessage) UsageUpdate {
	var v struct {
		Total struct {
			TotalTokens, InputTokens, OutputTokens                          *int64
			CachedInputTokens, CacheWriteInputTokens, ReasoningOutputTokens *int64
		}
		Last               struct{ TotalTokens *int64 }
		ModelContextWindow int64
	}
	if json.Unmarshal(raw, &v) != nil {
		return UsageUpdate{}
	}
	t := v.Total
	u := UsageUpdate{Total: tokens(t.TotalTokens, t.InputTokens, t.OutputTokens, t.CachedInputTokens, t.CacheWriteInputTokens, t.ReasoningOutputTokens)}
	// Last covers just the latest model call, not the entire user turn.
	if used := v.Last.TotalTokens; used != nil && *used >= 0 && v.ModelContextWindow > 0 {
		u.Context = &session.ContextUsage{Used: *used, Size: v.ModelContextWindow}
	}
	return u
}

func piUsage(raw json.RawMessage) UsageUpdate {
	var v struct {
		Input, Output, CacheRead, CacheWrite, Reasoning, TotalTokens *int64
		Cost                                                         struct{ Total json.RawMessage }
	}
	if json.Unmarshal(raw, &v) != nil {
		return UsageUpdate{}
	}
	return UsageUpdate{
		Call:     tokens(v.TotalTokens, inclusiveInput(v.Input, v.CacheRead, v.CacheWrite), v.Output, v.CacheRead, v.CacheWrite, v.Reasoning),
		CallCost: usageCost(v.Cost.Total, "USD"),
	}
}

func acpTokens(raw json.RawMessage) *session.Tokens {
	var v struct {
		TotalTokens, InputTokens, OutputTokens             *int64
		CachedReadTokens, CachedWriteTokens, ThoughtTokens *int64
	}
	if json.Unmarshal(raw, &v) != nil {
		return nil
	}
	return tokens(v.TotalTokens, v.InputTokens, v.OutputTokens, v.CachedReadTokens, v.CachedWriteTokens, v.ThoughtTokens)
}

func (u acpUpdate) usageUpdate() UsageUpdate {
	report := UsageUpdate{Total: acpTokens(u.CumulativeUsage)}
	var used, size *int64
	if json.Unmarshal(u.Used, &used) == nil && used != nil && *used >= 0 &&
		json.Unmarshal(u.Size, &size) == nil && size != nil && *size > 0 {
		report.Context = &session.ContextUsage{Used: *used, Size: *size}
	}
	var cost struct {
		Amount   json.RawMessage
		Currency string
	}
	if json.Unmarshal(u.Cost, &cost) == nil {
		report.Cost = usageCost(cost.Amount, cost.Currency)
	}
	return report
}
