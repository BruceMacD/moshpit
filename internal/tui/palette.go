package tui

import (
	_ "embed"
	"reflect"

	"moshpit/internal/uiconfig"
)

//go:embed colors.json
var defaultPaletteJSON []byte

//go:embed colors-light.json
var lightPaletteJSON []byte

type ink = uiconfig.Ink
type palette uiconfig.Palette

var (
	defaultPalette      = uiconfig.Defaults[palette](defaultPaletteJSON)
	defaultLightPalette = uiconfig.Defaults[palette](lightPaletteJSON)
)

// Moshpit has always installed a complete copy of the dark defaults in
// colors.json. Only edited colors should override their light counterparts.
func (p palette) lightVariant() palette {
	if p == defaultPalette {
		return defaultLightPalette
	}
	var inherit func(current, dark, light reflect.Value)
	inherit = func(current, dark, light reflect.Value) {
		if current.Equal(dark) {
			current.Set(light)
			return
		}
		// Keep an edited color intact, even if one RGB channel matches.
		if current.Type() == reflect.TypeFor[ink]() {
			return
		}
		for i := range current.NumField() {
			inherit(current.Field(i), dark.Field(i), light.Field(i))
		}
	}
	inherit(reflect.ValueOf(&p).Elem(), reflect.ValueOf(defaultPalette), reflect.ValueOf(defaultLightPalette))
	return p
}

func loadPalette() (palette, error) {
	return uiconfig.Load("colors.json", defaultPaletteJSON, defaultPalette)
}
