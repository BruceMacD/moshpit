package tui

import (
	"moshpit/internal/session"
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
	m := resized(loadingWelcome("/workspace/score"), 80, 24)
	if len(m.chats) != 0 || len(m.projects) != 1 || m.projects[0].Name != "score" || m.Init() == nil {
		t.Fatal("unexpected initial state")
	}

	press(&m, "c")
	press(&m, "right")
	m.apply(session.Event{Kind: session.Catalog, Agent: session.Pi, Models: []string{"c/d", "a/b", "a/b"}})
	press(&m, "down")
	press(&m, "right")
	m.apply(session.Event{Kind: session.Catalog, Agent: session.Pi, Models: []string{"c/d", "e/f"}})
	pressApply(&m)
	pressStart(&m)
	acceptCreation(t, &m, session.Pi, "a/b", "/workspace/score")
	if m.chat().Model != "a/b" || len(m.models[session.Pi]) != 3 || m.chat().ProjectPath != "/workspace/score" {
		t.Fatalf("wrong model: %+v", m.chat())
	}
}

func TestUnnamedModelsCannotStartAChat(t *testing.T) {
	m := resized(loadingWelcome("/repo"), 80, 24)
	press(&m, "+")
	press(&m, "down")
	press(&m, "right")
	press(&m, "space")
	pressApply(&m)
	if m.form.picking || sent(m, session.Create, 0) || !strings.Contains(plainRows(m)[m.welcomeLayout().model], "Loading") {
		t.Fatal("loading a catalog must not offer or start an unnamed model")
	}
	for _, reply := range []session.Event{
		{Kind: session.Catalog, Agent: session.Codex, Notice: "offline"},
		{Kind: session.Catalog, Agent: session.Codex, Models: []string{"", "default"}},
	} {
		m.apply(reply)
		m.outbox = nil
		l := m.welcomeLayout()
		if !strings.Contains(plainRows(m)[l.footer], "Retry") {
			t.Fatal("no retry control after an unavailable catalog")
		}
		click(&m, l.x+l.width-2, l.footer)
		if !sent(m, session.Discover, 0) || sent(m, session.Create, 0) {
			t.Fatal("retry should reload the catalog without starting a chat")
		}
	}
	m.apply(session.Event{Kind: session.Catalog, Agent: session.Codex, Models: []string{session.DefaultModel, "gpt-test"}})
	pressApply(&m)
	pressStart(&m)
	acceptCreation(t, &m, session.Codex, "gpt-test", "/repo")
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
