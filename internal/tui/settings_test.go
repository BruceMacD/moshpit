package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSettingsAndExistingPalette(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	dir := filepath.Join(home, ".moshpit")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	const old = `{"heading":"#123456","inlineCode":"#ABCDEF"}`
	colors := filepath.Join(dir, "colors.json")
	if err := os.WriteFile(colors, []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	p, err := loadPalette()
	if err != nil || p.Markdown != defaultPalette.Markdown || p.Heading == defaultPalette.Heading || p.InlineCode == defaultPalette.InlineCode {
		t.Fatalf("loading an older palette: %+v, %v", p, err)
	}
	prefs, err := loadSettings()
	if err != nil || !prefs.ColorfulMarkdown {
		t.Fatalf("first launch: %+v, %v", prefs, err)
	}
	path := filepath.Join(dir, "settings.json")
	if got, err := os.ReadFile(path); err != nil || string(got) != string(defaultSettingsJSON) {
		t.Fatalf("missing default settings: %s, %v", got, err)
	}
	for _, data := range []string{`{"colorfulMarkdown":false}`, `{}`, `{"colorfulMarkdown":"false"}`, `{"typo":false}`, `{} {}`, `null`} {
		if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
		prefs, err := loadSettings()
		switch data {
		case `{"colorfulMarkdown":false}`, `{}`:
			if err != nil || prefs.ColorfulMarkdown != (data == "{}") {
				t.Errorf("settings %s: got %+v, %v", data, prefs, err)
			}
		default:
			if err == nil || !strings.Contains(err.Error(), path) {
				t.Errorf("expected an error naming %s for %s, got %v", path, data, err)
			}
		}
		if got, err := os.ReadFile(path); err != nil || string(got) != data {
			t.Fatalf("settings were overwritten: %s, %v", got, err)
		}
	}
	if got, err := os.ReadFile(colors); err != nil || string(got) != old {
		t.Fatalf("existing palette was overwritten: %s, %v", got, err)
	}
}
