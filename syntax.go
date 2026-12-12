package main

import (
	"regexp"
	"strings"
	"unicode"

	"charm.land/lipgloss/v2"
	"github.com/alecthomas/chroma/v2"
	"github.com/alecthomas/chroma/v2/lexers"
	chromastyles "github.com/alecthomas/chroma/v2/styles"
	"github.com/charmbracelet/x/ansi"
)

var (
	codeFence = regexp.MustCompile("^ {0,3}(`{3,}|~{3,})(.*)$")
	codeTheme = chromastyles.Get("github-dark")
)

func syntaxStyle(base lipgloss.Style, token chroma.TokenType) lipgloss.Style {
	// Leave the background to the transcript, including the shaded user prompt.
	entry := codeTheme.Get(token)
	if entry.Colour.IsSet() {
		base = base.Foreground(lipgloss.Color(entry.Colour.String()))
	}
	return base.Bold(entry.Bold == chroma.Yes).Italic(entry.Italic == chroma.Yes)
}

type codeBlock struct {
	language, source, role string
	width                  int
}

// messageLines keeps fence markers visible and treats an unfinished block as
// code up to the end of this message, including while a reply is streaming.
func (m model) messageLines(text, role string, inner int, blocks map[codeBlock][]transcriptLine) []transcriptLine {
	prefix, fenceRole := "", "muted"
	if role == "input" {
		prefix, fenceRole = "  ", "inputMuted"
	}
	width := max(1, inner-2*len(prefix))
	var lines []transcriptLine
	prose := func(s, style string) {
		for _, row := range wrap(s, width) {
			lines = append(lines, transcriptLine{text: prefix + row, role: style})
		}
	}
	rows := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	for i := 0; i < len(rows); i++ {
		open := codeFence.FindStringSubmatch(rows[i])
		if open == nil || (open[1][0] == '`' && strings.Contains(open[2], "`")) {
			prose(rows[i], role)
			continue
		}
		prose(rows[i], fenceRole)
		language := ""
		if info := strings.Fields(open[2]); len(info) > 0 {
			language = info[0]
		}
		start := i + 1
		for i = start; i < len(rows); i++ {
			close := codeFence.FindStringSubmatch(rows[i])
			if close != nil && strings.HasPrefix(close[1], open[1]) && strings.TrimSpace(close[2]) == "" {
				break
			}
		}
		if i > start {
			block := codeBlock{language, strings.Join(rows[start:i], "\n"), role, width}
			var code []transcriptLine
			if m.lines != nil {
				code = m.lines.blocks[block]
			}
			if code == nil {
				code = block.lines(prefix)
			}
			blocks[block] = code
			lines = append(lines, code...)
		}
		if i < len(rows) {
			prose(rows[i], fenceRole)
		}
	}
	return lines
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

func (b codeBlock) lines(prefix string) []transcriptLine {
	// The canvas owns terminal styling. Never emit control codes from a snippet.
	source := ansi.Strip(b.source)
	source = strings.Map(func(r rune) rune {
		if r != '\n' && r != '\t' && unicode.IsControl(r) {
			return -1
		}
		return r
	}, source)
	tokens := highlightCode(b.language, source)
	if tokens == nil {
		tokens = []chroma.Token{{Type: chroma.Text, Value: source}}
	}
	var lines []transcriptLine
	var text strings.Builder
	var spans []styleSpan
	col := 0
	flush := func() {
		lines = append(lines, transcriptLine{text: prefix + text.String(), role: b.role, spans: spans})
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
				x := len(prefix) + col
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
