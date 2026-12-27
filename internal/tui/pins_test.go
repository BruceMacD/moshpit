package tui

import (
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"moshpit/internal/session"
)

func TestPinOrderStaysFixedDuringActivity(t *testing.T) {
	m := resized(testModel(), 36, 28)
	m.chats[0].PinNumber = 12
	m.chats[1].PinNumber = 2
	m.chats[2].PinNumber = 1
	check := func(order ...int) {
		t.Helper()
		screen := plainRows(m)
		var got []int
		for _, row := range m.sidebarRows() {
			s := screen[row.titleY]
			want := []string{"/12", "/2", "/1", ""}[row.chatIndex]
			if ansi.StringWidth(s) != m.width || !strings.HasSuffix(strings.TrimSpace(s), want) {
				t.Fatalf("missing shortcut %q in %q", want, s)
			}
			if want != "" {
				got = append(got, row.chatIndex)
			} else if strings.Contains(s, "/") {
				t.Fatalf("unexpected shortcut in Recent: %q", s)
			}
		}
		if !slices.Equal(got, order) {
			t.Fatalf("pinned order %v, want %v", got, order)
		}
	}
	check(2, 1, 0) // /1, /2, /12 even with /2 unread and /12 working
	m.chats[1].Unread = false
	change(&m, 0, "ready")
	check(2, 1, 0)
	for _, status := range []string{"working", "waiting", "working", "done"} {
		change(&m, 1, status)
		check(2, 1, 0)
	}
	m.searchQuery = "auth"
	check(0)
	m.searchQuery = ""
	c := session.Chat(m.chats[1])
	c.PinNumber, c.Messages = 0, nil
	m.apply(session.Event{Kind: session.Changed, Chat: &c})
	if got := m.visibleChats(); !slices.Equal(got, []int{2, 0, 1, 3}) || m.pinIndex("2") != 0 || m.pinIndex("12") != -1 {
		t.Fatalf("unpinning /2 should move it to Recent and make the next pin /2: %v", got)
	}
}

func TestUnpinAdvancesSidebarSelection(t *testing.T) {
	for _, width := range []int{40, 120} {
		m := resized(testModel(), width, 23)
		m.chats[2].PinNumber, m.chats[0].PinNumber, m.chats[1].PinNumber = 1, 2, 3
		m.selected = 0
		unpin := func(want int) {
			t.Helper()
			previous := session.Chat(*m.chat())
			m.outbox = nil
			press(&m, "p")
			if len(m.outbox) == 0 || m.outbox[0].Kind != session.Pin || m.outbox[0].ID != previous.ID || m.outbox[0].Enabled {
				t.Fatalf("wrong unpin request: %+v", m.outbox)
			}
			previous.PinNumber, previous.Messages = 0, nil
			updated, _ := m.Update(session.Event{Kind: session.Changed, Chat: &previous})
			m = updated.(model)
			if m.selected != want || m.focus != focusSidebar || !sent(m, session.Preferences, m.chats[want].ID) {
				t.Fatalf("after unpinning chat %d at width %d selected %d, want %d", previous.ID, width, m.selected, want)
			}
		}
		unpin(1) // The next pin takes /2, even though the removed chat is running.
		if m.pinIndex("1") != 2 || m.pinIndex("2") != 1 || m.pinIndex("3") >= 0 || !m.chats[1].Unread {
			t.Fatal("wrong shortcuts or unread state after removing the middle pin")
		}
		unpin(0) // The unread chat now leads Recent. Select the previous first Recent instead.
		if got := m.visibleChats(); !slices.Equal(got, []int{2, 1, 0, 3}) || m.pinIndex("2") >= 0 {
			t.Fatalf("wrong order after unpinning the last row: %v", got)
		}
		m.selected = 2
		unpin(1)
		if len(m.pinCommands()) != 0 {
			t.Fatal("expected no shortcuts after removing every pin")
		}
	}
}

func TestUnpinWithNoRecentChats(t *testing.T) {
	m := testModel()
	m.chats = m.chats[:2]
	m.chats[1].PinNumber = 2
	m.selected = 1
	press(&m, "p")
	if m.selected != 0 || !sent(m, session.Pin, 2) {
		t.Fatal("last pin should fall back to the previous pin when Recent is empty")
	}
	m = testModel()
	m.chats = m.chats[:1]
	press(&m, "p")
	if m.selected != 0 || !sent(m, session.Pin, 1) {
		t.Fatal("the only chat should remain selected")
	}
}

