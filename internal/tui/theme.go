package tui

import (
	"fmt"
	"image/color"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/alecthomas/chroma/v2"
	"moshpit/internal/session"
	"moshpit/internal/uiconfig"
)

type surface uint8

const (
	terminalBG surface = iota
	inputBG
	selectionBG
)

type styleKey struct {
	imageID  int
	role     string
	agent    int
	token    chroma.TokenType
	bg       surface
	glow     uint8
	fade     uint8
	markdown markdownStyle
	custom   *uiconfig.Style
}

// Each client owns its style IDs. Transcript spans and canvas cells share the
// same pre-rendered ANSI sequences for the lifetime of the palette.
type theme struct {
	dark, light      palette
	colors           palette
	colorfulMarkdown bool
	background       color.Color
	userStyle        *uiconfig.Style
	ids              map[styleKey]int
	styles           []ansiStyle
}

type ansiStyle struct {
	key            styleKey
	prefix, suffix string
}

func newTheme(p palette, prefs settings) *theme {
	return &theme{
		dark: p, light: p.lightVariant(), colors: p,
		colorfulMarkdown: prefs.ColorfulMarkdown, ids: make(map[styleKey]int),
	}
}

func (t *theme) id(key styleKey) int {
	if key.role != "agent" && key.role != "mosh" {
		key.agent = 0
	}
	if id, ok := t.ids[key]; ok {
		return id
	}
	id := len(t.styles)
	t.styles = append(t.styles, t.render(key))
	t.ids[key] = id
	return id
}

// Derive a faded style without modifying the cached transcript spans.
func (t *theme) faded(id int, percent uint8) int {
	key := t.styles[id].key
	key.fade = percent
	return t.id(key)
}

func isLight(bg color.Color) bool {
	return color.GrayModel.Convert(bg).(color.Gray).Y >= 128
}

// A terminal can reply after the first frame. Preserve the style IDs already
// stored in wrapped Markdown and syntax-highlighted code.
func (t *theme) setBackground(bg color.Color) {
	if bg == nil {
		return
	}
	t.background = bg
	next := t.dark
	if isLight(bg) {
		next = t.light
	}
	r, g, b, _ := bg.RGBA()
	next.Pane.R, next.Pane.G, next.Pane.B = byte(r>>8), byte(g>>8), byte(b>>8)
	if t.colors == next {
		return
	}
	t.colors = next
	for key, id := range t.ids {
		t.styles[id] = t.render(key)
	}
}

func (t *theme) render(key styleKey) ansiStyle {
	if id := key.imageID; id != 0 {
		prefix := fmt.Sprintf("\x1b[38;2;%d;%d;%dm", id>>16, id>>8&255, id&255)
		if bg, ok := t.colors.imageBackground(key); ok {
			prefix += fmt.Sprintf("\x1b[48;2;%d;%d;%dm", bg.R, bg.G, bg.B)
		}
		return ansiStyle{key, prefix, "\x1b[0m"}
	}
	style := t.colors.style(key)
	custom := key.custom
	if key.role == "user" || key.role == "userMuted" {
		custom = t.userStyle
	}
	if custom != nil {
		style = applyUIStyle(custom, style)
	}
	if key.markdown != 0 {
		style = key.markdown.apply(style, &t.colors, t.colorfulMarkdown)
	}
	if key.token != 0 {
		style = t.colors.syntaxStyle(style, key.token)
	}
	if key.fade != 0 {
		bg, ok := style.GetBackground().(ink)
		if !ok {
			bg = t.colors.Pane
		}
		fg := style.GetForeground().(ink)
		style = style.Foreground(fg.Blend(bg, key.fade))
	}
	rendered := style.Render("X")
	marker := strings.IndexByte(rendered, 'X')
	prefix := rendered[:marker]
	if key.fade == 100 {
		// Conceal also works over translucent backgrounds. The color match
		// above is the fallback for terminals that ignore SGR 8.
		prefix += "\x1b[8m"
	}
	return ansiStyle{key, prefix, rendered[marker+1:]}
}

// Kitty uses the foreground for the image ID. Resolve reverse-video
// highlights into explicit backgrounds so they don't invert the ID.
func (p *palette) imageBackground(k styleKey) (ink, bool) {
	style := p.style(k)
	if style.GetReverse() {
		return style.GetForeground().(ink), true
	}
	bg, ok := style.GetBackground().(ink)
	return bg, ok
}

func (p *palette) style(k styleKey) lipgloss.Style {
	base := lipgloss.NewStyle()
	if k.bg != terminalBG || k.glow != 0 {
		bg := [...]ink{terminalBG: p.Pane, inputBG: p.Input, selectionBG: p.Selection}[k.bg]
		if k.glow != 0 {
			bg = bg.Blend(p.Accent, k.glow)
		}
		base = base.Background(bg)
	}
	switch k.role {
	case "uiAction":
		// Use the terminal's own contrast even for a nearly invisible palette.
		return base.Reverse(true).Bold(true)
	case "border":
		return base.Foreground(p.Border)
	case "muted":
		return base.Foreground(p.Muted)
	case "accent", "success":
		return base.Foreground(p.Accent)
	case "title":
		return base.Foreground(p.Title).Bold(true)
	case "selected", "focus":
		return base.Foreground(p.Title).Reverse(true)
	case "disabled":
		return base.Foreground(p.Subtle)
	case "disabledSelected":
		return base.Foreground(p.Subtle).Background(p.Selection).Bold(true)
	case "textSelection":
		return base.Foreground(p.Accent).Background(p.Input).Reverse(true)
	case "subtle":
		return base.Foreground(p.Subtle)
	case "notice":
		return base.Foreground(p.Notice)
	case "metadata":
		return base.Foreground(p.Metadata)
	case "activity":
		return base.Foreground(p.Activity)
	case "user", "userMuted":
		var tint ink
		if !isLight(p.Pane) {
			tint.R, tint.G, tint.B = 255, 255, 255
		}
		fg := p.InputText
		if k.role == "userMuted" {
			fg = p.Placeholder
		}
		return base.Foreground(fg).Background(p.Pane.Blend(tint, 4))
	case "input":
		return base.Foreground(p.InputText).Background(p.Input)
	case "inputMuted":
		return base.Foreground(p.Placeholder).Background(p.Input)
	case "agent":
		colors := [session.AgentCount]ink{
			session.Claude:      p.Agents.Claude,
			session.Codex:       p.Agents.Codex,
			session.Pi:          p.Agents.Pi,
			session.OMP:         p.Agents.OMP,
			session.OpenCode:    p.Agents.OpenCode,
			session.Hermes:      p.Agents.Hermes,
			session.Antigravity: p.Agents.Antigravity,
		}
		return base.Foreground(colors[k.agent])
	case "mosh":
		colors := [moshColors]ink{crowd: p.Subtle, pit: p.Metadata, lime: p.Activity, ember: p.Accent}
		return base.Foreground(colors[k.agent])
	default:
		return base.Foreground(p.Text)
	}
}
