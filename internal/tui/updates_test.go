package tui

import (
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"moshpit/internal/session"
)

func modelWithUpdates() model {
	m := testModel()
	m.updates = &[session.AgentCount]session.HarnessUpdate{
		session.Claude:      {Status: session.Available, Version: "2.1.356", Latest: "2.1.358", Source: "Native", Command: "claude update"},
		session.Codex:       {Status: session.Current, Version: "0.180.0", Latest: "0.180.0", Source: "Homebrew"},
		session.Pi:          {Status: session.Available, Version: "1.2.0", Latest: "1.11.0", Source: "Homebrew", Command: "brew upgrade --formula pi-coding-agent"},
		session.OMP:         {Status: session.Current, Version: "19.8.14", Latest: "19.8.14", Source: "Homebrew"},
		session.Antigravity: {Status: session.Current, Version: "1.6.4", Latest: "1.6.4", Source: "Native"},
		session.Hermes:      {Status: session.Current, Version: "1.1.1+21.gd6d2733", Source: "Hermes"},
	}
	m.installed[session.OMP], m.installed[session.Hermes], m.installed[session.Antigravity] = true, true, true
	return m
}

func updatePanel(m model) string {
	rows := plainRows(m)
	l := m.updateLayout()
	var lines []string
	for _, row := range rows[l.y : l.y+l.height] {
		lines = append(lines, ansi.Cut(row, l.x, l.x+l.width))
	}
	return strings.Join(lines, "\n")
}

func TestUpdateListShowsOnlyPending(t *testing.T) {
	for _, width := range []int{120, 46, 24} {
		m := resized(modelWithUpdates(), width, 23)
		m.updates[session.Hermes].Status = session.CheckFailed
		m.updates[session.OMP].Status = session.Updated
		m.updates[session.Antigravity].Status = session.Checking
		press(&m, "u")
		list := updatePanel(m)
		if !slices.Equal(m.updateAgents(), []int{session.Claude, session.Pi}) {
			t.Fatal(list)
		}
		for _, hide := range []string{"Notify", "Check only", "Policy", "Codex", "Hermes", "Omp", "Antigravity", "Native", "claude update"} {
			if strings.Contains(list, hide) {
				t.Fatalf("unexpected %s at width %d:\n%s", hide, width, list)
			}
		}
		for _, show := range []string{"Claude", "Pi", "2.1.358", "Recheck"} {
			if !strings.Contains(list, show) {
				t.Fatalf("missing %s at width %d:\n%s", show, width, list)
			}
		}
		if width >= 46 && !strings.Contains(list, "Update all") {
			t.Fatal(list)
		}
		if width >= 68 && (!strings.Contains(list, "r Recheck") || !strings.Contains(list, "a Update all")) {
			t.Fatal(list)
		}
		press(&m, "p")
		if updatePanel(m) != list || len(m.outbox) != 0 {
			t.Fatal("p should not change the updates dialog")
		}
		press(&m, "down")
		if m.updateDialog.agent != session.Pi {
			t.Fatal("did not skip current harness")
		}
		for _, key := range []string{"enter", "esc", "a"} {
			press(&m, key)
			panel := updatePanel(m)
			if strings.Contains(panel, "Homebrew") || strings.Contains(panel, "brew upgrade") || !strings.Contains(panel, "1.11.0") {
				t.Fatalf("unexpected update details at width %d:\n%s", width, panel)
			}
		}
	}
}

