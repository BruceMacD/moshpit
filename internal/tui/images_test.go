package tui

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"maps"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/ansi/kitty"
	"moshpit/internal/session"
)

func imageModel(t *testing.T, text string) (model, string) {
	t.Helper()
	path, _ := pngFixture(t)
	m := testModel()
	m.focus = focusComposer
	m.trueColor, m.images, m.ticking = true, newImagePreviews(), true
	m.chat().ProjectPath, m.chat().Worktree = "/other", filepath.Dir(path)
	m.chat().Messages = []session.Message{{Role: "agent", Text: text}}
	return m, path
}

// Run the commands produced by a UI event as Bubble Tea would, recording
// terminal writes separately from the styled screen content.
func runImageCommands(t *testing.T, m *model, cmd tea.Cmd) string {
	t.Helper()
	var writes strings.Builder
	queue := []tea.Cmd{cmd}
	for i := 0; i < len(queue); i++ {
		if i > 32 {
			t.Fatal("preview commands did not settle")
		}
		if queue[i] == nil {
			continue
		}
		msg := queue[i]()
		switch v := msg.(type) {
		case tea.BatchMsg:
			queue = append(queue, v...)
			continue
		case tea.RawMsg:
			writes.WriteString(v.Msg.(string))
		case imageLoaded:
		default:
			t.Fatalf("unexpected command %T", msg)
		}
		next, cmd := m.Update(msg)
		*m = next.(model)
		queue = append(queue, cmd)
	}
	return writes.String()
}

func TestImageCapabilities(t *testing.T) {
	t.Setenv("TERM_PROGRAM", "rex")
	t.Setenv("TERM", "xterm-256color")
	t.Setenv("TMUX", "")
	m := testModel()
	next, _ := m.Update(tea.ColorProfileMsg{Profile: colorprofile.TrueColor})
	next, query := next.Update(tea.KeyboardEnhancementsMsg{})
	if query == nil || !strings.Contains(query().(tea.RawMsg).Msg.(string), "a=q") {
		t.Fatal("missing graphics query")
	}
	next, _ = next.Update(uv.KittyGraphicsEvent{Options: kitty.Options{ID: graphicsQueryID}, Payload: []byte("ERROR")})
	if next.(model).images != nil {
		t.Fatal("unsupported terminal enabled graphics")
	}
	next, _ = next.Update(uv.KittyGraphicsEvent{Options: kitty.Options{ID: graphicsQueryID}, Payload: []byte("OK")})
	next, _ = next.Update(uv.CellSizeEvent{Width: 10, Height: 19})
	if next.(model).images.cell != image.Pt(10, 19) {
		t.Fatal("ignored cell dimensions")
	}
	t.Setenv("TMUX", "multiplexer")
	if supportsImagePlaceholders() {
		t.Fatal("terminal identity leaked through tmux")
	}
}

