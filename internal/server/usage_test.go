package server

import (
	"context"
	"reflect"
	"testing"

	"moshpit/internal/harness"
	"moshpit/internal/ipc"
	"moshpit/internal/session"
)

func TestUsageAcrossTurnsAndRestart(t *testing.T) {
	dir, project := t.TempDir(), t.TempDir()
	runner := testRunner(func(ctx context.Context, req harness.Request, emit func(harness.Event)) error {
		emit(harness.Event{Kind: "session", SessionID: "thread"})
		total := func(input, output int64) {
			emit(harness.Event{Kind: "usage", Usage: &harness.UsageUpdate{
				Total:   &session.Tokens{Input: new(input), Output: new(output), Total: input + output},
				Context: &session.ContextUsage{Used: input / 2, Size: 10000},
			}})
		}
		if req.SessionID == "" {
			total(100, 15)
		} else {
			total(120, 20)
			total(160, 22)
			total(160, 22)
		}
		emit(harness.Event{Kind: "text", Text: "Answer"})
		return nil
	})
	s := start(t, dir, runner)
	ui := s.attach(t, project)
	c := ui.create(session.Codex)
	ui.send(prompt(c, "first"))
	c = ui.awaitChat(c.ID, "done")
	if c.Usage == nil || c.Usage.Total.Total != 115 || c.Usage.Turn.Total != 115 {
		t.Fatalf("first turn: %+v", c.Usage)
	}
	other := s.attach(t, project)
	ui.send(session.Command{Kind: session.ReportUsage, ID: c.ID})
	report := session.UsageReport{After: 2, Usage: c.Usage}
	for _, client := range []*terminal{ui, other} {
		e := client.expect(session.UsageReported)
		if e.ID != c.ID || !reflect.DeepEqual(e.Report, &report) {
			t.Fatalf("wrong inline report: %+v", e)
		}
	}
	if err := ipc.Stop(dir); err != nil {
		t.Fatal(err)
	}
	s.wait(t)
	s = start(t, dir, runner)
	ui = s.attach(t, project)
	if chat := ui.state.Chats[0]; !reflect.DeepEqual(chat.Usage, c.Usage) || len(chat.Messages) != 2 ||
		!reflect.DeepEqual(chat.UsageReports, []session.UsageReport{report}) || chat.RunID != c.RunID {
		t.Fatalf("wrong usage or extra messages after restart: %+v", chat)
	}
	ui.send(prompt(c, "second"))
	if u := ui.awaitChat(c.ID, "working").Usage; u == nil || u.Turn != nil || u.Total.Total != 115 {
		t.Fatalf("stale turn counters: %+v", u)
	}
	c = ui.awaitChat(c.ID, "done")
	want := &session.Usage{
		Turn:    &session.Tokens{Input: new(int64(60)), Output: new(int64(7)), Total: 67},
		Total:   &session.Tokens{Input: new(int64(160)), Output: new(int64(22)), Total: 182},
		Context: &session.ContextUsage{Used: 80, Size: 10000},
	}
	if !reflect.DeepEqual(c.Usage, want) {
		t.Fatalf("unexpected totals after resume: %+v", c.Usage)
	}
	ui.send(session.Command{Kind: session.ReportUsage, ID: c.ID})
	if got := ui.expect(session.UsageReported).Report; got.After != 4 || !reflect.DeepEqual(got.Usage, want) {
		t.Fatalf("wrong second snapshot: %+v", got)
	}
	ch := s.attach(t, project).state.Chats[0]
	if len(ch.UsageReports) != 2 || !reflect.DeepEqual(ch.UsageReports[0], report) || len(ch.Messages) != 4 {
		t.Fatal("new usage changed the previous report or the agent transcript")
	}
	if other := ui.create(session.Codex); other.Usage != nil || len(other.UsageReports) > 0 {
		t.Fatalf("new chat inherited usage: %+v", other.Usage)
	}
}

