package tui

import (
	"strings"
	"testing"

	"moshpit/internal/session"
)

func TestNewSessionFastMode(t *testing.T) {
	for _, agent := range []int{session.Claude, session.Codex} {
		t.Run(session.Agents[agent].Name, func(t *testing.T) {
			m := testModel()
			m.catalog[agent] = catalogIdle
			m.chats = []chat{{ID: 1, Agent: agent, Model: "quick", Thinking: "high", Speed: session.Fast}}
			m.fastDefaults[agent] = true
			m.openForm()
			if !sent(m, session.Discover, 0) {
				t.Fatal("expected speed discovery for a recent model")
			}
			m.apply(session.Event{Kind: session.Catalog, Agent: agent, Models: []string{"quick"}, FastModels: []string{"quick"}})
			l := m.welcomeLayout()
			row := plainRows(m)[l.fast]
			if !strings.Contains(row, "Fast mode") || !strings.Contains(row, "[x]") || !m.fastSelected() {
				t.Fatalf("missing saved Fast choice: %q", row)
			}
			press(&m, "down")
			press(&m, "enter")
			if m.form.field != fastField {
				t.Fatal("expected Fast mode after Harness")
			}
			press(&m, "space")
			if m.fastSelected() || !strings.Contains(plainRows(m)[l.fast], "[ ]") {
				t.Fatal("Space did not uncheck Fast mode")
			}
			off := m
			pressStart(&off)
			if req := off.outbox[len(off.outbox)-1]; req.Kind != session.Create || req.Speed != session.Standard || !req.RememberSpeed {
				t.Fatalf("unchecked speed: %+v", req)
			}
			press(&m, "enter")
			if !m.fastSelected() || m.form.creating {
				t.Fatal("Enter should toggle Fast mode without creating a session")
			}
			press(&m, "+")
			press(&m, "esc")
			pressStart(&m)
			req := m.outbox[len(m.outbox)-1]
			if req.Kind != session.Create || req.Agent != agent || req.Model != "quick" || req.Speed != session.Fast || !req.RememberSpeed || req.Thinking != "high" || req.Worktree {
				t.Fatalf("wrong Fast request after Cancel: %+v", req)
			}
		})
	}
}

func TestFastChoiceFollowsHarness(t *testing.T) {
	for _, first := range []int{session.Codex, session.Claude} {
		t.Run(session.Agents[first].Name, func(t *testing.T) {
			other := session.Claude
			if first == session.Claude {
				other = session.Codex
			}
			initial := session.Event{State: &session.State{
				Projects: []session.Project{{Name: "repo", Path: "/repo"}},
				Chats: []session.Chat{
					{ID: 3, Agent: first, Model: "one", Draft: "a"},
					{ID: 2, Agent: other, Model: "one", Draft: "b"},
					{ID: 1, Agent: first, Model: "two", Draft: "c"},
				},
			}}
			initial.Installed[first], initial.Installed[other] = true, true
			initial.State.FastDefaults[first] = true
			m := newModel("/repo", initial, testTheme())
			m.width, m.height = 120, 38
			m.openForm()
			for _, agent := range []int{first, other} {
				m.apply(session.Event{Kind: session.Catalog, Agent: agent, Models: []string{"one", "two", "slow"}, FastModels: []string{"one", "two"}})
			}
			if !m.fastSelected() {
				t.Fatal("saved speed was lost on attach")
			}
			m.selectRecent(1)
			if m.fastSelected() {
				t.Fatal("a matching model name must not carry Fast to another harness")
			}
			m.selectRecent(2)
			if !m.fastSelected() {
				t.Fatal("another compatible model should use the same harness default")
			}
			m.customize()
			m.openModelSearch("slow")
			press(&m, "enter")
			pressApply(&m)
			if m.fastSelected() {
				t.Fatal("incompatible model inherited Fast")
			}
			m.customize()
			m.openModelSearch("two")
			press(&m, "enter")
			pressApply(&m)
			if !m.fastSelected() {
				t.Fatal("browsing an incompatible model forgot the Fast choice")
			}
			m.form.field = fastField
			press(&m, "space")
			m.selectRecent(1)
			m.selectRecent(0)
			if m.fastSelected() {
				t.Fatal("switching models overwrote a manual opt-out")
			}
			m.openForm()
			if !m.fastSelected() {
				t.Fatal("an unsubmitted form changed the saved preference")
			}
			m.apply(session.Event{Kind: session.FastDefaults, FastDefaults: [session.AgentCount]bool{session.Codex: true, session.Claude: true}})
			m.selectRecent(1)
			if m.fastSelected() {
				t.Fatal("another terminal changed a form already being edited")
			}
			m.openForm()
			m.selectRecent(1)
			if !m.fastSelected() {
				t.Fatal("the next form missed the updated defaults")
			}
		})
	}
}

