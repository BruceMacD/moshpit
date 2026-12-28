package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"moshpit/internal/session"
)

func exampleUsage() *session.Usage {
	return &session.Usage{
		Turn:    &session.Tokens{Total: 15740, Input: new(int64(14261)), Output: new(int64(1479)), CacheRead: new(int64(12122)), CacheWrite: new(int64(218)), Reasoning: new(int64(181))},
		Total:   &session.Tokens{Total: 1178901, Input: new(int64(1020001)), Output: new(int64(158900)), CacheRead: new(int64(590000)), CacheWrite: new(int64(7321)), Reasoning: new(int64(42000))},
		Context: &session.ContextUsage{Used: 13928, Size: 200000},
		Cost:    &session.Cost{Currency: "USD", Amount: 0.04236},
	}
}

func receiveUsageReport(m *model, u *session.Usage) {
	c := m.chat()
	m.apply(session.Event{Kind: session.UsageReported, ID: c.ID, Report: &session.UsageReport{After: len(c.Messages), Usage: u}})
}

func TestUsageCommand(t *testing.T) {
	m := testModel()
	m.openSelectedChat()
	c := m.chat()
	original := len(c.Messages)
	c.Usage = exampleUsage()
	if strings.Contains(strings.Join(plainRows(m), "\n"), "1,178,901") {
		t.Fatal("usage shown before the command")
	}
	pasteDraft(&m, "/us")
	if m.completion == nil || m.completion.matches[0].value != "/usage" {
		t.Fatalf("missing /usage completion: %+v", m.completion)
	}
	press(&m, "tab")
	m.outbox = nil
	press(&m, "enter")
	if len(m.outbox) != 2 || m.outbox[0].Kind != session.ReportUsage || m.outbox[0].ID != c.ID ||
		m.outbox[1].Kind != session.Preferences || m.outbox[1].Draft == nil || m.outbox[1].Draft.Text != "" {
		t.Fatalf("expected one usage request and a cleared draft: %+v", m.outbox)
	}
	receiveUsageReport(&m, c.Usage)
	if m.dialogOpen() || m.View().Cursor == nil || c.Scroll != session.Latest || c.Draft != "" || len(c.Messages) != original || c.Status != "working" {
		t.Fatal("usage should keep the running chat and composer active")
	}
	view := strings.Join(plainRows(m), "\n")
	for _, s := range []string{"/usage", "Latest turn", "Chat", "15,740", "1,178,901", "Cache read", "Cache write", "Reasoning", "13,928 / 200,000", "7%", "$0.0424"} {
		if !strings.Contains(view, s) {
			t.Errorf("report missing %q\n%s", s, view)
		}
	}
	if strings.Contains(view, "Esc Close") || strings.Contains(view, "[ Close ]") {
		t.Fatal("report took over the chat")
	}
	pasteDraft(&m, "next question")
	if m.chat().Draft != "next question" {
		t.Fatal("composer lost focus")
	}
}

func TestUsageStaysBetweenTurns(t *testing.T) {
	m := testModel()
	m.openSelectedChat()
	m.chat().Messages = []session.Message{{Role: "user", Text: "first"}, {Role: "agent", Text: "Hel"}}
	receiveUsageReport(&m, exampleUsage())
	m.transcriptLines() // Prime the incremental layout cache before the next text delta.
	change(&m, 0, "working", session.Message{Role: "agent", Text: "lo"})
	if m.chat().Messages[1].Text != "Hello" {
		t.Fatal("usage split the streamed reply")
	}
	m.transcriptLines()
	change(&m, 0, "working", session.Message{Role: "user", Text: "second"}, session.Message{Role: "result", Text: "hidden"})
	receiveUsageReport(&m, &session.Usage{Total: &session.Tokens{Total: 2300000}})
	m.transcriptLines()
	change(&m, 0, "done", session.Message{Role: "agent", Text: "Finished"})
	for _, w := range []int{120, 32, 80} {
		m = resized(m, w, 30)
		var text strings.Builder
		for _, line := range m.transcriptLines() {
			if strings.Contains(line.text, "/usage") && line.role != "user" {
				t.Fatal("usage command should look like a user turn")
			}
			text.WriteString(line.text + "\n")
		}
		got := text.String()
		if strings.Count(got, "/usage") != 2 {
			t.Fatalf("expected two reports in %s", got)
		}
		for _, s := range []string{"Hello", "/usage", "1,178,901", "second", "/usage", "2,300,000", "Finished"} {
			_, rest, ok := strings.Cut(got, s)
			if !ok {
				t.Fatalf("missing or misplaced %q\n%s", s, text.String())
			}
			got = rest
		}
	}
}

func TestUsageMobile(t *testing.T) {
	for _, w := range []int{24, 32, 40} {
		m := resized(testModel(), w, 12)
		m.openSelectedChat()
		receiveUsageReport(&m, exampleUsage())
		var seen strings.Builder
		for range 30 {
			for _, row := range plainRows(m) {
				if ansi.StringWidth(row) != w {
					t.Fatalf("overflow at %d columns: %q", w, row)
				}
				seen.WriteString(row + "\n")
			}
			if m.chat().Scroll == 0 {
				break
			}
			updated, _ := m.Update(tea.MouseWheelMsg{X: 4, Y: 6, Button: tea.MouseWheelUp})
			m = updated.(model)
		}
		for _, value := range []string{"/usage", "15,740", "1,178,901", "$0.0424"} {
			if !strings.Contains(seen.String(), value) {
				t.Errorf("missing %q on a %d-column screen", value, w)
			}
		}
		if m.chat().Scroll != 0 || m.dialogOpen() {
			t.Fatal("usage should scroll with the rest of the conversation")
		}
	}
}

func TestUsageBeforeFirstPrompt(t *testing.T) {
	m := testModel()
	m.selected = 2
	m.openSelectedChat()
	receiveUsageReport(&m, nil)
	if !strings.Contains(strings.Join(plainRows(m), "\n"), "No usage reported yet.") {
		t.Fatal("no empty report")
	}
	change(&m, 2, "working", session.Message{Role: "user", Text: "start here"})
	receiveUsageReport(&m, &session.Usage{Total: &session.Tokens{Total: 5000}, Cost: &session.Cost{Currency: "EUR", Amount: 0.00001}})
	view := strings.Join(plainRows(m), "\n")
	if !strings.Contains(view, "5,000") || !strings.Contains(view, "<EUR 0.0001") || strings.Contains(view, "Input") || strings.Contains(view, "Context") || strings.Count(view, "/usage") != 2 {
		t.Fatalf("wrong partial reports:\n%s", view)
	}
}