func TestHarnessUpdateConfirmation(t *testing.T) {
	m := modelWithUpdates()
	press(&m, "u")
	if !strings.Contains(strings.Join(plainRows(m), "\n"), "Harness updates") || m.updateDialog.agent != session.Claude {
		t.Fatal("did not land on an available update")
	}
	press(&m, "enter")
	if !slices.Equal(m.updateDialog.confirm, []int{session.Claude}) || len(m.outbox) > 0 {
		t.Fatal("first enter should only request confirmation")
	}
	press(&m, "esc")
	if m.updateDialog == nil || len(m.updateDialog.confirm) != 0 || len(m.outbox) > 0 {
		t.Fatal("lost the dialog or applied without confirmation")
	}
	press(&m, "enter")
	press(&m, "enter")
	if len(m.outbox) != 1 || m.outbox[0].Kind != session.ApplyUpdate || m.outbox[0].Agent != session.Claude || m.outbox[0].Text != "2.1.358" {
		t.Fatalf("unexpected install: %+v", m.outbox)
	}
	press(&m, "esc")
	press(&m, "N")
	if !m.showNotifications || m.updateDialog != nil {
		t.Fatal("unread chats no longer accessible")
	}
}

func TestHarnessUpdatesStayOutOfTextFields(t *testing.T) {
	m := modelWithUpdates()
	m.openForm()
	m.customize()
	m.openModelSearch("")
	press(&m, "u")
	if m.form.query != "u" || m.updateDialog != nil {
		t.Fatal("intercepted text in model search")
	}
	m.form.closePicker()
	press(&m, "u")
	if m.updateDialog == nil {
		t.Fatal("expected update screen from harness setup")
	}
	m2, _ := m.Update(tea.PasteMsg{Content: "do not type"})
	m = m2.(model)
	if m.form.picking || m.form.query != "" || m.View().Cursor != nil {
		t.Fatal("edited behind the dialog")
	}
}

func TestNewSessionUpdateBadgeAndTap(t *testing.T) {
	for _, size := range [][2]int{{120, 38}, {80, 24}, {49, 23}, {36, 19}, {24, 8}} {
		m := resized(modelWithUpdates(), size[0], size[1])
		m.openForm()
		before := m.form.combo
		rows := plainRows(m)
		if !strings.Contains(strings.Join(rows, "\n"), "Pi ↑") || !strings.Contains(rows[m.statusY()], "1.11.0") {
			t.Fatalf("missing new session update at %v\n%s", size, strings.Join(rows, "\n"))
		}
		click(&m, m.width/2, m.statusY())
		d := m.updateDialog
		if d == nil || d.agent != session.Pi || !strings.Contains(strings.Join(plainRows(m), "\n"), "Harness updates") {
			t.Fatalf("wrong update target at %v: %+v", size, d)
		}
		l := m.updateLayout()
		click(&m, l.x+l.width*5/6, l.y+l.height-2)
		if !slices.Equal(d.confirm, []int{session.Pi}) || sent(m, session.ApplyUpdate, 0) {
			t.Fatal("tap did not open confirmation")
		}
		l = m.updateLayout()
		click(&m, l.x+l.width/4, l.y+l.height-2)
		l = m.updateLayout()
		click(&m, l.x+l.width-3, l.y)
		if m.updateDialog != nil || m.form.combo != before || !m.form.open || m.form.creating || sent(m, session.ApplyUpdate, 0) {
			t.Fatalf("interrupted setup at %v", size)
		}
		m.form.combo = m.form.recent[2]
		if strings.Contains(plainRows(m)[m.statusY()], "↑") {
			t.Fatal("notice from the previous selection remained visible")
		}
	}
}