func TestSavedFastWaitsForModelCheck(t *testing.T) {
	for _, result := range []string{"supported", "unsupported", "partial", "failed"} {
		t.Run(result, func(t *testing.T) {
			m := testModel()
			m.chats = []chat{{ID: 1, Agent: session.Claude, Model: "Opus"}}
			m.fastDefaults[session.Claude] = true
			m.catalog[session.Claude] = catalogIdle
			m.openForm()
			pressStart(&m)
			if !m.form.waitingForFast || sent(m, session.Create, 0) || !strings.Contains(strings.Join(plainRows(m), "\n"), "Checking Fast mode") {
				t.Fatal("Start should wait for the saved Fast choice to be checked")
			}
			m.apply(session.Event{Kind: session.Catalog, Agent: session.Codex, Models: []string{"other"}})
			if sent(m, session.Create, 0) {
				t.Fatal("a response for another harness triggered creation")
			}
			e := session.Event{Kind: session.Catalog, Agent: session.Claude, Models: []string{"opus-id"}, ModelAliases: map[string]string{"opus": "opus-id"}}
			want := session.Standard
			switch result {
			case "supported":
				e.FastModels, want = e.Models, session.Fast
			case "partial":
				e.FastModels, e.Notice = e.Models, "incomplete catalog"
			case "failed":
				e = session.Event{Kind: session.Failure, Failed: &session.Command{Kind: session.Discover, Agent: session.Claude}}
			}
			m.outbox = nil
			m.apply(e)
			m.apply(e)
			if len(m.outbox) != 1 || m.outbox[0].Kind != session.Create || m.outbox[0].Speed != want ||
				m.outbox[0].RememberSpeed != (result == "supported") || m.form.waitingForFast {
				t.Fatalf("unexpected creation: %+v", m.outbox)
			}
		})
	}
}

func TestFastModeOnlyForSupportedModels(t *testing.T) {
	m := testModel()
	m.openForm()
	m.apply(session.Event{Kind: session.Catalog, Agent: session.Codex, Models: []string{"gpt-test"}, FastModels: []string{"gpt-test"}})
	m.apply(session.Event{Kind: session.Catalog, Agent: session.Claude, Models: []string{"Sonnet", "Opus"}, FastModels: []string{"Opus"}})
	l := m.welcomeLayout()
	if strings.Contains(plainRows(m)[l.fast], "Fast") {
		t.Fatal("Pi offered Fast mode")
	}
	press(&m, "down")
	press(&m, "right")
	if row := plainRows(m)[l.fast]; !strings.Contains(row, "Use Opus") {
		t.Fatalf("missing supported model hint: %q", row)
	}
	click(&m, l.x+2, l.fast)
	press(&m, "down")
	if m.fastSelected() || m.form.field != worktreeField {
		t.Fatal("unavailable Fast mode should be skipped")
	}
	press(&m, "up")
	press(&m, "right")
	click(&m, l.x+2, l.fast)
	if !m.fastSelected() {
		t.Fatal("failed to enable Fast mode for Codex")
	}
	press(&m, "up")
	press(&m, "left")
	if m.fastSelected() {
		t.Fatal("different harness inherited Fast mode")
	}
	press(&m, "+")
	m.openModelSearch("Opus")
	press(&m, "enter")
	pressApply(&m)
	click(&m, l.x+2, l.fast)
	if !m.fastSelected() || m.selectedModel() != "Opus" {
		t.Fatal("expected Fast mode for the newly selected Claude model")
	}
	press(&m, "+")
	m.openModelSearch("Sonnet")
	press(&m, "enter")
	pressApply(&m)
	pressStart(&m)
	if req := m.outbox[len(m.outbox)-1]; req.Speed != session.Standard || req.RememberSpeed || req.Model != "Sonnet" {
		t.Fatalf("model change kept Fast mode: %+v", req)
	}
}

