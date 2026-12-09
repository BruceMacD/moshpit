package main

import (
	"context"
	"errors"
	"strings"

	tea "charm.land/bubbletea/v2"
)

func (m *model) startAgent(request harnessRequest) tea.Cmd {
	if chat := m.chatByRun(request.runID); chat != nil {
		chat.messages = append(chat.messages, message{role: "agent"})
	}
	stream := &agentStream{
		events:  make(chan harnessEvent, 64),
		done:    make(chan error, 1),
		process: request,
	}
	m.agentStream = stream
	go func() {
		stream.done <- m.harness.run(context.Background(), request, func(event harnessEvent) {
			stream.events <- event
		})
		close(stream.events)
	}()
	return waitAgentEvent(stream)
}

func waitAgentEvent(stream *agentStream) tea.Cmd {
	return func() tea.Msg {
		event, ok := <-stream.events
		if !ok {
			return agentFinishedMsg{runID: stream.process.runID, err: <-stream.done}
		}
		return agentEventMsg{runID: stream.process.runID, event: event}
	}
}

func (m *model) applyAgentEvent(msg agentEventMsg) tea.Cmd {
	if m.agentStream == nil || m.agentStream.process.runID != msg.runID {
		return nil
	}
	chat := m.chatByRun(msg.runID)
	if chat == nil {
		return waitAgentEvent(m.agentStream)
	}
	event := msg.event
	switch event.kind {
	case "session":
		chat.sessionID = event.sessionID
	case "text":
		m.appendAgentText(chat, "agent", event.text)
	case "thinking":
		m.appendAgentText(chat, "thinking", event.text)
	case "tool":
		m.appendAgentText(chat, "tool", event.text)
	}
	chat.scroll = 10_000
	m.spinner = (m.spinner + 1) % len(spinnerFrames)
	return waitAgentEvent(m.agentStream)
}

func (m *model) appendAgentText(chat *chat, role, text string) {
	if text == "" {
		return
	}
	if len(chat.messages) > 0 && chat.messages[len(chat.messages)-1].role == role {
		chat.messages[len(chat.messages)-1].text += text
		return
	}
	chat.messages = append(chat.messages, message{role: role, text: text})
}

func (m *model) finishAgent(msg agentFinishedMsg) tea.Cmd {
	if m.agentStream == nil || m.agentStream.process.runID != msg.runID {
		return nil
	}
	m.agentStream = nil
	m.agentRunning = false
	chat := m.chatByRun(msg.runID)
	if chat == nil {
		return nil
	}
	chat.status = "done"
	chat.age = "now"
	chat.scroll = 10_000
	if msg.err != nil {
		chat.status = "error"
		if errors.Is(msg.err, context.Canceled) || strings.Contains(msg.err.Error(), "signal: killed") {
			m.appendAgentText(chat, "agent", "Run cancelled.")
			m.notice = "Claude run cancelled"
		} else {
			m.appendAgentText(chat, "agent", "Claude Code error: "+msg.err.Error())
			m.notice = "Claude Code failed · see transcript"
		}
	} else {
		m.notice = "✓ " + chat.title + " finished"
	}
	if m.selectedChatRun() != msg.runID {
		chat.unread = true
	}
	return nil
}

func (m *model) cancelAgent(runID int) {
	if m.agentStream == nil || m.agentStream.process.runID != runID {
		return
	}
	m.harness.cancel(runID)
	m.notice = "Cancelling Claude run…"
}

func (m *model) chatByRun(runID int) *chat {
	for i := range m.chats {
		if m.chats[i].runID == runID {
			return &m.chats[i]
		}
	}
	return nil
}

func (m model) selectedChatRun() int {
	if m.selected < 0 || m.selected >= len(m.chats) {
		return 0
	}
	return m.chats[m.selected].runID
}

func (m *model) CloseAgents() {
	if m.agentStream != nil {
		m.harness.cancel(m.agentStream.process.runID)
	}
}
