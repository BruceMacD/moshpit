package tui

import (
	"image/color"
	"strings"
	"testing"

	uv "github.com/charmbracelet/ultraviolet"
	"moshpit/internal/session"
)

func TestTranscriptFadesOnlyClippedEdges(t *testing.T) {
	m := resized(testModel(), 82, 20)
	m.focus = focusChat
	m.chat().Messages = []session.Message{{Role: "agent", Text: "```go\n" + strings.Repeat("const x = 0\n", 30) + "```"}}
	x, _ := m.codeBounds()
	bottom := m.paneBottom()
	full := color.RGBAModel.Convert(m.theme.colors.Syntax.Keyword).(color.RGBA)
	frame := func(scroll int, hideTop, hideBottom bool) func(int) color.RGBA {
		m.chat().Scroll = scroll
		screen := uv.NewScreenBuffer(m.width, m.height)
		uv.NewStyledString(m.View().Content).Draw(screen, screen.Bounds())
		for y := transcriptTop; y <= bottom; y++ {
			hidden := screen.CellAt(x, y).Style.Attrs&uv.AttrConceal != 0
			want := (y == transcriptTop && hideTop) || (y == bottom && hideBottom)
			if hidden != want {
				t.Fatalf("scroll %d row %d: concealed = %t, want %t", scroll, y, hidden, want)
			}
		}
		return func(y int) color.RGBA {
			t.Helper()
			c := screen.CellAt(x, y)
			if c.Content != "c" || c.Style.Fg == nil {
				t.Fatalf("expected keyword on row %d, got %+v", y, c)
			}
			return color.RGBAModel.Convert(c.Style.Fg).(color.RGBA)
		}
	}
	atStart := frame(0, false, true)
	if atStart(transcriptTop+1) != full || atStart(bottom) == full {
		t.Fatal("only the bottom edge should fade at the start")
	}
	middle := frame(3, true, true)
	for i := range 3 {
		fg := middle(transcriptTop + i)
		if fg != middle(bottom-i) || fg.R >= middle(transcriptTop+i+1).R {
			t.Fatalf("expected matching gradients toward both clipped edges at depth %d", i)
		}
	}
	if middle(transcriptTop+3) != full || middle(bottom-3) != full {
		t.Fatal("fade extended past three rows")
	}
	// The closing fence is on the last visible row; only padding follows.
	last := frame(len(m.transcriptLines())-(bottom-transcriptTop+1)-1, true, false)
	if last(bottom-1) != full || last(transcriptTop) == full {
		t.Fatal("trailing blank row should not dim the end of the reply")
	}
	m.lowColor = true
	plain := frame(3, false, false)
	if plain(transcriptTop) != full || plain(bottom) != full {
		t.Fatal("low-color terminal should keep full contrast")
	}
}

func TestSidebarFadesOnlyOverflowingTitles(t *testing.T) {
	m := testModel()
	y := m.sidebarRows()[0].y
	m.chat().Unread = true
	end := m.sidebarRight() - 8 // space before the unread indicator and /1
	fitTitle := strings.Repeat("x", end-4)
	m.chat().Title = fitTitle
	draw := func() *canvas {
		c := newCanvas(m.width, m.height, m.theme)
		m.sidebar(c)
		return c
	}
	row := draw().rows[y]
	if row[end-1].text != "x" || row[end-1].style != row[4].style {
		t.Fatal("exact-fit title should be fully visible")
	}
	m.chat().Title = fitTitle[:len(fitTitle)-2] + "界more"
	row = draw().rows[y]
	if row[end-2].text != "界" || row[end-1].style != row[end-2].style || row[end-2].style == row[end-3].style || row[end+1].text != "●" {
		t.Fatalf("expected a faded, intact wide glyph before the unread marker: %+v", row[end-3:])
	}
	if strings.Contains(plainRows(m)[y], "…") || !m.chat().matches("界more") {
		t.Fatal("visual clipping must not add an ellipsis or truncate search")
	}
	m.lowColor = true
	if !strings.Contains(plainRows(m)[y], "…") {
		t.Fatal("missing low-color ellipsis")
	}
}
