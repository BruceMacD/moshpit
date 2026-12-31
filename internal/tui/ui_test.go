package tui

import (
	"image/color"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"moshpit/internal/session"
)

func withUI(t *testing.T, m model, data string) model {
	t.Helper()
	ui, err := parseUI([]byte(data), defaultPalette)
	if err != nil {
		t.Fatal(err)
	}
	changed, _ := m.Update(uiChange{config: ui})
	return changed.(model)
}

func TestDefaultUI(t *testing.T) {
	for _, size := range [][2]int{{120, 38}, {70, 15}, {40, 25}, {35, 10}} {
		for _, focus := range []focus{focusSidebar, focusComposer} {
			m := resized(testModel(), size[0], size[1])
			m.focus = focus
			before := m.View()
			after := withUI(t, m, "{}").View()
			if after.Content != before.Content || !reflect.DeepEqual(after.Cursor, before.Cursor) {
				t.Errorf("empty overrides changed %v, focus %v", size, focus)
			}
		}
	}
}

const rightLayout = `{
	"sidebar":{"position":"right","width":39,"rowHeight":4,"logo":false,
		"row":[["icon","title","status","pin"],["project","spacer","model"]]},
	"chat":{"header":[["title","pin"],["project","harness"],["model","fast"]]},
	"transcript":{"maxWidth":48},
	"composer":{"padding":1,"placeholder":"Write here…","compact":true},
	"newChat":{"title":"Start something","animation":false,"recentModels":1}
}`

func TestRightSidebarAndChatTargets(t *testing.T) {
	m := testModel()
	m.chat().ProjectPath = "/work/cat"
	m.chat().Speed = session.Fast
	m = withUI(t, m, rightLayout)
	if m.conversationX() != 0 || m.conversationRight() != 81 || m.sidebarX() != 82 || m.sidebarRight() != 120 || m.transcriptTop() != 4 || m.sidebarWidth != 34 || len(m.outbox) != 0 {
		t.Fatal("custom pane placement changed shared preferences")
	}
	rows := plainRows(m)
	row := m.sidebarRows()[0]
	if row.x != 82 || row.height != 4 || row.titleY != row.y+1 || !strings.Contains(ansi.Cut(rows[row.titleY], row.x+1, m.width), "/1") {
		t.Fatalf("bad sidebar row %+v", row)
	}
	for _, s := range []string{"cat", "gpt-test"} {
		if !strings.Contains(ansi.Cut(rows[row.titleY+1], row.x, m.width), s) {
			t.Fatalf("missing %q on second line: %q", s, rows[row.titleY+1])
		}
	}
	for i, want := range []string{"Trace the auth regression", "cat Codex", "gpt-test Fast"} {
		if !strings.Contains(ansi.Cut(rows[i+1], 0, 81), want) {
			t.Errorf("missing %q in %q", want, rows[i+1])
		}
	}
	r := m.sidebarRows()[1]
	click(&m, r.x+4, r.titleY+1)
	if m.selected != r.chatIndex || m.focus != focusSidebar {
		t.Fatal("metadata click missed row")
	}
	press(&m, "left")
	if m.focus != focusComposer || !strings.Contains(plainRows(m)[m.composerInputY()], "Write here…") {
		t.Fatal("left arrow did not open the chat to the left")
	}
	m.chat().insert("wide 你好 text")
	d := m.composerLayout()
	if d.width != 46 || m.View().Cursor.X != d.cursorX || d.cursorX >= m.conversationRight() {
		t.Fatal("composer layout failed to use the reading width")
	}
	click(&m, d.x+7, d.y)
	if m.chat().Cursor != len("wide 你") {
		t.Fatalf("incorrect draft hit: %d", m.chat().Cursor)
	}
	if bounds := m.selectionBounds(tea.Mouse{X: 12, Y: 4}); bounds.x != 1 || bounds.width != 79 {
		t.Fatalf("selection crosses sidebar: %+v", bounds)
	}
	click(&m, m.sidebarX()+4, m.sidebarSearchY())
	if m.focus != focusSearch || m.View().Cursor.X != m.sidebarX()+4 {
		t.Fatal("search cursor in wrong pane")
	}
	press(&m, "esc")
	click(&m, m.sidebarX()+4, m.paneBottom())
	if !m.form.open || m.showMosh() || len(m.recentChoices()) != 1 || !strings.Contains(strings.Join(plainRows(m), "\n"), "Start something") {
		t.Fatal("right-side New chat controls inaccessible")
	}
	l := m.welcomeLayout()
	if l.x+l.width > m.conversationRight() {
		t.Fatal("form overlaps sidebar")
	}
	press(&m, "tab")
	if m.form.open || m.focus != focusSidebar {
		t.Fatal("Tab did not return to sidebar")
	}
	m.outbox = nil
	press(&m, "]")
	if m.sidebarPaneWidth() != 41 || len(m.outbox) != 0 {
		t.Fatal("custom width escaped into shared preferences")
	}
	mouseDown(&m, m.dividerX(), 7)
	updated, _ := m.Update(tea.MouseMotionMsg{X: 84, Y: 7, Button: tea.MouseLeft})
	m = updated.(model)
	if m.sidebarPaneWidth() != 36 || m.sidebarWidth != 34 {
		t.Fatal("right divider moved the wrong way")
	}
}