func TestHarnessLogos(t *testing.T) {
	m := testModel()
	m.resizeSidebar(38) // Fit the full title, spinner and /1 for the selection check.
	m.trueColor, m.ticking = true, true
	m.openSelectedChat()
	if !strings.Contains(m.View().Content, "✺") {
		t.Fatal("the text fallback must remain until graphics support is confirmed")
	}
	ok := uv.KittyGraphicsEvent{Options: kitty.Options{ID: graphicsQueryID}, Payload: []byte("OK")}
	next, cmd := m.Update(ok)
	m = next.(model)
	raw := runImageCommands(t, &m, cmd)
	logos := m.images.logos
	placements := 2 * session.AgentCount
	for i, installed := range m.installed {
		if !installed {
			placements++
		}
		hasDisabledIcon := logos[session.Agents[i].Mark].disabled != 0
		if installed == hasDisabledIcon {
			t.Fatalf("wrong disabled icon for %s", session.Agents[i].Name)
		}
	}
	if len(logos) != session.AgentCount || strings.Count(raw, "c=2,r=1") != placements {
		t.Fatalf("expected %d reusable two-cell placements: %+v", placements, logos)
	}
	if m.images.spinnerID == 0 || strings.Count(raw, "U=1") != placements+1 ||
		!strings.Contains(raw, fmt.Sprintf("c=2,r=%d", filledFrame+1)) {
		t.Fatal("expected one reusable placement for all spinner frames")
	}
	if _, cmd := m.Update(ok); cmd != nil {
		t.Fatal("repeated capability response reuploaded the logo")
	}
	check := func(x, y, id int) {
		t.Helper()
		screen := uv.NewScreenBuffer(m.width, m.height)
		uv.NewStyledString(m.View().Content).Draw(screen, screen.Bounds())
		for col := range 2 {
			cell := screen.CellAt(x+col, y)
			if cell.Content != imageCell(0, col, 0).text || cell.Width != 1 || cell.Style.Attrs&uv.AttrReverse != 0 {
				t.Fatalf("invalid logo at (%d,%d): %+v", x+col, y, cell)
			}
			r, g, b, _ := cell.Style.Fg.RGBA()
			if int(r>>8)<<16|int(g>>8)<<8|int(b>>8) != id {
				t.Fatalf("wrong logo for the background at (%d,%d)", x+col, y)
			}
		}
	}
	for _, row := range m.sidebarRows() {
		chat := m.chats[row.chatIndex]
		logo := logos[session.Agents[chat.Agent].Mark]
		check(1, row.y, logo.onDark)
		if got := m.renderCanvas().rows[row.y][4].text; !strings.HasPrefix(chat.Title, got) {
			t.Fatalf("logo shifted the title of %q", chat.Title)
		}
	}
	logo := logos[session.Agents[session.Codex].Mark]
	y := m.sidebarRows()[0].y
	margin, _ := m.conversationLayout()
	x := m.conversationX() + margin
	check(x, 2, logo.onDark)
	drag(&m, 1, y, 3+len(m.chat().Title), y)
	if got := strings.TrimSpace(m.selection.text()); got != m.chat().Title {
		t.Fatalf("logo interfered with copying a pinned chat: %q", got)
	}
	press(&m, "esc")
	spinner := m.images.spinnerID
	next, cmd = m.Update(tea.BackgroundColorMsg{Color: color.White})
	m = next.(model)
	raw = runImageCommands(t, &m, cmd)
	if m.images.spinnerID == spinner || !strings.Contains(raw, "a=d") {
		t.Fatal("changing the terminal palette did not replace the colored artwork")
	}
	logo = m.images.logos[session.Agents[session.Codex].Mark]
	check(x, 2, logo.onLight)
	check(1, y, logo.onLight) // The selected row also switches to a light fill.
	m.selected = 1
	check(1, y, logo.onLight)
	if len(m.images.placed) != 0 || len(m.renderCanvas().imagePaths) != 0 {
		t.Fatal("a logo was treated as an attachment")
	}
}

func TestHarnessLogoPadding(t *testing.T) {
	m := testModel()
	m.trueColor, m.images = true, newImagePreviews()
	m.images.uploadLogos(m.theme, m.installed)
	m.openForm()
	l := m.welcomeLayout()
	check := func(field, y int) {
		t.Helper()
		screen := m.renderCanvas()
		items := m.choiceStrip(l, field)
		if field == comboField && len(items) != len(m.form.recent) {
			t.Fatalf("expected all recent harnesses to fit, got %+v", items)
		}
		for _, item := range items {
			if item.role == "accent" {
				continue // Scroll arrow.
			}
			width := item.width
			if field == comboField {
				width-- // Exclude the gap between recent choices.
			}
			row := screen.rows[y][item.x : item.x+width]
			if row[0].text != " " || row[width-1].text != " " || row[3].text != " " ||
				row[1].text != imageCell(0, 0, 0).text || row[2].text != imageCell(0, 1, 0).text {
				t.Fatalf("expected padded logo and name for choice %d: %q", item.index, plainRows(m)[y])
			}
			if field == agentField {
				agent := m.harnesses()[item.index]
				id := screen.theme.styles[row[1].style].key.imageID
				logo := screen.logos[session.Agents[agent].Mark]
				if id == 0 || (id == logo.disabled) == m.installed[agent] {
					t.Fatalf("wrong icon for %s", session.Agents[agent].Name)
				}
			}
			if (item.role == "selected" || item.role == "disabledSelected") && (row[0].style != row[4].style || row[width-1].style != row[4].style) {
				t.Fatal("the highlight must include both padding cells")
			}
		}
	}
	check(comboField, l.combo)
	press(&m, "+")
	for range m.harnesses() {
		check(agentField, l.harness)
		press(&m, "right")
	}
}

