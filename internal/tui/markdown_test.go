package tui

import (
	"errors"
	"image/color"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"moshpit/internal/session"
)

func TestColorfulMarkdown(t *testing.T) {
	const source = "# First\n## Second\n### Third\n###### Sixth\n\n**strong** *emphasis* normal **`literal` [docs](url)**\n\n| Header |\n| --- |\n| **entry** |\n\n```go\nconst value = 42\n```"
	p := defaultPalette
	// Distinguish roles that share a default color.
	p.Markdown.Bold = p.Agents.Claude
	p.Markdown.TableHeader = p.Accent
	for _, enabled := range []bool{true, false} {
		m := testModel()
		m.theme = newTheme(p, settings{ColorfulMarkdown: enabled})
		m.chat().Messages = []session.Message{{Role: "agent", Text: source}}
		screen := uv.NewScreenBuffer(m.width, m.height)
		uv.NewStyledString(m.View().Content).Draw(screen, screen.Bounds())
		for _, tc := range []struct {
			word    string
			on, off ink
			attrs   uint8
		}{
			{"First", p.Markdown.Heading1, p.Heading, uv.AttrBold},
			{"Second", p.Markdown.Heading2, p.Heading, uv.AttrBold},
			{"Third", p.Markdown.Heading3To6, p.Text, uv.AttrBold},
			{"Sixth", p.Markdown.Heading3To6, p.Text, uv.AttrBold},
			{"strong", p.Markdown.Bold, p.Text, uv.AttrBold},
			{"emphasis", p.Markdown.Italic, p.Text, uv.AttrItalic},
			{"normal", p.Text, p.Text, 0},
			{"literal", p.Markdown.InlineCode, p.InlineCode, uv.AttrBold},
			{"docs", p.Link, p.Link, uv.AttrBold},
			{"Header", p.Markdown.TableHeader, p.Text, uv.AttrBold},
			{"entry", p.Markdown.Bold, p.Text, uv.AttrBold},
			{"const", p.Syntax.Keyword, p.Syntax.Keyword, 0},
		} {
			x, y := position(t, m, tc.word)
			got := screen.CellAt(x, y).Style
			want := tc.off
			if enabled {
				want = tc.on
			}
			if got.Fg == nil || color.RGBAModel.Convert(got.Fg) != color.RGBAModel.Convert(want) || got.Attrs&(uv.AttrBold|uv.AttrItalic) != tc.attrs {
				t.Errorf("colorfulMarkdown=%t, %q: got %+v, want %v with attrs %d", enabled, tc.word, got, want, tc.attrs)
			}
		}
	}
}

func TestMarkdownTranscript(t *testing.T) {
	for _, role := range []string{"agent", "user"} {
		m := testModel()
		source := "## Changes\n\n**Added** *support* for `x_y` &amp; ~~old~~.\n\n> See [docs](https://example.org)\n\n3. Review\n   - [x] Tested\n\n| Name | Value |\n| --- | ---: |\n| alpha | 42 |"
		m.chat().Messages = []session.Message{{Role: role, Text: source}}
		rows := strings.Join(plainRows(m), "\n")
		for _, want := range []string{"Changes", "Added support for x_y & old.", "│ See docs (https://example.org)", "3. Review", "- [x] Tested", "Name  │ Value", "alpha │    42"} {
			if !strings.Contains(rows, want) {
				t.Errorf("%s missing %q:\n%s", role, want, rows)
			}
		}
		if strings.Contains(rows, "## Changes") || m.chat().Messages[0].Text != source {
			t.Fatal("heading markers leaked or original message changed")
		}
	}
}

func TestMarkdownWrapStyles(t *testing.T) {
	m := resized(testModel(), 20, 24)
	m.focus = focusChat
	m.chat().Messages = []session.Message{{Role: "agent", Text: "界 **wide words span rows** plain\n\n`**literal**`"}}
	lines := m.transcriptLines()
	if lines[0].text != "界 wide words" || lines[1].text != "span rows plain" {
		t.Fatalf("unexpected wrapping: %+v", lines)
	}
	for i, want := range [][2]int{{3, 13}, {0, 9}} {
		if len(lines[i].spans) != 1 || lines[i].spans[0].start != want[0] || lines[i].spans[0].end != want[1] {
			t.Fatalf("bold crossed a word boundary: %+v", lines[i])
		}
	}
	if lines[3].text != "**literal**" || len(lines[3].spans) == 0 || lines[3].spans[0].style == lines[0].spans[0].style {
		t.Fatalf("inline code parsed as emphasis: %+v", lines[3])
	}
}

