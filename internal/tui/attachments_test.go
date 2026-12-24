package tui

import (
	"bytes"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"moshpit/internal/session"
)

func pasteDraft(m *model, s string) {
	next, _ := m.Update(tea.PasteMsg{Content: s})
	*m = next.(model)
}

func pngFixture(t *testing.T) (string, []byte) {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 882, 720))); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "Screen Shot.png")
	if err := os.WriteFile(path, b.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	return path, b.Bytes()
}

func TestLoopWithTextAttachment(t *testing.T) {
	c := chat{}
	c.attach(session.Attachment{Text: "/loop 1s Check CI"})
	cmd, err := c.prompt()
	if err != nil || cmd.Kind != session.Prompt || cmd.Text != "/loop 1s Check CI" {
		t.Fatalf("expanded content was interpreted as a command: %+v, %v", cmd, err)
	}
	c = chat{Draft: "/loop 5m ", Cursor: len("/loop 5m ")}
	c.attach(session.Attachment{Text: "Check CI\n  If needed, delegate.\n"})
	cmd, err = c.prompt()
	if err != nil || cmd.Kind != session.StartLoop || cmd.Text != c.Attachments.Items[0].Text || cmd.Draft.Text != c.Draft {
		t.Fatalf("bad scheduled attachment: %+v, %v", cmd, err)
	}
}

func TestPasteCardsAndSend(t *testing.T) {
	t.Setenv("TERM_PROGRAM", "")
	m := testModel()
	m.selected = 1
	m.openSelectedChat()
	path, data := pngFixture(t)
	pasteDraft(&m, "'"+path+"' ")
	pasteDraft(&m, " compare with ")
	body := strings.Repeat("example line\r\n", 258)
	pasteDraft(&m, body)
	cards := m.attachmentCards()
	if len(cards) != 2 || cards[0].width != 13 || cards[1].width != 13 || cards[0].height != 5 || cards[1].height != 5 {
		t.Fatal("expected matching compact image and text cards")
	}
	text := strings.Join(plainRows(m), "\n")
	for _, want := range []string{"\U0001F5BC\uFE0E", "882×720", "│     \U0001F5B9     │", "╰ 258 lines ╯", "[Image #1] compare with [Text #2]"} {
		if !strings.Contains(text, want) {
			t.Fatalf("missing %q in\n%s", want, text)
		}
	}
	if strings.Contains(text, filepath.Dir(path)) || strings.Contains(text, ".png") || strings.Contains(text, "example") {
		t.Fatal("filename or paste content in attachment card")
	}
	for _, size := range [][2]int{{32, 12}, {15, 10}, {22, 18}, {80, 24}} {
		small := resized(m, size[0], size[1])
		if cursor := small.View().Cursor; cursor == nil || cursor.Y > small.paneBottom() || cursor.X >= small.width {
			t.Fatalf("missing or clipped caret in %v: %+v", size, cursor)
		}
	}
	press(&m, "enter")
	cmd := m.outbox[len(m.outbox)-1]
	if cmd.Kind != session.Prompt || cmd.Text != "[Image #1] compare with "+strings.ReplaceAll(body, "\r\n", "\n") ||
		len(cmd.Images) != 1 || cmd.Images[0].MimeType != "image/png" || !bytes.Equal(cmd.Images[0].Data, data) ||
		m.chat().Attachments != nil || m.chat().Draft != "" {
		t.Fatal("lost prompt text or image, or failed to clear cards")
	}
	pasteDraft(&m, "later")
	next, _ := m.Update(session.Event{Kind: session.Failure, Failed: &cmd, Notice: "rejected"})
	m = next.(model)
	if m.chat().Draft != "[Image #1] compare with [Text #2]later" || !m.chat().Attachments.Valid(m.chat().Draft) {
		t.Fatal("failed to restore rejected prompt")
	}
}

func TestCompactImageCards(t *testing.T) {
	t.Setenv("TERM_PROGRAM", "rex")
	m := resized(testModel(), 44, 18)
	m.selected = 1
	m.openSelectedChat()
	for range 3 {
		m.chat().attach(session.Attachment{Path: "/tmp/shot.png", Width: 3840, Height: 2160})
	}
	cards := m.attachmentCards()
	if len(cards) != 3 || cards[0].height != 5 {
		t.Fatal("image-only row should fit three small cards")
	}
	rows := plainRows(m)
	view := strings.Join(rows, "\n")
	if strings.Count(rows[cards[0].y+2], "│    \uF03E    │") != 3 || strings.Contains(view, "shot.png") || strings.Count(view, "3840×2160") != 3 {
		t.Fatalf("clipped image details:\n%s", view)
	}
	middle := cards[1]
	click(&m, middle.x+middle.width-3, middle.y)
	if m.chat().Draft != "[Image #1][Image #3]" {
		t.Fatalf("close button removed the wrong image: %q", m.chat().Draft)
	}
}