func TestFastAndWorktreeTapTargets(t *testing.T) {
	for _, size := range [][2]int{{120, 38}, {70, 8}, {44, 37}, {39, 27}, {32, 13}, {24, 8}} {
		m := resized(testModel(), size[0], size[1])
		m.openForm()
		m.apply(session.Event{Kind: session.Catalog, Agent: session.Codex, Models: []string{"gpt-test"}, FastModels: []string{"gpt-test"}})
		m.selectRecent(2)
		l := m.welcomeLayout()
		if !strings.Contains(plainRows(m)[l.fast], "Fast") || !strings.Contains(plainRows(m)[l.worktree], "Worktree") {
			t.Fatalf("missing controls at %v\n%s", size, strings.Join(plainRows(m), "\n"))
		}
		right := l.x + l.width - 1
		if l.fast == l.worktree {
			right = l.x + l.checkboxSplit() - 1
		}
		for _, x := range []int{l.x, right} {
			tap := m
			click(&tap, x, l.fast)
			if !tap.fastSelected() || tap.form.worktree || tap.form.picking || tap.View().Cursor != nil {
				t.Fatalf("Fast tap at %v, x=%d: %+v", size, x, tap.form)
			}
			click(&tap, l.x+l.width-1, l.worktree)
			click(&tap, l.x+l.width-1, l.footer)
			if req := tap.outbox[len(tap.outbox)-1]; req.Kind != session.Create || req.Speed != session.Fast || !req.Worktree {
				t.Fatalf("tap at %v: %+v", size, req)
			}
		}
	}
}

func TestFastChatChangesModel(t *testing.T) {
	m := testModel()
	m.openSelectedChat()
	m.chat().Speed = session.Fast
	if !strings.Contains(strings.Join(plainRows(m), "\n"), "gpt-test · Fast") {
		t.Fatal("missing fast indicator in chat header")
	}
	if rows := plainRows(resized(m, 28, 21)); !strings.Contains(strings.Join(rows[:4], "\n"), "↯") {
		t.Fatal("missing compact Fast indicator")
	}
	m.openChatModels()
	m.apply(session.Event{Kind: session.Catalog, Agent: session.Codex, Models: []string{"gpt-first", "gpt-test"}, FastModels: []string{"gpt-test"}})
	m.choose(0)
	if req := m.outbox[len(m.outbox)-1]; req.Kind != session.SetModel || req.Model != "gpt-first" || req.Speed != session.Standard {
		t.Fatalf("incompatible model should clear Fast: %+v", req)
	}
}

func TestSlashFast(t *testing.T) {
	for _, index := range []int{0, 1} {
		m := testModel()
		m.selected = index
		m.openSelectedChat()
		c := m.chat()
		m.apply(session.Event{Kind: session.Catalog, Agent: c.Agent, Models: []string{c.Model}, FastModels: []string{c.Model}})
		pasteDraft(&m, "/fa")
		press(&m, "tab")
		if c.Draft != "/fast" || m.completion != nil || sent(m, session.ToggleFast, c.ID) {
			t.Fatal("completing /fast should only fill the draft")
		}
		for _, speed := range []session.Speed{session.Fast, session.Standard} {
			if speed == session.Standard {
				pasteDraft(&m, "/fast")
			}
			m.outbox = nil
			press(&m, "enter")
			if len(m.outbox) != 2 || m.outbox[0].Kind != session.ToggleFast || !m.outbox[0].RememberSpeed || m.outbox[0].ID != c.ID ||
				m.outbox[0].Model != c.Model || m.outbox[1].Kind != session.Preferences || m.outbox[1].Draft == nil || m.outbox[1].Draft.Text != "" {
				t.Fatalf("/fast should only toggle speed and clear the draft: %+v", m.outbox)
			}
			changed := session.Chat(*c)
			changed.Speed, changed.Messages = speed, nil
			m.apply(session.Event{Kind: session.Changed, Chat: &changed})
			want := "off"
			if speed == session.Fast {
				want = "on"
			}
			if c.active() {
				want = "Fast " + want + " next turn"
			} else {
				want = "Fast mode " + want
			}
			if c.Speed != speed || c.Draft != "" || m.focus != focusComposer || !strings.Contains(plainRows(m)[m.statusY()], want) {
				t.Fatalf("unexpected speed %q or status %q, want %q", c.Speed, plainRows(m)[m.statusY()], want)
			}
		}
	}
}

