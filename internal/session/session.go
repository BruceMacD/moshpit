// Package session describes the workspace shared by the server and its clients.
package session

import (
	"strings"

	"github.com/charmbracelet/x/ansi"
)

const (
	Claude = iota
	Codex
	Pi
	AgentCount
)

const DefaultModel = "Default"
const Latest = 1<<31 - 1

var Agents = [AgentCount]struct{ Name, Mark string }{
	Claude: {"Claude", "✳"},
	Codex:  {"Codex", "✺"},
	Pi:     {"Pi", "π"},
}

type Project struct {
	Name string
	Path string
}

type Favorite struct {
	Agent int
	Model string
}

type Message struct {
	Role string
	Text string
}

type Approval struct {
	ID   int
	Text string
}

type Chat struct {
	ID          int
	Title       string
	Agent       int
	Model       string
	Worktree    string
	Status      string
	Messages    []Message
	Draft       string
	Cursor      int
	Scroll      int
	Project     string
	ProjectPath string
	Pinned      bool
	Unread      bool
	RunID       int
	SessionID   string
	Approval    *Approval
}

type State struct {
	Chats        []Chat
	Projects     []Project
	Favorites    []Favorite
	SelectedID   int
	SidebarWidth int
	LastChatID   int
	LastRunID    int
}

func PromptTitle(prompt string) string {
	return ansi.Truncate(strings.Join(strings.Fields(prompt), " "), 64, "…")
}
