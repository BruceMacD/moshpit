package main

import (
	"context"
	"fmt"
	"time"

	tea "charm.land/bubbletea/v2"
)

type persistentModel struct {
	model
	store       *store
	saveContext context.Context
	saveErr     error
	// saveGeneration counts input changes; a deferred save runs only for the latest one.
	saveGeneration    int
	checkpointPending bool
}

// inputSaveDelay batches saves while typing so SQLite writes never delay a keystroke.
const inputSaveDelay = 500 * time.Millisecond

type saveTickMsg struct{ generation int }

func newPersistentModel(ctx context.Context, projectPath string, store *store) (persistentModel, error) {
	m := newModel(projectPath)
	if err := store.load(ctx, &m); err != nil {
		m.CloseAgents()
		return persistentModel{}, fmt.Errorf("load sessions: %w", err)
	}
	return persistentModel{model: m, store: store, saveContext: ctx}, nil
}

func (m persistentModel) Init() tea.Cmd { return m.model.Init() }

func (m persistentModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	before := m.model
	updated, command := m.model.Update(msg)
	m.model = updated.(model)
	if m.deletedID != 0 {
		m.save()
		if m.saveErr != nil {
			before.showDelete = false
			before.notice = m.notice
			m.model = before
		} else {
			m.deletedID = 0
			if stream := m.streams[before.chat().runID]; stream != nil {
				stream.cancel()
			}
		}
		return m, nil
	}
	_, finished := msg.(agentFinishedMsg)
	_, worktree := msg.(worktreeMsg)
	if m.persistNow || finished || worktree {
		m.persistNow = false
		m.save()
		if m.saveErr != nil && m.nextRunID != before.nextRunID {
			m.finishAgent(agentFinishedMsg{m.chat().runID, m.saveErr})
			m.ticking = len(m.streams) > 0
			return m, nil
		}
		return m, command
	}
	if _, ok := msg.(checkpointMsg); ok {
		m.checkpointPending = false
		if len(m.streams) > 0 {
			m.save()
		}
		return m, command
	}
	if _, ok := msg.(agentEventMsg); ok && !m.checkpointPending {
		m.checkpointPending = true
		return m, tea.Batch(command, tea.Tick(time.Second, func(time.Time) tea.Msg { return checkpointMsg{} }))
	}
	if tick, ok := msg.(saveTickMsg); ok {
		if tick.generation == m.saveGeneration {
			m.save()
		}
		return m, command
	}
	_, keyEvent := msg.(tea.KeyPressMsg)
	_, paste := msg.(tea.PasteMsg)
	_, mouseClick := msg.(tea.MouseClickMsg)
	_, mouseRelease := msg.(tea.MouseReleaseMsg)
	if keyEvent || paste || mouseClick || mouseRelease {
		m.saveGeneration++
		generation := m.saveGeneration
		return m, tea.Batch(command, tea.Tick(inputSaveDelay, func(time.Time) tea.Msg {
			return saveTickMsg{generation: generation}
		}))
	}
	return m, command
}

type checkpointMsg struct{}

func (m *persistentModel) save() {
	m.saveErr = nil
	if err := m.store.save(m.saveContext, m.model); err != nil {
		err = fmt.Errorf("save sessions: %w", err)
		m.saveErr = err
		m.model.notice = "SQLite save failed: " + err.Error()
	}
}

func (m persistentModel) View() tea.View { return m.model.View() }

func (m persistentModel) Close() error {
	return m.store.save(m.saveContext, m.model)
}
