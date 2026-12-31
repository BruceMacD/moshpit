package tui

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"slices"
	"strings"
	"time"

	"moshpit/internal/session"
	"moshpit/internal/uiconfig"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
)

// The terminal owns only local presentation and editing state. A single reader
// receives ordered updates for every chat, regardless of which one has focus.
type client struct {
	model
	activity        rexActivity
	watcher         *uiWatcher
	lastAttachments *session.Attachments
	conn            net.Conn
	in              *json.Decoder
	out             *json.Encoder
	err             error

	restoreLightDark bool
}

func Run(conn net.Conn, project string, defaultUI bool) error {
	colors := defaultPalette
	if !defaultUI {
		var err error
		colors, err = loadPalette()
		if err != nil {
			return err
		}
	}
	prefs, err := loadSettings()
	if err != nil {
		return err
	}
	c := &client{conn: conn, in: json.NewDecoder(conn), out: json.NewEncoder(conn)}
	if err := c.out.Encode(session.Command{Kind: session.Attach, Path: project, WatchUpdates: true}); err != nil {
		return err
	}
	var initial session.Event
	if err := c.in.Decode(&initial); err != nil {
		return fmt.Errorf("attach to Moshpit server: %w", err)
	}
	if initial.Kind != session.Snapshot || initial.State == nil {
		return fmt.Errorf("expected workspace from Moshpit server: %s", initial.Notice)
	}
	c.model = newModel(project, initial, newTheme(colors, prefs))
	if !defaultUI {
		path, err := uiconfig.Path()
		if err != nil {
			return err
		}
		files := uiStat(path)
		if files.saved == nil && files.preview == nil {
			if err := uiconfig.Install(path, []byte("{}\n")); err != nil && !errors.Is(err, os.ErrExist) {
				return err
			}
			files = uiStat(path)
		}
		c.watcher = &uiWatcher{files: files, colors: colors, done: make(chan struct{})}
		defer close(c.watcher.done)
		c.changeUI(files.load(colors))
	}
	c.activity.enabled = prefs.RexNotifications
	c.legacyPaste = !initial.SupportsAttachments
	_, err = tea.NewProgram(c).Run()
	if c.restoreLightDark {
		_, resetErr := os.Stdout.WriteString(ansi.ResetModeLightDark)
		err = errors.Join(err, resetErr)
	}
	return errors.Join(err, c.err)
}

type disconnected struct{ err error }

func (c *client) receive() tea.Msg {
	var event session.Event
	if err := c.in.Decode(&event); err != nil {
		return disconnected{err}
	}
	return event
}

func (c *client) Init() tea.Cmd {
	var watch tea.Cmd
	if c.watcher != nil {
		watch = c.watcher.next
	}
	return tea.Batch(c.model.Init(), tea.Sequence(c.activity.attach(c.chats), c.receive),
		tea.RequestBackgroundColor, tea.Raw(ansi.RequestModeLightDark), watch)
}

func (c *client) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch event := msg.(type) {
	case disconnected:
		c.err = fmt.Errorf("lost connection to Moshpit server; relaunch pit to reconnect: %w", event.err)
		return c, tea.Quit
	case tea.ModeReportMsg:
		// Only enable notifications if the terminal supports them and
		// they were off on entry. Leave an existing subscription alone.
		if event.Mode == ansi.ModeLightDark && event.Value == ansi.ModeReset {
			c.restoreLightDark = true
			return c, tea.Raw(ansi.SetModeLightDark)
		}
	case uv.LightColorSchemeEvent, uv.DarkColorSchemeEvent:
		// The terminal can use a different theme than the operating system.
		return c, tea.RequestBackgroundColor
	}
	updated, cmd := c.model.Update(msg)
	c.model = updated.(model)
	if _, ok := msg.(uiChange); ok && c.watcher != nil {
		cmd = tea.Batch(cmd, c.watcher.next)
	}
	// Only the update loop writes. Concurrent Bubble Tea commands could
	// otherwise reorder draft changes, submissions and approvals.
	for _, req := range c.outbox {
		// Avoid resending an entire paste for every keystroke or cursor move.
		if d := req.Draft; d != nil {
			if d.Attachments != nil && d.Attachments == c.lastAttachments {
				small := *d
				small.Attachments, small.ReuseAttachments = nil, true
				req.Draft = &small
			}
			c.lastAttachments = d.Attachments
		}
		if req.Kind == session.Prompt || req.Kind == session.StartLoop || req.Kind == session.Steer {
			c.lastAttachments = nil
		}
		c.conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
		if err := c.out.Encode(req); err != nil {
			c.err = fmt.Errorf("send to Moshpit server: %w", err)
			return c, tea.Quit
		}
		if req.Kind == session.ListDirs {
			cmd = tea.Batch(cmd, c.form.dir.loading.timeout())
		}
	}
	clear(c.outbox)
	c.outbox = c.outbox[:0]
	if event, ok := msg.(session.Event); ok && event.Kind != session.Stopped {
		// Report transitions in server order, even when two turns finish
		// within one frame or another prompt starts immediately.
		cmd = tea.Batch(cmd, tea.Sequence(c.activity.update(event), c.receive))
	}
	return c, cmd
}

