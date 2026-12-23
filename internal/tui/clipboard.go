package tui

import (
	"os"
	"os/exec"
	"runtime"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
)

// Search back from the viewport bottom, never into later messages.
func (m model) lastCode() string {
	lines := m.transcriptLines()
	bottom := m.scrollOffset() + m.paneBottom() - transcriptTop
	for i := min(bottom, len(lines)-1); i >= 0; i-- {
		if block := lines[i].code; block != nil && block.source != "" {
			return block.source
		}
	}
	return ""
}

// Each request owns its result and timer so repeated copies can't race.
type copyFeedback struct {
	chatID  int
	notice  string
	success string
}

type copyResult struct {
	feedback *copyFeedback
	err      error
}

type copyExpired struct{ feedback *copyFeedback }

func (f *copyFeedback) finish(notice string) tea.Cmd {
	f.notice = notice
	return tea.Tick(2*time.Second, func(time.Time) tea.Msg { return copyExpired{f} })
}

func (m *model) copyCode() tea.Cmd {
	source := m.lastCode()
	if source == "" {
		m.copyFeedback = &copyFeedback{chatID: m.chat().ID}
		return m.copyFeedback.finish("No code block above")
	}
	return m.copyText(source, "Copied code")
}

// Use the original Markdown, independent of viewport position and wrapping.
func (m *model) copyReply() tea.Cmd {
	for _, msg := range slices.Backward(m.chat().Messages) {
		if msg.Role != "agent" {
			continue
		}
		if text := cleanContent(msg.Text); strings.TrimSpace(text) != "" {
			return m.copyText(text, "Copied reply")
		}
	}
	m.copyFeedback = &copyFeedback{chatID: m.chat().ID}
	return m.copyFeedback.finish("No agent reply to copy")
}

func (m *model) copyText(source, success string) tea.Cmd {
	f := &copyFeedback{chatID: m.preferences().id, success: success}
	m.copyFeedback = f
	cmd := localClipboard()
	if cmd == nil {
		// OSC 52 doesn't acknowledge the write.
		return tea.Batch(tea.SetClipboard(source), f.finish("Sent to terminal clipboard"))
	}
	cmd.Stdin = strings.NewReader(source)
	return func() tea.Msg {
		return copyResult{f, cmd.Run()}
	}
}

func localClipboard() *exec.Cmd {
	// A Rex pane can move between machines without an SSH connection.
	// Send the copy to the viewing terminal even when the host has pbcopy.
	if os.Getenv("TERM_PROGRAM") == "rex" || os.Getenv("SSH_TTY") != "" || os.Getenv("SSH_CONNECTION") != "" {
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