func TestSlashFastDiscoversRestoredModel(t *testing.T) {
	m := testModel()
	m.selected = 1
	m.openSelectedChat()
	c := m.chat()
	c.Model, c.ProjectPath = "Opus", "/git/website"
	m.catalog[c.Agent] = catalogIdle
	pasteDraft(&m, "/fast")
	m.outbox = nil
	press(&m, "enter")
	if len(m.outbox) != 2 || m.outbox[0].Kind != session.Discover || m.outbox[0].Path != c.ProjectPath || c.Draft != "" {
		t.Fatalf("expected discovery for the current project: %+v", m.outbox)
	}
	pasteDraft(&m, "next prompt")
	press(&m, "enter")
	if sent(m, session.Prompt, c.ID) || c.Draft != "next prompt" {
		t.Fatal("the next prompt overtook the pending change")
	}
	m.selected = 0
	m.openSelectedChat()
	m.outbox = nil
	m.apply(session.Event{Kind: session.Catalog, Agent: c.Agent, Models: []string{"claude-opus"}, FastModels: []string{"claude-opus"},
		ModelAliases: map[string]string{"opus": "claude-opus"}})
	if len(m.outbox) != 1 || !sent(m, session.ToggleFast, c.ID) || m.outbox[0].Model != "Opus" || len(m.pendingFast) != 0 {
		t.Fatalf("expected the original chat and alias to be preserved: %+v", m.outbox)
	}
}

func TestSlashFastUnavailable(t *testing.T) {
	m := resized(testModel(), 38, 21)
	m.openSelectedChat()
	c := m.chat()
	c.ApprovalMode = session.NoApprovals
	m.apply(session.Event{Kind: session.Catalog, Agent: c.Agent, Models: []string{c.Model, "other"}, FastModels: []string{"other"}})
	pasteDraft(&m, "/fast")
	press(&m, "enter")
	if sent(m, session.ToggleFast, c.ID) || sent(m, session.Prompt, c.ID) || !strings.Contains(plainRows(m)[m.statusY()], "/model") {
		t.Fatalf("unsupported model: notice %q, commands %+v", m.notice, m.outbox)
	}
	m.installed[c.Agent] = false
	c.Speed = session.Fast
	pasteDraft(&m, "/fast")
	press(&m, "enter")
	if !sent(m, session.ToggleFast, c.ID) || sent(m, session.Discover, 0) {
		t.Fatal("turning Fast off shouldn't require checking the CLI")
	}
}

func TestSlashFastCancelsPendingCheck(t *testing.T) {
	for _, reason := range []string{"toggle again", "model changed", "speed changed", "lookup failed"} {
		t.Run(reason, func(t *testing.T) {
			m := testModel()
			m.openSelectedChat()
			c := m.chat()
			pasteDraft(&m, "/fast")
			press(&m, "enter")
			if !m.pendingFast[c.ID] || !sent(m, session.Discover, 0) {
				t.Fatal("expected a model check")
			}
			m.outbox = nil
			switch reason {
			case "toggle again":
				pasteDraft(&m, "/fast")
				press(&m, "enter")
			case "model changed", "speed changed":
				other := session.Chat(*c)
				other.Messages = nil
				if reason == "model changed" {
					other.Model = "gpt-first"
				} else {
					other.Speed = session.Fast
				}
				m.apply(session.Event{Kind: session.Changed, Chat: &other})
			case "lookup failed":
				m.apply(session.Event{Kind: session.Failure, Failed: &session.Command{Kind: session.Discover, Agent: c.Agent}, Notice: "lookup failed"})
			}
			if m.pendingFast[c.ID] {
				t.Fatal("pending change should be cleared")
			}
			m.apply(session.Event{Kind: session.Catalog, Agent: c.Agent, Models: []string{c.Model}, FastModels: []string{c.Model}})
			if sent(m, session.ToggleFast, c.ID) || sent(m, session.Prompt, c.ID) {
				t.Fatal("late discovery must not change speed or start a turn")
			}
		})
	}
}

func TestSlashFastNativeCommand(t *testing.T) {
	m := testModel()
	m.selected = 2 // Pi can define its own /fast.
	m.openSelectedChat()
	pasteDraft(&m, "/fa")
	if m.completion != nil {
		t.Fatal("Moshpit should only advertise /fast for Claude and Codex")
	}
	m.apply(session.Event{Kind: session.Commands, ID: m.chat().ID, Commands: []session.SlashCommand{{Name: "fast"}}})
	press(&m, "tab")
	press(&m, "enter")
	if last := m.outbox[len(m.outbox)-1]; last.Kind != session.Prompt || last.Text != "/fast" {
		t.Fatalf("expected Pi's native command, got %+v", last)
	}
}
