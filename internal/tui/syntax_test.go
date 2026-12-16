package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"pit/internal/session"
)

func TestFencedCodeInTranscript(t *testing.T) {
	for _, role := range []string{"user", "agent"} {
		t.Run(role, func(t *testing.T) {
			m := testModel()
			source := "Example\n```Go title=main.go\nconst name = \"界\" // greeting\n```\nDone"
			m.chat().Messages = []session.Message{{Role: role, Text: source}}
			c := newCanvas(m.width, m.height)
			m.transcript(c)
			margin, _ := m.conversationLayout()
			x, y := m.conversationX()+margin, transcriptTop+2
			base := "text"
			if role == "user" {
				x += 2
				y++
				base = "input"
			}
			row := c.rows[y][x:]
			if row[0].style == c.styleID(base, 0) || row[0].style == row[6].style || row[0].style == row[13].style {
				t.Errorf("expected different styles for keyword, name, and string: %+v", row[:17])
			}
			if row[14].style != row[15].style || row[16].style != row[14].style || row[18].style == row[14].style {
				t.Errorf("styles shifted after a wide character: %+v", row[13:20])
			}
			if c.rows[y+2][x].style != c.styleID(base, 0) || c.rows[y+2][x].text != "D" {
				t.Error("style leaked into the following prose")
			}
			rendered := strings.Split(c.String(), "\n")[y]
			if !strings.Contains(ansi.Strip(rendered), "const name = \"界\" // greeting") || ansi.StringWidth(rendered) != m.width {
				t.Errorf("rendered code row = %q", rendered)
			}
			if got := m.chat().Messages[0].Text; got != source {
				t.Fatalf("message changed to %q", got)
			}
		})
	}
}

func TestCodeFallbackAndFences(t *testing.T) {
	m := testModel()
	m.chat().Messages = []session.Message{{Role: "agent", Text: "Inline `x`\n````unknown-language\n\tfoo  bar  \n\n```\n````\n~~~\nplain\n~~~\n~~~py\ndef f():\n~~~"}}
	lines := m.transcriptLines()
	want := []string{"Inline `x`", "````unknown-language", "    foo  bar  ", "", "```", "````", "~~~", "plain", "~~~", "~~~py", "def f():", "~~~", ""}
	if len(lines) != len(want) {
		t.Fatalf("got %d lines, want %d: %+v", len(lines), len(want), lines)
	}
	for i, line := range lines {
		if line.text != want[i] || (len(line.spans) > 0) != (i == 10) {
			t.Errorf("line %d = %+v, want %q with only Python highlighted", i, line, want[i])
		}
	}
}

func TestStreamingCodeWrapAndResize(t *testing.T) {
	m := resized(testModel(), 18, 24)
	m.focus = focusChat
	m.chat().Messages = []session.Message{{Role: "agent", Text: "```go\n/* a\nlong comment continues */"}}
	lines := m.transcriptLines()
	if len(lines) != 5 || lines[2].text != "long comment c" || lines[3].text != "ontinues */" {
		t.Fatalf("wrapped code = %+v", lines)
	}
	for i := 1; i <= 3; i++ {
		if len(lines[i].spans) != 1 || lines[i].spans[0].style != lines[1].spans[0].style {
			t.Fatalf("lost multiline comment style on line %d: %+v", i, lines)
		}
	}
	change(&m, 0, "working", session.Message{Role: "agent", Text: "\n```\nAfter"})
	m = resized(m, 52, 24)
	lines = m.transcriptLines()
	if len(lines) != 6 || lines[2].text != "long comment continues */" || lines[4].text != "After" || len(lines[4].spans) != 0 {
		t.Fatalf("completed block after resize = %+v", lines)
	}
}

func TestCodeGraphemesAndControls(t *testing.T) {
	m := resized(testModel(), 32, 24)
	m.focus = focusChat
	m.chat().Messages = []session.Message{{Role: "agent", Text: "```go\r\ns := \"👩‍💻 é\" // \x1b[31mhi\x1b[0m\a\r\n👩‍💻 := 1\r\n```"}}
	row := plainRows(m)[transcriptTop+1]
	if ansi.StringWidth(row) != m.width || !strings.Contains(row, "s := \"👩‍💻 é\" // hi") || strings.ContainsAny(row, "\a\r") {
		t.Fatalf("code row (%d columns) = %q", ansi.StringWidth(row), row)
	}
	// The Go lexer splits the unquoted emoji into multiple tokens.
	spans := m.transcriptLines()[2].spans
	if len(spans) < 2 || spans[1].start != 3 {
		t.Fatalf("expected := at column 3 after joined emoji and space, got %+v", spans)
	}
}

func TestDiffHighlightKeepsLastLine(t *testing.T) {
	m := testModel()
	m.chat().Messages = []session.Message{{Role: "agent", Text: "```diff\n-old\n+new\n```"}}
	lines := m.transcriptLines()
	if len(lines) != 5 || lines[2].text != "+new" || len(lines[1].spans) == 0 || len(lines[2].spans) == 0 {
		t.Fatalf("diff block = %+v", lines)
	}
	if lines[1].spans[0].style == lines[2].spans[0].style {
		t.Fatal("added and removed lines have the same style")
	}
}
