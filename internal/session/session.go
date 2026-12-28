// Package session describes the workspace shared by the server and its clients.
package session

import (
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"
)

const (
	Claude = iota
	Codex
	Pi
	OMP
	OpenCode
	Hermes
	Antigravity
	AgentCount
)

const DefaultModel = "Default"
const Latest = 1<<31 - 1

var Agents = [AgentCount]struct{ Name, Mark string }{
	Claude:      {"Claude", "✳"},
	Codex:       {"Codex", "✺"},
	Pi:          {"Pi", "π"},
	OMP:         {"Omp", "Π"},
	OpenCode:    {"OpenCode", "▣"},
	Hermes:      {"Hermes", "Ħ"},
	Antigravity: {"Antigravity", "Λ"},
}

// ThinkingLevels uses the CLI's native values. Empty leaves its settings alone.
var ThinkingLevels = [AgentCount][]string{
	Claude:      {"", "low", "medium", "high", "xhigh", "max"},
	Codex:       {"", "low", "medium", "high", "xhigh", "max"},
	Pi:          {"", "off", "minimal", "low", "medium", "high", "xhigh", "max"},
	OMP:         {"", "off", "minimal", "low", "medium", "high", "xhigh", "max", "persistent", "auto"},
	OpenCode:    {"", "minimal", "low", "medium", "high", "xhigh", "max"},
	Hermes:      {"", "none", "minimal", "low", "medium", "high", "xhigh", "max", "ultra", "persistent"},
	Antigravity: {"", "none", "low", "medium", "high", "xhigh", "max"},
}

// An unset speed preserves the CLI's configuration for existing sessions.
// Standard explicitly opts out, even if the CLI defaults to Fast.
type Speed string

const (
	Standard Speed = "standard"
	Fast     Speed = "fast"
)

func SupportsFastMode(agent int) bool {
	return agent == Claude || agent == Codex
}

type Project struct {
	Name string
	Path string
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
			return Summary("Using " + m.Text)
		}
		switch tool {
		case "read", "write", "edit", "multiedit":
			if filepath.IsAbs(arg) {
				arg = filepath.Base(arg)
			}
		}
		return Summary(action + " " + arg)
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
	ID                     int
	Title, Reason, Context string
	Text                   string // Exact command or other action details.
	IsCommand              bool
}

// A receipt identifies the exact transcript interval of a prompt from
// another session, even after a later turn starts. End is exclusive.
type Receipt struct {
	RunID, SenderID int
	Start, End      int
	Status          string
	// PendingDelivery is set only for an uncollected create_session turn.
	PendingDelivery bool
}

// Queued prompts are immutable. Only a compact preview travels with chat
// updates. Full text and submitted image bytes stay on the server until sent.
type QueuedPrompt struct {
	RunID, SenderID int
	Text            string
	Images          []Image `json:",omitempty"`
}

type Mailbox struct {
	Items         []QueuedPrompt `json:"-"`
	Count, LastID int
	Preview       string
}

func NewMailbox(items []QueuedPrompt) *Mailbox {
	if len(items) == 0 {
		return nil
	}
	last := items[len(items)-1]
	return &Mailbox{Items: items, Count: len(items), LastID: last.RunID, Preview: PromptTitle(last.Text)}
}

// Loop is live only for the lifetime of the server. Its first run identifies
// the schedule even when a new iteration starts while /stop is in transit.
type Loop struct {
	ID       int
	Interval time.Duration
}

