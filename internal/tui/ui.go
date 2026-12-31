package tui

import (
	"path/filepath"
	"strings"

	"charm.land/lipgloss/v2"
	"moshpit/internal/session"
	"moshpit/internal/uiconfig"
)

var builtInUI = uiconfig.BuiltIn(uiconfig.Palette(defaultPalette))

// Resolve explicit ui.json overrides against both bases at load time. Even
// a value equal to the dark default is an intentional choice in ui.json.
type uiConfig struct {
	*uiconfig.Config
	desktopLight, mobileLight palette
}

func parseUI(data []byte, colors palette) (*uiConfig, error) {
	dark, err := uiconfig.Parse(data, uiconfig.Palette(colors))
	if err != nil {
		return nil, err
	}
	light, err := uiconfig.Parse(data, uiconfig.Palette(colors.lightVariant()))
	if err != nil {
		return nil, err
	}
	return &uiConfig{dark, palette(light.Desktop.Colors), palette(light.Mobile.Colors)}, nil
}

func (m model) layout() *uiconfig.Layout {
	config := &builtInUI
	if m.ui != nil {
		config = m.ui.Config
	}
	if m.narrow() {
		return &config.Mobile
	}
	return &config.Desktop
}

func applyUIStyle(s *uiconfig.Style, base lipgloss.Style) lipgloss.Style {
	if s.Color != nil {
		base = base.Foreground(*s.Color)
	}
	if s.Background != nil {
		base = base.Background(*s.Background)
	}
	if s.Bold != nil {
		base = base.Bold(*s.Bold)
	}
	if s.Italic != nil {
		base = base.Italic(*s.Italic)
	}
	if s.Dim != nil {
		base = base.Faint(*s.Dim)
	}
	if s.Underline != nil {
		base = base.Underline(*s.Underline)
	}
	return base
}

func (c *chat) projectName() string {
	path := c.ProjectPath
	if path == "" {
		path = c.Project
	}
	if path == "" {
		return ""
	}
	return cleanContent(filepath.Base(path))
}

type chatAppearance struct {
	titleStyle *uiconfig.Style
	reasoning  bool
	tools      string
}

func (c *chat) matchesRule(rule *uiconfig.Rule) bool {
	w := rule.When
	if w.Harness != "" && !strings.EqualFold(w.Harness, session.Agents[c.Agent].Name) ||
		w.Project != "" && w.Project != c.projectName() ||
		w.Pinned != nil && *w.Pinned != c.pinned() ||
		w.Unread != nil && *w.Unread != c.Unread ||
		w.Child != nil && *w.Child != (c.ParentID != 0) {
		return false
	}
	switch w.Status {
	case "question":
		return c.Question != nil
	case "approval":
		return c.Approval != nil
	default:
		return w.Status == "" || w.Status == c.Status
	}
}

func (m model) appearance(c *chat, sidebar bool) chatAppearance {
	l := m.layout()
	a := chatAppearance{l.Chat.TitleStyle, l.Transcript.Reasoning, l.Transcript.Tools}
	if sidebar {
		a.titleStyle = l.Sidebar.TitleStyle
	}
	for i := range l.Rules {
		rule := &l.Rules[i]
		if !c.matchesRule(rule) {
			continue
		}
		if rule.TitleStyle != nil {
			a.titleStyle = rule.TitleStyle
		}
		if rule.Reasoning != nil {
			a.reasoning = *rule.Reasoning
		}
		if rule.Tools != "" {
			a.tools = rule.Tools
		}
	}
	return a
}
