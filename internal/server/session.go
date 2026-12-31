package server

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"moshpit/internal/harness"
	"moshpit/internal/session"
)

func (s *server) handle(p *peer, cmd session.Command) error {
	// Server management doesn't require a workspace or register a project.
	switch cmd.Kind {
	case session.Inspect:
		s.send(p, session.Event{Kind: session.Inspect, Server: &session.ServerInfo{
			PID: os.Getpid(), ActiveAgents: len(s.runs),
		}})
		return nil
	case session.QuitAll:
		// Recheck on the state loop so a prompt arriving after the installer's
		// status check cannot be cancelled by the restart.
		if cmd.IfIdle && !s.idleForRestart() {
			s.send(p, session.Event{Kind: session.Busy})
			return nil
		}
		// Receive the final Stopped event after the server releases its lock.
		p.attached = true
		s.stop()
		return nil
	}
	if !p.attached {
		if cmd.Kind != session.Attach || !filepath.IsAbs(cmd.Path) {
			return errors.New("attach with an absolute project path first")
		}
		p.cwd = filepath.Clean(cmd.Path)
		if _, added := s.registerProject(p.cwd); added {
			s.scheduleSave()
		}
		p.attached = true
		// A detached server can outlive a CLI install or removal.
		s.refreshHarnesses()
		event := session.Event{Kind: session.Snapshot, State: &s.state, Installed: s.installed, SupportsAttachments: true}
		if cmd.WatchUpdates {
			s.checkUpdates(false)
			p.watchUpdates = true
			event.Updates = &s.updates.rows
		}
		s.send(p, event)
		return nil
	}
	if cmd.Agent < 0 || cmd.Agent >= session.AgentCount {
		return errors.New("unknown agent")
	}
	switch cmd.Kind {
	case session.CheckUpdates, session.SetUpdatePolicy, session.ApplyUpdate, session.CancelUpdate:
		return s.handleUpdate(p, cmd)
	case session.ListDirs, session.AddProject:
		s.projectRequest(p, cmd)
		return nil
	case session.Discard:
		// A prompt or draft may have arrived before the client saw its
		// acknowledgement. Never turn a navigation event into a deletion.
		if p.pending != nil && p.pending.ID == cmd.ID {
			s.discard(p)
		}
		return nil
	case session.Create, session.Discover:
		project, ok := s.project(cmd.Path)
		if !ok {
			return errors.New("unknown project")
		}
		if cmd.Kind == session.Discover {
			s.harnessTask(cmd.Agent, func() {
				catalog, err := harness.DiscoverModels(s.ctx, cmd.Agent, project.Path)
				s.post(func() {
					event := session.Event{Kind: session.Catalog, Agent: cmd.Agent, Models: catalog.IDs,
						ModelLabels: catalog.Labels, ModelAliases: catalog.Aliases, FastModels: catalog.FastModels}
					if err != nil {
						event.Notice = err.Error()
					}
					s.send(p, event)
				})
			})
			return nil
		}
		return s.create(p, project, cmd)
	}
	c := p.pending
	if c == nil || c.ID != cmd.ID {
		c = s.chat(cmd.ID)
	}
	if c == nil {
		return errors.New("chat no longer exists")
	}
	switch cmd.Kind {
	case session.ReportUsage:
		report := session.UsageReport{After: len(c.Messages), Usage: c.Usage}
		c.UsageReports = append(c.UsageReports, report)
		event := session.Event{Kind: session.UsageReported, ID: c.ID, Report: &report}
		if c == p.pending {
			s.send(p, event)
		} else {
			s.broadcast(event)
		}
	case session.ListCommands:
		agent, dir := c.Agent, c.Directory()
		s.harnessTask(agent, func() {
			ctx, cancel := context.WithTimeout(s.ctx, 10*time.Second)
			defer cancel()
			commands, err := harness.SlashCommands(ctx, agent, dir)
			event := session.Event{Kind: session.Commands, ID: cmd.ID, Commands: commands}
			if err != nil {
				event.Notice = err.Error()
			}
			s.post(func() { s.send(p, event) })
		})
	case session.ListSkills:
		agent, dir := c.Agent, c.Directory()
		s.workers.Go(func() {
			skills := harness.Skills(agent, dir)
			s.post(func() {
				s.send(p, session.Event{Kind: session.Skills, ID: cmd.ID, Skills: skills})
			})
		})
	case session.Prompt, session.StartLoop, session.Steer:
		return s.prompt(p, c, cmd)
	case session.Unqueue:
		return s.unqueue(c, cmd.QueuedID)
	case session.Cancel:
		if cmd.LoopID != 0 {
			return s.cancelLoop(c, cmd)
		}
		if c.Status == "waiting" && c.RunID == cmd.RunID {
			return s.cancelWait(c)
		}
		return s.cancelRun(c, cmd.RunID)
	case session.SetModel:
		if cmd.Agent != c.Agent || strings.TrimSpace(cmd.Model) == "" || strings.EqualFold(cmd.Model, session.DefaultModel) {
			return errors.New("choose a model for this harness")
		}
		// Each run has its own request. Keep the session and apply the
		// selection when the harness starts the next turn.
		c.Model = cmd.Model
		if c.Speed == session.Fast && cmd.Speed == session.Standard {
			c.Speed = session.Standard
		}
		s.updateSettings(p, c)
	case session.ToggleFast:
		if !session.SupportsFastMode(c.Agent) {
			return errors.New("Fast mode requires Claude or Codex")
		}
		// The client checked this model against its catalog. Another
		// terminal may have switched models while discovery was running.
		if cmd.Model != c.Model {
			return errors.New("model changed, try /fast again")
		}
		if c.Speed == session.Fast {
			c.Speed = session.Standard
		} else {
			c.Speed = session.Fast
		}
		if cmd.RememberSpeed {
			s.rememberSpeed(c)
		}
		s.updateSettings(p, c)
	case session.SetApprovalMode:
		switch cmd.ApprovalMode {
		case session.Ask, session.NoApprovals:
		case session.AutoReview:
			if !session.SupportsAutoReview(c.Agent) {
				return errors.New("this harness has no native Auto mode")
			}
		default:
			return errors.New("unknown approval mode")
		}
		// A pending composer stays private until it has a draft or prompt.
		c.ApprovalMode = cmd.ApprovalMode
		s.updateSettings(p, c)
	case session.Respond:
		return s.respond(c, cmd)
	case session.Decide:
		r := s.runs[c.RunID]
		if r == nil || cmd.RunID != c.RunID {
			return errStale
		}
		if c.Approval == nil || c.Approval.ID != cmd.ApprovalID {
			return errors.New("this request has already been answered")
		}
		r.reply <- cmd.Enabled
		c.Approval, c.Unread = nil, c.Question != nil
		answer := session.Message{Role: "notice", Text: "Request declined."}
		if cmd.Enabled {
			answer.Text = "Allowed once."
		}
		c.Append(answer)
		s.changed(c, "", answer)
	case session.Delete:
		if c.RunID != cmd.RunID {
			return errors.New("chat changed; confirm deletion again")
		}
		if c == p.pending {
			s.discard(p)
			return nil
		}
		return s.delete(c)
	case session.Pin:
		prev := c.PinNumber
		if !cmd.Enabled {
			c.PinNumber = 0
		} else if c.PinNumber == 0 {
			c.PinNumber = s.nextPinNumber()
		}
		if err := s.syncHistory(p, c); err != nil {
			c.PinNumber = prev
			return err
		}
		if prev > 0 && !cmd.Enabled && !c.Empty() {
			s.compactPins()
		}
		s.updateSettings(p, c)
	case session.Preferences:
		if d := cmd.Draft; d != nil {
			if d.Cursor < 0 || d.Cursor > len(d.Text) || !utf8.ValidString(d.Text[:d.Cursor]) {
				return errors.New("invalid draft cursor")
			}
			if !d.Attachments.Valid(d.Text) {
				return errors.New("invalid draft attachments")
			}
			prev := *c
			c.Draft, c.Cursor, c.Scroll, c.Attachments = d.Text, d.Cursor, cmd.Scroll, d.Attachments
			if prev.Draft != c.Draft {
				started := d.StartedAt
				if now := time.Now().UTC(); started.IsZero() || started.After(now) {
					started = now // Older clients don't timestamp the first edit.
				}
				c.UpdateDraftMetadata(started)
			}
			// Creation and withdrawal already notify other terminals.
			changed := prev.Title != c.Title || !prev.LastUsedAt.Equal(c.LastUsedAt)
			shareMetadata := changed && c != p.pending && !c.Empty() && len(s.clients) > 1
			if err := s.syncHistory(p, c); err != nil {
				*c = prev
				return err
			}
			if shareMetadata {
				patch := *c
				patch.Draft, patch.Cursor, patch.Scroll, patch.Attachments = "", 0, 0, nil
				s.notifyOthers(p, session.Event{Kind: session.Changed, Chat: &patch})
			}
		}
		if p.pending == nil || p.pending.ID != c.ID {
			s.state.SelectedID = c.ID
		}
		c.Scroll = cmd.Scroll
		if cmd.SidebarWidth > 0 {
			s.state.SidebarWidth = cmd.SidebarWidth
		}
		if cmd.Read && c.Unread && c.RunID == cmd.RunID {
			c.Unread = false
			s.changed(c, "")
		}
	default:
		return fmt.Errorf("unknown command %q", cmd.Kind)
	}
	s.scheduleSave()
	return nil
}