func TestCodexLogoInHarnessChoices(t *testing.T) {
	m := testModel()
	m.trueColor, m.images = true, newImagePreviews()
	m.chats = nil
	m.installed = [session.AgentCount]bool{session.Codex: true}
	m.images.uploadLogos(m.theme, m.installed)
	m.openForm()
	check := func(y int) {
		t.Helper()
		row := plainRows(m)[y]
		before, _, found := strings.Cut(row, "Codex")
		if !found || strings.Count(before, string(kitty.Placeholder)) != 2 || ansi.StringWidth(row) != m.width {
			t.Fatalf("unexpected Codex label: %q", row)
		}
	}
	check(m.welcomeLayout().combo)
	press(&m, "+")
	check(m.welcomeLayout().harness)
	press(&m, "space")
	check(m.pickerLayout().y + 2)
}

func TestReplyImage(t *testing.T) {
	t.Setenv("TERM_PROGRAM", "rex")
	const source = "**Before**\n![Storm](Screen%20Shot.png)\n*After*"
	m, path := imageModel(t, source)
	raw := runImageCommands(t, &m, m.loadVisibleImage())
	if len(m.images.placed) != 1 || !strings.Contains(raw, "U=1") || !strings.Contains(raw, "a=p") {
		t.Fatalf("expected one virtual placement, got %v", m.images.placed)
	}
	var payload strings.Builder
	for _, chunk := range strings.Split(raw, "\x1b\\") {
		if opts, data, ok := strings.Cut(chunk, ";"); ok {
			if !strings.HasPrefix(opts, "\x1b_G") || !strings.Contains(opts, "q=2") || len(data) > kitty.MaxChunkSize {
				t.Fatalf("bad graphics chunk %q", opts)
			}
			payload.WriteString(data)
		}
	}
	decoded, err := png.Decode(base64.NewDecoder(base64.StdEncoding, strings.NewReader(payload.String())))
	if err != nil || decoded.Bounds().Size() != image.Pt(882, 720) {
		t.Fatalf("invalid transmitted PNG: %v", err)
	}
	lines := m.transcriptLines()
	rows := m.imageRows()
	if len(lines) != rows+3 || lines[0].text != "Before" || lines[1].image == nil || lines[rows+1].text != "After" || len(lines[rows+1].spans) == 0 {
		t.Fatalf("unexpected image layout: %+v", lines)
	}
	block := *lines[1].image
	id := m.images.placed[block]
	if block.path != path || !strings.Contains(raw, fmt.Sprintf("i=%d", id)) || !strings.Contains(raw, fmt.Sprintf("c=%d,r=%d", block.cells.X, rows)) {
		t.Fatal("wrong image, placement ID or size")
	}
	view := m.View().Content
	if strings.Contains(view, "Screen%20Shot") || strings.Count(view, string(kitty.Placeholder)) != rows*block.cells.X {
		t.Fatal("image missing or text fallback left behind")
	}
	margin, _ := m.conversationLayout()
	x, y := m.conversationX()+margin, m.transcriptTop()+1
	screen := uv.NewScreenBuffer(m.width, m.height)
	uv.NewStyledString(view).Draw(screen, screen.Bounds())
	last := screen.CellAt(x+block.cells.X-1, y+rows-1)
	if last.Content != string([]rune{kitty.Placeholder, kitty.Diacritic(rows - 1), kitty.Diacritic(block.cells.X - 1)}) || last.Width != 1 {
		t.Fatalf("lost placement coordinates: %+v", last)
	}
	r, g, b, _ := last.Style.Fg.RGBA()
	if int(r>>8)<<16|int(g>>8)<<8|int(b>>8) != id {
		t.Fatal("image ID corrupted by cell styling")
	}
	drag(&m, x, y, x+5, y+4)
	if got := m.selection.text(); got != path {
		t.Fatalf("copied %q, want path", got)
	}
	if terminalWrite(m.copyReply()) != tea.SetClipboard(source)() {
		t.Fatal("copy lost the original Markdown")
	}
}

