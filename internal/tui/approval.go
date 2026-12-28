package tui

import (
	"fmt"
	"strconv"
	"strings"
	"unicode"

	"moshpit/internal/session"
)

// Each Shift+Tab owns its timer. Several key presses may arrive before
// the server confirms the first one, so cycle from the latest request.
type approvalHint struct {
	chatID    int
	requested session.ApprovalMode
	pending   bool
}

func (m model) selectedApprovalMode() session.ApprovalMode {
	c := m.chat()
	if h := m.approvalHint; h != nil && h.chatID == c.ID && h.pending {
		return h.requested
	}
	return c.ApprovalMode
}

type approvalOption struct {
	mode session.ApprovalMode
	arg  string
}

func approvalOptions(agent int) []approvalOption {
	options := []approvalOption{{session.NoApprovals, "none"}, {session.Ask, "ask"}}
	if session.SupportsAutoReview(agent) {
		options = append(options, approvalOption{session.AutoReview, "auto"})
	}
	return options
}

func (m *model) setApprovalMode(mode session.ApprovalMode) {
	m.notice, m.approvalHint = "", nil
	m.queue(session.Command{Kind: session.SetApprovalMode, ID: m.chat().ID, ApprovalMode: mode})
}

// /approval opens a local picker. An explicit mode skips the picker.
func (m *model) chooseApproval(arg string) bool {
	c := m.chat()
	m.approvalHint = nil
	m.dismissReply()
	if arg != "" {
		mode, ok := c.parseApprovalMode(arg)
		if ok {
			m.setApprovalMode(mode)
		}
		return ok
	}
	options := approvalOptions(c.Agent)
	s := &completionMenu{id: c.ID, slash: true, approvals: options, localCount: len(options)}
	for i, option := range options {
		if option.mode == c.ApprovalMode {
			s.selected = i
		}
		s.matches = append(s.matches, completion{reviewMode(option.mode), "/approval " + option.arg})
	}
	m.completion = s
	return true
}

func (c *chat) parseApprovalMode(arg string) (session.ApprovalMode, bool) {
	for _, option := range approvalOptions(c.Agent) {
		if strings.EqualFold(arg, option.arg) {
			return option.mode, true
		}
	}
	return 0, false
}

func (c *chat) approvalCommandHint(arg string, width int) string {
	if arg == "" {
		return fittingHint(width, "Enter Choose approval mode", "Enter Approval mode", "↵ Approval")
	}
	if _, ok := c.parseApprovalMode(arg); ok {
		if c.Status == "working" {
			return fittingHint(width, "Enter Apply to next turn", "↵ Apply next turn", "↵ Apply")
		}
		return fittingHint(width, "Enter Apply approval mode", "Enter Apply", "↵ Apply")
	}
	if session.SupportsAutoReview(c.Agent) {
		return fittingHint(width, "Use /approval ask, auto or none", "Use ask, auto or none", "ask / auto / none")
	}
	return fittingHint(width, "Use /approval ask or none", "Use ask or none", "ask / none")
}

// Keep the inspection position local to this client and this approval. It
// must not move the shared transcript or replace the user's draft.
type approvalReview struct {
	id, scroll int
}

func (m *model) handleApprovalKey(key string) bool {
	c := m.chat()
	switch key {
	case "ctrl+y", "ctrl+n":
		m.queue(session.Command{Kind: session.Decide, ID: c.ID, RunID: c.RunID, ApprovalID: c.Approval.ID, Enabled: key == "ctrl+y"})
		c.Scroll, m.review = session.Latest, nil
	case "ctrl+o":
		if m.review == nil {
			m.review = &approvalReview{id: c.Approval.ID}
		} else {
			m.review = nil
		}
	default:
		if m.review == nil {
			return false
		}
		switch key {
		case "esc", "q":
			m.review = nil
		case "tab":
			m.review = nil
			m.focus = focusSidebar
		case "up", "k":
			m.scrollReview(-1)
		case "down", "j":
			m.scrollReview(1)
		case "pgup":
			m.scrollReview(-max(1, m.transcriptHeight()-2))
		case "pgdown":
			m.scrollReview(max(1, m.transcriptHeight()-2))
		case "home":
			m.review.scroll = 0
		case "end":
			m.scrollReview(session.Latest)
		}
	}
	return true
}

// Show control characters literally. A tool's proposed command must never
// be interpreted as terminal styling or Markdown.
func approvalText(s string) string {
	var out strings.Builder
	for _, r := range s {
		switch {
		case r == '\n':
			out.WriteRune(r)
		case r == '\t':
			out.WriteString("    ")
		case unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r):
			q := strconv.QuoteRuneToASCII(r)
			out.WriteString(q[1 : len(q)-1])
		default:
			out.WriteRune(r)
		}
	}
	return out.String()
}

func (m model) approvalLines(a *session.Approval, width int) []transcriptLine {
	var lines []transcriptLine
	add := func(role, text string) {
		if text != "" {
			for _, line := range wrap(approvalText(text), width) {
				lines = append(lines, transcriptLine{text: line, role: role})
			}
		}
	}
	title := a.Title
	if title == "" {
		title = "Allow this action?"
	}
	add("notice", title)
	add("text", a.Reason)
	add("muted", a.Context)
	if !a.IsCommand {
		add("text", a.Text)
		return lines
	}

	// Use the existing shell highlighter, but keep the request inset and
	// separate from the reply code blocks targeted by Ctrl+K.
	block := codeBlock{language: "bash", source: approvalText(a.Text), role: "text", width: max(1, width-2)}
	for i, line := range block.lines(m.theme) {
		prefix := "  "
		if i == 0 {
			prefix = "$ "
		}
		for j := range line.spans {
			line.spans[j].start += 2
			line.spans[j].end += 2
		}
		line.text, line.code = prefix+line.text, nil
		lines = append(lines, line)
	}
	return lines
}

func (m model) reviewPage() ([]transcriptLine, int) {
	// The inline preview and full view share the same cached, wrapped rows.
	m.transcriptLines()
	lines := m.lines.approval
	page := max(1, m.transcriptHeight()-1) // Reserve the bottom line for the scroll hint.
	return lines, max(0, len(lines)-page)
}

func (m *model) scrollReview(delta int) {
	_, last := m.reviewPage()
	m.review.scroll = max(0, min(last, min(m.review.scroll, last)+delta))
}

func (m model) approvalView(c *canvas) {
	margin, width := m.conversationLayout()
	x := m.conversationX() + margin
	m.transcriptHeader(c, x, width)
	lines, last := m.reviewPage()
	start := min(last, m.review.scroll)
	top := m.transcriptTop()
	end := min(len(lines), start+max(0, m.transcriptHeight()-1))
	for i, line := range lines[start:end] {
		c.put(top+i, x, line.text, line.role, width, 0, line.spans...)
	}
	hint := "Esc Back"
	if last > 0 {
		position := fmt.Sprintf("%d–%d/%d", start+1, end, len(lines))
		hint = fittingHint(width, position+"   ↑↓ Scroll   Esc Back", position+"  Esc Back", "Esc Back")
	}
	c.put(m.paneBottom(), x, fit(hint, width, true), "muted", width, 0)
}
