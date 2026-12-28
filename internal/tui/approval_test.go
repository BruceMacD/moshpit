package tui

import (
	"strings"
	"testing"
	"testing/synctest"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"moshpit/internal/session"
)

func approvalModel() model {
	m := testModel()
	m.openSelectedChat()
	c := m.chat()
	c.insert("draft")
	c.Approval = &session.Approval{
		ID: 42, Title: "Run this command?", Reason: "Check the launch sequence?", Context: "In /tmp/demo",
		Text: "python3 - <<'PY'\n" + strings.Repeat("    print(42)\n", 60) + "print('last line')\nPY", IsCommand: true,
	}
	return m
}

func TestApprovalPreviewAndReview(t *testing.T) {
	m := approvalModel()
	c := m.chat()
	view := func() string { return strings.Join(plainRows(m), "\n") }
	screen := view()
	for _, want := range []string{"Run this command?", "Check the launch sequence?", "In /tmp/demo", "$ python3 - <<'PY'", "Ctrl+O View all", "Ctrl+Y Allow once", "Ctrl+N Deny", "draft"} {
		if !strings.Contains(screen, want) {
			t.Fatalf("missing %q in:\n%s", want, screen)
		}
	}
	if strings.Contains(screen, "last line") || strings.Count(screen, "print(42)") > 4 || m.View().Cursor == nil {
		t.Fatal("approval did not leave room for the conversation and composer")
	}
	press(&m, "ctrl+o")
	if m.View().Cursor != nil || !strings.Contains(view(), "Esc Back") || !strings.Contains(view(), "    print(42)") {
		t.Fatal("review did not start with the indented command")
	}
	press(&m, "enter")
	updated, _ := m.Update(tea.MouseWheelMsg{Button: tea.MouseWheelDown})
	m = updated.(model)
	if m.review == nil || m.review.scroll == 0 {
		t.Fatal("wheel didn't scroll approval")
	}
	updated, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnd})
	m = updated.(model)
	if !strings.Contains(view(), "last line") {
		t.Fatal("cannot reach end of approval")
	}
	press(&m, "esc")
	if c.Draft != "draft" || m.review != nil || c.Scroll != session.Latest || len(m.outbox) != 0 {
		t.Fatalf("review changed draft, scroll or run: %+v", m.outbox)
	}
	press(&m, "ctrl+o")
	press(&m, "ctrl+y")
	if len(m.outbox) != 1 || m.outbox[0].Kind != session.Decide || m.outbox[0].ApprovalID != 42 || !m.outbox[0].Enabled || m.review != nil {
		t.Fatalf("wrong decision %+v", m.outbox)
	}
}

func TestApprovalNarrowAndRemoteDecision(t *testing.T) {
	m := resized(approvalModel(), 32, 16)
	press(&m, "ctrl+o")
	for _, size := range [][2]int{{32, 16}, {24, 12}, {105, 32}} {
		m = resized(m, size[0], size[1])
		for _, row := range plainRows(m) {
			if ansi.StringWidth(row) != m.width {
				t.Fatalf("bad width in %q", row)
			}
		}
	}
	c := session.Chat(*m.chat())
	c.Approval = nil
	c.Messages = nil
	updated, _ := m.Update(session.Event{Kind: session.Changed, Chat: &c})
	m = updated.(model)
	if m.review != nil || m.View().Cursor == nil || m.chat().Draft != "draft" {
		t.Fatal("review survived another client's decision")
	}
}

func TestNarrowApprovalHeaderReturnsToChats(t *testing.T) {
	m := resized(approvalModel(), 32, 16)
	press(&m, "ctrl+o")
	if m.review == nil || !strings.Contains(plainRows(m)[5], "Run this command?") {
		t.Fatal("approval text should start below the header")
	}
	click(&m, 6, 1)
	if m.review != nil || m.focus != focusSidebar || m.chat().Draft != "draft" || m.chat().Approval == nil || len(m.outbox) != 0 {
		t.Fatal("All chats should leave the approval pending and the draft intact")
	}
}

