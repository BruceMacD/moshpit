package tui

import (
	"image"
	"image/color"
	"math"
	"strings"

	"github.com/charmbracelet/x/ansi/kitty"
)

// In text terminals a two-dot gap travels clockwise around the braille cell.
var spinnerFrames = [...]string{"⣶", "⣧", "⣏", "⡟", "⠿", "⢻", "⣹", "⣼"}

const filledFrame = len(spinnerFrames)

// Upload one strip of frames. Each tick selects a row using the same virtual
// placement, even when several chats are running.
func (p *imagePreviews) uploadSpinner(colors palette) string {
	const size = 48
	img := image.NewNRGBA(image.Rect(0, 0, size, size*(filledFrame+1)))
	dot := func(cx, cy, radius, opacity float64, tint ink) {
		for y := int(cy - radius); y < int(cy+radius)+1; y++ {
			for x := int(cx - radius); x < int(cx+radius)+1; x++ {
				d := math.Hypot(float64(x)+0.5-cx, float64(y)+0.5-cy)
				if coverage := min(1, radius+0.5-d); coverage > 0 {
					img.SetNRGBA(x, y, color.NRGBA{R: tint.R, G: tint.G, B: tint.B, A: uint8(255 * opacity * coverage)})
				}
			}
		}
	}
	for frame := range spinnerFrames {
		for i := range spinnerFrames {
			angle := float64(frame-i) * 2 * math.Pi / float64(len(spinnerFrames))
			x := size/2 + 12*math.Sin(angle)
			y := float64(frame*size+size/2) - 12*math.Cos(angle)
			trail := float64(i) / float64(len(spinnerFrames)-1)
			dot(x, y, 3.7-1.4*trail, 1-0.72*trail, colors.Activity)
		}
	}
	dot(size/2, float64(filledFrame*size+size/2), 15, 1, colors.Accent)
	var out strings.Builder
	id := p.allocateID()
	err := kitty.EncodeGraphics(&out, img, &kitty.Options{
		Action: kitty.TransmitAndPut, ID: id, Format: kitty.PNG, Transmission: kitty.Direct, Quiet: 2, Chunk: true,
		VirtualPlacement: true, Columns: 2, Rows: filledFrame + 1,
	})
	if err != nil {
		return ""
	}
	p.spinnerID = id
	return out.String()
}

func (c *canvas) progress(y, x, frame int) {
	if c.spinnerID != 0 && y >= 0 && y < len(c.rows) && x >= 0 && x+1 < c.width {
		style := c.theme.id(styleKey{imageID: c.spinnerID, bg: c.bg, glow: c.glow})
		for col := range 2 {
			c.rows[y][x+col] = imageCell(frame, col, style)
		}
	} else if frame == filledFrame {
		c.put(y, x, "●", "accent", 1, 0)
	} else if c.spinner == "static" {
		c.put(y, x, "◌", "activity", 1, 0)
	} else if c.spinner == "line" {
		c.put(y, x, []string{"|", "/", "–", "\\"}[frame%4], "activity", 1, 0)
	} else {
		c.put(y, x, spinnerFrames[frame], "activity", 1, 0)
	}
}
