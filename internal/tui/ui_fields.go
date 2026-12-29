package tui

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"
	"moshpit/internal/session"
	"moshpit/internal/uiconfig"
)

// Missing values take no space. Only use information already supplied by the
// harness. Displaying usage here never requests a report or inserts a turn.
func (m model) fieldText(c *chat, key string) string {
	switch key {
	case "title":
		return m.displayTitle(c)
	case "icon":
		return session.Agents[c.Agent].Mark
	case "harness":
		return session.Agents[c.Agent].Name
	case "model":
		if name := m.modelLabel(c.Agent, c.Model); namedModel(name) {
			return name
		}
	case "project":
		return c.projectName()
	case "thinking":
		return c.Thinking
	case "fast":
		if c.Speed == session.Fast {
			return "Fast"
		}
	case "age":
		if !c.LastUsedAt.IsZero() && c.ID != m.hideLastUsed {
			if m.narrow() {
				return mobileChatDetails("", c.LastUsedAt, 12)
			}
			return timeAgo(time.Since(c.LastUsedAt))
		}
	case "pin":
		if c.pinned() {
			return fmt.Sprintf("/%d", c.PinNumber)
		}
	case "draft":
		if s := strings.TrimSpace(c.Draft); s != "" {
			line, _, _ := strings.Cut(s, "\n")
			return "Draft · " + line
		}
	case "status":
		switch {
		case c.Question != nil, c.Approval != nil:
			return "?"
		case c.Unread, c.ID == m.chat().ID && m.doneTicks > 0:
			return "●"
		case c.Status == "working":
			return spinnerFrames[m.spinner]
		case c.Status == "error":
			return "×"
		case c.Status == "waiting":
			return "…"
		case c.Loop != nil:
			return "↻"
		}
	case "elapsed":
		if c.Status == "working" && !c.RunStartedAt.IsZero() {
			return m.elapsed(c)
		}
	case "tokens":
		if u := c.Usage; u != nil && u.Total != nil {
			return usageNumber(u.Total.Total) + " tokens"
		}
	case "context":
		if u := c.Usage; u != nil && u.Context != nil && u.Context.Size > 0 {
			percent := 100 * float64(u.Context.Used) / float64(u.Context.Size)
			if percent >= float64(m.layout().StatusBar.ContextThreshold) {
				return fmt.Sprintf("%.0f%% context", percent)
			}
		}
	case "cost":
		if u := c.Usage; u != nil && u.Cost != nil {
			return usagePrice(u.Cost)
		}
	}
	return ""
}

func (m model) elapsed(c *chat) string {
	return max(0, m.spinnerTime.Sub(c.RunStartedAt)).Truncate(time.Second).String()
}

// Without an explicit spacer the title stretches to put later fields on the
// right. Shorten the longest text first, keeping icons and pin numbers intact.
func (m model) drawFields(dst *canvas, c *chat, keys []string, y, x, width int, titleRole string, style *uiconfig.Style) {
	type field struct {
		key, text string
		width     int
	}
	var fields []field
	used, split, title := 0, -1, -1
	for _, key := range keys {
		if key == "spacer" {
			split = len(fields)
			continue
		}
		text := strings.Join(strings.Fields(cleanContent(m.fieldText(c, key))), " ")
		if text == "" {
			continue
		}
		w := min(max(1, width), ansi.StringWidth(text))
		switch key {
		case "title":
			title = len(fields)
		case "icon", "status":
			w = 2 // Kitty placements cover two cells.
		}
		if len(fields) > 0 {
			used++
		}
		fields = append(fields, field{key, text, w})
		used += w
	}
	if split < 0 && title >= 0 {
		split = title + 1
	}
	for used > width {
		longest, next := -1, 1
		for i, f := range fields {
			if f.key == "icon" || f.key == "status" || f.key == "pin" || f.width <= 1 {
				continue
			}
			if longest < 0 || f.width > fields[longest].width {
				if longest >= 0 {
					next = fields[longest].width
				}
				longest = i
			} else {
				next = max(next, f.width)
			}
		}
		if longest < 0 {
			break
		}
		shrink := min(used-width, max(1, fields[longest].width-next))
		fields[longest].width -= shrink
		used -= shrink
	}
	end := x + width
	for i, f := range fields {
		if i == split {
			x += max(0, width-used)
		}
		if x+f.width > end {
			break
		}
		switch f.key {
		case "title":
			dst.styled(style).put(y, x, fit(f.text, f.width, true), titleRole, f.width, 0)
		case "icon":
			dst.put(y, x, f.text, "agent", f.width, c.Agent)
			dst.agentIcon(y, x)
		case "status":
			switch f.text {
			case "●":
				dst.progress(y, x, filledFrame)
			case "?", "×":
				dst.put(y, x, f.text, "notice", f.width, 0)
			case "…", "↻":
				dst.put(y, x, f.text, "activity", f.width, 0)
			default:
				dst.progress(y, x, m.spinner)
			}
		default:
			dst.put(y, x, fit(f.text, f.width, true), "metadata", f.width, 0)
		}
		x += f.width + 1
	}
}

func (m model) customHeader(dst *canvas, rows [][]string, x, width int, style *uiconfig.Style) {
	y := panePadding
	if m.narrow() {
		y = m.mobileHeaderHeight() - len(rows)
		if y > 3 {
			y = 3
		}
		y = max(1, y)
		m.mobileBackButton(dst, y)
	}
	for i, row := range rows {
		if y+i >= m.transcriptTop() {
			break
		}
		m.drawFields(dst, m.chat(), row, y+i, x, width, "title", style)
	}
}

func (m model) footerFields(fields []string, width int) string {
	var parts []string
	for _, field := range fields {
		s := strings.Join(strings.Fields(cleanContent(m.fieldText(m.chat(), field))), " ")
		if s != "" {
			parts = append(parts, s)
		}
	}
	return fit(strings.Join(parts, " · "), width, true)
}
