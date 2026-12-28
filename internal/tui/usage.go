package tui

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/mattn/go-runewidth"
	"moshpit/internal/session"
)

func usageNumber(n int64) string {
	s := strconv.FormatInt(n, 10)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}

func usagePrice(cost *session.Cost) string {
	prefix := cost.Currency + " "
	if cost.Currency == "USD" {
		prefix = "$"
	}
	if cost.Amount > 0 && cost.Amount < 0.0001 {
		return "<" + prefix + "0.0001"
	}
	amount := fmt.Sprintf("%.4f", cost.Amount)
	return prefix + strings.TrimSuffix(strings.TrimSuffix(amount, "0"), "0")
}

func usageLines(u *session.Usage, width int) []transcriptLine {
	var lines []transcriptLine
	line := func(text, role string) {
		lines = append(lines, transcriptLine{text: text, role: role})
	}
	pair := func(name, value, role string) {
		if len(name)+runewidth.StringWidth(value)+1 > width {
			line(name, role)
			name = ""
		}
		line(fmt.Sprintf("%s%*s", name, width-len(name), value), role)
	}
	if u == nil || *u == (session.Usage{}) {
		for _, text := range wrap("No usage reported yet.", width) {
			line(text, "muted")
		}
		return lines
	}

	if total := u.Total; total != nil {
		turn := u.Turn
		var turnTotal *int64
		if turn == nil {
			turn = &session.Tokens{}
		} else {
			turnTotal = &turn.Total
		}
		type row struct {
			label, role string
			counts      [2]string
		}
		var rows []row
		labelWidth, turnWidth, chatWidth := 6, 4, 4
		add := func(label, role string, a, b *int64) {
			if a == nil && b == nil {
				return
			}
			if role == "muted" && (a == nil || *a == 0) && (b == nil || *b == 0) {
				return
			}
			counts := [2]string{"—", "—"}
			if a != nil {
				counts[0] = usageNumber(*a)
			}
			if b != nil {
				counts[1] = usageNumber(*b)
			}
			labelWidth = max(labelWidth, len(label))
			turnWidth = max(turnWidth, len(counts[0]))
			chatWidth = max(chatWidth, len(counts[1]))
			rows = append(rows, row{label, role, counts})
		}
		add("Input", "text", turn.Input, total.Input)
		add("  Cache read", "muted", turn.CacheRead, total.CacheRead)
		add("  Cache write", "muted", turn.CacheWrite, total.CacheWrite)
		add("Output", "text", turn.Output, total.Output)
		add("  Reasoning", "muted", turn.Reasoning, total.Reasoning)
		add("Total", "accent", turnTotal, &total.Total)

		// Stack the columns only when exact counts won't fit side by side.
		space := width - labelWidth - turnWidth - chatWidth
		if space >= 2 {
			chatWidth += space / 2
			turnWidth = width - labelWidth - chatWidth
			table := func(name, left, right, role string) {
				line(fmt.Sprintf("%-*s%*s%*s", labelWidth, name, turnWidth, left, chatWidth, right), role)
			}
			table("Tokens", fittingHint(turnWidth-1, "Latest turn", "Turn"), "Chat", "title")
			for _, r := range rows {
				table(r.label, r.counts[0], r.counts[1], r.role)
			}
		} else {
			for i, title := range []string{"Turn tokens", "Chat tokens"} {
				if i == 0 && turnTotal == nil {
					continue
				}
				line(title, "title")
				for _, r := range rows {
					if r.counts[i] != "—" {
						pair(r.label, r.counts[i], r.role)
					}
				}
			}
		}
		if u.Context != nil || u.Cost != nil {
			line("", "text")
		}
	}
	if ctx := u.Context; ctx != nil && ctx.Size > 0 {
		percent := fmt.Sprintf("%.0f%%", 100*float64(ctx.Used)/float64(ctx.Size))
		if ctx.Used > 0 && percent == "0%" {
			percent = "<1%"
		}
		counts := usageNumber(ctx.Used) + " / " + usageNumber(ctx.Size)
		pair("Context", fittingHint(width-8, counts+" · "+percent, counts), "text")
	}
	if u.Cost != nil {
		price := usagePrice(u.Cost)
		pair(fittingHint(width-len(price)-1, "Est. chat cost", "Est. cost"), price, "text")
	}
	return lines
}
