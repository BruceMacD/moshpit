package tui

import (
	"bytes"
	"strconv"
	"strings"
	"unicode"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	ext "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
	"moshpit/internal/session"
)

var markdown = goldmark.New(
	goldmark.WithExtensions(extension.GFM),
	// Run just before Goldmark's default fenced block parser (priority 700).
	goldmark.WithParserOptions(parser.WithBlockParsers(
		util.Prioritized(fenceParser{parser.NewFencedCodeBlockParser()}, 699),
	)),
).Parser()

// Goldmark keeps the opening position and body, but discards the closing
// marker. Record it only when the parser consumes a real fence, not at EOF.
type fenceParser struct{ parser.BlockParser }

func (p fenceParser) Continue(n ast.Node, reader text.Reader, pc parser.Context) parser.State {
	line, _ := reader.PeekLine()
	state := p.BlockParser.Continue(n, reader, pc)
	if state == parser.Close {
		n.SetAttributeString("closingFence", string(bytes.TrimSpace(line)))
	}
	return state
}

type markdownStyle uint16

const (
	bold markdownStyle = 1 << iota
	italic
	strike
	inlineCode
	link
	heading1
	heading2
	heading3To6
	tableHeader
)

func (s markdownStyle) apply(base lipgloss.Style, p *palette, colorful bool) lipgloss.Style {
	if s&bold != 0 {
		base = base.Bold(true)
	}
	if s&italic != 0 {
		base = base.Italic(true)
	}
	if s&strike != 0 {
		base = base.Strikethrough(true)
	}
	// Inline code and links keep their own colors inside headings and emphasis.
	if s&inlineCode != 0 {
		if colorful {
			return base.Foreground(p.Markdown.InlineCode)
		}
		return base.Foreground(p.InlineCode)
	}
	if s&link != 0 {
		return base.Foreground(p.Link).Underline(true)
	}
	if !colorful {
		if s&(heading1|heading2) != 0 {
			return base.Foreground(p.Heading)
		}
		return base
	}
	switch {
	case s&heading1 != 0:
		return base.Foreground(p.Markdown.Heading1)
	case s&heading2 != 0:
		return base.Foreground(p.Markdown.Heading2)
	case s&heading3To6 != 0:
		return base.Foreground(p.Markdown.Heading3To6)
	case s&tableHeader != 0:
		return base.Foreground(p.Markdown.TableHeader)
	case s&bold != 0:
		return base.Foreground(p.Markdown.Bold)
	case s&italic != 0:
		return base.Foreground(p.Markdown.Italic)
	}
	return base
}

// Only the canvas may emit terminal control sequences. The clipboard gets the
// printable source before tab expansion and display wrapping.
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
	theme            *theme
	source           []byte
	role             string
	width, codeWidth int
	lines            []transcriptLine
	previous, blocks map[codeBlock][]transcriptLine
	images           *imagePreviews
	dir              string
	imageRows        int
}

func (m model) messageLines(message, role string, inner int, blocks map[codeBlock][]transcriptLine) []transcriptLine {
	prefix := ""
	if role == "user" {
		prefix = strings.Repeat(" ", m.composerInset())
	}
	_, codeWidth := m.codeBounds()
	r := markdownRenderer{
		theme:  m.theme,
		source: []byte(cleanContent(strings.ReplaceAll(message, "\r\n", "\n"))),
		role:   role, width: inner - len(prefix), codeWidth: codeWidth, blocks: blocks,
	}
	if m.lines != nil {
		r.previous = m.lines.blocks
	}
	if role == "text" && m.images != nil && m.trueColor {
		r.images, r.dir, r.imageRows = m.images, (*session.Chat)(m.chat()).Directory(), m.imageRows()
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
		case *ast.FencedCodeBlock, *ast.CodeBlock:
			r.code(n)
		case *ast.Blockquote:
			r.render(n, prefix+"│ ")
		case *ast.List:
			number := n.Start
			for item := n.FirstChild(); item != nil; item = item.NextSibling() {
				marker := string(n.Marker) + " "
				if n.IsOrdered() {
					marker = strconv.Itoa(number) + marker
					number++
				}
				indent := prefix + strings.Repeat(" ", ansi.StringWidth(marker))
				first := len(r.lines)
				r.render(item, indent)
				if first == len(r.lines) {
					r.lines = append(r.lines, transcriptLine{role: r.role})
				}
				row := &r.lines[first]
				if row.code == nil {
					row.text = prefix + marker + strings.TrimPrefix(row.text, indent)
				}
			}
		case *ast.ThematicBreak:
			r.lines = append(r.lines, transcriptLine{role: r.muted(), text: prefix + fit(r.marker(n), width, false)})
		case *ext.Table:
			r.table(n, prefix, width)
		case *ast.HTMLBlock:
			var p paragraph
			p.write(string(n.Lines().Value(r.source)), 0, r)
			if n.HasClosure() {
				p.write(string(n.ClosureLine.Value(r.source)), 0, r)
			}
			r.prose(&p, prefix, width)
		default:
			p := paragraph{prefix: prefix, width: width}
			var style markdownStyle
			if h, ok := n.(*ast.Heading); ok {
				switch h.Level {
				case 1:
					style = bold | heading1
				case 2:
					style = bold | heading2
				default:
					style = bold | heading3To6
				}
			}
			r.inline(&p, node, style)
			r.prose(&p, prefix, width)
		}
	}
}

func (r *markdownRenderer) muted() string {
	if r.role == "user" {
		return "userMuted"
	}
	return "muted"
}

func (r *markdownRenderer) marker(n ast.Node) string {
	line, _, _ := bytes.Cut(r.source[n.Pos():], []byte{'\n'})
	return string(bytes.TrimSpace(line))
}

