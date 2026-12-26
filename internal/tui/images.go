package tui

import (
	"bytes"
	"fmt"
	"image"
	"math"
	"math/rand/v2"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/ansi/kitty"
	"golang.org/x/image/draw"
)

const graphicsQueryID = 54998

func inTmuxOrScreen() bool {
	term := os.Getenv("TERM")
	return os.Getenv("TMUX") != "" || strings.HasPrefix(term, "screen") || strings.HasPrefix(term, "tmux")
}

// A successful Kitty query alone doesn't establish Unicode placeholder support.
func supportsImagePlaceholders() bool {
	if inTmuxOrScreen() {
		return false
	}
	switch os.Getenv("TERM_PROGRAM") {
	case "rex", "kitty", "ghostty":
		return true
	}
	term := os.Getenv("TERM")
	return term == "xterm-kitty" || term == "xterm-ghostty"
}

func queryGraphics() tea.Cmd {
	return tea.Raw(ansi.KittyGraphics([]byte("AAAA"), "a=q", "U=1", "f=24", "s=1", "v=1", fmt.Sprintf("i=%d", graphicsQueryID)))
}

// Never fetch URLs in a reply. Resolve local references in the agent's checkout,
// which may be a different worktree from the one running the terminal client.
func replyImagePath(dir, destination string) string {
	u, err := url.Parse(destination)
	if err != nil || u.User != nil || u.Opaque != "" || strings.HasPrefix(destination, "//") {
		return ""
	}
	switch u.Scheme {
	case "file":
		if u.Host != "" && u.Host != "localhost" || !filepath.IsAbs(u.Path) {
			return ""
		}
	case "":
		if u.Host != "" {
			return ""
		}
	default:
		return ""
	}
	path := u.Path
	if !imageExtension(path) || strings.HasPrefix(path, "//") || cleanContent(path) != path || strings.ContainsAny(path, "\n\t") {
		return ""
	}
	if !filepath.IsAbs(path) {
		if !filepath.IsAbs(dir) {
			return ""
		}
		path = filepath.Join(dir, path)
	}
	return filepath.Clean(path)
}

// Virtual placements live on the alternate screen. Keep only dimensions for
// older images so scrolling back to them doesn't change the transcript height.
type imagePreviews struct {
	cell          image.Point
	logos         agentLogos
	spinnerID     int
	chatID, runID int
	sizes         map[string]image.Point
	placed        map[imageBlock]int
	loading       bool
	nextID        int
}

func newImagePreviews() *imagePreviews {
	return &imagePreviews{
		cell: image.Pt(8, 16), sizes: make(map[string]image.Point),
		placed: make(map[imageBlock]int), nextID: rand.IntN(1 << 24),
	}
}

func (p *imagePreviews) allocateID() int {
	p.nextID = p.nextID%0xffffff + 1
	return p.nextID
}

type imageBlock struct {
	path  string
	cells image.Point // Zero until the first decode.
}

func (m model) imageRows() int {
	return min(24, max(1, (m.paneBottom()-transcriptTop-4)*2/3))
}

func imageCells(size, cell image.Point, width, rows int) image.Point {
	width = min(96, width)
	scale := min(1.0, float64(width*cell.X)/float64(size.X), float64(rows*cell.Y)/float64(size.Y))
	return image.Pt(
		min(width, max(1, int(math.Ceil(float64(size.X)*scale/float64(cell.X))))),
		min(rows, max(1, int(math.Ceil(float64(size.Y)*scale/float64(cell.Y))))),
	)
}

type imageLoaded struct {
	chatID, runID int
	path          string
	size          image.Point
	id            int
	data          string
}

// Decode at most one image at a time, outside Update and View. A reply may
// contain many images, or compressed files with enormous pixel dimensions.
func (msg imageLoaded) load() tea.Msg {
	info, img, err := readImage(msg.path)
	if err != nil || info.Width > 16384 || info.Height > 16384 || info.Width > (16<<20)/info.Height {
		return msg
	}
	src, _, err := image.Decode(bytes.NewReader(img.Data))
	if err != nil {
		return msg
	}
	size := src.Bounds().Size()
	if side := max(size.X, size.Y); side > 1024 {
		dst := image.NewRGBA(image.Rect(0, 0, max(1, size.X*1024/side), max(1, size.Y*1024/side)))
		draw.BiLinear.Scale(dst, dst.Bounds(), src, src.Bounds(), draw.Src, nil)
		src = dst
	}
	var out strings.Builder
	err = kitty.EncodeGraphics(&out, src, &kitty.Options{
		Action: kitty.Transmit, ID: msg.id, Format: kitty.PNG, Transmission: kitty.Direct, Quiet: 2, Chunk: true,
	})
	if err == nil {
		msg.size, msg.data = size, out.String()
	}
	return msg
}

