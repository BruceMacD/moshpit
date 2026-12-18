package server

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"pit/internal/harness"
	"pit/internal/session"
)

func (s *server) handle(p *peer, cmd session.Command) error {
	if !p.attached {
		if cmd.Kind != session.Attach || !filepath.IsAbs(cmd.Path) {
			return errors.New("attach with an absolute project path first")
		}
		p.cwd = filepath.Clean(cmd.Path)
		if _, added := s.registerProject(p.cwd); added {
			s.scheduleSave()
		}
		p.attached = true
		s.send(p, session.Event{Kind: session.Snapshot, State: &s.state, Installed: s.installed})
		return nil
	}
	if cmd.Agent < 0 || cmd.Agent >= session.AgentCount {
		return errors.New("unknown agent")
	}
	switch cmd.Kind {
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
	case session.QuitAll:
		s.stop()
		return nil
	case session.Create, session.Discover:
		project, ok := s.project(cmd.Path)
		if !ok {
			return errors.New("unknown project")
		}
		if cmd.Kind == session.Discover {
			s.workers.Go(func() {
				ctx, cancel := context.WithTimeout(s.ctx, 10*time.Second)
				defer cancel()
				models, err := harness.Models(ctx, cmd.Agent, project.Path)
				s.post(func() {
					event := session.Event{Kind: session.Catalog, Agent: cmd.Agent, Models: models}
					if err != nil {
						event.Notice = err.Error()
					}
					s.send(p, event)
				})
			})
			return nil
		}
		return s.create(p, project, cmd)
	case session.Star:
		f := session.Favorite{Agent: cmd.Agent, Model: cmd.Model}
		i := slices.Index(s.state.Favorites, f)
		if cmd.Enabled && i < 0 {
			s.state.Favorites = append(s.state.Favorites, f)
		} else if !cmd.Enabled && i >= 0 {
			s.state.Favorites = slices.Delete(s.state.Favorites, i, i+1)
		}
		s.scheduleSave()
		s.broadcast(session.Event{Kind: session.Starred, Favorites: s.state.Favorites})
		return nil
	}
	c := p.pending
	if c == nil || c.ID != cmd.ID {
		c = s.chat(cmd.ID)
	}
	if c == nil {
		return errors.New("chat no longer exists")
	}
	switch cmd.Kind {
	case session.Prompt:
		return s.prompt(p, c, cmd)
	case session.Cancel, session.Decide:
		r := s.runs[c.RunID]
		if r == nil || cmd.RunID != c.RunID {
			return errStale
		}
		if cmd.Kind == session.Cancel {
			r.needsTitle = false
			r.cancel()
			if job := s.titles[c.ID]; job.runID == c.RunID {
				s.cancelTitle(c.ID)
			}
			return nil
		}
		if c.Approval == nil || c.Approval.ID != cmd.ApprovalID {
			return errors.New("this request has already been answered")
		}
		r.reply <- cmd.Enabled
		c.Approval, c.Unread = nil, false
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
		prev := c.Pinned
		c.Pinned = cmd.Enabled
		if err := s.syncHistory(p, c); err != nil {
			c.Pinned = prev
			return err
		}
		s.updateSettings(p, c)
	case session.Choose:
		if c.Status == "working" || (c.Agent != cmd.Agent && (len(c.Messages) > 0 || c.SessionID != "")) {
			return errors.New("cannot change the agent for this conversation")
		}
		c.Agent, c.Model = cmd.Agent, cmd.Model
		s.updateSettings(p, c)
	case session.Preferences:
		if d := cmd.Draft; d != nil {
			if d.Cursor < 0 || d.Cursor > len(d.Text) || !utf8.ValidString(d.Text[:d.Cursor]) {
				return errors.New("invalid draft cursor")
			}
			prev, cursor, title := c.Draft, c.Cursor, c.Title
			c.Draft, c.Cursor, c.Scroll = d.Text, d.Cursor, cmd.Scroll
			if prev != c.Draft {
				c.UpdateDraftTitle()
			}
			// Creation and withdrawal already notify other terminals.
			shareTitle := title != c.Title && c != p.pending && !c.Empty() && len(s.clients) > 1
			if err := s.syncHistory(p, c); err != nil {
				c.Draft, c.Cursor, c.Title = prev, cursor, title
				return err
			}
			if shareTitle {
				patch := *c
				patch.Draft, patch.Cursor, patch.Scroll = "", 0, 0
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
	s.state.LastChatID++
	id := s.state.LastChatID
	commit := func(worktree string) {
		if !s.clients[p] {
			return
		}
		if p.pending != nil {
			s.discard(p)
		}
		p.pending = &session.Chat{ID: id, Agent: cmd.Agent, Model: cmd.Model, Title: "New chat", Status: "ready", Worktree: worktree, Project: project.Name, ProjectPath: project.Path, Scroll: session.Latest}
		s.send(p, session.Event{Kind: session.Created, Chat: p.pending, Self: true})
	}
	if !cmd.Worktree {
		commit("Current directory")
		return nil
	}
	// Reserve the ID before starting Git; a worktree can outlive the chat.
	if err := s.save(0); err != nil {
		return err
	}
	s.workers.Go(func() {
		dir := project.Path
		slug := fmt.Sprintf("session-%d", id)
		path := filepath.Join(filepath.Dir(dir), "."+filepath.Base(dir)+"-worktrees", slug)
		git := exec.CommandContext(s.ctx, "git", "worktree", "add", "-b", "pit/"+slug, path, "HEAD")
		git.Dir = dir
		output, err := git.CombinedOutput()
		s.post(func() {
			if err != nil {
				s.fail(p, cmd, fmt.Errorf("Worktree: %w: %s", err, strings.TrimSpace(string(output))))
			} else {
				commit(path)
			}
		})
	})
	return nil
}

func (s *server) remove(id int) error {
	chats, selected := s.state.Chats, s.state.SelectedID
	i := slices.IndexFunc(chats, func(chat session.Chat) bool { return chat.ID == id })
	s.state.Chats = slices.Delete(slices.Clone(chats), i, i+1)
	if selected == id {
		s.state.SelectedID = 0
		if len(s.state.Chats) > 0 {
			s.state.SelectedID = s.state.Chats[min(i, len(s.state.Chats)-1)].ID
		}
	}
	if err := s.save(id); err != nil {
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
	s.cancelTitle(id)
	if r := s.runs[runID]; r != nil {
		r.cancel()
		delete(s.runs, runID)
	}
	s.broadcast(session.Event{Kind: session.Deleted, ID: id})
	return nil
}
