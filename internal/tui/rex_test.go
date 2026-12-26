package tui

import (
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"moshpit/internal/session"
)

func testRex(t *testing.T) *rexActivity {
	t.Helper()
	t.Setenv("TERM_PROGRAM", "rex")
	t.Setenv("TERM", "xterm-256color")
	t.Setenv("TMUX", "")
	return &rexActivity{enabled: defaultSettings.RexNotifications}
}

func checkRex(t *testing.T, cmd tea.Cmd, state ansi.ProgramState, message string) {
	t.Helper()
	var got, want string
	if cmd != nil {
		got = cmd().(tea.RawMsg).Msg.(string)
	}
	if state != "" {
		want = ansi.SetProgramStatus(ansi.ProgramStatus{App: "moshpit", State: state, Message: message})
	}
	if got != want {
		t.Fatalf("Rex report %q, want %q", got, want)
	}
}

func TestRexActivityRequiresDirectTerminal(t *testing.T) {
	for _, tc := range []struct{ program, term, tmux string }{
		{"ghostty", "xterm-256color", ""},
		{"rex", "screen-256color", ""},
		{"rex", "tmux-256color", ""},
		{"rex", "xterm-256color", "nested"},
	} {
		t.Setenv("TERM_PROGRAM", tc.program)
		t.Setenv("TERM", tc.term)
		t.Setenv("TMUX", tc.tmux)
		a := rexActivity{enabled: true}
		checkRex(t, a.attach(testModel().chats), "", "")
		created := session.Event{Kind: session.Created, Chat: &session.Chat{ID: 1, Status: "working"}}
		checkRex(t, a.update(created), "", "")
	}
}

func TestRexNotificationsDisabled(t *testing.T) {
	a := testRex(t)
	a.enabled = false
	m := testModel()
	m.selected = 2
	checkRex(t, a.attach(m.chats), "", "")
	c := session.Chat{ID: 1, Status: "done", Unread: true}
	e := session.Event{Kind: session.Changed, Chat: &c}
	m.apply(e)
	checkRex(t, a.update(e), "", "")
	if !m.chats[0].Unread {
		t.Fatal("disabling Rex alerts also hid the unread marker")
	}
	c.Status, c.Unread = "working", false
	checkRex(t, a.update(e), "", "")
	c.Status, c.Unread = "error", true
	checkRex(t, a.update(e), "", "")
}

func TestRexCompletionWhileChatOpen(t *testing.T) {
	m := testModel()
	m.openSelectedChat()
	a := testRex(t)
	// The snapshot also contains an old unread completion.
	checkRex(t, a.attach(m.chats), "working", "")

	// The selected conversation is marked read even when Rex is in the
	// background. The terminal still needs the original completion.
	done := session.Chat(*m.chat())
	done.Status, done.Unread, done.Messages = "done", true, nil
	e := session.Event{Kind: session.Changed, Chat: &done}
	m.apply(e)
	if m.chat().Unread {
		t.Fatal("selected chat stayed unread")
	}
	checkRex(t, a.update(e), "done", "Codex finished · Trace the auth regression")
	done.Title = "Late title"
	checkRex(t, a.update(e), "", "")
	done.Unread = false
	checkRex(t, a.update(e), "", "")
	checkRex(t, testRex(t).attach(m.chats), "idle", "")
}

func TestRexConcurrentChats(t *testing.T) {
	a := testRex(t)
	a.attach(nil)
	parent := session.Chat{ID: 7, Status: "working", Agent: session.Claude, Title: "Build"}
	other := session.Chat{ID: 8, Status: "working", Agent: session.Pi, Title: "Test"}
	child := session.Chat{ID: 9, Status: "working", ParentID: parent.ID}
	update := func(c *session.Chat) tea.Cmd {
		return a.update(session.Event{Kind: session.Changed, Chat: c})
	}
	checkRex(t, a.update(session.Event{Kind: session.Created, Chat: &parent}), "working", "")
	checkRex(t, update(&other), "", "")
	parent.Approval, parent.Unread = &session.Approval{ID: 1}, true
	checkRex(t, update(&parent), "", "")
	checkRex(t, update(&child), "", "")
	parent.Approval, parent.Unread, parent.Status = nil, false, "waiting"
	child.Status, child.Unread = "done", true // Older servers can mark children unread.
	checkRex(t, update(&parent), "", "")
	checkRex(t, update(&child), "", "")

	other.Status, other.Unread = "error", true
	checkRex(t, update(&other), "error", "Pi failed · Test")
	parent.Status, parent.RunID = "working", 2
	checkRex(t, update(&parent), "", "")
	parent.Status, parent.Unread = "done", true
	checkRex(t, update(&parent), "done", "Claude finished · Build")
	checkRex(t, a.update(session.Event{Kind: session.Deleted, ID: other.ID}), "", "")
	checkRex(t, a.update(session.Event{Kind: session.Deleted, ID: parent.ID}), "idle", "")
}

func TestRexQueueCancellationAndLoops(t *testing.T) {
	a := testRex(t)
	c := session.Chat{ID: 3, Status: "working", Agent: session.Codex, Title: "Review", RunID: 1}
	e := session.Event{Kind: session.Changed, Chat: &c}
	checkRex(t, a.attach([]chat{chat(c)}), "working", "")
	c.Status, c.Mailbox = "error", &session.Mailbox{Count: 1}
	checkRex(t, a.update(e), "", "")
	c.Status, c.Mailbox, c.RunID = "working", nil, 2
	checkRex(t, a.update(e), "", "")
	c.Status, c.Unread = "done", true
	checkRex(t, a.update(e), "done", "Codex finished · Review")

	for _, end := range []session.Chat{
		{ID: c.ID, Status: "cancelled", Unread: true},
		{ID: c.ID, Status: "done", Unread: true, Loop: &session.Loop{ID: 4}},
		{ID: c.ID, Status: "done"}, // Last pending child deleted.
	} {
		c.Status, c.Unread = "working", false
		checkRex(t, a.update(e), "working", "")
		checkRex(t, a.update(session.Event{Kind: session.Changed, Chat: &end}), "idle", "")
	}
}
