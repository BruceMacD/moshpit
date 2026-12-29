package tui

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"
	"moshpit/internal/session"
)

func attachmentRole(a session.Attachment) string {
	if a.Path != "" {
		return "activity"
	}
	return "notice"
}

// Odd dimensions give the one-cell icon a center cell.
const (
	attachmentCardWidth    = 13
	minAttachmentCardWidth = 11
)

// Keep markers visible even when the pane is too small for preview cards.
func (m model) attachmentHeight() int {
	if m.chat().Attachments == nil || !m.layout().Composer.AttachmentPreviews {
		return 0
	}
	_, width := m.conversationLayout()
	room := m.transcriptHeight() - m.composerHeight() - 4
	if width < minAttachmentCardWidth || room < 3 {
		return 0
	}
	if room < 5 {
		return 3
	}
	return 5
}

type attachmentCard struct {
	rect
	item session.Attachment
}

func (m model) attachmentCards() []attachmentCard {
	height := m.attachmentHeight()
	if height == 0 {
		return nil
	}
	items := m.chat().Attachments.Items
	margin, width := m.conversationLayout()
	const gap = 2
	count := min(len(items), (width+gap)/(minAttachmentCardWidth+gap))
	cardWidth := attachmentCardWidth
	if count*cardWidth+(count-1)*gap > width {
		cardWidth = minAttachmentCardWidth
	}
	// Follow the last attachment marker before the cursor as the row fills.
	first := 0
	for first+count < len(items) && items[first+count].Start < m.chat().Cursor {
		first++
	}
	x, y := m.conversationX()+margin, m.composerScreenY()-height
	cards := make([]attachmentCard, 0, count)
	for _, a := range items[first : first+count] {
		cards = append(cards, attachmentCard{rect{x, y, cardWidth, height}, a})
		x += cardWidth + gap
	}
	return cards
}

func (card attachmentCard) icon() string {
	// Rex bundles Symbols Nerd Font. Elsewhere use Unicode text symbols.
	if os.Getenv("TERM_PROGRAM") == "rex" {
		if card.item.Path != "" {
			return "\uF03E" // Image
		}
		return "\uF15C" // File with text
	}
	if card.item.Path != "" {
		return "\U0001F5BC\uFE0E" // Frame with picture, text presentation
	}
	return "\U0001F5B9" // Document with text
}

func (card attachmentCard) summary() string {
	a := card.item
	if a.Path != "" {
		return fmt.Sprintf("%d×%d", a.Width, a.Height)
	}
	count := strings.Count(strings.TrimSuffix(a.Text, "\n"), "\n") + 1
	unit, short := "lines", "ln"
	if count == 1 {
		count = utf8.RuneCountInString(a.Text)
		unit, short = "chars", "ch"
	}
	digits := strconv.Itoa(count)
	if len(digits)+1+len(unit) > card.width-2 {
		unit = short
	}
	// Put any spare cell between the number and unit, keeping the margins equal.
	gap := " "
	if (len(digits)+len(unit))%2 != 0 {
		gap = "  "
	}
	return digits + gap + unit
}

func (card attachmentCard) draw(c *canvas) {
	role := attachmentRole(card.item)
	x, y, w, h := card.x, card.y, card.width, card.height
	border := strings.Repeat("─", w-2)
	c.put(y, x, "╭"+border+"╮", role, w, 0)
	title := fit(fmt.Sprintf(" #%d ", card.item.ID), w-6, true)
	c.put(y, x+2, title, role, ansi.StringWidth(title), 0)
	c.put(y, x+w-4, " × ", "muted", 3, 0)

	for i := 1; i < h-1; i++ {
		c.put(y+i, x, "│", role, 1, 0)
		c.put(y+i, x+w-1, "│", role, 1, 0)
	}
	icon := card.icon()
	width := ansi.StringWidth(icon)
	c.put(y+(h-1)/2, x+(w-width)/2, icon, "muted", width, 0)

	c.put(y+h-1, x, "╰"+border+"╯", role, w, 0)
	label := fit(card.summary(), w-2, true)
	if ansi.StringWidth(label) <= w-4 {
		label = " " + label + " "
	}
	c.put(y+h-1, x+(w-ansi.StringWidth(label))/2, label, role, ansi.StringWidth(label), 0)
}

func (m model) attachmentSpans(row draftRow) []styleSpan {
	var spans []styleSpan
	for _, a := range m.chat().Attachments.List() {
		left, right := max(0, a.Start-row.start), min(len(row.text), a.End()-row.start)
		if left >= right {
			continue
		}
		key := styleKey{role: attachmentRole(a)}
		if m.focus == focusComposer {
			key.bg = inputBG
		}
		start := ansi.StringWidth(row.text[:left])
		spans = append(spans, styleSpan{start, start + right - left, m.theme.id(key)})
	}
	return spans
}
