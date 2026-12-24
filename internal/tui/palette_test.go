package tui

import (
	"image/color"
	"os"
	"path/filepath"
	"strings"
	"testing"

	uv "github.com/charmbracelet/ultraviolet"
)

func TestPaletteOverrides(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	original, err := loadPalette()
	if err != nil {
		t.Fatal(err)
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