func TestUsageDuringStream(t *testing.T) {
	dir := t.TempDir()
	resume := make(chan struct{})
	s := start(t, dir, testRunner(func(ctx context.Context, r harness.Request, emit func(harness.Event)) error {
		if r.Prompt != "start" {
			t.Errorf("unexpected prompt %q", r.Prompt)
		}
		emit(harness.Event{Kind: "text", Text: "hel"})
		emit(harness.Event{Kind: "usage", Usage: &harness.UsageUpdate{Call: &session.Tokens{Total: 10}}})
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-resume:
		}
		emit(harness.Event{Kind: "text", Text: "lo"})
		emit(harness.Event{Kind: "usage", Usage: &harness.UsageUpdate{Call: &session.Tokens{Total: 20}}})
		return nil
	}))
	ui := s.attach(t, dir)
	c := ui.create(session.Pi)
	ui.send(session.Command{Kind: session.ReportUsage, ID: c.ID})
	if e := ui.expect(session.UsageReported); e.Report.After != 0 || e.Report.Usage != nil {
		t.Fatal("empty chat should have no usage")
	}
	ui.send(prompt(c, "start"))
	for c.Usage == nil {
		c = ui.awaitChat(c.ID, "working")
	}
	ui.send(session.Command{Kind: session.ReportUsage, ID: c.ID})
	report := ui.expect(session.UsageReported).Report
	if report.After != 2 || report.Usage.Total.Total != 10 {
		t.Fatalf("wrong in-flight snapshot: %+v", report)
	}
	close(resume)
	done := ui.awaitChat(c.ID, "done")
	if done.RunID != c.RunID || done.Mailbox != nil || done.Usage.Total.Total != 30 || done.UsageReports != nil {
		t.Fatal("report changed the run or was sent again in an ordinary delta")
	}
	chat := s.attach(t, dir).state.Chats[0]
	if len(chat.Messages) != 2 || chat.Messages[1].Text != "hello" || len(chat.UsageReports) != 2 ||
		chat.UsageReports[0].Usage != nil || chat.UsageReports[1].Usage.Total.Total != 10 {
		t.Fatalf("wrong report history: %+v", chat)
	}
}

func TestUsagePerCallAndSnapshots(t *testing.T) {
	c := &session.Chat{}
	turn := beginUsage(c)
	call := &harness.UsageUpdate{
		Call:     &session.Tokens{Total: 23, Input: new(int64(20)), Output: new(int64(3)), CacheRead: new(int64(10))},
		CallCost: &session.Cost{Currency: "USD", Amount: 0.125},
	}
	turn.apply(c, call)
	first := c.Usage
	turn.apply(c, call)
	if first.Total.Total != 23 || first.Cost.Amount != 0.125 || c.Usage.Total.Total != 46 || *c.Usage.Total.CacheRead != 20 || c.Usage.Cost.Amount != 0.25 {
		t.Fatal("individual model calls did not accumulate independently")
	}
	c.SessionID = "resumed"
	turn = beginUsage(c)
	turn.apply(c, call)
	if c.Usage.Turn.Total != 23 || c.Usage.Total.Total != 69 || c.Usage.Cost.Amount != 0.375 {
		t.Fatal("expected only the turn counters to reset")
	}
	report := &harness.UsageUpdate{Turn: &session.Tokens{Total: 50}, Cost: &session.Cost{Currency: "USD", Amount: 0.50}}
	turn.apply(c, report)
	turn.apply(c, report)
	if c.Usage.Turn.Total != 50 || c.Usage.Total.Total != 96 || c.Usage.Total.Input != nil || c.Usage.Cost.Amount != 0.5 {
		t.Fatal("turn snapshot should supersede earlier model calls, keeping missing fields unknown")
	}
	turn.apply(c, &harness.UsageUpdate{Total: &session.Tokens{Total: 110}})
	turn.apply(c, &harness.UsageUpdate{Call: &session.Tokens{Total: 64}})
	turn.apply(c, &harness.UsageUpdate{Context: &session.ContextUsage{Used: 17, Size: 100}})
	if c.Usage.Total.Total != 110 || c.Usage.Turn.Total != 64 || c.Usage.Context.Used != 17 || c.Usage.Cost.Amount != 0.5 {
		t.Fatal("a session snapshot must not be counted again")
	}
}

func TestUsageWithoutBaseline(t *testing.T) {
	c := &session.Chat{SessionID: "preexisting"}
	for _, n := range []int64{1200, 50} {
		turn := beginUsage(c)
		turn.apply(c, &harness.UsageUpdate{Total: &session.Tokens{Total: n}})
		if c.Usage.Turn != nil || c.Usage.Total.Total != n {
			t.Fatal("resumed or reset counters are not a turn's usage")
		}
	}
	turn := beginUsage(c)
	turn.apply(c, &harness.UsageUpdate{Before: &session.Tokens{Total: 112}})
	if c.Usage.Turn != nil || c.Usage.Total.Total != 112 {
		t.Fatal("replayed usage belongs to the previous turn")
	}
	turn.apply(c, &harness.UsageUpdate{Total: &session.Tokens{Total: 324}})
	if c.Usage.Turn.Total != 212 || c.Usage.Total.Total != 324 {
		t.Fatal("should use native resume counters as the baseline")
	}
}
