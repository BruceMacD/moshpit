package tui

import (
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/alecthomas/chroma/v2"
	"github.com/alecthomas/chroma/v2/lexers"
	chromastyles "github.com/alecthomas/chroma/v2/styles"
	"github.com/charmbracelet/x/ansi"
)

var codeTheme = chromastyles.Get("github-dark")

func syntaxStyle(base lipgloss.Style, token chroma.TokenType) lipgloss.Style {
	// Leave the background to the transcript, including the shaded user prompt.
	entry := codeTheme.Get(token)
	if entry.Colour.IsSet() {
		base = base.Foreground(lipgloss.Color(entry.Colour.String()))
	}
	return base.Bold(entry.Bold == chroma.Yes).Italic(entry.Italic == chroma.Yes)
}

type codeBlock struct {
	language, source, role, prefix string
	width                          int
}

// highlightCode tokenizes the entire source before wrapping, so multiline
// tokens keep their style. Return nil to render the original code as plain text.
func highlightCode(language, source string) (tokens []chroma.Token) {
	if language == "" || source == "" {
		return nil
	}
	// Chroma iterators may signal lexer errors by panicking.
	defer func() {
		if recover() != nil {
			tokens = nil
		}
	}()
	lexer := lexers.Get(language)
	if lexer == nil {
		return nil
	}
	it, err := lexer.Tokenise(nil, source)
	if err != nil {
		return nil
	}
	for token := range it.Stdlib() {
		// Line-oriented lexers such as Diff can add a final newline.
		if len(token.Value) > len(source) {
			token.Value = strings.TrimSuffix(token.Value, "\n")
		}
		if !strings.HasPrefix(source, token.Value) {
			return nil
		}
		source = source[len(token.Value):]
		tokens = append(tokens, token)
	}
	if source != "" {
		return nil
	}
	return tokens
}

func (b codeBlock) lines() []transcriptLine {
	source := b.source
	indent := ansi.StringWidth(b.prefix)
	tokens := highlightCode(b.language, source)
	if tokens == nil {
		tokens = []chroma.Token{{Type: chroma.Text, Value: source}}
	}
	var lines []transcriptLine
	var text strings.Builder
	var spans []styleSpan
	col := 0
	flush := func() {
		lines = append(lines, transcriptLine{text: b.prefix + text.String(), role: b.role, spans: spans})
		text.Reset()
		spans = nil
		col = 0
	}
	// A lexer can split a single grapheme across several tokens. Read each
	// cluster from the source and style it by the token in which it starts.
	pos, end := 0, 0
	for _, token := range tokens {
		end += len(token.Value)
		style := -1
		if token.Type != chroma.Text && token.Type != chroma.TextWhitespace {
			style = styleKey{role: b.role, token: token.Type}.id()
		}
		for pos < end {
			cluster, w := ansi.FirstGraphemeCluster(source[pos:], ansi.GraphemeWidth)
			pos += len(cluster)
			if cluster == "\n" {
				flush()
				continue
			}
			if cluster == "\t" {
				w = min(4, b.width)
				cluster = "    "[:w]
			}
			if col > 0 && col+w > b.width {
				flush()
			}
			text.WriteString(cluster)
			if style >= 0 {
				x := indent + col
				if n := len(spans); n > 0 && spans[n-1].end == x && spans[n-1].style == style {
					spans[n-1].end = x + w
				} else {
					spans = append(spans, styleSpan{x, x + w, style})
				}
			}
			col += w
		}
	}
	flush()
	return lines
}
