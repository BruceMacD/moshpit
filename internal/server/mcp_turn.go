package server

import (
	"context"
	"errors"
	"strings"
	"time"

	"moshpit/internal/session"
)

type sendArgs struct {
	ID      int    `json:"session_id"`
	Text    string `json:"text"`
	Mode    string `json:"mode,omitempty" jsonschema:"queue (default) starts a new turn when available. steer adds input to a running turn you started."`
	Run     int    `json:"run_id,omitempty" jsonschema:"Required only for steer. Use your active turn receipt."`
	Wait    bool   `json:"wait,omitempty" jsonschema:"Wait for the reply instead of returning a receipt immediately"`
	Timeout int    `json:"timeout_secs,omitempty" jsonschema:"Wait duration in seconds, default 30, maximum 300"`
}

type createArgs struct {
	Prompt   string        `json:"prompt" jsonschema:"Explicit task for the new child"`
	Project  string        `json:"project,omitempty" jsonschema:"Current project name or absolute path"`
	Parent   int           `json:"parent_id,omitempty" jsonschema:"Must match your session ID, which is the default"`
	Harness  string        `json:"harness,omitempty" jsonschema:"Installed harness name, defaults to yours"`
	Model    string        `json:"model,omitempty" jsonschema:"Model ID from list_models. Required when changing harnesses."`
	Thinking string        `json:"thinking,omitempty"`
	Speed    session.Speed `json:"speed,omitempty" jsonschema:"Claude or Codex only. Use standard or fast. Fast can increase usage and requires a model in list_models.fast_models."`
	Worktree bool          `json:"worktree,omitempty" jsonschema:"Create a separate Git worktree from HEAD"`
	Branch   string        `json:"branch,omitempty" jsonschema:"New branch name for a separate worktree"`
	Wait     bool          `json:"wait,omitempty" jsonschema:"Collect the result now. Otherwise it is delivered when your session is idle."`
	Timeout  int           `json:"timeout_secs,omitempty"`
}

type turnArgs struct {
	ID  int `json:"session_id"`
	Run int `json:"run_id"`
}

type waitArgs struct {
	ID      int `json:"session_id"`
	Run     int `json:"run_id"`
	Timeout int `json:"timeout_secs,omitempty" jsonschema:"Seconds to wait, default 30, maximum 300"`
}

func validatePrompt(text string, timeout int) error {
	if strings.TrimSpace(text) == "" || len(text) > 65536 {
		return errors.New("provide a nonempty prompt up to 64 KiB")
	}
	if timeout < 0 || timeout > 300 {
		return errors.New("timeout_secs must be between 0 and 300")
	}
	return nil
}