type Chat struct {
	ID           int
	ParentID     int       `json:",omitempty"`
	Receipts     []Receipt `json:"-"`
	Title        string
	Agent        int
	Model        string
	Thinking     string `json:",omitempty"`
	Speed        Speed  `json:",omitempty"`
	Worktree     string
	Status       string
	Messages     []Message
	Suggestion   string `json:",omitempty"` // Live suggestion for this run, separate from saved drafts.
	Draft        string
	Attachments  *Attachments `json:",omitempty"`
	Cursor       int
	Scroll       int
	Project      string
	ProjectPath  string
	PinNumber    int `json:",omitempty"` // Zero for unpinned chats.
	Unread       bool
	RunID        int
	Loop         *Loop     `json:",omitempty"`
	LastUsedAt   time.Time `json:",omitzero"` // First draft until a prompt is accepted, then the latest prompt.
	RunStartedAt time.Time `json:",omitzero"` // Live run only; runs do not survive a server restart.
	RunStep      string    `json:",omitempty"`
	SessionID    string
	Usage        *Usage        `json:",omitempty"`
	UsageReports []UsageReport `json:",omitempty"`
	Approval     *Approval
	Question     *QuestionSet `json:",omitempty"`
	Mailbox      *Mailbox     `json:",omitempty"`
	Steering     bool         `json:",omitempty"`

	// Original run while resuming a task after delegated work.
	ContinuationOf int `json:",omitempty"`

	// Only the preference persists. A running CLI keeps its launch mode.
	ApprovalMode    ApprovalMode `json:",omitempty"`
	RunApprovalMode ApprovalMode `json:",omitempty"`
}

// Stored values 0 and 1 preserve the former Ask/Auto preference.
type ApprovalMode int

const (
	Ask ApprovalMode = iota
	AutoReview
	NoApprovals
)

func SupportsAutoReview(agent int) bool {
	return agent == Claude || agent == Codex
}

func (mode ApprovalMode) Next(agent int) ApprovalMode {
	switch mode {
	case Ask:
		if SupportsAutoReview(agent) {
			return AutoReview
		}
		return NoApprovals
	case AutoReview:
		return NoApprovals
	default:
		return Ask
	}
}

func SupportsSteering(agent int) bool {
	return agent == Claude || agent == Codex || agent == Pi || agent == OMP
}

func (c *Chat) FinishReceipt(status string) {
	for i := len(c.Receipts) - 1; i >= 0; i-- {
		r := &c.Receipts[i]
		if r.RunID < c.RunID {
			break
		}
		if r.RunID == c.RunID && r.Status == "working" {
			r.Status, r.End = status, len(c.Messages)
			return
		}
	}
}

func (c *Chat) Directory() string {
	if filepath.IsAbs(c.Worktree) {
		return c.Worktree
	}
	return c.ProjectPath
}

// Empty reports whether closing the composer would lose no saved work.
func (c *Chat) Empty() bool {
	return len(c.Messages) == 0 && c.SessionID == "" && c.PinNumber == 0 &&
		c.Status != "working" && strings.TrimSpace(c.Draft) == ""
}

type State struct {
	Chats          []Chat
	Projects       []Project
	SelectedID     int
	SidebarWidth   int
	LastChatID     int
	LastRunID      int
	FastDefaults   [AgentCount]bool
	UpdatePolicies [AgentCount]UpdatePolicy `json:"-"`
}

// CompactPins preserves pin order without reordering chat history. The server
// and each terminal apply the same change on a single unpin or deletion event.
func CompactPins(pins []*Chat) bool {
	slices.SortStableFunc(pins, func(a, b *Chat) int { return a.PinNumber - b.PinNumber })
	changed := false
	for i, c := range pins {
		if c.PinNumber != i+1 {
			c.PinNumber = i + 1
			changed = true
		}
	}
	return changed
}

func Summary(text string) string {
	return ansi.Truncate(strings.Join(strings.Fields(text), " "), 64, "…")
}

func PromptTitle(prompt string) string {
	line := strings.TrimSpace(prompt)
	if end := strings.IndexAny(line, "\r\n"); end >= 0 {
		line = line[:end]
	}
	if strings.ContainsRune(line, '\x1b') {
		line = ansi.Strip(line)
	}
	if line == "" {
		return "New chat"
	}
	return Summary(line)
}

// Only the first draft names a chat. Its title follows edits, but its
// position in Recent is set once, when the draft first becomes nonblank.
func (c *Chat) UpdateDraftMetadata(editedAt time.Time) {
	if len(c.Messages) != 0 || c.SessionID != "" {
		return
	}
	c.Title = PromptTitle(c.Draft)
	if strings.TrimSpace(c.Draft) == "" {
		c.LastUsedAt = time.Time{}
	} else if c.LastUsedAt.IsZero() {
		c.LastUsedAt = editedAt
	}
}
