package tui

import (
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/alecthomas/chroma/v2"
	"github.com/alecthomas/chroma/v2/lexers"
	"github.com/charmbracelet/x/ansi"
)

func (p *palette) syntaxStyle(base lipgloss.Style, token chroma.TokenType) lipgloss.Style {
	s := &p.Syntax
	switch token {
	case chroma.GenericInserted:
		return base.Foreground(s.Added)
	case chroma.GenericDeleted, chroma.GenericError, chroma.Error:
		return base.Foreground(s.Deleted)
	case chroma.NameClass, chroma.KeywordType, chroma.NameTag, chroma.NameNamespace:
		return base.Foreground(s.Type)
	case chroma.NameConstant, chroma.KeywordConstant:
		return base.Foreground(s.Number)
	}
	switch token.SubCategory() {
	case chroma.NameFunction, chroma.NameBuiltin:
		return base.Foreground(s.Function)
	case chroma.LiteralString:
		return base.Foreground(s.String)
	case chroma.LiteralNumber:
		return base.Foreground(s.Number)
	}
	switch token.Category() {
	case chroma.Comment:
		return base.Foreground(s.Comment)
	case chroma.Keyword, chroma.Operator:
		return base.Foreground(s.Keyword)
	}
	return base
}

type codeBlock struct {
	language, source, role string
	width                  int
}

// Tokenize before wrapping to preserve multiline strings and comments. Ignore
// lexers that fail or change the source rather than displaying altered code.
func (b *codeBlock) tokens() (tokens []chroma.Token) {
	if b.language == "" || b.source == "" {
		return nil
	}
	// Chroma iterators can signal lexer errors by panicking.
	defer func() {
		if recover() != nil {
			tokens = nil
		}
	}()
	lexer := lexers.Get(b.language)
	if lexer == nil {
		return nil
	}
	it, err := lexer.Tokenise(nil, b.source)
	if err != nil {
		return nil
	}
	remaining := b.source
	for token := range it.Stdlib() {
		// Line-oriented lexers such as Diff may add a final newline.
		if len(token.Value) > len(remaining) {
			token.Value = strings.TrimSuffix(token.Value, "\n")
		}
		var ok bool
		remaining, ok = strings.CutPrefix(remaining, token.Value)
		if !ok {
			return nil
		}
		tokens = append(tokens, token)
	}
	if remaining != "" {
		return nil
	}
	return tokens
}

func (b *codeBlock) lines(theme *theme) []transcriptLine {
	tokens := b.tokens()
	if tokens == nil {
		tokens = []chroma.Token{{Type: chroma.Text, Value: b.source}}
	}
	var lines []transcriptLine
	var text strings.Builder
	var spans []styleSpan
	col := 0
	flush := func() {
		lines = append(lines, transcriptLine{text: text.String(), role: b.role, code: b, spans: spans})
		text.Reset()
		spans = nil
		col = 0
	}
	// A lexer can split a grapheme across tokens. Read whole clusters from
	// the original text and apply the style of the token where each starts.
	pos, end := 0, 0
	for _, token := range tokens {
		end += len(token.Value)
		style := -1
		if token.Type != chroma.Text && token.Type != chroma.TextWhitespace {
			style = theme.id(styleKey{role: b.role, token: token.Type})
		}
		for pos < end {
			cluster, w := ansi.FirstGraphemeCluster(b.source[pos:], ansi.GraphemeWidth)
			pos += len(cluster)
			if cluster == "\n" {
				flush()
				continue
			}
			if cluster == "\t" {
				cluster, w = "    ", 4
			}
			if col > 0 && col+w > b.width {
				flush()
			}
			text.WriteString(cluster)
			if style >= 0 {
				if n := len(spans); n > 0 && spans[n-1].end == col && spans[n-1].style == style {
					spans[n-1].end += w
				} else {
					spans = append(spans, styleSpan{col, col + w, style})
				}
			}
			col += w
		}
	}
	flush()
	return lines
}