func (r *markdownRenderer) fence(marker string, block *codeBlock) {
	for row := range strings.SplitSeq(ansi.Hardwrap(marker, r.codeWidth, true), "\n") {
		r.lines = append(r.lines, transcriptLine{text: row, role: r.muted(), code: block})
	}
}

func (r *markdownRenderer) code(n ast.Node) {
	block := &codeBlock{
		source: strings.TrimSuffix(string(n.Lines().Value(r.source)), "\n"),
		role:   r.role, width: r.codeWidth,
	}
	if fenced, ok := n.(*ast.FencedCodeBlock); ok {
		block.language = string(fenced.Language(r.source))
		r.fence(r.marker(n), block)
	}
	if n.Lines().Len() != 0 {
		// Appending prose to a streamed reply shouldn't re-tokenize finished blocks.
		rows := r.blocks[*block]
		if rows == nil {
			rows = r.previous[*block]
			if rows == nil {
				rows = block.lines(r.theme)
			}
			r.blocks[*block] = rows
		}
		r.lines = append(r.lines, rows...)
	}
	if closing, ok := n.AttributeString("closingFence"); ok {
		r.fence(closing.(string), block)
	}
}

// Inline marks use display columns, not byte offsets. Wrap the whole paragraph
// once so a change in emphasis never introduces a word break.
type paragraph struct {
	text       strings.Builder
	columns    int
	spans      []styleSpan
	prefix     string
	width      int // Zero in table cells and image descriptions.
	afterImage bool
}

func (p *paragraph) write(s string, style markdownStyle, r *markdownRenderer) {
	s = strings.ReplaceAll(s, "\t", "    ")
	start := p.columns
	p.text.WriteString(s)
	p.columns += ansi.StringWidth(s)
	if style != 0 && start < p.columns {
		p.spans = append(p.spans, styleSpan{start, p.columns, r.theme.id(styleKey{role: r.role, markdown: style})})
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
			p.write(s, style, r)
			if n.HardLineBreak() || n.SoftLineBreak() {
				p.text.WriteByte('\n')
			}
		case *ast.String:
			p.write(string(n.Value), style, r)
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
			p.write(mark+" ", style|bold, r)
		case *ast.AutoLink:
			p.write(string(n.Label(r.source)), style|link, r)
		case *ast.Link:
			r.inline(p, n, style|link)
			p.write(" ("+string(n.Destination)+")", style, r)
		case *ast.Image:
			if r.images != nil && p.width > 0 && r.image(p, n) {
				continue
			}
			r.inline(p, n, style)
			p.write(" ("+string(n.Destination)+")", style, r)
		case *ast.RawHTML:
			p.write(string(n.Segments.Value(r.source)), style, r)
		default:
			r.inline(p, n, style)
		}
	}
}

func (r *markdownRenderer) image(p *paragraph, n *ast.Image) bool {
	dest := util.UnescapePunctuations(n.Destination)
	path := replyImagePath(r.dir, string(util.ResolveEntityNames(util.ResolveNumericReferences(dest))))
	size, known := r.images.sizes[path]
	if path == "" || known && size.X == 0 {
		return false
	}
	r.wrapProse(strings.TrimRight(p.content(), " \n"), p.spans, p.prefix, p.width)
	b := &imageBlock{path: path}
	if known {
		b.cells = imageCells(size, r.images.cell, p.width, r.imageRows)
		for row := range b.cells.Y {
			r.lines = append(r.lines, transcriptLine{role: r.role, text: p.prefix, image: b, imageRow: row})
		}
	} else {
		// Keep a readable fallback until the image reaches the viewport.
		var alt paragraph
		r.inline(&alt, n, 0)
		alt.write(" ("+string(n.Destination)+")", 0, r)
		start := len(r.lines)
		r.prose(&alt, p.prefix, p.width)
		for i := start; i < len(r.lines); i++ {
			r.lines[i].image = b
		}
	}
	*p = paragraph{prefix: p.prefix, width: p.width, afterImage: true}
	return true
}

func (p *paragraph) content() string {
	if p.afterImage {
		return strings.TrimPrefix(p.text.String(), "\n")
	}
	return p.text.String()
}

func (r *markdownRenderer) prose(p *paragraph, prefix string, width int) {
	r.wrapProse(p.content(), p.spans, prefix, width)
}

func (r *markdownRenderer) wrapProse(remaining string, spans []styleSpan, prefix string, width int) {
	if remaining == "" {
		return
	}
	indent, offset := ansi.StringWidth(prefix), 0
	first := true
	for row := range strings.SplitSeq(ansi.Wrap(remaining, width, ""), "\n") {
		line := transcriptLine{text: prefix + row, role: r.role}
		// A visual break can replace whitespace or split a long token.
		// Keep the exact gap for copying, without joining real line breaks.
		before, after, found := strings.Cut(remaining, row)
		if !first && row != "" && found && !strings.Contains(before, "\n") && strings.TrimSpace(before) == "" {
			line.wrap = &softWrap{space: before, indent: indent}
		}
		first = false
		remaining = after
		if len(spans) > 0 {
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
			style = bold | tableHeader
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
				p.write(" │ ", 0, r)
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
			p.write(strings.Repeat(" ", left), 0, r)
			for _, span := range cell.spans {
				p.spans = append(p.spans, styleSpan{p.columns + span.start, p.columns + span.end, span.style})
			}
			p.write(cell.text.String(), 0, r)
			if j < len(cells)-1 {
				p.write(strings.Repeat(" ", pad-left), 0, r)
			}
		}
		r.prose(&p, prefix, width)
		if i == 0 {
			r.lines = append(r.lines, transcriptLine{text: prefix + strings.Repeat("─", min(width, total)), role: r.muted()})
		}
	}
}
