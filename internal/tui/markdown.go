package tui

import (
	"strconv"
	"strings"
	"unicode"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	ext "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

var markdown = goldmark.New(goldmark.WithExtensions(extension.GFM)).Parser()

type markdownStyle uint8

const (
	bold markdownStyle = 1 << iota
	italic
	strike
	inlineCode
	link
	heading
)

func (s markdownStyle) apply(base lipgloss.Style) lipgloss.Style {
	if s&bold != 0 {
		base = base.Bold(true)
	}
	if s&italic != 0 {
		base = base.Italic(true)
	}
	if s&strike != 0 {
		base = base.Strikethrough(true)
	}
	switch {
	case s&inlineCode != 0:
		base = base.Foreground(lipgloss.Color("223"))
	case s&link != 0:
		base = base.Foreground(lipgloss.Color("116")).Underline(true)
	case s&heading != 0:
		base = base.Foreground(lipgloss.Color("114"))
	}
	return base
}

// Only the canvas may emit terminal control sequences. The clipboard gets the
// same printable source as the highlighter, before tab expansion and wrapping.
func cleanContent(s string) string {
	if strings.ContainsRune(s, '\x1b') {
		s = ansi.Strip(s)
	}
	return strings.Map(func(r rune) rune {
		if r != '\n' && r != '\t' && unicode.IsControl(r) {
			return -1
		}
		return r
	}, s)
}

type markdownRenderer struct {
	message          int
	source           []byte
	role             string
	width            int
	lines            []transcriptLine
	previous, blocks map[codeBlock][]transcriptLine
}

func (m model) messageLines(index int, message, role string, inner int, blocks map[codeBlock][]transcriptLine) []transcriptLine {
	prefix := ""
	if role == "input" {
		prefix = strings.Repeat(" ", composerInset)
	}
	r := markdownRenderer{
		message: index, source: []byte(cleanContent(strings.ReplaceAll(message, "\r\n", "\n"))),
		role: role, width: inner - len(prefix), blocks: blocks,
	}
	if m.lines != nil {
		r.previous = m.lines.blocks
	}
	r.render(markdown.Parse(text.NewReader(r.source)), prefix)
	return r.lines
}

func (r *markdownRenderer) render(parent ast.Node, prefix string) {
	width := max(1, r.width-ansi.StringWidth(prefix))
	for node := parent.FirstChild(); node != nil; node = node.NextSibling() {
		if prev := node.PreviousSibling(); prev != nil && (node.HasBlankPreviousLines() || prev.Kind() == ast.KindFencedCodeBlock || prev.Kind() == ast.KindCodeBlock) {
			r.lines = append(r.lines, transcriptLine{role: r.role})
		}
		switch n := node.(type) {
		case *ast.FencedCodeBlock:
			r.code(n, string(n.Language(r.source)), prefix, width)
		case *ast.CodeBlock:
			r.code(n, "", prefix, width)
		case *ast.Blockquote:
			r.render(n, prefix+"│ ")
		case *ast.List:
			number := n.Start
			for item := n.FirstChild(); item != nil; item = item.NextSibling() {
				marker := "• "
				if n.IsOrdered() {
					marker = strconv.Itoa(number) + ". "
					number++
				}
				indent := prefix + strings.Repeat(" ", ansi.StringWidth(marker))
				first := len(r.lines)
				r.render(item, indent)
				if first == len(r.lines) {
					r.lines = append(r.lines, transcriptLine{role: r.role})
				}
				row := &r.lines[first]
				row.text = prefix + marker + strings.TrimPrefix(row.text, indent)
			}
		case *ast.ThematicBreak:
			r.lines = append(r.lines, transcriptLine{role: r.muted(), text: prefix + strings.Repeat("─", width)})
		case *ext.Table:
			r.table(n, prefix, width)
		case *ast.HTMLBlock:
			var p paragraph
			p.write(string(n.Lines().Value(r.source)), 0, r.role)
			if n.HasClosure() {
				p.write(string(n.ClosureLine.Value(r.source)), 0, r.role)
			}
			r.prose(&p, prefix, width)
		default:
			var p paragraph
			var style markdownStyle
			if h, ok := n.(*ast.Heading); ok {
				style = bold
				if h.Level <= 2 {
					style |= heading
				}
			}
			r.inline(&p, node, style)
			r.prose(&p, prefix, width)
		}
	}
}

func (r *markdownRenderer) muted() string {
	if r.role == "input" {
		return "inputMuted"
	}
	return "muted"
}

func (r *markdownRenderer) code(n ast.Node, language, prefix string, width int) {
	source := strings.TrimSuffix(string(n.Lines().Value(r.source)), "\n")
	label := language
	if label == "" {
		label = "Code"
	}
	bodyRole, headerRole := "code", "codeHeader"
	if r.role == "input" {
		bodyRole, headerRole = "input", "inputMuted"
	}
	header := transcriptLine{role: headerRole, text: prefix + fit(label, width, true)}
	if source == "" {
		r.lines = append(r.lines, header)
		return
	}
	block := codeBlock{language: language, source: source, role: bodyRole, width: width, prefix: prefix}
	button := &copyButton{message: r.message, offset: n.Lines().At(0).Start, source: source}
	switch {
	case width >= copyWidth+4:
		button.x, button.width = r.width-copyWidth-1, copyWidth
	case width >= compactCopyWidth:
		button.x, button.width = r.width-compactCopyWidth, compactCopyWidth
	}
	if button.width > 0 {
		header.text = prefix + fit(label, button.x-(r.width-width)-1, true)
	}
	header.code = button
	r.lines = append(r.lines, header)
	rows := r.previous[block]
	if rows == nil {
		rows = block.lines()
	}
	r.blocks[block] = rows
	r.lines = append(r.lines, rows...)
}

// Inline marks use display columns, not byte offsets. Wrap the whole paragraph
// once so a change in emphasis never introduces a word break.
type paragraph struct {
	text    strings.Builder
	columns int
	spans   []styleSpan
}

func (p *paragraph) write(s string, style markdownStyle, role string) {
	s = strings.ReplaceAll(s, "\t", "    ")
	start := p.columns
	p.text.WriteString(s)
	p.columns += ansi.StringWidth(s)
	if style != 0 && start < p.columns {
		p.spans = append(p.spans, styleSpan{start, p.columns, styleKey{role: role, markdown: style}.id()})
	}
}

func (r *markdownRenderer) inline(p *paragraph, parent ast.Node, style markdownStyle) {
	for node := parent.FirstChild(); node != nil; node = node.NextSibling() {
		switch n := node.(type) {
		case *ast.Text:
			value := n.Value(r.source)
			if !n.IsRaw() && style&inlineCode == 0 {
				value = util.UnescapePunctuations(value)
				value = util.ResolveEntityNames(util.ResolveNumericReferences(value))
			}
			s := cleanContent(string(value))
			if style&inlineCode != 0 {
				s = strings.ReplaceAll(s, "\n", " ")
			}
			p.write(s, style, r.role)
			if n.HardLineBreak() || n.SoftLineBreak() {
				p.text.WriteByte('\n')
			}
		case *ast.String:
			p.write(string(n.Value), style, r.role)
		case *ast.Emphasis:
			mark := italic
			if n.Level == 2 {
				mark = bold
			}
			r.inline(p, n, style|mark)
		case *ast.CodeSpan:
			r.inline(p, n, style|inlineCode)
		case *ext.Strikethrough:
			r.inline(p, n, style|strike)
		case *ext.TaskCheckBox:
			mark := "[ ]"
			if n.IsChecked {
				mark = "[x]"
			}
			p.write(mark+" ", style|bold, r.role)
		case *ast.AutoLink:
			p.write(string(n.Label(r.source)), style|link, r.role)
		case *ast.Link:
			r.inline(p, n, style|link)
			p.write(" ("+string(n.Destination)+")", style, r.role)
		case *ast.Image:
			r.inline(p, n, style)
			p.write(" ("+string(n.Destination)+")", style, r.role)
		case *ast.RawHTML:
			p.write(string(n.Segments.Value(r.source)), style, r.role)
		default:
			r.inline(p, n, style)
		}
	}
}

func (r *markdownRenderer) prose(p *paragraph, prefix string, width int) {
	remaining := p.text.String()
	if remaining == "" {
		return
	}
	indent, offset := ansi.StringWidth(prefix), 0
	spans := p.spans
	for row := range strings.SplitSeq(ansi.Wrap(remaining, width, ""), "\n") {
		line := transcriptLine{text: prefix + row, role: r.role}
		if len(spans) > 0 {
			// Wrap drops spaces at line breaks. Account for those cells before
			// intersecting the source styles with this row.
			before, after, _ := strings.Cut(remaining, row)
			remaining = after
			offset += ansi.StringWidth(before)
			end := offset + ansi.StringWidth(row)
			for len(spans) > 0 && spans[0].start < end {
				s := spans[0]
				if s.end > offset {
					line.spans = append(line.spans, styleSpan{indent + max(0, s.start-offset), indent + min(end, s.end) - offset, s.style})
				}
				if s.end > end {
					break
				}
				spans = spans[1:]
			}
			offset = end
		}
		r.lines = append(r.lines, line)
	}
}

func (r *markdownRenderer) table(table *ext.Table, prefix string, width int) {
	widths := make([]int, len(table.Alignments))
	var rows [][]paragraph
	for row := table.FirstChild(); row != nil; row = row.NextSibling() {
		cells := make([]paragraph, len(widths))
		style := markdownStyle(0)
		if row == table.FirstChild() {
			style = bold
		}
		for cell, i := row.FirstChild(), 0; cell != nil; cell, i = cell.NextSibling(), i+1 {
			r.inline(&cells[i], cell, style)
			widths[i] = max(widths[i], cells[i].columns)
		}
		rows = append(rows, cells)
	}
	total := 3 * (len(widths) - 1)
	for _, w := range widths {
		total += w
	}
	for i, cells := range rows {
		var p paragraph
		for j := range cells {
			if j > 0 {
				p.write(" │ ", 0, r.role)
			}
			cell := &cells[j]
			// On narrow terminals flow cells together instead of clipping values.
			pad, left := 0, 0
			if total <= width {
				pad = widths[j] - cell.columns
				switch table.Alignments[j] {
				case ext.AlignRight:
					left = pad
				case ext.AlignCenter:
					left = pad / 2
				}
			}
			p.write(strings.Repeat(" ", left), 0, r.role)
			for _, span := range cell.spans {
				p.spans = append(p.spans, styleSpan{p.columns + span.start, p.columns + span.end, span.style})
			}
			p.write(cell.text.String(), 0, r.role)
			if j < len(cells)-1 {
				p.write(strings.Repeat(" ", pad-left), 0, r.role)
			}
		}
		r.prose(&p, prefix, width)
		if i == 0 {
			r.lines = append(r.lines, transcriptLine{text: prefix + strings.Repeat("─", min(width, total)), role: r.muted()})
		}
	}
}
