package server

import (
	"math"

	"moshpit/internal/harness"
	"moshpit/internal/session"
)

// Compare every session snapshot with the same pre-turn baseline, even
// when several model calls and tool results arrive in a single batch.
type turnUsage struct {
	before     *session.Tokens
	resumed    bool
	cumulative bool
}

func beginUsage(c *session.Chat) turnUsage {
	t := turnUsage{resumed: c.SessionID != ""}
	if c.Usage != nil {
		t.before = c.Usage.Total
		u := *c.Usage
		u.Turn = nil
		c.Usage = &u
	}
	return t
}

func (t *turnUsage) apply(c *session.Chat, update *harness.UsageUpdate) {
	var u session.Usage
	if c.Usage != nil {
		u = *c.Usage
	}
	switch {
	case update.Before != nil:
		t.before, u.Total = update.Before, update.Before
	case update.Total != nil:
		t.cumulative = true
		u.Total = update.Total
		// A chat first observed on resume has no reliable turn baseline.
		if t.before != nil || !t.resumed {
			u.Turn = u.Total.Since(t.before)
		}
	case update.Turn != nil && !t.cumulative:
		u.Turn = update.Turn
		u.Total = session.AddTokens(t.before, u.Turn)
	case update.Call != nil && !t.cumulative:
		u.Turn = session.AddTokens(u.Turn, update.Call)
		u.Total = session.AddTokens(t.before, u.Turn)
	}
	if u.Turn == nil && update.Turn != nil {
		u.Turn = update.Turn
	}
	if update.Context != nil {
		u.Context = update.Context
	}
	if update.Cost != nil {
		u.Cost = update.Cost
	} else if update.CallCost != nil {
		cost := *update.CallCost
		if u.Cost != nil && u.Cost.Currency == cost.Currency {
			cost.Amount += u.Cost.Amount
		}
		if !math.IsInf(cost.Amount, 0) {
			u.Cost = &cost
		}
	}
	c.Usage = &u
}
