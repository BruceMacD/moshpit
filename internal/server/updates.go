package server

import (
	"context"
	"errors"
	"slices"
	"time"

	"moshpit/internal/harness"
	"moshpit/internal/session"
)

type updateBackend interface {
	Check(context.Context, int) (session.HarnessUpdate, error)
	Apply(context.Context, int, session.HarnessUpdate) (session.HarnessUpdate, error)
}

type harnessUpdates struct {
	backend updateBackend
	started bool
	rows    [session.AgentCount]session.HarnessUpdate
	slots   [session.AgentCount]struct {
		next       time.Time
		checkID    int
		cancel     context.CancelFunc
		users      int
		installing chan struct{}
	}
}

func (s *server) hasAutomaticUpdates() bool {
	return slices.Contains(s.state.UpdatePolicies[:], session.AutoWhenIdle)
}

// Only attached TUIs subscribe. Inspect and MCP connections never initiate
// checks or receive unsolicited events.
func (s *server) publishUpdates() {
	for p := range s.clients {
		if p.watchUpdates {
			s.send(p, session.Event{Kind: session.Updates, Installed: s.installed, Updates: &s.updates.rows})
		}
	}
}

// Keep one cache across reconnects and multiple terminals. Timers and CLI
// workers only post results back to the state owner.
func (s *server) checkUpdates(force bool) {
	u := &s.updates
	if !u.started {
		u.started = true
		if u.backend == nil {
			u.backend = harness.Updater{}
		}
		s.workers.Go(func() {
			tick := time.NewTicker(15 * time.Minute)
			defer tick.Stop()
			for {
				select {
				case <-s.ctx.Done():
					return
				case <-tick.C:
					s.post(func() {
						s.refreshHarnesses()
						s.checkUpdates(false)
					})
				}
			}
		})
	}
	before := u.rows
	for agent := range session.Agents {
		s.checkHarness(agent, force)
	}
	if force || u.rows != before {
		s.publishUpdates()
	}
}

func (s *server) checkHarness(agent int, force bool) {
	u := &s.updates
	row, slot := &u.rows[agent], &u.slots[agent]
	policy := s.state.UpdatePolicies[agent]
	if row.Status == session.Installing {
		return
	}
	if !s.installed[agent] || policy == session.UpdatesOff {
		if slot.cancel != nil {
			slot.cancel()
			slot.cancel = nil
			slot.checkID++
		}
		*row = session.HarnessUpdate{Policy: policy}
		slot.next = time.Time{}
		return
	}
	if row.Status == session.Checking || row.Status == session.WaitingForIdle || !force && time.Now().Before(slot.next) {
		return
	}
	ctx, cancel := context.WithTimeout(s.ctx, 25*time.Second)
	slot.cancel = cancel
	slot.checkID++
	id := slot.checkID
	*row = session.HarnessUpdate{Policy: policy, Status: session.Checking, Version: row.Version}
	s.workers.Go(func() {
		defer cancel()
		result, err := u.backend.Check(ctx, agent)
		s.post(func() {
			if id != slot.checkID {
				return
			}
			slot.cancel = nil
			result.Policy = s.state.UpdatePolicies[agent]
			slot.next = time.Now().Add(6 * time.Hour)
			if err != nil {
				result.Status, result.Detail = session.CheckFailed, err.Error()
				slot.next = time.Now().Add(30 * time.Minute)
			} else if result.Policy == session.AutoWhenIdle && result.Status == session.Available && result.Command != "" {
				result.Status = session.WaitingForIdle
			}
			*row = result
			s.startReadyUpdate()
			s.publishUpdates()
		})
	})
}