func (s *server) nextPinNumber() int {
	next := 1
	for i := range s.state.Chats {
		next = max(next, s.state.Chats[i].PinNumber+1)
	}
	return next
}

func (s *server) compactPins() bool {
	var pins []*session.Chat
	for i := range s.state.Chats {
		if c := &s.state.Chats[i]; c.PinNumber > 0 {
			pins = append(pins, c)
		}
	}
	return session.CompactPins(pins)
}

func (s *server) cancelRun(c *session.Chat, runID int) error {
	r := s.runs[c.RunID]
	if r == nil || c.RunID != runID {
		return errStale
	}
	r.needsTitle = false
	r.cancelled = true
	r.cancel()
	// Persist the opt-out even if the provider takes time to exit.
	if pending := s.delegations(c.ID); len(pending) > 0 {
		setPending(pending, false)
		s.flush()
	}
	if job := s.titles[c.ID]; job.runID == c.RunID {
		s.cancelTitle(c.ID)
	}
	return nil
}

func (s *server) project(path string) (session.Project, bool) {
	for _, project := range s.state.Projects {
		if project.Path == path {
			return project, true
		}
	}
	return session.Project{}, false
}

func (s *server) discard(p *peer) {
	s.send(p, session.Event{Kind: session.Deleted, ID: p.pending.ID, Self: true})
	p.pending = nil
}

