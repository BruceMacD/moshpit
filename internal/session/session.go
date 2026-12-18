// Package session describes the workspace shared by the server and its clients.
package session

import (
	"path/filepath"
	"strings"
	"time"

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

// Step describes the activity without echoing reasoning, reply text or tool output.
func (m Message) Step() string {
	switch m.Role {
	case "thinking":
		return "Thinking"
	case "agent":
		return "Writing reply"
	case "tool":
		name, arg, _ := strings.Cut(m.Text, " ")
		tool := strings.ToLower(name)
		action := toolActions[tool]
		if action == "" || arg == "" {
			return PromptTitle("Using " + m.Text)
		}
		switch tool {
		case "read", "write", "edit", "multiedit":
			if filepath.IsAbs(arg) {
				arg = filepath.Base(arg)
			}
		}
		return PromptTitle(action + " " + arg)
	}
	return "Generating"
}

var toolActions = map[string]string{
	"read": "Reading", "write": "Writing", "edit": "Editing", "multiedit": "Editing",
	"bash": "Running", "run": "Running", "ls": "Listing",
	"grep": "Searching for", "glob": "Searching for", "find": "Searching for",
	"search": "Searching for", "websearch": "Searching for",
	"webfetch": "Fetching", "fetch": "Fetching",
}

type Approval struct {
	ID   int
	Text string
}

type Chat struct {
	ID           int
	Title        string
	Agent        int
	Model        string
	Worktree     string
	Status       string
	Messages     []Message
	Draft        string
	Cursor       int
	Scroll       int
	Project      string
	ProjectPath  string
	Pinned       bool
	Unread       bool
	RunID        int
	RunStartedAt time.Time `json:",omitzero"` // Live run only; runs do not survive a server restart.
	RunStep      string    `json:",omitempty"`
	SessionID    string
	Approval     *Approval
}

// Empty reports whether closing the composer would lose no saved work.
func (c *Chat) Empty() bool {
	return len(c.Messages) == 0 && c.SessionID == "" && !c.Pinned &&
		c.Status != "working" && strings.TrimSpace(c.Draft) == ""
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