func (s *server) handleUpdate(p *peer, cmd session.Command) error {
	if !p.watchUpdates {
		return errors.New("open the updates screen in Moshpit")
	}
	if cmd.Kind == session.CheckUpdates {
		s.refreshHarnesses()
		s.checkUpdates(true)
		return nil
	}
	agent := cmd.Agent
	row := &s.updates.rows[agent]
	if !s.installed[agent] || row.Status == session.Installing {
		return errors.New("harness unavailable or updating")
	}
	switch cmd.Kind {
	case session.SetUpdatePolicy:
		if cmd.UpdatePolicy != session.Notify && cmd.UpdatePolicy != session.AutoWhenIdle && cmd.UpdatePolicy != session.UpdatesOff {
			return errors.New("unknown update policy")
		}
		prev := s.state.UpdatePolicies[agent]
		if prev == cmd.UpdatePolicy {
			return nil
		}
		s.state.UpdatePolicies[agent] = cmd.UpdatePolicy
		if err := s.save(0); err != nil {
			s.state.UpdatePolicies[agent] = prev
			return err
		}
		row.Policy = cmd.UpdatePolicy
		if row.Status == session.WaitingForIdle {
			row.Status = session.Available
		}
		if row.Policy == session.AutoWhenIdle && row.Status == session.Available && row.Command != "" {
			row.Status = session.WaitingForIdle
		} else if row.Policy == session.UpdatesOff || prev == session.UpdatesOff {
			s.checkHarness(agent, true)
		}
	case session.ApplyUpdate:
		if row.Status != session.Available || row.Command == "" || row.Latest != cmd.Text {
			return errors.New("update changed or unavailable, check again")
		}
		row.Status = session.WaitingForIdle
	case session.CancelUpdate:
		if row.Status != session.WaitingForIdle {
			return errors.New("no update waiting")
		}
		row.Status = session.Available
	}
	s.startReadyUpdate()
	s.publishUpdates()
	return nil
}

// Serialize installers (several harnesses can share one package manager).
// Delay the install until even title generation, suggestions and discovery
// have released the executable. Other harnesses remain usable throughout.
func (s *server) startReadyUpdate() {
	u := &s.updates
	for i := range u.slots {
		if u.slots[i].installing != nil {
			return
		}
	}
	for agent, ready := range u.rows {
		slot := &u.slots[agent]
		if ready.Status != session.WaitingForIdle || slot.users != 0 {
			continue
		}
		u.rows[agent].Status = session.Installing
		slot.installing = make(chan struct{})
		s.workers.Go(func() {
			ctx, cancel := context.WithTimeout(s.ctx, 15*time.Minute)
			defer cancel()
			result, err := u.backend.Apply(ctx, agent, ready)
			s.post(func() {
				close(slot.installing)
				slot.installing = nil
				result.Policy = s.state.UpdatePolicies[agent]
				if err != nil {
					result.Status, result.Detail = session.CheckFailed, err.Error()
				}
				u.rows[agent] = result
				slot.next = time.Now().Add(6 * time.Hour)
				s.installed[agent] = harness.Installed(agent)
				s.startReadyUpdate()
				s.publishUpdates()
			})
		})
		return
	}
}

// Reserve on the server loop, before spawning a worker. A new turn arriving
// during installation can still be cancelled while it waits off the loop.
type harnessLease struct {
	installing <-chan struct{}
	release    func()
}

func (s *server) reserveHarness(agent int) harnessLease {
	slot := &s.updates.slots[agent]
	slot.users++
	return harnessLease{installing: slot.installing, release: func() {
		s.post(func() {
			slot.users--
			if slot.users == 0 && s.updates.rows[agent].Status == session.WaitingForIdle {
				s.startReadyUpdate()
				s.publishUpdates()
			}
		})
	}}
}

func (l harnessLease) wait(ctx context.Context) error {
	if l.installing != nil {
		select {
		case <-l.installing:
		case <-ctx.Done():
		}
	}
	return ctx.Err()
}

func (s *server) harnessTask(agent int, task func()) {
	lease := s.reserveHarness(agent)
	s.workers.Go(func() {
		defer lease.release()
		if lease.wait(s.ctx) == nil {
			task()
		}
	})
}