func TestHarnessUpdateFooterAndUpdateAll(t *testing.T) {
	for _, width := range []int{120, 46, 24} {
		m := resized(modelWithUpdates(), width, 23)
		row := plainRows(m)[m.statusY()]
		index := strings.Index(row, "u Updates (2)")
		if index < 0 {
			t.Fatal(row)
		}
		x := ansi.StringWidth(row[:index]) + 3
		click(&m, x, m.statusY())
		if m.updateDialog == nil || m.showNotifications {
			t.Fatalf("bad footer hit at width %d", width)
		}
		l := m.updateLayout()
		click(&m, l.x+2, l.itemY(1))
		if m.updateDialog.agent != session.Pi {
			t.Fatal("wrong harness after tap")
		}
		click(&m, l.x+l.width/2, l.y+l.height-2)
		l = m.updateLayout()
		if len(m.outbox) > 0 || !strings.Contains(updatePanel(m), "Update all") {
			t.Fatal("tap did not review the batch before installing")
		}
		click(&m, l.x+l.width*3/4, l.y+l.height-2)
		if len(m.outbox) != 2 || m.outbox[0].Agent != session.Claude || m.outbox[1].Agent != session.Pi {
			t.Fatalf("unexpected batch: %+v", m.outbox)
		}
		press(&m, "r")
		if !sent(m, session.CheckUpdates, 0) {
			t.Fatal("refresh missing")
		}
		press(&m, "esc")
		click(&m, 2, m.statusY())
		if !m.showNotifications {
			t.Fatal("unread click lost")
		}
	}
}

func TestUpdateEventsKeepSetupAndInvalidateStaleConfirmation(t *testing.T) {
	m := modelWithUpdates()
	m.openForm()
	m.customize()
	m.openPicker()
	picker := strings.Join(plainRows(m), "\n")
	if !strings.Contains(picker, "Pi ↑ 1.11.0") || !strings.Contains(picker, "Claude Code ↑ 2.1.358") {
		t.Fatal(picker)
	}
	press(&m, "u")
	press(&m, "enter")
	updates := *m.updates
	updates[session.Pi] = session.HarnessUpdate{Status: session.Updated, Version: "1.11.0"}
	m.catalog[session.Pi] = catalogReady
	installed := m.installed
	installed[session.Claude] = false
	m.apply(session.Event{Kind: session.Updates, Updates: &updates, Installed: installed})
	if len(m.updateDialog.confirm) != 0 || m.catalog[session.Pi] != catalogIdle || m.updateBadge(session.Pi) != "" || m.updateBadge(session.Claude) != "" {
		t.Fatal("stale update")
	}
	press(&m, "enter")
	if sent(m, session.ApplyUpdate, 0) {
		t.Fatal("applied a stale update")
	}
	press(&m, "esc")
	if !m.form.picking || m.harnesses()[m.form.choice] != session.Pi || m.form.agent != session.Pi {
		t.Fatal("lost the selected harness when the installed list changed")
	}
}

func TestUpdateAllConfirmsOnlyEligibleReleases(t *testing.T) {
	m := modelWithUpdates()
	m.updates[session.OMP] = session.HarnessUpdate{Status: session.Available, Latest: "1.0.1", Detail: "Use the original installer."}
	m.updates[session.Hermes] = session.HarnessUpdate{Status: session.WaitingForIdle, Latest: "2.3.4", Command: "hermes update --yes"}
	m.updates[session.Antigravity] = session.HarnessUpdate{Status: session.Installing, Latest: "1.7.0", Command: "agy update"}
	m.updates[session.OpenCode] = session.HarnessUpdate{Status: session.Available, Latest: "1.9.4", Command: "opencode upgrade"}
	press(&m, "u")
	press(&m, "down")
	press(&m, "down")
	if m.updateDialog.agent != session.OMP {
		t.Fatal(updatePanel(m))
	}
	press(&m, "a")
	press(&m, "a")
	press(&m, "r")
	if len(m.outbox) != 0 || !slices.Equal(m.updateDialog.confirm, []int{session.Claude, session.Pi}) {
		t.Fatalf("queued before review: %+v", m.outbox)
	}
	review := updatePanel(m)
	if !strings.Contains(review, "Update all (2)?") || !strings.Contains(review, "2.1.358") || strings.Contains(review, "claude update") || strings.Contains(review, "Omp") || strings.Contains(review, "Hermes") {
		t.Fatal(review)
	}
	press(&m, "down")
	if review = updatePanel(m); !strings.Contains(review, "1.11.0") || strings.Contains(review, "brew upgrade") {
		t.Fatal(review)
	}
	press(&m, "esc")
	if len(m.outbox) != 0 || m.updateDialog == nil || len(m.updateDialog.confirm) > 0 {
		t.Fatal("cancel should return to list")
	}
	press(&m, "a")
	press(&m, "enter")
	want := []session.Command{{Kind: session.ApplyUpdate, Agent: session.Claude, Text: "2.1.358"}, {Kind: session.ApplyUpdate, Agent: session.Pi, Text: "1.11.0"}}
	if len(m.outbox) != len(want) {
		t.Fatal(m.outbox)
	}
	for i, c := range want {
		if got := m.outbox[i]; got.Kind != c.Kind || got.Agent != c.Agent || got.Text != c.Text {
			t.Fatalf("unexpected request %+v", got)
		}
	}
	m.outbox = nil
	updates := *m.updates
	updates[session.Claude].Status = session.Installing
	updates[session.Pi].Status = session.WaitingForIdle
	m.apply(session.Event{Kind: session.Updates, Updates: &updates, Installed: m.installed})
	press(&m, "a")
	if len(m.updateDialog.confirm) > 0 || len(m.outbox) > 0 || strings.Contains(updatePanel(m), "Update all") {
		t.Fatal("offered a second install")
	}
}

