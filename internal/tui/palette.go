package tui

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"

	"github.com/charmbracelet/x/ansi"
)

//go:embed colors.json
var defaultPaletteJSON []byte

type ink struct{ ansi.RGBColor }

func (c *ink) UnmarshalText(text []byte) error {
	if len(text) == 7 && text[0] == '#' {
		if rgb, err := strconv.ParseUint(string(text[1:]), 16, 24); err == nil {
			c.RGBColor = ansi.RGBColor{R: byte(rgb >> 16), G: byte(rgb >> 8), B: byte(rgb)}
			return nil
		}
	}
	return fmt.Errorf("invalid color %q: expected #RRGGBB", text)
}

type palette struct {
	Window, Sidebar                            ink // Older palettes specified fills for the divider and chat list.
	Border, Pane, Input, Selection             ink
	Text, Title, Muted, Subtle                 ink
	InputText, Placeholder, Metadata, Activity ink
	Accent, Notice, Heading, Link, InlineCode  ink
	Agents                                     struct{ Claude, Codex, Pi ink }
	Syntax                                     struct {
		Keyword, Function, String, Number, Type ink
		Comment, Added, Deleted                 ink
	}
}

var defaultPalette = func() palette {
	var p palette
	if err := decodePalette(defaultPaletteJSON, &p); err != nil {
		panic(err)
	}
	return p
}()

func decodePalette(data []byte, p *palette) error {
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if err := d.Decode(&p); err != nil {
		return err
	}
	if p == nil || len(bytes.TrimSpace(data[d.InputOffset():])) != 0 {
		return errors.New("expected a single JSON object")
	}
	return nil
}

// Publish a complete file without overwriting edits or exposing a partial
// palette when two terminals start at once.
func installPalette(path string) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".colors-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, writeErr := f.Write(defaultPaletteJSON)
	if err := errors.Join(writeErr, f.Close()); err != nil {
		return err
	}
	return os.Link(f.Name(), path)
}

func loadPalette() (palette, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return palette{}, err
	}
	path := filepath.Join(home, ".moshpit", "colors.json")
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		if err := installPalette(path); !errors.Is(err, os.ErrExist) {
			return defaultPalette, err
		}
		data, err = os.ReadFile(path)
	}
	if err != nil {
		return palette{}, err
	}
	// Decode over the defaults so a user can override just one color.
	p := defaultPalette
	if err := decodePalette(data, &p); err != nil {
		return palette{}, fmt.Errorf("%s: %w", path, err)
	}
	return p, nil
}