// A terminal can attach to a server that predates run timestamps. In that
// case, time the run from first observation rather than from each delta.
func localChat(c *session.Chat, previous *chat) chat {
	current := chat(*c)
	// A detached server may still be sending child completion alerts.
	if current.ParentID != 0 && current.Approval == nil && current.Question == nil {
		current.Unread = false
	}
	if previous == nil && current.Draft != "" {
		(*session.Chat)(&current).UpdateDraftMetadata(time.Time{})
	}
	if current.Status == "working" && current.RunStartedAt.IsZero() {
		if previous != nil && previous.Status == "working" && previous.RunID == current.RunID {
			current.RunStartedAt = previous.RunStartedAt
		} else {
			current.RunStartedAt = time.Now()
		}
	}
	return current
}

func newModel(project string, initial session.Event, theme *theme) model {
	state := initial.State
	m := model{projects: state.Projects, installed: initial.Installed, updates: initial.Updates, fastDefaults: state.FastDefaults,
		sidebarWidth: state.SidebarWidth, lines: &lineCache{}, spinnerTime: time.Now(), theme: theme,
	}
	for i, p := range m.projects {
		if p.Path == project {
			m.projects[0], m.projects[i] = p, m.projects[0]
			break
		}
	}
	// A running server may still have blank composers in its snapshot.
	// Restore selection against the same history the sidebar can show.
	m.chats = make([]chat, 0, len(state.Chats))
	for i := range state.Chats {
		c := &state.Chats[i]
		if c.Empty() {
			continue
		}
		if c.ID == state.SelectedID {
			m.selected = len(m.chats)
		}
		m.chats = append(m.chats, localChat(c, nil))
		m.syncQuestion(c)
	}
	if len(m.chats) == 0 {
		m.openForm()
		m.welcomeTicking = true
	}
	m.ticking = m.runningCount() > 0
	return m
}

func (m *model) queue(req session.Command) { m.outbox = append(m.outbox, req) }

// Older servers and saved workspaces can still refer to the CLI's implicit
// choice. It is not a model name and must never become a selectable option.
func namedModel(name string) bool {
	return name != "" && !strings.EqualFold(name, session.DefaultModel)
}

func (m *model) addModel(agent int, name string) {
	if namedModel(name) && !slices.Contains(m.models[agent], name) {
		m.models[agent] = append(m.models[agent], name)
	}
}

func (m *model) modelLabel(agent int, id string) string {
	if agent == session.Claude && m.claudeLabels[id] != "" {
		return m.claudeLabels[id]
	}
	return id
}

// Resolve old shortcuts for display in the pickers. Keep the saved model
// (including a floating alias) until the user explicitly chooses a model.
func (m *model) recentModel(agent int, name string) string {
	if agent == session.Claude {
		if id := m.claudeAliases[strings.ToLower(name)]; id != "" {
			return id
		}
	}
	return name
}