func TestReplyImageViewport(t *testing.T) {
	m, _ := imageModel(t, "![storm](Screen%20Shot.png)\n\n"+strings.Repeat("below\n", 60))
	m.chat().Scroll = session.Latest
	if cmd := m.loadVisibleImage(); cmd != nil {
		t.Fatal("loaded an offscreen image")
	}
	m.chat().Scroll = 0
	runImageCommands(t, &m, m.loadVisibleImage())
	height := len(m.transcriptLines())
	m.chat().Scroll = 3
	change(&m, 0, "working", session.Message{Role: "agent", Text: "more"})
	if m.loadVisibleImage() != nil || !strings.Contains(m.View().Content, string([]rune{kitty.Placeholder, kitty.Diacritic(3), kitty.Diacritic(0)})) {
		t.Fatal("scrolling or streaming lost the original placement")
	}
	m.chat().Scroll = session.Latest
	if raw := runImageCommands(t, &m, m.loadVisibleImage()); !strings.Contains(raw, "d=I") || len(m.images.placed) != 0 || strings.ContainsRune(m.View().Content, kitty.Placeholder) {
		t.Fatal("scrolled image left behind")
	}
	if len(m.transcriptLines()) != height+1 {
		t.Fatal("eviction changed layout")
	}
	m.chat().Scroll = 0
	pending := m.loadVisibleImage()
	next, _ := m.Update(tea.WindowSizeMsg{Width: 20, Height: 40})
	m = next.(model)
	runImageCommands(t, &m, pending)
	_, width := m.conversationLayout()
	if b := m.transcriptLines()[0].image; b == nil || b.cells.X != width || m.images.placed[*b] == 0 {
		t.Fatal("did not fit resized viewport")
	}
	for _, row := range strings.Split(m.View().Content, "\n") {
		if ansi.StringWidth(row) != m.width {
			t.Fatal("preview overflowed narrow viewport")
		}
	}
}

func TestReplyImagesStayVisibleOnSend(t *testing.T) {
	m, path := imageModel(t, "![first](Screen%20Shot.png)\n\n![second](second.png)")
	if err := os.Link(path, filepath.Join(filepath.Dir(path), "second.png")); err != nil {
		t.Fatal(err)
	}
	m.chat().Status, m.chat().Scroll = "done", session.Latest
	runImageCommands(t, &m, m.loadVisibleImage())
	before := maps.Clone(m.images.placed)
	if len(before) != 2 {
		t.Fatalf("expected two visible previews, got %v", before)
	}
	check := func(cmd tea.Cmd) {
		t.Helper()
		if !maps.Equal(m.images.placed, before) || len(m.renderCanvas().imagePaths) != 2 {
			t.Fatalf("visible images disappeared or changed IDs: %v -> %v", before, m.images.placed)
		}
		if m.images.loading || cmd != nil {
			t.Fatal("sending or streaming scheduled a preview reload")
		}
	}
	m.chat().insert("Try another")
	check(press(&m, "enter"))
	if !sent(m, session.Prompt, m.chat().ID) {
		t.Fatal("prompt not sent")
	}
	// The server assigns a new run ID when it acknowledges the prompt.
	runID := m.chat().RunID + 1
	for _, msg := range []session.Message{{Role: "user", Text: "Try another"}, {Role: "agent", Text: "Sure"}} {
		c := session.Chat(*m.chat())
		c.RunID, c.Status, c.Messages = runID, "working", []session.Message{msg}
		next, cmd := m.Update(session.Event{Kind: session.Changed, Chat: &c})
		m = next.(model)
		check(cmd)
	}
}