func (a *agentTools) sendMessage(ctx context.Context, in sendArgs) (result, error) {
	if err := validatePrompt(in.Text, in.Timeout); err != nil {
		return nil, err
	}
	if in.Mode != "" && in.Mode != "queue" && in.Mode != "steer" {
		return nil, errors.New("mode must be queue or steer")
	}
	if in.Mode == "steer" && in.Run <= 0 {
		return nil, errors.New("steering requires the active run_id")
	}
	if in.Mode != "steer" && in.Run != 0 {
		return nil, errors.New("omit run_id when queueing a message")
	}
	var sent result
	var ack chan error
	err := a.onLoop(ctx, func(from *session.Chat) error {
		c := a.s.chat(in.ID)
		if !visible(from, c) {
			return errInvisible
		}
		if c == from {
			return errors.New("cannot send a message to your own session")
		}
		if in.Mode == "steer" {
			if _, _, err := a.receipt(from, c.ID, in.Run); err != nil {
				return err
			}
			ack = make(chan error, 1)
			cmd := session.Command{Kind: session.Steer, ID: c.ID, RunID: in.Run, Text: peerPrompt(from.ID, in.Text)}
			if err := a.s.steer(c, nil, cmd, ack); err != nil {
				return err
			}
			sent = info(c)
			return nil
		}
		if c.Status == "working" || c.Mailbox != nil {
			id, err := a.s.enqueue(c, in.Text, nil, from.ID)
			if err != nil {
				return err
			}
			sent = info(c)
			sent["run_id"], sent["status"] = id, "queued"
			return nil
		}
		if err := a.s.startPrompt(nil, c, in.Text, from.ID, false); err != nil {
			return err
		}
		sent = info(c)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return a.collect(ctx, sent, in.Wait, in.Timeout, ack)
}

func (a *agentTools) createSession(ctx context.Context, in createArgs) (result, error) {
	if err := validatePrompt(in.Prompt, in.Timeout); err != nil {
		return nil, err
	}
	if in.Branch != "" && (!in.Worktree || strings.HasPrefix(in.Branch, "-")) {
		return nil, errors.New("a branch requires worktree=true and a valid new branch name")
	}
	type outcome struct {
		sent result
		err  error
	}
	created := make(chan outcome, 1)
	err := a.onLoop(ctx, func(from *session.Chat) error {
		if from.ParentID != 0 {
			return errors.New("a child cannot create further sessions")
		}
		if in.Parent != 0 && in.Parent != from.ID {
			return errors.New("parent_id must match your session")
		}
		if in.Project != "" && in.Project != from.ProjectPath && in.Project != from.Project {
			return errInvisible
		}
		project, ok := a.s.project(from.ProjectPath)
		if !ok {
			return errors.New("unknown project")
		}
		agent := from.Agent
		if in.Harness != "" {
			var err error
			agent, err = a.s.agent(in.Harness)
			if err != nil {
				return err
			}
		}
		if in.Model == "" && agent == from.Agent {
			in.Model = from.Model
		}
		if strings.TrimSpace(in.Model) == "" {
			return errors.New("choose a model with list_models")
		}
		cmd := session.Command{Agent: agent, Model: in.Model, Worktree: in.Worktree, Thinking: in.Thinking, Speed: in.Speed}
		parent, worktree := from.ID, from.Worktree
		return a.s.prepareChat(ctx, project, cmd, in.Branch, func(c *session.Chat, err error) {
			// Git may have finished after the initiating turn was cancelled.
			if err == nil {
				err = ctx.Err()
			}
			if err == nil {
				err = a.caller.ctx.Err()
			}
			if err == nil {
				c.ParentID = parent
				if !in.Worktree {
					c.Worktree = worktree
				}
				err = a.s.startPrompt(nil, c, in.Prompt, parent, true)
			}
			if err != nil {
				created <- outcome{err: err}
				return
			}
			created <- outcome{sent: info(c)}
		})
	})
	if err != nil {
		return nil, err
	}
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-a.caller.ctx.Done():
		return nil, errStale
	case res := <-created:
		if res.err != nil {
			return nil, res.err
		}
		return a.collect(ctx, res.sent, in.Wait, in.Timeout, nil)
	}
}

// A receipt belongs to its sender. A later UI or peer turn must never
// satisfy an earlier wait or be cancelled by an old interrupt.
func (a *agentTools) receipt(from *session.Chat, id, runID int) (*session.Chat, *session.Receipt, error) {
	c := a.s.chat(id)
	if visible(from, c) {
		for i := len(c.Receipts) - 1; i >= 0; i-- {
			r := &c.Receipts[i]
			if r.RunID == runID && r.SenderID == from.ID {
				return c, r, nil
			}
		}
	}
	return nil, nil, errors.New("no matching turn sent by this session")
}

func (a *agentTools) interruptSession(ctx context.Context, in turnArgs) (result, error) {
	status := "cancelling"
	err := a.onLoop(ctx, func(from *session.Chat) error {
		c, r, err := a.receipt(from, in.ID, in.Run)
		if err != nil {
			return err
		}
		if r.Status == "queued" {
			status = "cancelled"
			return a.s.unqueue(c, in.Run)
		}
		return a.s.cancelRun(c, in.Run)
	})
	return result{"session_id": in.ID, "run_id": in.Run, "status": status}, err
}

func turnTimeout(seconds int) <-chan time.Time {
	if seconds == 0 {
		seconds = 30
	}
	return time.After(time.Duration(seconds) * time.Second)
}

func (a *agentTools) collect(ctx context.Context, sent result, wait bool, timeout int, ack <-chan error) (result, error) {
	// A steering acknowledgement and the optional reply share one deadline.
	deadline := turnTimeout(timeout)
	if ack != nil {
		select {
		case err := <-ack:
			if err != nil {
				return nil, err
			}
			sent["delivery"] = "steered"
		case <-deadline:
			sent["status"], sent["delivery"] = "timed_out", "unconfirmed"
			return sent, nil
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-a.caller.ctx.Done():
			return nil, errStale
		}
	}
	if !wait {
		return sent, nil
	}
	turn, err := a.awaitTurn(ctx, waitArgs{ID: sent["session_id"].(int), Run: sent["run_id"].(int)}, deadline)
	if err != nil {
		return nil, err
	}
	for k, v := range turn {
		sent[k] = v
	}
	return sent, nil
}

func (a *agentTools) waitForTurn(ctx context.Context, in waitArgs) (result, error) {
	if in.Timeout < 0 || in.Timeout > 300 {
		return nil, errors.New("timeout_secs must be between 0 and 300")
	}
	return a.awaitTurn(ctx, in, turnTimeout(in.Timeout))
}

func (a *agentTools) awaitTurn(ctx context.Context, in waitArgs, deadline <-chan time.Time) (result, error) {
	out := result{"session_id": in.ID, "run_id": in.Run}
	for {
		var changed <-chan struct{}
		err := a.onLoop(ctx, func(from *session.Chat) error {
			c, r, err := a.receipt(from, in.ID, in.Run)
			if err != nil {
				return err
			}
			out["status"] = r.Status
			if r.Status == "working" && c.RunID != in.Run {
				return errStale
			}
			if r.Status == "working" || r.Status == "queued" {
				if c.Approval != nil {
					out["status"] = "awaiting_approval"
					return nil
				}
				if c.Question != nil {
					out["status"] = "awaiting_input"
					return nil
				}
				active := a.s.runs[c.RunID]
				if active == nil {
					if r.Status == "queued" {
						return nil
					}
					return errStale
				}
				changed = active.changed
				return nil
			}
			reply, notice, err := turnReply(c, r)
			if err != nil {
				return err
			}
			if reply != "" {
				out["reply"] = reply
			}
			if notice != "" {
				out["notice"] = notice
			}
			// Only a terminal result consumes automatic delivery. A timeout
			// or request for input leaves the delegation outstanding.
			if r.PendingDelivery {
				r.PendingDelivery = false
				if err := a.s.save(0); err != nil {
					r.PendingDelivery = true
					return err
				}
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
		if changed == nil {
			return out, nil
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-a.caller.ctx.Done():
			return nil, errStale
		case <-deadline:
			out["status"] = "timed_out"
			return out, nil
		case <-changed:
		}
	}
}

// Explicit waits and background continuations see the same bounded result,
// even if the child has already moved on to a different turn.
func turnReply(c *session.Chat, r *session.Receipt) (reply, notice string, err error) {
	if r.Start < 0 && r.Status == "cancelled" {
		return "", "Cancelled before delivery.", nil
	}
	if r.Start < 0 || r.End <= r.Start || r.End > len(c.Messages) {
		return "", "", errors.New("turn transcript unavailable")
	}
	for i := r.End - 1; i > r.Start; i-- {
		m := c.Messages[i]
		if m.Role == "agent" {
			return clip(m.Text, 65536), notice, nil
		}
		if m.Role == "notice" && notice == "" && r.Status != "done" {
			notice = clip(m.Text, 2048)
		}
	}
	return "", notice, nil
}