// The form may already reference models from history when discovery finishes.
// Put the CLI's default first without changing the user's active selection.
func (m *model) applyClaudeCatalog(e session.Event) {
	m.claudeAliases, m.claudeLabels = e.ModelAliases, e.ModelLabels
	old := m.models[session.Claude]
	m.models[session.Claude] = nil
	for _, id := range e.Models {
		m.addModel(session.Claude, id)
	}
	if len(old) == 0 {
		return
	}
	indices := make([]int, len(old))
	for i, name := range old {
		name = m.recentModel(session.Claude, name)
		m.addModel(session.Claude, name)
		indices[i] = slices.Index(m.models[session.Claude], name)
	}
	f := &m.form
	if f.agent == session.Claude {
		f.model = indices[f.model]
		if f.picking && f.field == modelField && f.query == "" {
			f.choice = indices[f.choice]
		}
	}
	if f.previous != nil && f.previous.agent == session.Claude {
		f.previous.model = indices[f.previous.model]
	}
	recent := f.recent
	f.recent = recent[:0]
	for _, pair := range recent {
		if pair.agent == session.Claude {
			pair.model = indices[pair.model]
		}
		if f.pairIndex(pair) < 0 {
			f.recent = append(f.recent, pair)
		}
	}
}

func (m *model) index(id int) int {
	return slices.IndexFunc(m.chats, func(c chat) bool { return c.ID == id })
}

