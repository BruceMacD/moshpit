package session

import "time"

// Commands and events are ordered JSON streams on a single local connection.
// IDs are server-assigned; a client's selection index never goes over the wire.
const (
	Attach          = "attach"
	Inspect         = "inspect"
	MCP             = "mcp"
	ListDirs        = "list-dirs"
	ListSkills      = "list-skills"
	ListCommands    = "list-commands"
	ReportUsage     = "report-usage"
	AddProject      = "add-project"
	Create          = "create"
	Prompt          = "prompt"
	Steer           = "steer"
	Unqueue         = "unqueue"
	StartLoop       = "start-loop"
	Cancel          = "cancel"
	Decide          = "decide"
	Respond         = "respond"
	SetApprovalMode = "set-approval-mode"
	SetModel        = "set-model"
	ToggleFast      = "toggle-fast"
	Delete          = "delete"
	Discard         = "discard"
	Pin             = "pin"
	Discover        = "discover"
	CheckUpdates    = "check-updates"
	ApplyUpdate     = "apply-update"
	CancelUpdate    = "cancel-update"
	SetUpdatePolicy = "set-update-policy"
	Preferences     = "preferences"
	QuitAll         = "quit-all"
)

type Command struct {
	Kind                  string
	ID, RunID, ApprovalID int
	QuestionID            int           `json:",omitempty"`
	Answers               []Answer      `json:",omitempty"`
	LoopID                int           `json:",omitempty"`
	QueuedID              int           `json:",omitempty"`
	Interval              time.Duration `json:",omitempty"`
	Path, Text, Model     string
	Thinking              string       `json:",omitempty"`
	Speed                 Speed        `json:",omitempty"`
	RememberSpeed         bool         `json:",omitempty"`
	ApprovalMode          ApprovalMode `json:",omitempty"`
	IfIdle                bool         `json:",omitempty"`
	WatchUpdates          bool         `json:",omitempty"`
	UpdatePolicy          UpdatePolicy `json:",omitempty"`
	Agent                 int
	Worktree, Enabled     bool
	Draft                 *Draft  `json:",omitempty"`
	Images                []Image `json:",omitempty"`
	SidebarWidth, Scroll  int
	Read                  bool
}

type Draft struct {
	Text        string
	Cursor      int
	Attachments *Attachments `json:",omitempty"`
	StartedAt   time.Time    `json:",omitzero"` // First nonblank edit in a new chat.
	// Reuse the last draft's immutable attachments on this ordered connection.
	ReuseAttachments bool `json:",omitempty"`
}

// SlashCommand describes a command the harness accepts as a prompt.
// Name excludes the leading slash.
type SlashCommand struct {
	Name, Description string
}

const (
	Snapshot      = "snapshot"
	Directories   = "directories"
	Skills        = "skills"
	Commands      = "commands"
	UsageReported = "usage-reported"
	ProjectAdded  = "project-added"
	Created       = "created"
	Changed       = "changed"
	Deleted       = "deleted"
	Catalog       = "catalog"
	FastDefaults  = "fast-defaults"
	Updates       = "harness-updates"
	Failure       = "failure"
	Busy          = "busy"
	Stopped       = "stopped"
)

// ServerInfo is available without attaching a UI or loading chat history.
type ServerInfo struct {
	PID          int
	ActiveAgents int
}

type Event struct {
	SupportsAttachments bool `json:",omitempty"`
	Kind                string
	Server              *ServerInfo `json:",omitempty"`
	State               *State      `json:",omitempty"`
	Installed           [AgentCount]bool
	Updates             *[AgentCount]HarnessUpdate `json:",omitempty"`
	// Changed carries metadata plus only the new message fragments.
	Chat         *Chat             `json:",omitempty"`
	Report       *UsageReport      `json:",omitempty"`
	ID           int               `json:",omitempty"`
	Self         bool              `json:",omitempty"`
	Agent        int               `json:",omitempty"`
	Models       []string          `json:",omitempty"`
	FastModels   []string          `json:",omitempty"`
	FastDefaults [AgentCount]bool  `json:",omitzero"`
	ModelLabels  map[string]string `json:",omitempty"`
	ModelAliases map[string]string `json:",omitempty"`
	Path         string            `json:",omitempty"`
	Dirs         []string          `json:",omitempty"`
	Skills       []Skill           `json:",omitempty"`
	Commands     []SlashCommand    `json:",omitempty"`
	Project      *Project          `json:",omitempty"`
	Notice       string            `json:",omitempty"`
	Failed       *Command          `json:",omitempty"`
}

// Append coalesces successive deltas without conflating distinct tool calls.
func (c *Chat) Append(messages ...Message) {
	for _, msg := range messages {
		if msg.Text == "" {
			continue
		}
		n := len(c.Messages)
		if n > 0 && (msg.Role == "agent" || msg.Role == "thinking") && c.Messages[n-1].Role == msg.Role {
			c.Messages[n-1].Text += msg.Text
		} else {
			c.Messages = append(c.Messages, msg)
		}
	}
}
