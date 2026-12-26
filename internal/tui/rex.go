package tui

import (
	"os"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"moshpit/internal/session"
)

// Track chats independently, but report on the pane's root OSC 7501 record.
// Rex can silence sounds and notifications for sub-agent records.
type rexActivity struct {
	enabled bool
	working map[int]bool
	result  int // Chat whose completion is currently reported.
}

func rexStatus(state ansi.ProgramState, message string) tea.Cmd {
	return tea.Raw(ansi.SetProgramStatus(ansi.ProgramStatus{
		App: "moshpit", State: state, Message: message,
	}))
}

func (a *rexActivity) attach(chats []chat) tea.Cmd {
	if !a.enabled || os.Getenv("TERM_PROGRAM") != "rex" || inTmuxOrScreen() {
		return nil
	}
	// Restore live work without replaying unread results from the snapshot.
	a.working = make(map[int]bool)
	for i := range chats {
		c := &chats[i]
		if c.ParentID == 0 && (c.active() || c.Mailbox != nil) {
			a.working[c.ID] = true
		}
	}
	return a.reset()
}

func (a *rexActivity) reset() tea.Cmd {
	a.result = 0
	if len(a.working) > 0 {
		return rexStatus(ansi.ProgramStateWorking, "")
	}
	return rexStatus(ansi.ProgramStateIdle, "")
}

func (a *rexActivity) update(e session.Event) tea.Cmd {
	if a.working == nil {
		return nil
	}
	switch e.Kind {
	case session.Deleted:
		if !a.working[e.ID] && e.ID != a.result {
			return nil
		}
		delete(a.working, e.ID)
		if e.ID == a.result {
			return a.reset()
		}
	case session.Created, session.Changed:
		c := (*chat)(e.Chat)
		if c.ParentID != 0 {
			return nil
		}
		// Waiting for children and handing off to a queued turn are part
		// of the same task. Ignore deltas, renames and read acknowledgements.
		working := c.active() || c.Mailbox != nil
		if working == a.working[c.ID] {
			return nil
		}
		if working {
			a.working[c.ID] = true
			if len(a.working) == 1 || a.result != 0 {
				return a.reset()
			}
			return nil
		}
		delete(a.working, c.ID)
		if c.Unread && (c.Status == "error" || c.Status == "done" && c.Loop == nil) {
			a.result = c.ID
			name := session.Agents[c.Agent].Name
			if c.Status == "error" {
				return rexStatus(ansi.ProgramStateError, name+" failed · "+c.Title)
			}
			return rexStatus(ansi.ProgramStateDone, name+" finished · "+c.Title)
		}
	default:
		return nil
	}
	// Cancelling or deleting one chat must not dismiss another's result.
	if len(a.working) == 0 && a.result == 0 {
		return a.reset()
	}
	return nil
}
