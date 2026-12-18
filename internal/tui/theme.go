package tui

import (
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/alecthomas/chroma/v2"
	"pit/internal/session"
)

type surface uint8

const (
	paneBG surface = iota
	windowBG
	sidebarBG
	inputBG
	selectionBG
)

type styleKey struct {
	role     string
	agent    int
	token    chroma.TokenType
	bg       surface
	glow     uint8
	markdown markdownStyle
}

// Each client owns its style IDs. Transcript spans and canvas cells share the
// same pre-rendered ANSI sequences for the lifetime of the palette.
type theme struct {
	colors palette
	ids    map[styleKey]int
	styles []ansiStyle
}

type ansiStyle struct{ prefix, suffix string }

func newTheme(p palette) *theme {
	return &theme{colors: p, ids: make(map[styleKey]int)}
}

func (t *theme) id(key styleKey) int {
	if key.role != "agent" && key.role != "mosh" {
		key.agent = 0
	}
	if id, ok := t.ids[key]; ok {
		return id
	}
	style := t.colors.style(key)
	if key.markdown != 0 {
		style = key.markdown.apply(style, &t.colors)
	}
	if key.token != 0 {
		style = t.colors.syntaxStyle(style, key.token)
	}
	rendered := style.Render("X")
	marker := strings.IndexByte(rendered, 'X')
	id := len(t.styles)
	t.styles = append(t.styles, ansiStyle{rendered[:marker], rendered[marker+1:]})
	t.ids[key] = id
	return id
}

func (p *palette) background(bg surface) ink {
	return [...]ink{paneBG: p.Pane, windowBG: p.Window, sidebarBG: p.Sidebar, inputBG: p.Input, selectionBG: p.Selection}[bg]
}

func (p *palette) style(k styleKey) lipgloss.Style {
	bg := p.background(k.bg)
	if k.glow > 0 {
		blend := func(base, accent byte) byte {
			return byte(int(base) + (int(accent)-int(base))*int(k.glow)/100)
		}
		bg.R = blend(bg.R, p.Accent.R)
		bg.G = blend(bg.G, p.Accent.G)
		bg.B = blend(bg.B, p.Accent.B)
	}
	base := lipgloss.NewStyle().Background(bg)
	switch k.role {
	case "muted":
		return base.Foreground(p.Muted)
	case "accent", "success":
		return base.Foreground(p.Accent)
	case "title":
		return base.Foreground(p.Title).Bold(true)
	case "selected", "focus":
		return base.Foreground(p.Title).Reverse(true)
	case "subtle":
		return base.Foreground(p.Subtle)
	case "notice":
		return base.Foreground(p.Notice)
	case "metadata":
		return base.Foreground(p.Metadata)
	case "activity":
		return base.Foreground(p.Activity)
	case "input":
		return base.Foreground(p.InputText).Background(p.Input)
	case "inputMuted":
		return base.Foreground(p.Placeholder).Background(p.Input)
	case "agent":
		colors := [session.AgentCount]ink{session.Claude: p.Agents.Claude, session.Codex: p.Agents.Codex, session.Pi: p.Agents.Pi}
		return base.Foreground(colors[k.agent])
	case "mosh":
		colors := [moshColors]ink{crowd: p.Subtle, pit: p.Metadata, lime: p.Activity, ember: p.Accent}
		return base.Foreground(colors[k.agent])
	default:
		return base.Foreground(p.Text)
	}
}