func TestCompactTextCards(t *testing.T) {
	t.Setenv("TERM_PROGRAM", "rex")
	m := resized(testModel(), 44, 18)
	m.selected = 1
	m.openSelectedChat()
	pasteDraft(&m, strings.Repeat("example\n", 12))
	pasteDraft(&m, strings.Repeat("界", 1001))
	pasteDraft(&m, strings.Repeat("x\n", 12345))

	cards := m.attachmentCards()
	if len(cards) != 3 || cards[0].height != 5 {
		t.Fatal("expected three compact text cards")
	}
	rows := plainRows(m)
	if strings.Count(rows[cards[0].y+2], "│    \uF15C    │") != 3 {
		t.Fatal("missing centered document icons")
	}
	footer := rows[cards[0].y+4]
	for _, want := range []string{"╰12  lines╯", "╰ 1001 ch ╯", "╰12345  ln╯"} {
		if !strings.Contains(footer, want) {
			t.Fatalf("missing %q in %q", want, footer)
		}
	}

	wide := resized(m, 120, 38)
	rows = plainRows(wide)
	top := wide.attachmentCards()[0].y
	if strings.Count(rows[top+2], "│     \uF15C     │") != 3 || !strings.Contains(rows[top+4], "╰ 12  lines ╯  ╰1001  chars╯  ╰12345 lines╯") {
		t.Fatalf("misaligned text cards:\n%s", strings.Join(rows[top:top+5], "\n"))
	}

	pasteDraft(&m, strings.Repeat("a", 12345))
	if got := m.attachmentCards(); len(got) != 3 || got[0].item.ID != 2 || got[2].summary() != "12345  ch" {
		t.Fatal("expected the newest card to stay visible")
	}
	press(&m, "ctrl+a")
	if m.attachmentCards()[0].item.ID != 1 {
		t.Fatal("expected the first card at the start of the draft")
	}
}

func TestPasteMarkersEditAsUnits(t *testing.T) {
	m := testModel()
	m.selected = 1
	m.openSelectedChat()
	pasteDraft(&m, "first\r\nsecond ")
	pasteDraft(&m, strings.Repeat("界", 1000))
	if m.chat().Attachments != nil {
		t.Fatal("short paste collapsed")
	}
	press(&m, "ctrl+u")
	body := strings.Repeat("界", 1001)
	pasteDraft(&m, "before ")
	pasteDraft(&m, body)
	press(&m, "left")
	pasteDraft(&m, "new ")
	press(&m, "right")
	pasteDraft(&m, " after [Text #1]")
	c := m.chat()
	if got := c.expandedText(0, len(c.Draft)); got != "before new "+body+" after [Text #1]" {
		t.Fatalf("incorrect expansion after edit: %q", got)
	}
	a := c.Attachments.Items[0]
	c.Cursor = a.End()
	press(&m, "backspace")
	if c.Draft != "before new  after [Text #1]" || c.Attachments != nil {
		t.Fatal("backspace failed to remove only the real marker")
	}
	pasteDraft(&m, body)
	pasteDraft(&m, body)
	card := m.attachmentCards()[0]
	click(&m, card.x+card.width-3, card.y)
	if len(c.Attachments.List()) != 1 || !c.Attachments.Valid(c.Draft) || c.Attachments.Items[0].ID != 2 {
		t.Fatal("wrong card removed")
	}
	press(&m, "delete")
	if c.Attachments != nil {
		t.Fatal("delete left a dangling marker")
	}
	pasteDraft(&m, body)
	press(&m, "esc")
	if c.Attachments != nil || c.Draft != "" {
		t.Fatal("Esc did not clear attachments")
	}
}

func TestImagePathPasteAndChangedFile(t *testing.T) {
	m := testModel()
	m.selected = 1
	m.openSelectedChat()
	path, _ := pngFixture(t)
	pasteDraft(&m, path)
	if m.chat().Draft != "[Image #1]" {
		t.Fatal("literal path with spaces did not attach")
	}
	press(&m, "ctrl+u")
	pasteDraft(&m, "Please read "+path)
	if m.chat().Attachments != nil {
		t.Fatal("attached a path embedded in prose")
	}
	press(&m, "ctrl+u")
	pasteDraft(&m, strings.ReplaceAll(path, " ", "\\ ")+" file://"+strings.ReplaceAll(path, " ", "%20"))
	if m.chat().Draft != "[Image #1][Image #2]" {
		t.Fatalf("paths not recognized: %s", m.chat().Draft)
	}
	if err := os.WriteFile(path, []byte("different"), 0600); err != nil {
		t.Fatal(err)
	}
	press(&m, "enter")
	if sent(m, session.Prompt, m.chat().ID) || !strings.Contains(m.notice, "Image #1") || len(m.chat().Attachments.List()) != 2 {
		t.Fatal("missing image silently submitted or draft discarded")
	}
}

func TestAttachmentPreservesActivityAndCopy(t *testing.T) {
	t.Setenv("SSH_TTY", "/dev/pts/1")
	m := testModel()
	m.openSelectedChat()
	m.chat().RunStep = "Reviewing code"
	body := strings.Repeat("paste\n", 12)
	pasteDraft(&m, body)
	card := m.attachmentCards()[0]
	if !strings.Contains(plainRows(m)[card.y-1], "Reviewing code") {
		t.Fatal("card covered the activity row")
	}
	x, y := position(t, m, "[Text #1]")
	drag(&m, x, y, x+len("[Text #1]")-1, y)
	if terminalWrite(press(&m, "ctrl+c")) != tea.SetClipboard(body)() {
		t.Fatal("copied the text marker instead of the original paste")
	}
	drag(&m, x+1, y, x+3, y)
	pasteDraft(&m, "replace")
	if m.chat().Draft != "replace" || m.chat().Attachments != nil {
		t.Fatal("replacing a partial marker left dangling attachment data")
	}
}
