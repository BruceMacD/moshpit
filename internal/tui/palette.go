package tui

import (
	_ "embed"
	"fmt"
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
	Markdown                                   struct {
		Bold, Italic, InlineCode                     ink
		Heading1, Heading2, Heading3To6, TableHeader ink
	}
	Agents struct{ Claude, Codex, Pi, OMP, OpenCode, Hermes, Antigravity ink }
	Syntax struct {
		Keyword, Function, String, Number, Type ink
		Comment, Added, Deleted                 ink
	}
}

var defaultPalette = configDefaults[palette](defaultPaletteJSON)

func loadPalette() (palette, error) {
	return loadConfig("colors.json", defaultPaletteJSON, defaultPalette)
}