func TestApprovalControlCharacters(t *testing.T) {
	m := approvalModel()
	m.chat().Approval.Text = "echo first\x1b[2J\necho second\rend"
	screen := strings.Join(plainRows(m), "\n")
	if !strings.Contains(screen, "echo first\\x1b[2J") || !strings.Contains(screen, "echo second\\rend") {
		t.Fatal("command bytes hidden or executed as display controls")
	}
}

func TestApprovalHintLastsFiveSeconds(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := testModel()
		m.openSelectedChat()
		m.chat().Status = "ready"
		start := time.Now()
		expire := press(&m, "shift+tab")
		if expire == nil || m.reviewLabel() == "" {
			t.Fatal("missing shortcut feedback")
		}
		next, _ := m.Update(expire())
		m = next.(model)
		if elapsed := time.Since(start); elapsed != 5*time.Second || m.reviewLabel() != "" {
			t.Fatalf("approval label %q after %v", m.reviewLabel(), elapsed)
		}
	})
}

func TestRapidApprovalChanges(t *testing.T) {
	m := testModel()
	m.openSelectedChat()
	c := m.chat()
	c.Status, c.ApprovalMode = "ready", session.NoApprovals
	press(&m, "shift+tab")
	press(&m, "shift+tab")
	if len(m.outbox) != 2 || m.outbox[0].ApprovalMode != session.Ask || m.outbox[1].ApprovalMode != session.AutoReview {
		t.Fatalf("rapid presses must advance twice: %+v", m.outbox)
	}
	for _, req := range m.outbox {
		changed := session.Chat(*c)
		changed.ApprovalMode, changed.Messages = req.ApprovalMode, nil
		m.apply(session.Event{Kind: session.Changed, Chat: &changed})
		if m.reviewLabel() != "Auto" {
			t.Fatalf("an earlier reply changed the latest selection to %q", m.reviewLabel())
		}
	}
	if m.approvalHint.pending || c.ApprovalMode != session.AutoReview {
		t.Fatal("server confirmation did not replace the temporary selection")
	}
	press(&m, "shift+tab")
	m.apply(session.Event{Kind: session.Failure, Failed: &m.outbox[2], Notice: "server rejected the change"})
	if m.reviewLabel() != "" || c.ApprovalMode != session.AutoReview {
		t.Fatal("a rejected mode must not stay visible or overwrite the saved mode")
	}
}

func TestApprovalHintStaysInThisChat(t *testing.T) {
	m := resized(testModel(), 24, 16)
	m.openSelectedChat()
	c := m.chat()
	c.ApprovalMode = session.AutoReview
	press(&m, "shift+tab")
	changed := session.Chat(*c)
	changed.ApprovalMode, changed.Messages = session.NoApprovals, nil
	m.apply(session.Event{Kind: session.Changed, Chat: &changed})
	if row := plainRows(m)[m.statusY()]; !strings.Contains(row, "No approvals next") {
		t.Fatalf("missing mobile notice: %q", row)
	}
	press(&m, "tab")
	m.selected = 1
	press(&m, "enter")
	if m.approvalHint != nil || m.reviewLabel() != "" {
		t.Fatal("Shift+Tab feedback followed the user to another chat")
	}
	changed = session.Chat(*m.chat())
	changed.ApprovalMode, changed.Messages = session.AutoReview, nil
	m.apply(session.Event{Kind: session.Changed, Chat: &changed})
	if strings.Contains(plainRows(m)[m.statusY()], "Auto") {
		t.Fatal("a remote mode change should not show the label")
	}
}