// Inspect the immediate clipboard write without waiting for the feedback timer.
func terminalWrite(cmd tea.Cmd) tea.Msg {
	if cmd == nil {
		return nil
	}
	msg := cmd()
	if batch, ok := msg.(tea.BatchMsg); ok {
		return batch[0]()
	}
	return msg
}

func TestCopyBlockFromScrolledChat(t *testing.T) {
	// Inspect the OSC 52 command without touching the machine's clipboard.
	t.Setenv("SSH_TTY", "/dev/pts/1")
	m := resized(testModel(), 34, 18)
	m.focus = focusComposer
	m.chat().Draft = "unfinished"
	m.chat().Scroll = 2
	source := "\tfirst  \n\n" + strings.Repeat("界", 24) + "\nlast"
	m.chat().Messages = []session.Message{
		{Role: "user", Text: "intro\n\n```text\r\n" + source + "\r\n```"},
		{Role: "agent", Text: strings.Repeat("later\n", 12) + "~~~sh\necho second\n~~~"},
	}
	cmd := press(&m, "ctrl+k")
	if terminalWrite(cmd) != tea.SetClipboard(source)() || m.focus != focusComposer || m.chat().Draft != "unfinished" || m.chat().Scroll != 2 {
		t.Fatal("shortcut failed to copy unwrapped source or disturbed the draft and scroll position")
	}
	m.chat().Scroll = 5
	if cmd = press(&m, "ctrl+k"); terminalWrite(cmd) != tea.SetClipboard(source)() {
		t.Fatal("shortcut skipped the partially visible block")
	}
	m.chat().Scroll = session.Latest
	if cmd = press(&m, "ctrl+k"); terminalWrite(cmd) != tea.SetClipboard("echo second")() {
		t.Fatal("shortcut did not copy the newest block")
	}
}

func TestCopyFeedbackFollowsLatestRequest(t *testing.T) {
	t.Setenv("SSH_TTY", "/dev/pts/1")
	m := testModel()
	m.focus = focusComposer
	m.chat().Messages = []session.Message{{Role: "agent", Text: "```go\nsame\n```\n```go\nsame\n```"}}
	compact := resized(m, 42, 24)
	footer := plainRows(compact)[compact.statusY()]
	press(&m, "ctrl+k")
	first := m.copyFeedback
	press(&m, "ctrl+k")
	current := m.copyFeedback
	update := func(msg tea.Msg) {
		next, _ := m.Update(msg)
		m = next.(model)
	}
	update(copyExpired{first})
	update(copyResult{first, errors.New("late failure")})
	m = resized(m, 42, 24)
	if got := plainRows(m)[m.statusY()]; !strings.Contains(got, "Sent to terminal clipboard") {
		t.Fatalf("resize or an old result replaced the feedback: %q", got)
	}
	update(copyExpired{current})
	if got := plainRows(m)[m.statusY()]; got != footer {
		t.Fatalf("expiry did not restore the shortcuts: %q", got)
	}
}

func TestLocalCopyFeedback(t *testing.T) {
	m := testModel()
	m.focus = focusComposer
	m.chat().Messages = []session.Message{{Role: "agent", Text: "```go\nfirst\n```\n```go\nsecond\n```"}}
	for _, tc := range []struct {
		err  error
		want string
	}{{nil, "Copied code"}, {errors.New("unavailable"), "Copy failed: unavailable"}} {
		m.copyFeedback = &copyFeedback{chatID: m.chat().ID, success: "Copied code"}
		updated, _ := m.Update(copyResult{m.copyFeedback, tc.err})
		if got := plainRows(updated.(model))[m.statusY()]; !strings.Contains(got, tc.want) {
			t.Fatalf("expected %q in the footer: %q", tc.want, got)
		}
	}
}

func TestCopyStreamingAndNestedCode(t *testing.T) {
	t.Setenv("SSH_TTY", "/dev/pts/1")
	m := testModel()
	m.focus = focusComposer
	m.chat().Messages = []session.Message{{Role: "agent", Text: "> ```go\n> a := \x1b[31m1\x1b[0m"}}
	if cmd := press(&m, "ctrl+k"); terminalWrite(cmd) != tea.SetClipboard("a := 1")() {
		t.Fatal("copied control sequences or quote prefix")
	}
	change(&m, 0, "working", session.Message{Role: "agent", Text: "\n> b := 2\n> ```"})
	if cmd := press(&m, "ctrl+k"); terminalWrite(cmd) != tea.SetClipboard("a := 1\nb := 2")() {
		t.Fatal("copied stale code after streaming")
	}
	m.showHelp, m.ticking = true, true
	if cmd := press(&m, "ctrl+k"); cmd != nil {
		t.Fatal("copied from behind a dialog")
	}
}