func TestCustomMobileScrollAndBack(t *testing.T) {
	m := resized(testModel(), 40, 16)
	m = withUI(t, m, `{"sidebar":{"logo":false,"sections":false,"rowHeight":3,"row":[["title"],["model"]]},"chat":{"header":[]}}`)
	row := m.sidebarRows()[0]
	if row.height != 3 || strings.Contains(strings.Join(plainRows(m), "\n"), "PINNED") {
		t.Fatal("custom sections still present")
	}
	m.scrollSidebar(1, time.Now())
	if got := plainRows(m)[m.sidebarListY()]; !strings.Contains(got, "gpt-test") {
		t.Fatalf("partially visible chat lost metadata %q", got)
	}
	click(&m, 5, m.sidebarListY())
	if m.focus != focusComposer || m.chat().ID != 1 || m.mobileHeaderHeight() != 3 {
		t.Fatal("visible portion of first chat was not tappable")
	}
	if got := strings.Join(plainRows(m)[:3], "\n"); !strings.Contains(got, "All chats") || strings.Contains(got, "gpt-test") {
		t.Fatal("back button or hidden header incorrect")
	}
	click(&m, 3, 1)
	if m.focus != focusSidebar {
		t.Fatal("no way back from mobile chat")
	}
}

func TestUIRulesAndUsage(t *testing.T) {
	m := testModel()
	m.chat().ProjectPath = "/workspace/tui"
	m.chat().Usage = &session.Usage{Context: &session.ContextUsage{Size: 100, Used: 74}, Total: &session.Tokens{Total: 11234}, Cost: &session.Cost{Amount: 0.05, Currency: "USD"}}
	m.chat().Messages = append(m.chat().Messages, session.Message{Role: "result", Text: "Failed: no file"})
	m = withUI(t, m, `{
		"statusBar":{"fields":["context","tokens","cost"],"contextThreshold":75,"hints":false,"elapsed":false},
		"rules":[
			{"when":{"project":"tui","harness":"codex","pinned":true},"titleStyle":{"color":"#40a16e","bold":false},"reasoning":false,"tools":"hidden"},
			{"when":{"unread":true},"titleStyle":{"italic":true}}
		]}`)
	rows := plainRows(m)
	footer := rows[m.statusY()]
	if strings.Contains(footer, "context") || strings.Contains(footer, "Help") || !strings.Contains(footer, "11,234 tokens · $0.05") || !strings.Contains(footer, "1 unread") {
		t.Fatalf("wrong customized status %q", footer)
	}
	if strings.Contains(strings.Join(rows, "\n"), "Writing reply  0s") {
		t.Fatal("elapsed timer still visible")
	}
	m.chat().Usage.Context.Used = 75
	if !strings.Contains(plainRows(m)[m.statusY()], "75% context") {
		t.Fatal("threshold not inclusive")
	}
	if len(m.chat().UsageReports) != 0 || len(m.outbox) != 0 {
		t.Fatal("showing usage triggered a request")
	}
	lines := func() string {
		var out []string
		for _, l := range m.transcriptLines() {
			out = append(out, l.text)
		}
		return strings.Join(out, "\n")
	}
	if got := lines(); strings.Contains(got, "Thinking") || strings.Contains(got, "Read auth.go") || !strings.Contains(got, "Failed: no file") {
		t.Fatalf("hidden tools or reasoning incorrect: %s", got)
	}
	frame := m.renderCanvas()
	margin, _ := m.conversationLayout()
	chatStyle := m.theme.styles[frame.rows[1][m.conversationX()+margin].style].key.custom
	sr := m.sidebarRows()
	if chatStyle == nil || chatStyle.Color.G != 0xa1 || *chatStyle.Bold || m.theme.styles[frame.rows[sr[0].titleY][4].style].key.custom != chatStyle {
		t.Fatal("rule must style the title in both panes")
	}
	if style := m.theme.styles[frame.rows[sr[1].titleY][4].style].key.custom; style == nil || !*style.Italic {
		t.Fatal("unread style not applied to second chat")
	}
	m.focus = focusChat
	press(&m, "e")
	if !strings.Contains(lines(), "time.Now().Unix()") {
		t.Fatal("temporary expansion inaccessible with tools hidden")
	}
	press(&m, "e")
	m.chat().PinNumber = 0
	if got := lines(); !strings.Contains(got, "Thinking") || !strings.Contains(got, "Read auth.go") {
		t.Fatal("stale conditional transcript after unpin")
	}
}

