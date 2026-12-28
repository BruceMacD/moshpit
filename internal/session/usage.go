package session

// Usage is the latest report for one chat. A missing metric is unknown.
// Context measures window occupancy, which can fall after compaction.
type Usage struct {
	Turn    *Tokens       `json:",omitempty"`
	Total   *Tokens       `json:",omitempty"`
	Context *ContextUsage `json:",omitempty"`
	Cost    *Cost         `json:",omitempty"`
}

// Snapshot the counters at the end of a transcript block so an in-progress
// reply can continue as one Markdown message even after a /usage request.
type UsageReport struct {
	After int // Number of messages preceding this report.
	Usage *Usage
}

// Input includes cache reads and writes. Output includes reasoning.
// Keep the harness's total even when it doesn't give a full breakdown.
type Tokens struct {
	Total      int64
	Input      *int64 `json:",omitempty"`
	Output     *int64 `json:",omitempty"`
	CacheRead  *int64 `json:",omitempty"`
	CacheWrite *int64 `json:",omitempty"`
	Reasoning  *int64 `json:",omitempty"`
}

type ContextUsage struct {
	Used, Size int64
}

type Cost struct {
	Amount   float64
	Currency string
}

func AddTokens(a, b *Tokens) *Tokens {
	if a == nil {
		return b
	}
	if b == nil {
		return a
	}
	return combineTokens(a, b, func(x, y int64) int64 { return x + y })
}

func (t *Tokens) Since(before *Tokens) *Tokens {
	if before == nil {
		return t
	}
	return combineTokens(t, before, func(x, y int64) int64 { return x - y })
}

// Omitted breakdowns stay unknown. A counter reset invalidates a
// difference without invalidating the new session total.
func combineTokens(a, b *Tokens, op func(int64, int64) int64) *Tokens {
	total := op(a.Total, b.Total)
	if total < 0 {
		return nil
	}
	combine := func(x, y *int64) *int64 {
		if x == nil || y == nil {
			return nil
		}
		n := op(*x, *y)
		if n < 0 {
			return nil
		}
		return new(n)
	}
	return &Tokens{
		Total: total, Input: combine(a.Input, b.Input), Output: combine(a.Output, b.Output),
		CacheRead: combine(a.CacheRead, b.CacheRead), CacheWrite: combine(a.CacheWrite, b.CacheWrite),
		Reasoning: combine(a.Reasoning, b.Reasoning),
	}
}
