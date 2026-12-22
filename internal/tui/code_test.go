package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"moshpit/internal/session"
)

func TestFencedCodeInTranscript(t *testing.T) {
	for _, role := range []string{"user", "agent"} {
		t.Run(role, func(t *testing.T) {
			m := testModel()
			const code = "const name = \"界\" // **literal**"
			source := "Example\n```Go title=main.go\n" + code + "\n```\nDone"
			m.chat().Messages = []session.Message{{Role: role, Text: source}}
			c := newCanvas(m.width, m.height, m.theme)
			m.transcript(c)
			x, _ := m.codeBounds()
			y := transcriptTop + 2
			if role == "user" {
				y++
			}
			row := c.rows[y][x:]
			if row[0].style == row[6].style || row[0].style == row[13].style || row[13].style == row[20].style {
				t.Fatal("expected distinct Go keyword, identifier, string and comment styles")
			}
			rows := strings.Split(ansi.Strip(c.String()), "\n")
			if strings.TrimRight(rows[y-1][x:], " ") != "```Go title=main.go" || strings.TrimRight(rows[y+1][x:], " ") != "```" {
				t.Fatalf("missing or decorated fence: %q", rows[y-1:y+2])
			}
			if got := strings.TrimRight(rows[y][x:], " "); got != code {
				t.Fatalf("code has added padding or markup: %q", got)
			}
			if got := m.chat().Messages[0].Text; got != source {
				t.Fatalf("message changed to %q", got)
			}
		})
	}
}

func TestFramedCodeWrapsBeforeBorder(t *testing.T) {
	m := resized(testModel(), 80, 24)
	m.focus = focusChat
	width := m.width - m.sidebarWidth - 2
	line := strings.Repeat("x", width-2) + "界"
	m.chat().Messages = []session.Message{{Role: "agent", Text: "```text\n" + line + "next\n```"}}
	rows := plainRows(m)
	if !strings.HasSuffix(rows[transcriptTop+1], "│"+line+"│") || !strings.Contains(rows[transcriptTop+2], "│next") {
		t.Fatalf("frame clipped code: %q", rows[transcriptTop+1:transcriptTop+3])
	}
	// The same pane width without a sidebar has two more usable columns.
	m = resized(m, width+2, 24)
	if got := m.transcriptLines()[1].text; got != line+"ne" {
		t.Fatalf("stale wrapping after switching to single-pane mode: %q", got)
	}
}

func TestCodeFences(t *testing.T) {
	m := testModel()
	m.chat().Messages = []session.Message{{Role: "agent", Text: "Inline `x`\n````unknown-language\n\tfoo  bar  \n\n```\n````\n~~~\nplain\n~~~\n~~~py\ndef f():\n~~~"}}
	lines := m.transcriptLines()
	var rows []string
	for _, line := range lines {
		rows = append(rows, line.text)
	}
	if got := strings.Join(rows, "\n"); got != "Inline x\n````unknown-language\n    foo  bar  \n\n```\n````\n\n~~~\nplain\n~~~\n\n~~~py\ndef f():\n~~~\n" {
		t.Fatalf("wrong fence boundaries or whitespace: %q", got)
	}
}

func TestVisibleMarkersAndDiffColors(t *testing.T) {
	m := resized(testModel(), 42, 24)
	m.focus = focusChat
	m.chat().Messages = []session.Message{{Role: "agent", Text: "---\n\n```diff\n-old\n+new\n````\n\n~~~text\n~~~"}}
	rows := plainRows(m)
	for i, want := range []string{"---", "", "```diff", "-old", "+new", "````", "", "~~~text", "~~~"} {
		if got := strings.TrimSpace(rows[transcriptTop+i]); got != want {
			t.Fatalf("row %d: got %q, want %q", i, got, want)
		}
	}
	c := newCanvas(m.width, m.height, m.theme)
	m.transcript(c)
	if c.rows[transcriptTop+3][0].style == c.rows[transcriptTop+4][0].style {
		t.Fatal("added and deleted lines have the same style")
	}
}

func TestStreamingCodeWrapAndResize(t *testing.T) {
	m := resized(testModel(), 18, 24)
	m.focus = focusChat
	m.chat().Messages = []session.Message{{Role: "agent", Text: "```go\n/* a\nlong comment continues */"}}
	lines := m.transcriptLines()
	if len(lines) != 5 || lines[2].text != "long comment conti" || lines[3].text != "nues */" {
		t.Fatalf("wrapped code = %+v", lines)
	}
	for _, row := range lines[1:4] {
		if len(row.spans) != 1 || row.spans[0].style != lines[1].spans[0].style {
			t.Fatal("lost multiline comment highlighting across a wrap")
		}
	}
	change(&m, 0, "working", session.Message{Role: "agent", Text: "\n```\nAfter"})
	m = resized(m, 52, 24)
	lines = m.transcriptLines()
	if len(lines) != 7 || lines[2].text != "long comment continues */" || lines[3].text != "```" || lines[5].text != "After" || len(lines[5].spans) != 0 {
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
	if !strings.HasPrefix(plainRows(m)[transcriptTop+2], "👩‍💻 := 1") {
		t.Fatal("lost grapheme or inserted indentation in code")
	}
}

func TestPlainCodeSelection(t *testing.T) {
	m := resized(testModel(), 42, 24)
	m.focus = focusChat
	m.chat().Messages = []session.Message{{Role: "agent", Text: "> ```python\n> def double(x):\n>     y = x * 2\n>\n>     return y\n> ```"}}
	rows := plainRows(m)[transcriptTop+1 : transcriptTop+5]
	for i := range rows {
		rows[i] = strings.TrimRight(rows[i], " ")
	}
	if got := strings.Join(rows, "\n"); got != "def double(x):\n    y = x * 2\n\n    return y" {
		t.Fatalf("terminal selection changed the source: %q", got)
	}
}