func (m *model) finishImage(msg imageLoaded) tea.Cmd {
	p := m.images
	p.loading = false
	if len(m.chats) == 0 || m.chat().ID != msg.chatID || m.chat().RunID != msg.runID {
		return nil
	}
	if size, ok := p.sizes[msg.path]; !ok || size != msg.size {
		p.sizes[msg.path] = msg.size
		m.lines.key = lineCacheKey{}
	}
	if msg.data == "" || !m.showConversation() || m.review != nil || !m.trueColor {
		return nil
	}
	// Use the current layout even if a resize arrived during decoding.
	for _, l := range m.visibleLines() {
		if b := l.image; b != nil && b.path == msg.path && p.placed[*b] == 0 {
			p.placed[*b] = msg.id
			opts := kitty.Options{Action: kitty.Put, ID: msg.id, Quiet: 2, VirtualPlacement: true, Columns: b.cells.X, Rows: b.cells.Y}
			return tea.Raw(msg.data + ansi.KittyGraphics(nil, opts.Options()...))
		}
	}
	return nil
}

func (m model) visibleLines() []transcriptLine {
	lines := m.transcriptLines()
	start := min(len(lines), m.scrollOffset())
	return lines[start:min(len(lines), start+max(0, m.paneBottom()-transcriptTop+1))]
}

func (m *model) loadVisibleImage() tea.Cmd {
	p := m.images
	if !m.trueColor || p.loading || !m.showConversation() || m.review != nil || len(m.chats) == 0 || m.selection.active() {
		return nil
	}
	chat := m.chat()
	if p.chatID != chat.ID {
		clear(p.sizes)
		m.lines.key = lineCacheKey{}
	} else if p.runID != chat.RunID {
		// Existing placements need their dimensions to survive a new turn.
		// Retry only files that were missing or unreadable last time.
		for path, size := range p.sizes {
			if size.X == 0 {
				delete(p.sizes, path)
				m.lines.key = lineCacheKey{}
			}
		}
	}
	p.chatID, p.runID = chat.ID, chat.RunID
	var next string
	lines := m.visibleLines()
	for _, l := range lines {
		if b := l.image; b != nil && p.placed[*b] == 0 {
			next = b.path
		}
	}
	var remove strings.Builder
	for block, id := range p.placed {
		if !slices.ContainsFunc(lines, func(l transcriptLine) bool { return l.image != nil && *l.image == block }) {
			remove.WriteString(ansi.KittyGraphics(nil, "a=d", "d=I", "q=2", fmt.Sprintf("i=%d", id)))
			delete(p.placed, block)
		}
	}
	var cmd tea.Cmd
	if remove.Len() > 0 {
		cmd = tea.Raw(remove.String())
	}
	if next == "" {
		return cmd
	}
	p.loading = true
	req := imageLoaded{chatID: chat.ID, runID: chat.RunID, path: next, id: p.allocateID()}
	return tea.Batch(cmd, req.load)
}

// Each cell encodes the image ID in its foreground color and its original
// row and column in combining marks. Bubble Tea can diff, clip and overwrite
// these cells just like text, even when a dialog covers part of the picture.
func (c *canvas) imageRow(y, x, row, width, id int, path string) {
	if id == 0 || x < 0 || y < 0 || y >= len(c.rows) {
		return
	}
	if c.imagePaths == nil {
		c.imagePaths = make(map[int]string)
	}
	c.imagePaths[id] = path
	style := c.theme.id(styleKey{imageID: id})
	for col := 0; col < width && x+col < c.width; col++ {
		c.rows[y][x+col] = imageCell(row, col, style)
	}
}

func imageCell(row, col, style int) cell {
	cluster := string([]rune{kitty.Placeholder, kitty.Diacritic(row), kitty.Diacritic(col)})
	return cell{text: cluster, style: style}
}