func (m *model) apply(e session.Event) {
	switch e.Kind {
	case session.Updates:
		m.receiveUpdates(e)
	case session.FastDefaults:
		m.fastDefaults = e.FastDefaults
	case session.Directories:
		m.receiveDirectories(e)
	case session.Commands:
		m.receiveCommands(e)
	case session.UsageReported:
		if i := m.index(e.ID); i >= 0 && e.Report != nil {
			c := &m.chats[i]
			c.UsageReports = append(c.UsageReports, *e.Report)
		}
	case session.Skills:
		if s := m.completion; s != nil && !s.slash && s.loading && s.id == e.ID {
			s.loading, s.skills = false, e.Skills
			s.filterSkills()
			if s.accept && len(s.matches) > 0 {
				m.insertCompletion(s.selected)
			}
		}
	case session.ProjectAdded:
		index := slices.IndexFunc(m.projects, func(p session.Project) bool { return p.Path == e.Project.Path })
		if index < 0 {
			index = len(m.projects)
			m.projects = append(m.projects, *e.Project)
		}
		if e.Self {
			m.form.project, m.form.picking, m.form.dir = index, false, nil
			m.notice = ""
		}
	case session.Failure:
		if d := m.updateDialog; d != nil && e.Failed != nil {
			switch e.Failed.Kind {
			case session.CheckUpdates, session.ApplyUpdate, session.CancelUpdate:
				d.notice = e.Notice
				return
			}
		}
		if e.Failed != nil && e.Failed.Kind == session.ListCommands {
			m.receiveCommands(session.Event{ID: e.Failed.ID, Notice: e.Notice})
			return
		}
		if e.Failed != nil && e.Failed.Kind == session.ListSkills {
			if s := m.completion; s != nil && !s.slash && s.loading && s.id == e.Failed.ID {
				m.completion = nil
				m.notice = "Restart Moshpit server for skill completion"
			}
			return
		}
		if e.Failed != nil && (e.Failed.Kind == session.ListDirs || e.Failed.Kind == session.AddProject) {
			// Servers predating the project commands dispatch them as
			// chat operations, then reject the missing chat ID.
			notice := e.Notice
			if notice == "chat no longer exists" {
				notice = "Server out of date. Restart Moshpit server"
			}
			if e.Failed.Kind == session.ListDirs {
				m.receiveDirectories(session.Event{Path: e.Failed.Path, Notice: notice})
			} else if d := m.form.dir; d != nil {
				d.saving, d.notice = false, notice
			}
			return
		}
		m.notice = e.Notice
		if e.Failed == nil {
			return
		}
		switch e.Failed.Kind {
		case session.SetApprovalMode:
			if h := m.approvalHint; h != nil && h.chatID == e.Failed.ID && h.requested == e.Failed.ApprovalMode {
				m.approvalHint = nil
			}
		case session.Respond:
			if d := m.questions[e.Failed.ID]; d != nil && d.ID == e.Failed.QuestionID {
				d.sent, d.notice = false, e.Notice
			}
		case session.SetModel:
			if strings.Contains(e.Notice, "unknown command") {
				m.notice = "Restart Moshpit server to change models"
			}
		case session.ToggleFast:
			if strings.Contains(e.Notice, "unknown command") {
				m.notice = "Restart Moshpit server to use /fast"
			}
		case session.Discover:
			m.catalog[e.Failed.Agent] = catalogIdle
			m.finishFastChecks(e.Failed.Agent)
		case session.Create:
			m.form.creating = false
		case session.Prompt, session.StartLoop, session.Steer:
			if e.Failed.Kind == session.StartLoop && strings.Contains(e.Notice, "unknown command") {
				m.notice = "Restart Moshpit server to use /loop"
			}
			if m.hideLastUsed == e.Failed.ID {
				m.hideLastUsed = 0
			}
			if m.submitting == e.Failed.ID {
				m.submitting = 0
			}
			if i := m.index(e.Failed.ID); i >= 0 {
				c := &m.chats[i]
				c.restorePrompt(e.Failed)
			}
		}
	case session.Catalog:
		m.fastModels[e.Agent] = e.FastModels
		start := len(m.models[e.Agent])
		if e.Agent == session.Claude && (len(e.ModelAliases) > 0 || len(e.ModelLabels) > 0) {
			m.applyClaudeCatalog(e)
			start = 0
			if m.form.agent == e.Agent && m.form.query != "" {
				m.form.matches, m.form.choice = nil, 0
			}
		} else {
			for _, name := range e.Models {
				m.addModel(e.Agent, name)
			}
		}
		if m.form.agent == e.Agent && len(m.models[e.Agent]) > start {
			if m.form.previous != nil {
				m.fitModels()
			}
			if m.form.query != "" {
				m.matchModels(start)
			}
		}
		if m.form.chatID != 0 && m.form.agent == e.Agent {
			m.notice = e.Notice
		}
		m.catalog[e.Agent] = catalogIdle
		if e.Notice == "" && slices.ContainsFunc(e.Models, namedModel) {
			m.catalog[e.Agent] = catalogReady
		}
		m.finishFastChecks(e.Agent)
		if m.form.open && m.form.agent == e.Agent && m.form.field == fastField && !m.fastAvailable() {
			m.form.field = worktreeField
		}
	case session.Created:
		if !e.Self && e.Chat.Empty() {
			return
		}
		if e.Self && len(m.chats) > 0 {
			m.returnChatID = m.chat().ID
		}
		m.chats = append(m.chats, localChat(e.Chat, nil))
		m.syncQuestion(e.Chat)
		if e.Chat.PinNumber != 0 {
			m.refreshPinCommands()
		}
		if e.Self {
			m.selected = len(m.chats) - 1
			m.form = sessionForm{}
			m.notice, m.searchQuery = "", ""
			m.openSelectedChat()
		}
	case session.Deleted:
		i := m.index(e.ID)
		if i < 0 {
			return
		}
		discarded := e.Self && i == m.selected
		wasPinned := m.chats[i].pinned()
		m.removeChat(i)
		if wasPinned {
			m.pinRemoved()
		}
		if discarded {
			m.notice = ""
			if previous := m.index(m.returnChatID); previous >= 0 {
				m.selected = previous
			}
		}
	case session.Changed:
		if m.submitting == e.Chat.ID && len(e.Chat.Messages) > 0 {
			m.submitting = 0
		}
		i := m.index(e.Chat.ID)
		if i < 0 {
			// The first update to a skipped blank chat contains its whole transcript.
			if !e.Chat.Empty() {
				m.chats = append(m.chats, localChat(e.Chat, nil))
				m.syncQuestion(e.Chat)
				if e.Chat.PinNumber != 0 {
					m.refreshPinCommands()
				}
			}
			return
		}
		old := m.chats[i]
		c := e.Chat
		delta := c.Messages
		c.Messages, c.Draft, c.Cursor, c.Scroll = old.Messages, old.Draft, old.Cursor, old.Scroll
		c.Attachments = old.Attachments
		c.UsageReports = old.UsageReports
		c.Append(delta...)
		m.chats[i] = localChat(c, &old)
		m.syncQuestion(c)
		if h := m.approvalHint; h != nil && h.chatID == c.ID && h.requested == c.ApprovalMode {
			h.pending = false
		}
		if old.Model != c.Model || old.Speed != c.Speed {
			delete(m.pendingFast, c.ID)
		}
		if i == m.selected && old.Speed != c.Speed && m.editingDraft() {
			state := "off"
			if c.Speed == session.Fast {
				state = "on"
			}
			m.notice = "Fast mode " + state
			if m.chats[i].active() {
				m.notice = "Fast " + state + " next turn"
			}
		}
		if old.pinned() && c.PinNumber == 0 {
			m.pinRemoved()
			// An empty chat was only in history because it was pinned.
			if m.hiddenChat(&m.chats[i]) && (i != m.selected || m.focus == focusSidebar) {
				m.queue(session.Command{Kind: session.Discard, ID: c.ID})
			}
		} else if c.PinNumber != old.PinNumber || c.PinNumber != 0 && c.Title != old.Title {
			m.refreshPinCommands()
		}
		// Only a rename after submission is a generated title. Draft edits,
		// restored chats and the initial prompt should appear immediately.
		if len(old.Messages) > 0 && c.Title != old.Title && m.focus != focusSearch && !m.layout().ReducedMotion {
			if m.typingTitles == nil {
				m.typingTitles = make(map[int]titleReveal)
			}
			now := time.Now()
			r := titleReveal{title: c.Title, next: now}
			r.advance(now)
			m.typingTitles[c.ID] = r
		}
		if c.Unread && !m.chats[i].Unread {
			return // Suppress the accompanying notice from older servers too.
		}
		if e.Notice != "" {
			m.notice = e.Notice
		}
		if i == m.selected && c.Unread && m.showConversation() && !m.dialogOpen() {
			m.chats[i].Unread = false
			if old.Status == "working" && c.Status == "done" {
				m.doneTicks = 10
			}
			m.queue(m.preferenceCommand(true))
		}
	}
}