func TestReplyImageFallback(t *testing.T) {
	m, path := imageModel(t, "![missing](missing.png)\n\n![broken](bad.png)")
	if err := os.WriteFile(filepath.Join(filepath.Dir(path), "bad.png"), []byte("not an image"), 0600); err != nil {
		t.Fatal(err)
	}
	if writes := runImageCommands(t, &m, m.loadVisibleImage()); writes != "" || m.loadVisibleImage() != nil {
		t.Fatal("invalid image sent to terminal or repeatedly loaded")
	}
	text := ansi.Strip(m.View().Content)
	if !strings.Contains(text, "missing (missing.png)") || !strings.Contains(text, "broken (bad.png)") {
		t.Fatal("fallback missing")
	}
	const source = "![storm](Screen%20Shot.png)"
	m.chat().Messages = []session.Message{
		{Role: "user", Text: source},
		{Role: "agent", Text: "~~~md\n" + source + "\n~~~\n\n![web](https://example.org/image.png)"},
	}
	if m.loadVisibleImage() != nil {
		t.Fatal("loaded an image from a prompt, code block or URL")
	}
	m.trueColor = false
	m.chat().Messages = []session.Message{{Role: "agent", Text: source}}
	if m.loadVisibleImage() != nil || !strings.Contains(ansi.Strip(m.View().Content), "storm (Screen%20Shot.png)") {
		t.Fatal("missing fallback on unsupported display")
	}
}

func TestNextTurnRetriesOnlyFailedImages(t *testing.T) {
	m, path := imageModel(t, "![ready](Screen%20Shot.png)\n\n![later](later.png)")
	runImageCommands(t, &m, m.loadVisibleImage())
	if len(m.images.placed) != 1 {
		t.Fatal("expected only the first image to load")
	}
	before := maps.Clone(m.images.placed)
	if err := os.Link(path, filepath.Join(filepath.Dir(path), "later.png")); err != nil {
		t.Fatal(err)
	}
	m.chat().RunID++
	raw := runImageCommands(t, &m, m.loadVisibleImage())
	if len(m.images.placed) != 2 || strings.Contains(raw, "d=I") || strings.Count(raw, "a=p") != 1 {
		t.Fatal("expected just one new placement and no deletions")
	}
	for block, id := range before {
		if m.images.placed[block] != id {
			t.Fatal("replaced the existing preview while retrying another")
		}
	}
}

func TestReplyImagePaths(t *testing.T) {
	path, _ := pngFixture(t)
	uri := (&url.URL{Scheme: "file", Path: path}).String()
	for _, dest := range []string{path, uri, "Screen%20Shot.png", "./Screen%20Shot.png?rev=1#section"} {
		if got := replyImagePath(filepath.Dir(path), dest); got != path {
			t.Fatalf("resolved %q to %q", dest, got)
		}
	}
	for _, dest := range []string{"//server/p.png", "file://server/p.png", "http://example.com/a.png", "https://example.com/a.png", "data:image/png;base64,AAAA", "%00.png", "%1b%5b31m.png", "foo.svg"} {
		if got := replyImagePath("/repo", dest); got != "" {
			t.Fatalf("unexpected path %q for %q", got, dest)
		}
	}
}

func TestImageLoadAfterSwitch(t *testing.T) {
	m, _ := imageModel(t, "![storm](Screen%20Shot.png)")
	cmd := m.loadVisibleImage()
	m.selected = 1
	if raw := runImageCommands(t, &m, cmd); raw != "" || len(m.images.placed) > 0 || m.images.loading {
		t.Fatal("stale preview reached a different chat")
	}
}

func TestImageDecodeLimits(t *testing.T) {
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 16385, 1))); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "wide.png")
	if err := os.WriteFile(path, b.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	if got := (imageLoaded{path: path}).load().(imageLoaded); got.data != "" {
		t.Fatal("accepted excessive dimensions")
	}
}
