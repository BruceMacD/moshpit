package tui

import (
	"bytes"
	_ "embed"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"strings"

	"github.com/charmbracelet/x/ansi/kitty"
	"moshpit/internal/session"
)

// Each mask centers a 54-pixel-wide mark on an 80-pixel square.
// OpenAI source: https://github.com/openai/openai-agents-python/blob/main/docs/assets/logo.svg
var (
	//go:embed openai.png
	openAILogo []byte
	//go:embed claude.png
	claudeLogo []byte
	//go:embed pi.png
	piLogo []byte
	//go:embed omp.png
	ompLogo []byte
	//go:embed opencode.png
	opencodeLogo []byte
	//go:embed hermes.png
	hermesLogo []byte
	//go:embed antigravity.png
	antigravityLogo []byte
)

type agentLogo struct{ onDark, onLight int }
type agentLogos map[string]agentLogo

// Reuse these placements for every label, independently of reply images.
func (p *imagePreviews) uploadLogos(colors palette) string {
	var out strings.Builder
	logos := make(agentLogos)
	for agent, icon := range [...]struct {
		mask            []byte
		onDark, onLight color.Color
	}{
		session.Claude:      {claudeLogo, colors.Agents.Claude, colors.Agents.Claude.blend(ink{}, 45)},
		session.Codex:       {openAILogo, color.White, color.Black},
		session.Pi:          {piLogo, colors.Agents.Pi, colors.Agents.Pi.blend(ink{}, 45)},
		session.OMP:         {ompLogo, colors.Agents.OMP, colors.Agents.OMP.blend(ink{}, 45)},
		session.OpenCode:    {opencodeLogo, colors.Agents.OpenCode, colors.Agents.OpenCode.blend(ink{}, 45)},
		session.Hermes:      {hermesLogo, colors.Agents.Hermes, colors.Agents.Hermes.blend(ink{}, 45)},
		session.Antigravity: {antigravityLogo, colors.Agents.Antigravity, colors.Agents.Antigravity.blend(ink{}, 45)},
	} {
		mask, err := png.Decode(bytes.NewReader(icon.mask))
		if err != nil {
			return ""
		}
		upload := func(tint color.Color) (int, error) {
			id := p.allocateID()
			img := image.NewRGBA(mask.Bounds())
			draw.DrawMask(img, img.Bounds(), image.NewUniform(tint), image.Point{}, mask, image.Point{}, draw.Src)
			err := kitty.EncodeGraphics(&out, img, &kitty.Options{
				Action: kitty.TransmitAndPut, ID: id, Format: kitty.PNG, Transmission: kitty.Direct, Quiet: 2, Chunk: true,
				VirtualPlacement: true, Columns: 2, Rows: 1,
			})
			return id, err
		}
		dark, err := upload(icon.onDark)
		if err != nil {
			return ""
		}
		light, err := upload(icon.onLight)
		if err != nil {
			return ""
		}
		logos[session.Agents[agent].Mark] = agentLogo{dark, light}
	}
	p.logos = logos
	return out.String()
}

// Replace a mark and its adjacent space together. The space is to the left
// in the sidebar so the pin and title keep their original columns.
func (c *canvas) agentIcon(y, x int) {
	if c.logos == nil || y < 0 || y >= len(c.rows) || x < 0 || x+1 >= c.width {
		return
	}
	pair := c.rows[y][x : x+2]
	logo, ok := c.logos[strings.TrimSpace(pair[0].text+pair[1].text)]
	if !ok {
		return
	}
	key := c.theme.styles[pair[0].style].key
	bg, ok := c.theme.colors.imageBackground(key)
	if !ok {
		bg = c.theme.colors.Pane
	}
	key.imageID = logo.onDark
	if color.GrayModel.Convert(bg).(color.Gray).Y >= 128 {
		key.imageID = logo.onLight
	}
	style := c.theme.id(key)
	for col := range pair {
		pair[col] = imageCell(0, col, style)
	}
}