type preferences struct {
	id, scroll, width int
	unread            bool
	draft             session.Draft
}

func (m *model) preferences() preferences {
	if len(m.chats) == 0 {
		return preferences{}
	}
	c := m.chat()
	return preferences{c.ID, c.Scroll, m.sidebarWidth, c.Unread, session.Draft{Text: c.Draft, Cursor: c.Cursor, Attachments: c.Attachments}}
}

func (m *model) preferenceCommand(read bool) session.Command {
	c := m.chat()
	return session.Command{Kind: session.Preferences, ID: c.ID, RunID: c.RunID, SidebarWidth: m.sidebarWidth, Scroll: c.Scroll, Read: read}
}

func (m *model) syncPreferences(before preferences) {
	after := m.preferences()
	if after.id == 0 || before == after {
		return
	}
	cmd := m.preferenceCommand(!after.unread && (before.unread || before.id != after.id))
	if before.id == after.id && before.draft != after.draft {
		cmd.Draft = &after.draft
		if before.draft.Text != after.draft.Text && m.submitting != after.id {
			c := (*session.Chat)(m.chat())
			previous := c.LastUsedAt
			c.UpdateDraftMetadata(time.Now().UTC())
			if previous.IsZero() {
				cmd.Draft.StartedAt = c.LastUsedAt
			}
		}
	}
	if n := len(m.outbox); n > 0 {
		switch m.outbox[n-1].Kind {
		case session.Prompt, session.StartLoop, session.Steer:
			// The server clears the draft atomically with the accepted prompt.
			return
		case session.QuitAll:
			m.outbox[n-1] = cmd
			m.queue(session.Command{Kind: session.QuitAll})
			return
		}
	}
	m.queue(cmd)
}
