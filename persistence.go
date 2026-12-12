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
	saveGeneration int
}

// inputSaveDelay batches saves while typing so SQLite writes never delay a keystroke.
const inputSaveDelay = 500 * time.Millisecond

type saveTickMsg struct{ generation int }

func newPersistentModel(ctx context.Context, projectPath string, store *store) (persistentModel, error) {
	m := newModel(projectPath)
	populated, err := store.hasChats(ctx)
	if err != nil {
		return persistentModel{}, err
	}
	if populated {
		if err := store.load(ctx, &m); err != nil {
			return persistentModel{}, fmt.Errorf("load sessions: %w", err)
		}
		for i := range m.chats {
			if m.chats[i].agent == 0 && m.chats[i].status == "working" {
				m.chats[i].status = "ready"
				m.chats[i].age = "stopped"
			}
		}
		m.notice = "Restored local sessions"
	} else if err := store.save(ctx, m); err != nil {
		return persistentModel{}, fmt.Errorf("seed local sessions: %w", err)
	}
	return persistentModel{model: m, store: store, saveContext: ctx}, nil
}

func (m persistentModel) Init() tea.Cmd { return m.model.Init() }

func (m persistentModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	updated, command := m.model.Update(msg)
	m.model = updated.(model)
	if m.model.persistNow {
		m.model.persistNow = false
		if err := m.store.save(m.saveContext, m.model); err != nil {
			m.saveErr = fmt.Errorf("save new Claude session: %w", err)
			m.model.notice = "SQLite save failed: " + err.Error()
			return m, nil
		}
	}
	if m.saveErr != nil {
		return m, command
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
	_, agentEvent := msg.(agentEventMsg)
	_, agentFinished := msg.(agentFinishedMsg)
	completed := false
	if tick, ok := msg.(activityTickMsg); ok {
		completed = tick.remaining == 0
	}
	if completed || agentEvent || agentFinished {
		m.save()
	}
	return m, command
}

func (m *persistentModel) save() {
	if err := m.store.save(m.saveContext, m.model); err != nil {
		err = fmt.Errorf("save sessions: %w", err)
		m.saveErr = err
		m.model.notice = "SQLite save failed: " + err.Error()
	}
}

func (m persistentModel) View() tea.View { return m.model.View() }

func (m persistentModel) Close() error {
	if m.saveErr != nil {
		return m.saveErr
	}
	return m.store.save(m.saveContext, m.model)
}