func (s *server) updateSettings(p *peer, c *session.Chat) {
	if p.pending != nil && p.pending.ID == c.ID {
		s.send(p, session.Event{Kind: session.Changed, Chat: c})
	} else {
		s.changed(c, "")
	}
}

// Only an explicit user choice sets the default. Child sessions and a
// model that forces standard speed must leave the user's choice alone.
func (s *server) rememberSpeed(c *session.Chat) {
	if c.ParentID != 0 || !session.SupportsFastMode(c.Agent) || c.Speed == "" {
		return
	}
	fast := c.Speed == session.Fast
	if s.state.FastDefaults[c.Agent] == fast {
		return
	}
	s.state.FastDefaults[c.Agent] = fast
	s.scheduleSave()
	s.broadcast(session.Event{Kind: session.FastDefaults, FastDefaults: s.state.FastDefaults})
}

func (s *server) notifyOthers(p *peer, event session.Event) {
	for client := range s.clients {
		if client.attached && client != p {
			s.send(client, event)
		}
	}
}

// Only nonempty chats belong in shared history. Clearing the last draft
// returns the composer to its editor without leaving a saved placeholder.
func (s *server) syncHistory(p *peer, c *session.Chat) error {
	if c == p.pending {
		if !c.Empty() {
			s.state.Chats = append(s.state.Chats, *c)
			s.state.SelectedID = c.ID
			p.pending = nil
			s.notifyOthers(p, session.Event{Kind: session.Created, Chat: c})
		}
	} else if c.Empty() {
		if err := s.remove(c.ID); err != nil {
			return err
		}
		if p.pending != nil {
			s.discard(p)
		}
		blank := *c
		p.pending = &blank
		s.notifyOthers(p, session.Event{Kind: session.Deleted, ID: c.ID})
	}
	return nil
}

