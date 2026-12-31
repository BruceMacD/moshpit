package tui

import (
	"image/color"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
	"moshpit/internal/session"
)

func TestPaletteOverrides(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	original, err := loadPalette()
	if err != nil {
		t.Fatal(err)
	}
	// The full, auto-installed palette should still follow the terminal.
	if saved, err := loadPalette(); err != nil || saved.lightVariant() != defaultLightPalette {
		t.Fatalf("installed defaults changed light colors: %v", err)
	}
	if original.Metadata == original.InputText || original.Activity == original.InputText || original.Metadata == original.Placeholder {
		t.Fatal("session details, activity and draft should be distinguishable")
	}
	path := filepath.Join(home, ".moshpit", "colors.json")
	if err := os.WriteFile(path, []byte(`{"metadata":"#B3DCAC","activity":"#FF9040","syntax":{"string":"#B4D4CE"},"markdown":{"bold":"#FF9040"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	p, err := loadPalette()
	if err != nil {
		t.Fatal(err)
	}
	if p.InputText != original.InputText || p.Syntax.Keyword != original.Syntax.Keyword || p.Syntax.String == original.Syntax.String {
		t.Fatal("partial overrides should preserve other colors, including nested syntax colors")
	}
	if p.Markdown.Bold != p.Activity || p.Markdown.Italic != original.Markdown.Italic || p.Markdown.InlineCode != original.Markdown.InlineCode {
		t.Fatal("a bold override should only affect bold Markdown")
	}
	light := p.lightVariant()
	if light.Metadata != p.Metadata || light.Activity != p.Activity || light.Markdown.Bold != p.Markdown.Bold || light.Syntax.String != p.Syntax.String {
		t.Fatal("light mode dropped a custom color")
	}
	if light.InputText != defaultLightPalette.InputText || light.Markdown.Italic != defaultLightPalette.Markdown.Italic || light.Syntax.Keyword != defaultLightPalette.Syntax.Keyword {
		t.Fatal("custom colors prevented other fields from following the terminal")
	}
	m := testModel()
	m.theme = newTheme(p, defaultSettings)
	m.focus = focusComposer
	m.chat().insert("draft")
	screen := uv.NewScreenBuffer(m.width, m.height)
	uv.NewStyledString(m.View().Content).Draw(screen, screen.Bounds())
	check := func(x, y int, want color.Color) {
		t.Helper()
		got := screen.CellAt(x, y).Style.Fg
		if got == nil || color.RGBAModel.Convert(got) != color.RGBAModel.Convert(want) {
			t.Errorf("foreground at %d,%d: got %v, want %v", x, y, got, want)
		}
	}
	x, y := m.composerInputX(), m.composerScreenY()
	margin, _ := m.conversationLayout()
	check(m.conversationX()+margin+2, 2, color.RGBA{0xB3, 0xDC, 0xAC, 0xFF})
	check(x, y-1, color.RGBA{0xFF, 0x90, 0x40, 0xFF})
	check(x, m.composerInputY(), original.InputText)
}

func TestInvalidPalettePreservesUserFile(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	if _, err := loadPalette(); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(home, ".moshpit", "colors.json")
	for _, bad := range []string{`{"activity":"#ZZ3344"}`, `{"agents":{"codex":"blue"}}`, `{"markdown":{"bold":"red"}}`, `{"metdata":"#FFFFFF"}`, `{} {}`, `null`} {
		if err := os.WriteFile(path, []byte(bad), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := loadPalette(); err == nil || !strings.Contains(err.Error(), path) {
			t.Fatalf("expected an error naming the file for %s, got %v", bad, err)
		}
		if got, err := os.ReadFile(path); err != nil || string(got) != bad {
			t.Fatalf("user palette was changed: %s, %v", got, err)
		}
	}
}

func TestTerminalPaletteSwitch(t *testing.T) {
	m := testModel()
	m.focus = focusComposer
	m.chat().insert("Unsent draft")
	m.chat().Messages = []session.Message{
		{Role: "user", Text: "Prompt"},
		{Role: "agent", Text: "Reply **bold**\n\n```go\nconst result = 42\n```"},
	}
	// Populate the wrapped transcript and style cache before the first reply.
	m.View()
	cache := m.lines
	rgba := func(c color.Color) color.Color {
		if c == nil {
			return nil
		}
		return color.RGBAModel.Convert(c)
	}
	for _, tc := range []struct {
		bg   color.Color
		want palette
		tint color.RGBA
	}{
		{nil, defaultPalette, color.RGBA{22, 26, 32, 255}},
		{color.White, defaultLightPalette, color.RGBA{245, 245, 245, 255}},
		{color.RGBA{239, 241, 245, 255}, defaultLightPalette, color.RGBA{230, 232, 236, 255}},
		{defaultPalette.Pane, defaultPalette, color.RGBA{22, 26, 32, 255}},
	} {
		updated, _ := m.Update(tea.BackgroundColorMsg{Color: tc.bg})
		m = updated.(model)
		screen := uv.NewScreenBuffer(m.width, m.height)
		uv.NewStyledString(m.View().Content).Draw(screen, screen.Bounds())
		if m.lines != cache || m.focus != focusComposer || m.chat().Draft != "Unsent draft" {
			t.Fatal("background response reset the transcript or composer")
		}
		p := tc.want
		for _, sample := range []struct {
			text   string
			fg, bg color.Color
		}{
			{"Prompt", p.InputText, tc.tint},
			{"Reply", p.Text, nil},
			{"bold", p.Markdown.Bold, nil},
			{"const", p.Syntax.Keyword, nil},
			{"Unsent", p.InputText, p.Input},
			{"Trace the auth", p.Title, nil},
			{"/1", p.Muted, p.Selection},
			{"gpt-test", p.Metadata, nil},
		} {
			x, y := position(t, m, sample.text)
			style := screen.CellAt(x, y).Style
			if rgba(style.Fg) != rgba(sample.fg) || rgba(style.Bg) != rgba(sample.bg) {
				t.Errorf("terminal %v, %q: got %v on %v, want %v on %v", tc.bg, sample.text, rgba(style.Fg), rgba(style.Bg), rgba(sample.fg), rgba(sample.bg))
			}
		}
	}
}

func TestColorSchemeNotifications(t *testing.T) {
	c := &client{model: testModel()}
	c.ticking = true
	for _, value := range []ansi.ModeSetting{ansi.ModeNotRecognized, ansi.ModeSet, ansi.ModePermanentlyReset} {
		_, cmd := c.Update(tea.ModeReportMsg{Mode: ansi.ModeLightDark, Value: value})
		if cmd != nil || c.restoreLightDark {
			t.Fatalf("changed terminal subscription in mode %d", value)
		}
	}
	_, cmd := c.Update(tea.ModeReportMsg{Mode: ansi.ModeLightDark, Value: ansi.ModeReset})
	if cmd == nil || cmd() != tea.Raw(ansi.SetModeLightDark)() || !c.restoreLightDark {
		t.Fatal("available color notifications were not enabled for this session")
	}
	for _, event := range []tea.Msg{uv.LightColorSchemeEvent{}, uv.DarkColorSchemeEvent{}} {
		_, cmd := c.Update(event)
		if cmd == nil || cmd() != tea.RequestBackgroundColor() {
			t.Fatalf("no background query for %T", event)
		}
	}
}
