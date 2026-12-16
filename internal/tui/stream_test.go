package tui

import (
	"pit/internal/session"
	"strings"
	"testing"
)

func BenchmarkStreamingView(b *testing.B) {
	m := testModel()
	m.chat().Messages = nil
	m.width, m.height = 120, 38
	m.focus = focusComposer
	for range 500 {
		m.chat().Messages = append(m.chat().Messages, session.Message{Role: "user", Text: "Check the build."}, session.Message{Role: "agent", Text: "The build passed. Here is the code.\n```go\nconst x = 1\n```"})
	}
	m.chat().Messages = append(m.chat().Messages, session.Message{Role: "agent"})
	m.View()
	text := strings.Repeat("A streamed response. ", 100)
	b.ReportAllocs()
	for i := 0; b.Loop(); i++ {
		m.chat().Messages[1000].Text = text[:1000+i%1000]
		m.View()
	}
}

func TestEmptyWorkspaceAndModelChoices(t *testing.T) {
	m := resized(welcome("/workspace/score"), 80, 24)
	if len(m.chats) != 0 || len(m.projects) != 1 || len(m.favorites) != 0 || m.projects[0].Name != "score" || m.Init() == nil {
		t.Fatal("unexpected initial state")
	}

	m.openForm()
	m.form.agent = session.Pi
	m.apply(session.Event{Kind: session.Catalog, Agent: session.Pi, Models: []string{"a/b", "a/b", "c/d"}})
	m.form.field = 2
	press(&m, "right")
	m.apply(session.Event{Kind: session.Catalog, Agent: session.Pi, Models: []string{"c/d", "e/f"}})
	press(&m, "ctrl+enter")
	acceptCreation(t, &m, session.Pi, "a/b", "/workspace/score")
	if m.chat().Model != "a/b" || len(m.models[session.Pi]) != 4 || m.chat().ProjectPath != "/workspace/score" {
		t.Fatalf("wrong model: %+v", m.chat())
	}
}

func TestStreamPreservesScrollAndLayout(t *testing.T) {
	m := resized(testModel(), 78, 18)
	m.focus = focusChat
	m.chat().Scroll = session.Latest
	m.scrollBy(-3)
	pos := m.scrollOffset()
	for _, event := range []session.Message{{Role: "tool", Text: "Run git status"}, {Role: "result", Text: "real output"}, {Role: "agent", Text: "More text"}, {Role: "agent", Text: " and more"}} {
		change(&m, 0, "working", event)
		actual := m.View().Content
		m.lines = &lineCache{}
		if actual != m.View().Content || m.scrollOffset() != pos {
			t.Fatal("stream moved the viewport or reused stale lines")
		}
	}
	press(&m, "g")
	if strings.Contains(strings.Join(plainRows(m), "\n"), "real output") {
		t.Fatal("unexpanded output leaked into the transcript")
	}
	press(&m, "e")
	if !strings.Contains(strings.Join(plainRows(m), "\n"), "real output") {
		t.Fatal("missing tool output")
	}
}