func TestUnpinBlankChat(t *testing.T) {
	m := testModel()
	m.chats[0].Status, m.chats[0].Messages = "ready", nil
	press(&m, "p")
	c := session.Chat(m.chats[0])
	c.PinNumber = 0
	m.apply(session.Event{Kind: session.Changed, Chat: &c})
	if !sent(m, session.Discard, 1) || m.chat().ID != 2 {
		t.Fatal("an empty unpinned chat should leave the list without taking focus")
	}
	m.apply(session.Event{Kind: session.Deleted, ID: 1, Self: true})
	if m.chat().ID != 2 || len(m.chats) != 3 || m.form.open {
		t.Fatal("discarding the empty chat lost the selected Recent chat")
	}
}

func TestUnpinAcrossTerminals(t *testing.T) {
	m := testModel()
	m.chats[2].PinNumber, m.chats[3].PinNumber = 2, 3
	m.openSelectedChat()
	press(&m, "/")
	unpinned := session.Chat(m.chats[0])
	unpinned.PinNumber, unpinned.Messages = 0, nil
	m.apply(session.Event{Kind: session.Changed, Chat: &unpinned})
	want := []completion{{"/1", m.chats[2].Title}, {"/2", m.chats[3].Title}}
	if m.chat().ID != 1 || m.chat().Draft != "/" || m.completion == nil ||
		!slices.Equal(m.completion.matches[len(slashCommands):], want) {
		t.Fatal("remote unpin should refresh shortcuts without moving the editor")
	}
	m.apply(session.Event{Kind: session.Deleted, ID: 3})
	if m.pinIndex("1") != m.index(4) || m.pinIndex("2") >= 0 ||
		!slices.Equal(m.completion.matches[len(slashCommands):], []completion{{"/1", m.chats[m.index(4)].Title}}) {
		t.Fatal("deleting a pin should close the gap in the open menu")
	}
	press(&m, "1")
	press(&m, "enter")
	if m.chat().ID != 4 {
		t.Fatal("/1 did not open the newly numbered pin")
	}
}

func TestNumericSearchTracksPinRemoval(t *testing.T) {
	m := testModel()
	m.chats[2].PinNumber, m.chats[3].PinNumber = 2, 3
	press(&m, "/")
	press(&m, "2")
	if m.chat().ID != 3 {
		t.Fatal("wrong initial shortcut")
	}
	c := session.Chat(m.chats[0])
	c.PinNumber, c.Messages = 0, nil
	m.apply(session.Event{Kind: session.Changed, Chat: &c})
	press(&m, "enter")
	if m.chat().ID != 4 || m.focus != focusComposer {
		t.Fatal("search opened the old /2 after a remote unpin")
	}
}

func TestJumpToPinPreservesDestinationDraft(t *testing.T) {
	m := testModel()
	m.openSelectedChat()
	dest := &m.chats[1]
	dest.PinNumber, dest.RunID = 10, 19
	dest.insert("unfinished ")
	dest.attach(session.Attachment{Text: "long paste"})
	draft, cursor, attachments := dest.Draft, dest.Cursor, dest.Attachments
	press(&m, "/")
	press(&m, "1")
	if m.completion != nil || m.selected != 0 {
		t.Fatal("/1 must wait for Enter or another digit")
	}
	press(&m, "0")
	if !strings.Contains(plainRows(m)[m.statusY()], "Enter Open "+dest.Title) {
		t.Fatal("missing target preview")
	}
	m.outbox = nil
	press(&m, "enter")
	if m.chat() != dest || m.focus != focusComposer || dest.Unread || dest.Scroll != session.Latest {
		t.Fatal("jump did not open and read the destination")
	}
	if m.chats[0].Draft != "" || m.chats[0].Status != "working" || dest.Draft != draft || dest.Cursor != cursor || dest.Attachments != attachments {
		t.Fatal("jump modified the active run or the destination draft")
	}
	if len(m.outbox) != 2 {
		t.Fatalf("expected only two preference changes: %+v", m.outbox)
	}
	clearDraft, read := m.outbox[0], m.outbox[1]
	if clearDraft.Kind != session.Preferences || clearDraft.ID != 1 || clearDraft.Draft == nil || clearDraft.Draft.Text != "" ||
		read.Kind != session.Preferences || read.ID != dest.ID || !read.Read || read.RunID != dest.RunID || read.Draft != nil {
		t.Fatalf("wrong preferences after switching: %+v", m.outbox)
	}
}

