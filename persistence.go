package main

import (
	"context"
	"fmt"

	tea "charm.land/bubbletea/v2"
)

type persistentModel struct {
	model
	store       *store
	saveContext context.Context
	saveErr     error
}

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
	_, keyEvent := msg.(tea.KeyPressMsg)
	_, mouseClick := msg.(tea.MouseClickMsg)
	_, mouseRelease := msg.(tea.MouseReleaseMsg)
	_, agentEvent := msg.(agentEventMsg)
	_, agentFinished := msg.(agentFinishedMsg)
	completed := false
	if tick, ok := msg.(activityTickMsg); ok {
		completed = tick.remaining == 0
	}
	if keyEvent || mouseClick || mouseRelease || completed || agentEvent || agentFinished {
		if err := m.store.save(m.saveContext, m.model); err != nil {
			err = fmt.Errorf("save sessions: %w", err)
			m.saveErr = err
			m.model.notice = "SQLite save failed: " + err.Error()
		}
	}
	return m, command
}

func (m persistentModel) View() tea.View { return m.model.View() }

func (m persistentModel) Close() error {
	if m.saveErr != nil {
		return m.saveErr
	}
	return m.store.save(m.saveContext, m.model)
}
