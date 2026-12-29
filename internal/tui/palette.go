package tui

import (
	_ "embed"
	"moshpit/internal/uiconfig"
)

//go:embed colors.json
var defaultPaletteJSON []byte

type ink = uiconfig.Ink
type palette uiconfig.Palette

var defaultPalette = uiconfig.Defaults[palette](defaultPaletteJSON)

func loadPalette() (palette, error) {
	return uiconfig.Load("colors.json", defaultPaletteJSON, defaultPalette)
}