func TestSlashApprovalPicker(t *testing.T) {
	m := testModel()
	m.openSelectedChat()
	c := m.chat()
	pasteDraft(&m, "/app")
	press(&m, "tab")
	if c.Draft != "/approval" || m.completion != nil || sent(m, session.SetApprovalMode, c.ID) {
		t.Fatal("Tab should only complete the command")
	}
	press(&m, "enter")
	if c.Draft != "" || m.completion == nil || len(m.completion.matches) != 3 || m.completion.selected != 1 {
		t.Fatalf("expected the three modes with Ask selected: %+v", m.completion)
	}
	l := m.completionLayout()
	if row := plainRows(m)[l.y+1]; !strings.Contains(row, "› Ask ✓") || !strings.Contains(row, "/approval ask") {
		t.Fatalf("missing current mode or shortcut: %q", row)
	}
	m.outbox = nil
	press(&m, "shift+tab")
	press(&m, "esc")
	if m.completion != nil || m.approvalHint != nil || len(m.outbox) != 0 || m.focus != focusComposer {
		t.Fatalf("navigating or cancelling the picker sent a command: %+v", m.outbox)
	}
	pasteDraft(&m, "/approval")
	press(&m, "enter")
	m.outbox = nil
	press(&m, "down")
	press(&m, "enter")
	if len(m.outbox) != 1 || !sent(m, session.SetApprovalMode, c.ID) || m.outbox[0].ApprovalMode != session.AutoReview ||
		m.completion != nil || m.focus != focusComposer || m.reviewLabel() != "" {
		t.Fatalf("unexpected choice: %+v", m.outbox)
	}
}

func TestSlashApprovalTap(t *testing.T) {
	for i, agent := range session.Agents {
		m := resized(testModel(), 38, 17)
		m.openSelectedChat()
		c := m.chat()
		c.Agent = i
		press(&m, "/")
		pasteDraft(&m, "approval")
		press(&m, "enter")
		m.outbox = nil
		m.apply(session.Event{Kind: session.Commands, ID: c.ID, Commands: []session.SlashCommand{{Name: "approval"}, {Name: "compact"}}})
		want := 2
		if session.SupportsAutoReview(i) {
			want++
		}
		if m.completion == nil || len(m.completion.matches) != want {
			t.Fatalf("%s mode list changed after late discovery: %+v", agent.Name, m.completion)
		}
		l := m.completionLayout()
		click(&m, l.x+2, l.y)
		if len(m.outbox) != 1 || !sent(m, session.SetApprovalMode, c.ID) || m.outbox[0].ApprovalMode != session.NoApprovals || m.completion != nil {
			t.Fatalf("%s tap missed No approvals: %+v", agent.Name, m.outbox)
		}
	}
}

func TestSlashApprovalModes(t *testing.T) {
	for _, tc := range []struct {
		arg  string
		mode session.ApprovalMode
	}{
		{"ask", session.Ask}, {"auto", session.AutoReview}, {"none", session.NoApprovals},
	} {
		m := approvalModel()
		c := m.chat()
		c.Draft, c.Cursor = "", 0
		pasteDraft(&m, " /approval  "+tc.arg+" ")
		m.outbox = nil
		press(&m, "enter")
		if len(m.outbox) != 2 || !sent(m, session.SetApprovalMode, c.ID) || m.outbox[0].ApprovalMode != tc.mode ||
			m.outbox[1].Kind != session.Preferences || m.outbox[1].Draft == nil || m.outbox[1].Draft.Text != "" {
			t.Fatalf("%s should only set the preference and clear the draft: %+v", tc.arg, m.outbox)
		}
		if m.reviewLabel() != "" || m.completion != nil || c.Approval == nil || c.RunApprovalMode != session.Ask || c.Status != "working" {
			t.Fatalf("%s changed the pending approval or active turn", tc.arg)
		}
	}
}

func TestInvalidSlashApprovalStaysLocal(t *testing.T) {
	for _, input := range []string{"/approval auto", "/approval atuo", "/approval ask none"} {
		m := testModel()
		m.selected = 2 // Pi has no Auto mode.
		m.openSelectedChat()
		pasteDraft(&m, input)
		m.outbox = nil
		press(&m, "enter")
		if m.chat().Draft != input || len(m.outbox) != 0 || !strings.Contains(plainRows(m)[m.statusY()], "ask or none") {
			t.Fatalf("invalid mode %q should be editable with a hint: %+v", input, m.outbox)
		}
	}
}