func TestLiveUIInvalidEditAndRecovery(t *testing.T) {
	m := testModel()
	m.focus = focusComposer
	m.chat().insert("draft")
	m.chat().Scroll = session.Latest
	m.theme.setBackground(color.RGBA{R: 91, G: 17, B: 23, A: 255})
	_ = m.View()
	old := m.lines
	m = withUI(t, m, `{"colors":{"accent":"#11FF02"},"transcript":{"spacing":0,"userPadding":0},"reducedMotion":true,"sidebar":{"width":37}}`)
	if m.lines == old || m.theme.colors.Pane.R != 91 || m.theme.colors.Accent.G != 255 || m.glowChat(m.chat()) != nil || m.showMosh() {
		t.Fatal("layout did not refresh styles, cache and motion settings")
	}
	expected := m.ui
	path := filepath.Join(t.TempDir(), "ui.json")
	if err := os.WriteFile(path, []byte(`{"typo":1}`), 0600); err != nil {
		t.Fatal(err)
	}
	updated, _ := m.Update(uiStat(path).load(defaultPalette))
	m = updated.(model)
	if m.ui != expected || !strings.Contains(plainRows(m)[m.statusY()], "typo") || m.sidebarPaneWidth() != 37 {
		t.Fatal("bad edit replaced a working layout")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	updated, _ = m.Update(uiStat(path).load(defaultPalette))
	m = updated.(model)
	if m.uiError != "" || m.theme.colors.Accent != defaultPalette.Accent || m.sidebarPaneWidth() != 34 || m.chat().Draft != "draft" || m.chat().Scroll != session.Latest || len(m.outbox) != 0 {
		t.Fatal("reset must preserve the running conversation, draft and stored width")
	}
}

func TestLightPaletteWithLiveUI(t *testing.T) {
	m := testModel()
	m.theme.setBackground(color.White)
	// A ui.json color is explicit even if it matches a built-in dark value.
	m = withUI(t, m, `{"colors":{"accent":"#58A6FF"},"mobile":{"colors":{"accent":"#123456"}}}`)
	if p := m.theme.colors; p.Accent != defaultPalette.Accent || p.Text != defaultLightPalette.Text {
		t.Fatal("desktop override was lost or replaced the rest of the light palette")
	}
	m = resized(m, 42, 28)
	if p := m.theme.colors; p.Accent.R != 0x12 || p.Accent.G != 0x34 || p.Accent.B != 0x56 || p.Text != defaultLightPalette.Text {
		t.Fatal("mobile override did not apply on the light palette")
	}
	m = withUI(t, m, "{}")
	if m.theme.colors != defaultLightPalette {
		t.Fatal("resetting the layout discarded the terminal background")
	}
	m.theme.setBackground(defaultPalette.Pane)
	if m.theme.colors != defaultPalette {
		t.Fatal("dark defaults did not return")
	}
}
