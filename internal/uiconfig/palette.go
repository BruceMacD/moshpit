package uiconfig

import (
	"fmt"
	"strconv"

	"github.com/charmbracelet/x/ansi"
)

type Ink struct{ ansi.RGBColor }

func (c *Ink) UnmarshalText(text []byte) error {
	if len(text) == 7 && text[0] == '#' {
		if rgb, err := strconv.ParseUint(string(text[1:]), 16, 24); err == nil {
			c.RGBColor = ansi.RGBColor{R: byte(rgb >> 16), G: byte(rgb >> 8), B: byte(rgb)}
			return nil
		}
	}
	return fmt.Errorf("invalid color %q: expected #RRGGBB", text)
}

type Palette struct {
	Window, Sidebar                            Ink // Older palettes specified fills for the divider and chat list.
	Border, Pane, Input, Selection             Ink
	Text, Title, Muted, Subtle                 Ink
	InputText, Placeholder, Metadata, Activity Ink
	Accent, Notice, Heading, Link, InlineCode  Ink
	Markdown                                   struct {
		Bold, Italic, InlineCode                     Ink
		Heading1, Heading2, Heading3To6, TableHeader Ink
	}
	Agents struct{ Claude, Codex, Pi, OMP, OpenCode, Hermes, Antigravity Ink }
	Syntax struct {
		Keyword, Function, String, Number, Type Ink
		Comment, Added, Deleted                 Ink
	}
}

func (base Ink) Blend(target Ink, percent uint8) Ink {
	mix := func(a, b byte) byte { return byte(int(a) + (int(b)-int(a))*int(percent)/100) }
	base.R, base.G, base.B = mix(base.R, target.R), mix(base.G, target.G), mix(base.B, target.B)
	return base
}