func TestPinCommandFromBlankComposer(t *testing.T) {
	m := testModel()
	press(&m, "n")
	pressStart(&m)
	acceptCreation(t, &m, session.Pi, "test/model", "/repo")
	pasteDraft(&m, "/1")
	m.outbox = nil
	press(&m, "enter")
	if m.chat().ID != 1 || !sent(m, session.Discard, 99) || sent(m, session.Prompt, 99) {
		t.Fatalf("shortcut left a phantom chat: %+v", m.outbox)
	}
	m.apply(session.Event{Kind: session.Deleted, ID: 99, Self: true})
	if m.chat().ID != 1 || m.focus != focusComposer || len(m.chats) != 4 {
		t.Fatal("discard acknowledgement moved away from the pin")
	}
}

func TestUnusedPinStaysLocal(t *testing.T) {
	for _, shortcut := range []string{"/0", "/2", "/999999999999999999999999"} {
		m := testModel()
		m.openSelectedChat()
		m.chats[0].PinNumber = 20
		pasteDraft(&m, shortcut)
		m.outbox = nil
		press(&m, "enter")
		if m.selected != 0 || m.chat().Draft != "" || m.notice != "No chat pinned to "+shortcut ||
			sent(m, session.Prompt, 1) || sent(m, session.Steer, 1) || sent(m, session.Cancel, 1) {
			t.Fatalf("bad handling of %s: %q, %+v", shortcut, m.notice, m.outbox)
		}
	}
}

func TestPinJumpFromSidebarAndMenu(t *testing.T) {
	m := resized(testModel(), 40, 21)
	m.chats[0].PinNumber = 12
	m.chats[1].PinNumber = 2
	m.chats[0].Draft = "keep draft 2"
	m.chats[0].Messages = append(m.chats[0].Messages, session.Message{Role: "user", Text: "2"})
	press(&m, "/")
	press(&m, "2")
	if m.chat().ID != 2 || len(m.visibleChats()) != 2 {
		t.Fatal("numeric search should select the pin and retain transcript matches")
	}
	press(&m, "enter")
	if m.focus != focusComposer || m.searchQuery != "" || m.chat().ID != 2 || m.chats[0].Draft != "keep draft 2" {
		t.Fatal("sidebar jump lost the previous draft or missed the destination")
	}
	press(&m, "/")
	s := m.completion
	want := []completion{{"/2", m.chats[1].Title}, {"/12", m.chats[0].Title}}
	if s == nil || !slices.Equal(s.matches[len(slashCommands):], want) {
		t.Fatalf("missing pinned shortcuts in number order: %+v", s)
	}
	press(&m, "shift+tab")
	press(&m, "enter")
	if m.chat().Draft != "/12" || m.selected != 1 {
		t.Fatal("menu selection should insert the shortcut and wait for Enter")
	}
	press(&m, "enter")
	if m.selected != 0 || m.chat().Draft != "keep draft 2" || m.focus != focusComposer {
		t.Fatal("inserted shortcut did not open the original chat")
	}
}

func TestPinMenuTracksOtherTerminals(t *testing.T) {
	m := testModel()
	m.selected = 1
	m.openSelectedChat()
	press(&m, "/")
	m.apply(session.Event{Kind: session.Commands, ID: m.chat().ID, Commands: []session.SlashCommand{
		{Name: "1"}, {Name: "23"}, {Name: "compact"},
	}})
	press(&m, "shift+tab")
	check := func(pins ...completion) {
		t.Helper()
		s := m.completion
		if s == nil || !slices.Equal(s.matches[len(slashCommands):s.localCount], pins) ||
			len(s.matches) != s.localCount+1 || s.selected != s.localCount || s.matches[s.selected].value != "/compact" {
			t.Fatalf("expected pins %v followed by selected /compact, got %+v", pins, s)
		}
	}
	check(completion{"/1", m.chats[0].Title})
	c := session.Chat(m.chats[0])
	c.PinNumber, c.Messages = 0, nil
	m.apply(session.Event{Kind: session.Changed, Chat: &c})
	check()
	m.apply(session.Event{Kind: session.Created, Chat: &session.Chat{ID: 10, Title: "Draft", PinNumber: 1}})
	check(completion{"/1", "Draft"})
	m.apply(session.Event{Kind: session.Changed, Chat: &session.Chat{ID: 10, Title: "Database tests", PinNumber: 1}})
	check(completion{"/1", "Database tests"})
	m.apply(session.Event{Kind: session.Deleted, ID: 10})
	check()
}
