package server

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"moshpit/internal/harness"
	"moshpit/internal/session"
)

type noArgs struct{}
type sessionArgs struct {
	ID int `json:"session_id" jsonschema:"Numeric Moshpit session ID from list_sessions"`
}
type readArgs struct {
	ID     int `json:"session_id"`
	Limit  int `json:"limit,omitempty" jsonschema:"Number of messages, 1 to 50, default 10"`
	Offset int `json:"offset,omitempty" jsonschema:"Number of newest messages to skip"`
}
type modelArgs struct {
	Harness string `json:"harness" jsonschema:"Harness name from list_harnesses"`
}

func info(c *session.Chat) result {
	queued := 0
	if c.Mailbox != nil {
		queued = c.Mailbox.Count
	}
	chat := result{
		"session_id": c.ID, "parent_id": c.ParentID, "run_id": c.RunID, "title": c.Title,
		"harness": strings.ToLower(session.Agents[c.Agent].Name), "model": c.Model,
		"project": c.ProjectPath, "directory": c.Directory(), "status": c.Status,
		"approval_pending": c.Approval != nil, "question_pending": c.Question != nil, "queued": queued,
	}
	if c.Speed != "" {
		chat["speed"] = c.Speed
	}
	return chat
}

// A saved draft can supply a chat's title. Keep draft-only chats private.
func visible(from, c *session.Chat) bool {
	return c != nil && from.ProjectPath == c.ProjectPath && len(c.Messages) > 0
}

func (a *agentTools) whoami(ctx context.Context, _ noArgs) (result, error) {
	var out result
	err := a.onLoop(ctx, func(from *session.Chat) error {
		out = info(from)
		return nil
	})
	return out, err
}

func (a *agentTools) listSessions(ctx context.Context, _ noArgs) (result, error) {
	chats := []result{}
	err := a.onLoop(ctx, func(from *session.Chat) error {
		for i := len(a.s.state.Chats) - 1; i >= 0; i-- {
			c := &a.s.state.Chats[i]
			if visible(from, c) {
				chats = append(chats, info(c))
			}
		}
		return nil
	})
	return result{"sessions": chats}, err
}

var errInvisible = errors.New("unknown session in this project")

func (a *agentTools) getSession(ctx context.Context, in sessionArgs) (result, error) {
	var out result
	err := a.onLoop(ctx, func(from *session.Chat) error {
		c := a.s.chat(in.ID)
		if !visible(from, c) {
			return errInvisible
		}
		out = info(c)
		return nil
	})
	return out, err
}

func clip(text string, limit int) string {
	if len(text) <= limit {
		return text
	}
	for !utf8.RuneStart(text[limit]) {
		limit--
	}
	return text[:limit] + "…"
}

func (a *agentTools) readSession(ctx context.Context, in readArgs) (result, error) {
	if in.Limit == 0 {
		in.Limit = 10
	}
	if in.Limit < 1 || in.Limit > 50 || in.Offset < 0 {
		return nil, errors.New("expected limit 1..50 and a nonnegative offset")
	}
	var out result
	err := a.onLoop(ctx, func(from *session.Chat) error {
		c := a.s.chat(in.ID)
		if !visible(from, c) {
			return errInvisible
		}
		rows := []result{}
		skip, receipt := in.Offset, len(c.Receipts)-1
		more := false
		for i := len(c.Messages) - 1; i >= 0; i-- {
			m := c.Messages[i]
			if m.Role != "agent" && m.Role != "user" {
				continue
			}
			if skip > 0 {
				skip--
				continue
			}
			if len(rows) == in.Limit {
				more = true
				break
			}
			row := result{"role": m.Role, "text": clip(m.Text, 8192)}
			for receipt >= 0 && (c.Receipts[receipt].Start < 0 || c.Receipts[receipt].Start > i) {
				receipt--
			}
			if receipt >= 0 && c.Receipts[receipt].Start == i {
				row["sender_id"] = c.Receipts[receipt].SenderID
				row["run_id"] = c.Receipts[receipt].RunID
			}
			rows = append(rows, row)
		}
		slices.Reverse(rows)
		out = result{"session_id": c.ID, "messages": rows, "has_more": more}
		return nil
	})
	return out, err
}

func (a *agentTools) listHarnesses(ctx context.Context, _ noArgs) (result, error) {
	items := []result{}
	err := a.onLoop(ctx, func(from *session.Chat) error {
		for i, agent := range session.Agents {
			if a.s.installed[i] {
				items = append(items, result{
					"harness": strings.ToLower(agent.Name), "thinking": session.ThinkingLevels[i],
					"live_steering": session.SupportsSteering(i), "can_create_session": from.ParentID == 0,
				})
			}
		}
		return nil
	})
	return result{"harnesses": items}, err
}

func (s *server) agent(name string) (int, error) {
	switch strings.ToLower(name) {
	case "agy":
		name = "antigravity"
	case "claude-code":
		name = "claude"
	}
	for i, h := range session.Agents {
		if strings.EqualFold(name, h.Name) {
			if !s.installed[i] {
				return 0, fmt.Errorf("%s is not installed", h.Name)
			}
			return i, nil
		}
	}
	return 0, fmt.Errorf("unknown harness %q", name)
}

func (a *agentTools) listModels(ctx context.Context, in modelArgs) (result, error) {
	var dir string
	var agent int
	var lease harnessLease
	err := a.onLoop(ctx, func(from *session.Chat) error {
		dir = from.Directory()
		var err error
		agent, err = a.s.agent(in.Harness)
		if err == nil {
			lease = a.s.reserveHarness(agent)
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	defer lease.release()
	if err := lease.wait(ctx); err != nil {
		return nil, err
	}
	catalog, err := harness.DiscoverModels(ctx, agent, dir)
	out := result{"models": catalog.IDs}
	if len(catalog.FastModels) > 0 {
		out["fast_models"] = catalog.FastModels
	}
	return out, err
}
