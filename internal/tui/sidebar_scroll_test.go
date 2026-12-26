package tui

import (
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"moshpit/internal/session"
)

func swipeList(m *model, steps int) {
	ev := tea.MouseWheelMsg{X: 4, Y: m.sidebarListY(), Button: tea.MouseWheelDown}
	if steps < 0 {
		ev.Button, steps = tea.MouseWheelUp, -steps
	}
	for range steps {
		updated, _ := m.Update(ev)
		*m = updated.(model)
	}
}

// Space the events apart so edge and tap tests can stop on an exact line.
func dragListDown(m *model, lines int) {
	for range lines {
		m.scrollSidebar(1, m.sidebarScroll.lastWheel.Add(100*time.Millisecond))
	}
}

func TestMobileSwipePace(t *testing.T) {
	m := resized(testModel(), 42, 14)
	now := time.Unix(1000, 0)
	for _, step := range []struct{ delayMS, direction, want int }{
		{0, 1, 1}, {100, 1, 2}, {100, 1, 3}, // Slow drag.
		{12, 1, 4}, {12, 1, 6}, {12, 1, 8}, // Flick.
		{12, -1, 7}, {12, -1, 6}, {12, -1, 4}, // Reverse immediately.
		{200, -1, 3}, // Fine adjustment after stopping.
	} {
		now = now.Add(time.Duration(step.delayMS) * time.Millisecond)
		m.scrollSidebar(step.direction, now)
		if got := m.sidebarScroll.offset; got != step.want {
			t.Fatalf("scroll offset %d, want %d after %+v", got, step.want, step)
		}
	}
}

func TestMobileSwipeScrollsWithoutSelecting(t *testing.T) {
	m := resized(testModel(), 42, 21)
	m.chat().Scroll = 4
	before := plainRows(m)
	swipeList(&m, 1)
	after := plainRows(m)
	top, bottom := m.sidebarListY(), m.newChatAction().y
	if !slices.Equal(before[:top], after[:top]) || !slices.Equal(before[bottom:], after[bottom:]) ||
		!slices.Equal(before[top+1:bottom], after[top:bottom-1]) || !strings.Contains(after[bottom-1], m.chats[1].Title) {
		t.Fatalf("first scroll should move just the list by one line:\n%s", strings.Join(after, "\n"))
	}
	swipeList(&m, 10)
	last := plainRows(m)
	if !strings.Contains(last[bottom-2], m.chats[2].Title) || strings.Contains(strings.Join(last, "\n"), m.chat().Title) {
		t.Fatalf("could not scroll past the selected chat to the end:\n%s", strings.Join(last, "\n"))
	}
	swipeList(&m, 1)
	if !slices.Equal(last, plainRows(m)) {
		t.Fatal("scrolled past the last chat")
	}
	swipeList(&m, -10)
	if !slices.Equal(before, plainRows(m)) || m.selected != 0 || m.focus != focusSidebar ||
		m.chat().Scroll != 4 || !m.chats[1].Unread || len(m.outbox) != 0 {
		t.Fatal("browsing changed selection, read state, transcript position or server preferences")
	}

	m = resized(m, 42, 36)
	swipeList(&m, 3)
	if m.selected != 0 || len(m.outbox) != 0 {
		t.Fatal("swiping a list that already fits should do nothing")
	}
}

func TestMobileSwipeClipsTapTargets(t *testing.T) {
	m := resized(testModel(), 42, 20)
	top, bottom := m.sidebarListY(), m.newChatAction().y
	tap := func(y int) model {
		tapped := m
		tapped.chats = slices.Clone(m.chats)
		click(&tapped, 4, y)
		return tapped
	}
	dragListDown(&m, 2)
	if !strings.Contains(plainRows(m)[bottom-1], m.chats[1].Title) {
		t.Fatal("expected a title just above New chat")
	}
	for _, y := range []int{bottom - 2, bottom - 1} {
		if got := tap(y); got.focus != focusComposer || got.selected != 1 {
			t.Fatalf("tap at %d missed the partially visible chat", y)
		}
	}
	if !tap(bottom).form.open {
		t.Fatal("the bottom chat covered New chat")
	}
	dragListDown(&m, 2)
	if !strings.Contains(plainRows(m)[top], m.chat().Title) || tap(top-1).focus != focusSearch {
		t.Fatal("the top chat covered Search")
	}
	for _, y := range []int{top, top + 1} {
		if got := tap(y); got.focus != focusComposer || got.selected != 0 {
			t.Fatalf("tap at %d missed the first chat", y)
		}
	}
	if got := tap(top + 3); got.focus != focusSidebar {
		t.Fatal("tapping the scrolled Recent heading opened a chat")
	}
}

