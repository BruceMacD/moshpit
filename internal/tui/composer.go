package tui

import (
	"sort"

	"github.com/charmbracelet/x/ansi"
	"moshpit/internal/session"
)

type draftRow struct {
	start int // Byte offset in the editable draft.
	text  string
	last  int // Last cursor position on this row, before the next row takes over.
}

type draftCache struct {
	text        string
	attachments *session.Attachments
	width       int
	rows        []draftRow
}

func (m model) composerWidth() int {
	_, inner := m.conversationLayout()
	return max(1, inner-2*composerInset)
}

// Layout, hit testing and vertical navigation share the same byte offsets.
// Moving the cursor or receiving streamed output doesn't rewrap the draft.
func (m model) draftRows() []draftRow {
	c, width := m.chat(), m.composerWidth()
	var cache draftCache
	if m.lines != nil {
		cache = m.lines.draft
	}
	if cache.width != width || cache.text != c.Draft || cache.attachments != c.Attachments {
		cache = draftCache{c.Draft, c.Attachments, width, c.wrapDraft(width)}
		if m.lines != nil {
			m.lines.draft = cache
		}
	}
	return cache.rows
}

func (c *chat) cursorRow(rows []draftRow) int {
	return sort.Search(len(rows), func(i int) bool { return rows[i].start > c.Cursor }) - 1
}

// The entire draft contributes to the chat's scrollable height.
func (m model) composerHeight() int {
	return len(m.draftRows())
}

func (c *chat) wrapDraft(width int) []draftRow {
	var rows []draftRow
	start, column, previous := 0, 0, 0
	space, afterSpace := -1, 0
	attachments := c.Attachments.List()
	for i := 0; i < len(c.Draft); {
		cluster, size := ansi.FirstGraphemeCluster(c.Draft[i:], ansi.GraphemeWidth)
		if len(attachments) > 0 && attachments[0].Start == i {
			// Keep an attachment marker together whenever it fits on a row.
			end := attachments[0].End()
			if end-i <= width {
				cluster, size = c.Draft[i:end], end-i
			}
			attachments = attachments[1:]
		}
		blank := cluster == " " || cluster == "\t"
		if cluster == "\n" || (blank && column+size > width) {
			rows = append(rows, draftRow{start, c.Draft[start:i], i})
			i += len(cluster)
			start, column, space = i, 0, -1
			continue
		}
		if column > 0 && column+size > width {
			if space > start && column-afterSpace+size <= width {
				// Leave the separator in the draft, outside both visual rows.
				rows = append(rows, draftRow{start, c.Draft[start:space], space})
				start, column = space+1, column-afterSpace
			} else {
				// A long token can break only between whole graphemes.
				rows = append(rows, draftRow{start, c.Draft[start:i], previous})
				start, column = i, 0
			}
			space = -1
		}
		column += size
		if blank {
			space, afterSpace = i, column
		}
		previous = i
		i += len(cluster)
	}
	// After the final cell is filled, the caret belongs on the next row.
	if column >= width {
		rows = append(rows, draftRow{start, c.Draft[start:], previous})
		start = len(c.Draft)
	}
	return append(rows, draftRow{start, c.Draft[start:], len(c.Draft)})
}

func (m *model) moveLine(up bool) {
	c, rows := m.chat(), m.draftRows()
	current := c.cursorRow(rows)
	target := current + 1
	if up {
		target = current - 1
	}
	if target < 0 || target >= len(rows) {
		return
	}
	column := ansi.StringWidth(c.Draft[rows[current].start:c.Cursor])
	row := rows[target]
	offset := row.start + byteOffsetForCell(row.text, column)
	c.Cursor = c.snap(min(row.last, offset), !up)
}