func TestUpdateSelectionAndEmptyStates(t *testing.T) {
	m := modelWithUpdates()
	m.openForm()
	m.form.combo = m.form.recent[2] // Codex is current.
	m.outbox = nil
	press(&m, "u")
	if m.updateDialog.agent != session.Claude {
		t.Fatal("current harness should not be selected")
	}
	emit := func(agent int, status session.UpdateStatus) {
		next := *m.updates
		next[agent].Status = status
		m.apply(session.Event{Kind: session.Updates, Updates: &next, Installed: m.installed})
	}
	emit(session.Claude, session.Updated)
	if m.updateDialog.agent != session.Pi || strings.Contains(updatePanel(m), "Claude") {
		t.Fatal(updatePanel(m))
	}
	emit(session.Pi, session.Updated)
	if m.updateDialog.agent != -1 || !strings.Contains(updatePanel(m), "No updates available") {
		t.Fatal(updatePanel(m))
	}
	for _, k := range []string{"a", "enter", "down", "p", "up"} {
		press(&m, k)
	}
	if len(m.outbox) != 0 {
		t.Fatalf("unexpected action on empty list: %+v", m.outbox)
	}
	press(&m, "r")
	if !sent(m, session.CheckUpdates, 0) {
		t.Fatal("cannot recheck empty list")
	}
	emit(session.Pi, session.Checking)
	if !strings.Contains(updatePanel(m), "Checking for updates") {
		t.Fatal(updatePanel(m))
	}
	emit(session.Pi, session.CheckFailed)
	if strings.Contains(updatePanel(m), "No updates available") || !strings.Contains(updatePanel(m), "could not be checked") {
		t.Fatal(updatePanel(m))
	}
	emit(session.Pi, session.Available)
	if m.updateDialog.agent != session.Pi {
		t.Fatal(updatePanel(m))
	}
	press(&m, "a")
	press(&m, "enter")
	if got := m.outbox[len(m.outbox)-1]; got.Kind != session.ApplyUpdate || got.Agent != session.Pi {
		t.Fatal(got)
	}
}

func TestUpdateAllInvalidatesChangedRelease(t *testing.T) {
	m := modelWithUpdates()
	press(&m, "u")
	press(&m, "a")
	next := *m.updates
	next[session.Pi].Latest = "1.11.1"
	m.apply(session.Event{Kind: session.Updates, Updates: &next, Installed: m.installed})
	if len(m.updateDialog.confirm) != 0 || !strings.Contains(updatePanel(m), "Updates changed") {
		t.Fatal("stale confirmation remained active")
	}
	press(&m, "enter")
	if len(m.outbox) != 0 {
		t.Fatal("installed after the release changed")
	}
}
