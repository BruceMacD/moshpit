package tui

import (
	_ "embed"
	"moshpit/internal/uiconfig"
)

//go:embed settings.json
var defaultSettingsJSON []byte

type settings struct {
	ColorfulMarkdown bool
	RexNotifications bool
}

var defaultSettings = uiconfig.Defaults[settings](defaultSettingsJSON)

func loadSettings() (settings, error) {
	return uiconfig.Load("settings.json", defaultSettingsJSON, defaultSettings)
}