func TestMobileSwipeKeepsPlaceWhenReturningFromChat(t *testing.T) {
	m := resized(testModel(), 42, 21)
	dragListDown(&m, 6)
	before := plainRows(m)
	y := m.newChatAction().y - 3
	if !strings.Contains(before[y], m.chats[3].Title) {
		t.Fatalf("expected a chat in the middle of the scrolled list:\n%s", strings.Join(before, "\n"))
	}
	click(&m, 4, y)
	if m.focus != focusComposer || m.selected != 3 {
		t.Fatal("tap missed the scrolled chat")
	}
	click(&m, 4, 1)
	if m.focus != focusSidebar || !strings.Contains(plainRows(m)[y], m.chat().Title) {
		t.Fatal("returning to the chat list moved the tapped row")
	}
}

func TestMobileSwipeReflectsChanges(t *testing.T) {
	m := resized(testModel(), 42, 20)
	swipeList(&m, 2)
	before := plainRows(m)
	if !slices.Equal(before, plainRows(m)) {
		t.Fatal("redrawing changed the scrolled rows")
	}
	added := &session.Chat{ID: 5, PinNumber: 2, Title: "Newly pinned"}
	updated, _ := m.Update(session.Event{Kind: session.Created, Chat: added})
	m = updated.(model)
	if !strings.Contains(strings.Join(plainRows(m), "\n"), added.Title) {
		t.Fatal("new chat missing from the scrolled list")
	}
	swipeList(&m, 1)
	updated, _ = m.Update(session.Event{Kind: session.Deleted, ID: added.ID})
	m = updated.(model)
	if strings.Contains(strings.Join(plainRows(m), "\n"), added.Title) {
		t.Fatal("deleted chat left in the scrolled list")
	}
	swipeList(&m, 1)
	m = resized(m, 32, 10)
	rows := plainRows(m)
	if !strings.Contains(rows[m.sidebarSearchY()], "Search chats") || !strings.Contains(rows[m.paneBottom()], "New chat") {
		t.Fatalf("resize left stale chat positions:\n%s", strings.Join(rows, "\n"))
	}
}

func TestMobileSwipeOnShortScreens(t *testing.T) {
	for height := 7; height <= 16; height++ {
		m := resized(testModel(), 38, height)
		for range 10 {
			visible := false
			for _, row := range m.sidebarRows() {
				if row.height > 0 {
					visible = true
					if row.y < m.sidebarListY() || row.y+row.height > m.newChatAction().y {
						t.Fatalf("height %d has an overlapping tap target: %+v", height, row)
					}
				}
			}
			if !visible {
				t.Fatalf("height %d has no chat to tap:\n%s", height, strings.Join(plainRows(m), "\n"))
			}
			dragListDown(&m, 1)
		}
	}
}

func TestMobileSwipeAndKeyboardNavigation(t *testing.T) {
	m := resized(testModel(), 42, 14)
	swipeList(&m, 10)
	press(&m, "down")
	if m.selected != 1 || !strings.Contains(strings.Join(plainRows(m), "\n"), m.chat().Title) {
		t.Fatal("keyboard navigation did not reveal the next selected chat")
	}
	press(&m, "up")
	if m.selected != 0 || !strings.Contains(strings.Join(plainRows(m), "\n"), "PINNED") {
		t.Fatal("keyboard navigation did not reveal the first section again")
	}
	press(&m, "down")
	press(&m, "/")
	press(&m, "t")
	swipeList(&m, 10)
	if m.focus != focusSearch || m.selected != 1 || !m.chat().Unread || m.searchQuery != "t" ||
		strings.Contains(strings.Join(plainRows(m), "\n"), m.chat().Title) {
		t.Fatal("scrolling search results changed the search or selection")
	}
	press(&m, "e")
	if m.selected != 1 || !strings.Contains(strings.Join(plainRows(m), "\n"), m.chat().Title) {
		t.Fatal("a changed query should reveal the matching selection")
	}
	press(&m, "esc")
	m = resized(m, narrowWidth, 28)
	swipeList(&m, 1)
	if m.selected != 3 {
		t.Fatal("desktop wheel should still move the selection")
	}
}
