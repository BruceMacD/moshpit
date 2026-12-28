package server

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"moshpit/internal/harness"
	"moshpit/internal/session"
)

func (c *terminal) awaitQuestion(id int) *session.Chat {
	c.t.Helper()
	for {
		if chat := c.awaitChat(id, "working"); chat.Question != nil {
			return chat
		}
	}
}

func TestQuestionsSurviveDetachAndAnswerOnce(t *testing.T) {
	dir := t.TempDir()
	questions := []session.Question{
		{Text: "Database?", Options: []session.Option{{Label: "Postgres"}, {Label: "SQLite"}}},
		{Text: "Name?"},
	}
	want := []session.Answer{{Selected: []int{1}}, {Text: "demo"}}
	s := start(t, dir, testRunner(func(ctx context.Context, r harness.Request, emit func(harness.Event)) error {
		if r.ApprovalMode != session.NoApprovals || !r.Approve(session.Approval{Text: "Run"}) {
			t.Error("expected tool permissions to be independent of questions")
		}
		if got := r.AskQuestions(ctx, questions); !reflect.DeepEqual(want, got) {
			t.Errorf("wrong answers %+v", got)
		}
		if got := r.AskQuestions(ctx, questions[:1]); len(got) != 0 {
			t.Errorf("skip delivered an answer %+v", got)
		}
		emit(harness.Event{Kind: "text", Text: "continued"})
		return nil
	}))
	ui := s.attach(t, dir)
	c := ui.create(session.Codex)
	ui.send(prompt(c, "ask"))
	c = ui.awaitQuestion(c.ID)
	if !c.Unread || c.Approval != nil || !reflect.DeepEqual(c.Question.Questions, questions) {
		t.Fatalf("wrong question state %+v", c)
	}
	ui.send(session.Command{Kind: session.Preferences, ID: c.ID, RunID: c.RunID, Draft: &session.Draft{Text: "saved draft", Cursor: 3}})
	steer := prompt(c, "interrupt")
	steer.Kind = session.Steer
	ui.send(steer)
	if !strings.Contains(ui.expect(session.Failure).Notice, "question") {
		t.Fatal("steer did not respect the pending request")
	}
	ui.Close()
	a, b := s.attach(t, dir), s.attach(t, dir)
	if got := a.state.Chats[0]; got.Question == nil || got.Question.ID != c.Question.ID || got.Draft != "saved draft" {
		t.Fatalf("reattached to %+v", got)
	}
	reply := session.Command{Kind: session.Respond, ID: c.ID, RunID: c.RunID, QuestionID: c.Question.ID, Answers: want}
	for _, invalid := range [][]session.Answer{want[:1], {{Selected: []int{9}}, want[1]}, {{Text: "not an option"}, want[1]}, {{Selected: []int{0, 1}}, want[1]}, {want[0], {Text: " "}}} {
		bad := reply
		bad.Answers = invalid
		a.send(bad)
		if e := a.expect(session.Failure); e.Failed == nil || e.Failed.Answers != nil {
			t.Fatal("rejected answers must not be echoed")
		}
	}
	a.send(reply)
	if e := b.expect(session.Changed); e.Chat.Question != nil || e.Chat.Unread || len(e.Chat.Messages) > 0 {
		t.Fatal("other terminal did not clear the question")
	}
	next := b.awaitQuestion(c.ID)
	if next.Question.ID == c.Question.ID {
		t.Fatal("question ID was reused within a turn")
	}
	b.send(reply)
	b.expect(session.Failure)
	reply.QuestionID = next.Question.ID
	reply.Answers = nil
	reply.RunID++
	b.send(reply)
	b.expect(session.Failure)
	reply.RunID--
	b.send(reply)
	b.awaitChat(c.ID, "done")
	saved := s.attach(t, dir).state.Chats[0]
	if saved.Question != nil || saved.RunID != c.RunID || saved.Draft != "saved draft" || saved.Cursor != 3 || len(saved.Messages) != 2 || saved.Messages[1].Text != "continued" {
		t.Fatalf("answer changed the draft or spawned a new turn: %+v", saved)
	}
}

func TestQuestionWithdrawalAndCancellation(t *testing.T) {
	dir := t.TempDir()
	expiring, withdraw := context.WithCancel(t.Context())
	defer withdraw()
	s := start(t, dir, testRunner(func(ctx context.Context, r harness.Request, emit func(harness.Event)) error {
		for _, pending := range []context.Context{expiring, ctx} {
			if a := r.AskQuestions(pending, []session.Question{{Text: "Continue?"}}); len(a) > 0 {
				t.Errorf("unexpected answer %+v", a)
			}
		}
		return ctx.Err()
	}))
	ui := s.attach(t, dir)
	c := ui.create(session.Pi)
	ui.send(prompt(c, "ask"))
	first := ui.awaitQuestion(c.ID)
	withdraw()
	second := ui.awaitQuestion(c.ID)
	if first.Question.ID == second.Question.ID {
		t.Fatal("withdrawal left the original question open")
	}
	ui.send(session.Command{Kind: session.Cancel, ID: c.ID, RunID: second.RunID})
	if got := ui.awaitChat(c.ID, "cancelled"); got.Question != nil {
		t.Fatal("cancelled question still open")
	}
}

func TestDelegatedQuestion(t *testing.T) {
	dir := t.TempDir()
	requests := make(chan harness.Request, 1)
	s := start(t, dir, testRunner(func(ctx context.Context, r harness.Request, emit func(harness.Event)) error {
		if r.Prompt == "delegate" {
			requests <- r
			<-ctx.Done()
			return ctx.Err()
		}
		r.AskQuestions(ctx, []session.Question{{Text: "Which branch?"}})
		emit(harness.Event{Kind: "text", Text: "done"})
		return nil
	}))
	ui := s.attach(t, dir)
	parent := ui.create(session.Pi)
	ui.send(prompt(parent, "delegate"))
	client := connectTools(t, nextRequest(t, requests).MCP)
	got := invoke(t, client, "create_session", result{"prompt": "check", "wait": true}, "")
	if got["status"] != "awaiting_input" {
		t.Fatal(got)
	}
	info := invoke(t, client, "get_session", result{"session_id": got["session_id"]}, "")
	if info["question_pending"] != true || info["approval_pending"] != false {
		t.Fatal(info)
	}
	child := ui.awaitQuestion(int(got["session_id"].(float64)))
	ui.send(session.Command{Kind: session.Respond, ID: child.ID, RunID: child.RunID, QuestionID: child.Question.ID, Answers: []session.Answer{{Text: "main"}}})
	done := invoke(t, client, "wait_for_turn", result{"session_id": child.ID, "run_id": child.RunID}, "")
	if done["status"] != "done" || done["reply"] != "done" {
		t.Fatal(done)
	}
}
