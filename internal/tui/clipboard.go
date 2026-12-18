package tui

import (
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
)

// Identify the block by its source position, independent of scrolling and reflow.
type copyButton struct {
	message, offset int
	x, width        int
	source          string
}

const (
	copyWidth        = 10
	compactCopyWidth = 6
)

type copyState int

const (
	copyIdle copyState = iota
	copyPending
	copyDone
	copySent
	copyFailed
)

// Keep the hit area fixed as the label changes. Each variant occupies the
// same number of terminal cells, including the space around the icon.
var copyLabels = [...]struct{ full, compact, role string }{
	copyIdle:    {"  ⧉ Copy  ", " Copy ", "copyButton"},
	copyPending: {" Copying… ", " Wait ", "copyButton"},
	copyDone:    {" ✓ Copied ", "Copied", "copyDone"},
	copySent:    {"  ↗ Sent  ", " Sent ", "copyDone"},
	copyFailed:  {" × Failed ", "Failed", "copyFailed"},
}

func (m model) drawCopy(c *canvas, y, x int, button *copyButton) {
	state := copyIdle
	if f := m.copyFeedback; f != nil && f.chatID == m.chat().ID && f.button != nil &&
		f.button.message == button.message && f.button.offset == button.offset && f.button.source == button.source {
		state = f.state
	}
	labels := copyLabels[state]
	label := labels.full
	if button.width == compactCopyWidth {
		label = labels.compact
	}
	c.put(y, x+button.x, label, labels.role, button.width, 0)
}

func (m model) codeAt(mouse tea.Mouse) *copyButton {
	if mouse.Button != tea.MouseLeft || m.dialogOpen() || !m.showConversation() || mouse.Y < transcriptTop || mouse.Y > m.paneBottom() {
		return nil
	}
	margin, inner := m.conversationLayout()
	x := mouse.X - m.conversationX() - margin
	if x < inner-copyWidth-composerInset-1 || x >= inner {
		return nil
	}
	lines := m.transcriptLines()
	row := m.scrollOffset() + mouse.Y - transcriptTop
	if row < len(lines) {
		button := lines[row].code
		if button != nil && x >= button.x && x < button.x+button.width {
			return button
		}
	}
	return nil
}

// Search back from the bottom of the viewport, including a long block whose
// header has scrolled offscreen. Never copy from later in the conversation.
func (m model) lastCode() *copyButton {
	lines := m.transcriptLines()
	bottom := m.scrollOffset() + m.paneBottom() - transcriptTop
	for i := min(bottom, len(lines)-1); i >= 0; i-- {
		if lines[i].code != nil {
			return lines[i].code
		}
	}
	return nil
}

// Each copy owns its result and timer, even when the same button is pressed twice.
type copyFeedback struct {
	chatID int
	button *copyButton
	state  copyState
	notice string
}

type copyResult struct {
	feedback *copyFeedback
	err      error
}

type copyExpired struct{ feedback *copyFeedback }

func (f *copyFeedback) finish(state copyState, notice string) tea.Cmd {
	f.state, f.notice = state, notice
	return tea.Tick(2*time.Second, func(time.Time) tea.Msg { return copyExpired{f} })
}

func (m *model) copyCode(button *copyButton) tea.Cmd {
	f := &copyFeedback{chatID: m.chat().ID, button: button, state: copyPending}
	m.copyFeedback = f
	if button == nil {
		return f.finish(copyFailed, "No code block above")
	}
	cmd := localClipboard()
	if cmd == nil {
		// OSC 52 doesn't acknowledge the write.
		return tea.Batch(tea.SetClipboard(button.source), f.finish(copySent, "Sent to terminal clipboard"))
	}
	cmd.Stdin = strings.NewReader(button.source)
	return func() tea.Msg {
		return copyResult{f, cmd.Run()}
	}
}

func localClipboard() *exec.Cmd {
	// Over SSH the terminal, not the remote host, owns the user's clipboard.
	if os.Getenv("SSH_TTY") != "" || os.Getenv("SSH_CONNECTION") != "" {
		return nil
	}
	if runtime.GOOS == "darwin" {
		return exec.Command("/usr/bin/pbcopy")
	}
	if os.Getenv("WAYLAND_DISPLAY") != "" {
		if path, err := exec.LookPath("wl-copy"); err == nil {
			return exec.Command(path)
		}
	}
	if os.Getenv("DISPLAY") != "" {
		if path, err := exec.LookPath("xclip"); err == nil {
			return exec.Command(path, "-selection", "clipboard")
		}
		if path, err := exec.LookPath("xsel"); err == nil {
			return exec.Command(path, "--clipboard", "--input")
		}
	}
	return nil
}