func (s *server) create(p *peer, project session.Project, cmd session.Command) error {
	return s.prepareChat(s.ctx, project, cmd, "", func(c *session.Chat, err error) {
		if !s.clients[p] {
			return
		}
		if err != nil {
			s.fail(p, cmd, err)
			return
		}
		if p.pending != nil {
			s.discard(p)
		}
		p.pending = c
		if cmd.RememberSpeed {
			s.rememberSpeed(c)
		}
		s.send(p, session.Event{Kind: session.Created, Chat: c, Self: true})
	})
}

// Reserve the ID on the engine loop. Only Git runs off-loop.
func (s *server) prepareChat(ctx context.Context, project session.Project, cmd session.Command, branch string, ready func(*session.Chat, error)) error {
	if !slices.Contains(session.ThinkingLevels[cmd.Agent], cmd.Thinking) {
		return errors.New("unsupported thinking level for this harness")
	}
	if cmd.Speed != "" && (!session.SupportsFastMode(cmd.Agent) || cmd.Speed != session.Standard && cmd.Speed != session.Fast) {
		return errors.New("speed must be standard or fast and is only available for Claude and Codex")
	}
	s.state.LastChatID++
	id := s.state.LastChatID
	commit := func(worktree string) {
		ready(&session.Chat{
			ID: id, Agent: cmd.Agent, Model: cmd.Model, Thinking: cmd.Thinking, Speed: cmd.Speed,
			ApprovalMode: session.NoApprovals,
			Title:        "New chat", Status: "ready", Scroll: session.Latest,
			Worktree: worktree, Project: project.Name, ProjectPath: project.Path,
		}, nil)
	}
	if !cmd.Worktree {
		commit("Current directory")
		return nil
	}
	// Persist the reserved chat ID before starting Git.
	if err := s.save(0); err != nil {
		return err
	}
	s.workers.Go(func() {
		path, err := createWorktree(ctx, project.Path, branch, worktreeName)
		s.post(func() {
			if err != nil {
				ready(nil, fmt.Errorf("Worktree: %w", err))
			} else {
				commit(path)
			}
		})
	})
	return nil
}

func (s *server) remove(id int) error {
	chats, selected := s.state.Chats, s.state.SelectedID
	pending := s.delegations(id)
	setPending(pending, false)
	i := slices.IndexFunc(chats, func(chat session.Chat) bool { return chat.ID == id })
	s.state.Chats = slices.Delete(slices.Clone(chats), i, i+1)
	s.compactPins()
	if selected == id {
		s.state.SelectedID = 0
		if len(s.state.Chats) > 0 {
			s.state.SelectedID = s.state.Chats[min(i, len(s.state.Chats)-1)].ID
		}
	}
	if err := s.save(id); err != nil {
		setPending(pending, true)
		s.state.Chats, s.state.SelectedID = chats, selected
		return err
	}
	return nil
}

func (s *server) delete(c *session.Chat) error {
	id, runID := c.ID, c.RunID
	if err := s.remove(id); err != nil {
		return err
	}
	s.stopLoop(c)
	s.cancelTitle(id)
	s.cancelPrediction(id)
	if r := s.runs[runID]; r != nil {
		s.resolveSteer(c, r, errStale)
		r.cancel()
		delete(s.runs, runID)
		close(r.changed)
	}
	s.broadcast(session.Event{Kind: session.Deleted, ID: id})
	if c.ParentID != 0 {
		s.deliverResults(s.chat(c.ParentID))
	}
	return nil
}
