package main

import (
	"context"
	"errors"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
)

type agentStream struct {
	events chan harnessEvent
	done   chan struct{}
	cancel context.CancelFunc
	err    error // read only after events closes
}

type agentEventMsg struct {
	runID  int
	events []harnessEvent
}

type agentFinishedMsg struct {
	runID int
	err   error
}

type spinnerMsg struct{}

func spinnerTick() tea.Cmd {
	return tea.Tick(100*time.Millisecond, func(time.Time) tea.Msg { return spinnerMsg{} })
}

func (m *model) startAgent(req harnessRequest) tea.Cmd {
	ctx, cancel := context.WithCancel(m.ctx)
	stream := &agentStream{events: make(chan harnessEvent, 128), cancel: cancel, done: make(chan struct{})}
	m.streams[req.runID] = stream
	h := m.harness
	// Bubble Tea starts the command after persistence has saved the prompt.
	start := func() tea.Msg {
		go func() {
			emit := func(event harnessEvent) {
				select {
				case stream.events <- event:
				case <-ctx.Done():
				}
			}
			req.approve = func(detail string) bool {
				reply := make(chan bool, 1)
				emit(harnessEvent{kind: "approval", text: detail, reply: reply})
				select {
				case yes := <-reply:
					return yes
				case <-ctx.Done():
					return false
				}
			}
			stream.err = h.run(ctx, req, emit)
			close(stream.events)
			close(stream.done)
		}()
		return waitAgentEvent(req.runID, stream)()
	}
	if !m.ticking {
		m.ticking = true
		return tea.Batch(start, spinnerTick())
	}
	return start
}

// Deliver bursts in frame-sized batches instead of redrawing on every token.
func waitAgentEvent(runID int, stream *agentStream) tea.Cmd {
	return func() tea.Msg {
		first, ok := <-stream.events
		if !ok {
			return agentFinishedMsg{runID, stream.err}
		}
		msg := agentEventMsg{runID: runID, events: []harnessEvent{first}}
		timer := time.NewTimer(12 * time.Millisecond)
		defer timer.Stop()
		for len(msg.events) < 128 {
			select {
			case e, ok := <-stream.events:
				if !ok {
					return msg
				}
				msg.events = append(msg.events, e)
			case <-timer.C:
				return msg
			}
		}
		return msg
	}
}

func (m *model) applyAgentEvent(msg agentEventMsg) tea.Cmd {
	stream := m.streams[msg.runID]
	if stream == nil {
		return nil
	}
	chat := m.chatByRun(msg.runID)
	if chat == nil {
		// A deleted chat may still have queued events. Drain through completion.
		return waitAgentEvent(msg.runID, stream)
	}
	for i := 0; i < len(msg.events); i++ {
		event := msg.events[i]
		if (event.kind == "text" || event.kind == "thinking") && i+1 < len(msg.events) && msg.events[i+1].kind == event.kind {
			var chunk strings.Builder
			chunk.WriteString(event.text)
			for i+1 < len(msg.events) && msg.events[i+1].kind == event.kind {
				i++
				chunk.WriteString(msg.events[i].text)
			}
			event.text = chunk.String()
		}
		switch event.kind {
		case "session":
			if event.sessionID != chat.sessionID {
				chat.sessionID = event.sessionID
				m.persistNow = true
			}
		case "approval":
			chat.approval = &event
			if m.chat() != chat || !m.showConversation() {
				chat.unread = true
			}
		case "text":
			m.appendAgentText(chat, "agent", event.text)
		case "thinking", "tool", "result":
			m.appendAgentText(chat, event.kind, event.text)
		}
	}
	return waitAgentEvent(msg.runID, stream)
}

func (m *model) appendAgentText(chat *chat, role, text string) {
	if text == "" {
		return
	}
	n := len(chat.messages)
	if (role == "agent" || role == "thinking") && n > 0 && chat.messages[n-1].role == role {
		chat.messages[n-1].text += text
		return
	}
	chat.messages = append(chat.messages, message{role: role, text: text})
}

func (m *model) finishAgent(msg agentFinishedMsg) {
	stream := m.streams[msg.runID]
	if stream == nil {
		return
	}
	stream.cancel()
	delete(m.streams, msg.runID)
	chat := m.chatByRun(msg.runID)
	if chat == nil {
		return
	}
	name := agents[chat.agent].name
	chat.approval = nil
	chat.status = "done"
	m.notice = "✓ " + name + " finished"
	if msg.err != nil {
		chat.status = "error"
		if errors.Is(msg.err, context.Canceled) {
			chat.status = "cancelled"
			m.appendAgentText(chat, "notice", "Run cancelled.")
			m.notice = name + " run cancelled"
		} else {
			m.appendAgentText(chat, "notice", name+" error: "+msg.err.Error())
			m.notice = name + " failed · see transcript"
		}
	}
	if m.chat() != chat || !m.showConversation() {
		chat.unread = true
	}
}

func (m *model) cancelAgent(runID int) {
	if stream := m.streams[runID]; stream != nil {
		stream.cancel()
		m.notice = "Cancelling run…"
	}
}

func (m *model) chatByRun(runID int) *chat {
	for i := range m.chats {
		if m.chats[i].runID == runID {
			return &m.chats[i]
		}
	}
	return nil
}

func (m *model) CloseAgents() {
	m.cancel()
	// Let CommandContext terminate and reap children before main exits.
	if len(m.streams) == 0 {
		return
	}
	timeout := time.After(1500 * time.Millisecond)
	for _, s := range m.streams {
		select {
		case <-s.done:
		case <-timeout:
			return
		}
	}
}
