// Package store persists Moshpit sessions in SQLite.
package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"moshpit/internal/harness"
	"moshpit/internal/session"

	_ "modernc.org/sqlite"
)

// Store tracks the server's last committed transcript for each chat.
type Store struct {
	db    *sql.DB
	saved map[int]checkpoint
}

type checkpoint struct {
	attachments *session.Attachments
	mailbox     *session.Mailbox
	count       int
	last        session.Message
	receipts    int
}

// Keep existing counters at the top level of the chat's usage blob.
type storedUsage struct {
	*session.Usage
	Reports []session.UsageReport `json:",omitempty"`
}

func Open(ctx context.Context, path string) (*Store, error) {
	db, err := sql.Open("sqlite", path+"?_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	s := &Store{db: db, saved: make(map[int]checkpoint)}
	if err := s.migrate(ctx); err != nil {
		db.Close()
		return nil, fmt.Errorf("initialize SQLite: %w", err)
	}
	return s, nil
}

func (s *Store) Close() error { return s.db.Close() }

func (s *Store) migrate(ctx context.Context) error {
	if _, err := s.db.ExecContext(ctx, `
		PRAGMA foreign_keys = ON;
		PRAGMA journal_mode = WAL;
		PRAGMA busy_timeout = 5000;
		CREATE TABLE IF NOT EXISTS schema_migrations (
			version INTEGER PRIMARY KEY,
			applied_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
		);
		INSERT OR IGNORE INTO schema_migrations(version) VALUES (1);
	`); err != nil {
		return err
	}
	migrations := []string{`
		CREATE TABLE projects (
			name TEXT PRIMARY KEY,
			path TEXT NOT NULL UNIQUE
		);

		CREATE TABLE chats (
			id INTEGER PRIMARY KEY,
			title TEXT NOT NULL,
			agent INTEGER NOT NULL,
			model TEXT NOT NULL,
			branch TEXT NOT NULL,
			worktree TEXT NOT NULL,
			status TEXT NOT NULL,
			age TEXT NOT NULL,
			changes TEXT NOT NULL,
			draft TEXT NOT NULL DEFAULT '',
			cursor INTEGER NOT NULL DEFAULT 0,
			scroll INTEGER NOT NULL DEFAULT 0,
			project TEXT NOT NULL REFERENCES projects(name),
			project_path TEXT NOT NULL,
			pinned INTEGER NOT NULL DEFAULT 0,
			unread INTEGER NOT NULL DEFAULT 0,
			run_id INTEGER NOT NULL DEFAULT 0,
			created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
			updated_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
		);

		CREATE TABLE messages (
			id INTEGER PRIMARY KEY,
			chat_id INTEGER NOT NULL REFERENCES chats(id) ON DELETE CASCADE,
			position INTEGER NOT NULL,
			role TEXT NOT NULL,
			text TEXT NOT NULL,
			created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
			UNIQUE(chat_id, position)
		);

		CREATE TABLE favorites (
			agent INTEGER NOT NULL,
			model TEXT NOT NULL,
			created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
			PRIMARY KEY(agent, model)
		);

		CREATE TABLE app_state (
			key TEXT PRIMARY KEY,
			value TEXT NOT NULL
		);
	`, `
		ALTER TABLE chats ADD COLUMN session_id TEXT NOT NULL DEFAULT '';
    `, `
        -- Only the four original seed rows had no project path. Preserve
        -- prompts, drafts and real Claude replies appended to these rows.
        CREATE TEMP TABLE seeds AS
            SELECT id, CASE title
                WHEN 'Trace the auth regression' THEN 6
                WHEN 'Fix the rate-limit window' THEN 6
                WHEN 'Tidy the session renderer' THEN 3
                WHEN 'Normalize CLI events' THEN 2
                END AS prefix
            FROM chats WHERE project_path = '' AND id BETWEEN 1 AND 4;
        DELETE FROM messages WHERE position < (SELECT prefix FROM seeds WHERE seeds.id = chat_id)
            OR (role = 'agent' AND text = 'This is a static preview. Connect an asynchronous agent backend to receive a response.');
        DELETE FROM chats WHERE id IN (SELECT id FROM seeds WHERE prefix IS NOT NULL)
            AND session_id = '' AND draft = '' AND NOT EXISTS (SELECT 1 FROM messages WHERE chat_id = chats.id);
        UPDATE chats SET title = '', pinned = 0, unread = 0,
            project_path = (SELECT path FROM projects WHERE name = chats.project)
            WHERE id IN (SELECT id FROM seeds WHERE prefix IS NOT NULL);
        DROP TABLE seeds;
        CREATE TEMP TABLE positions AS
            SELECT id, row_number() OVER (PARTITION BY chat_id ORDER BY position) - 1 AS pos FROM messages;
        UPDATE messages SET position = -id;
        UPDATE messages SET position = pos FROM positions WHERE messages.id = positions.id;
        DROP TABLE positions;
        UPDATE chats SET worktree = 'Current directory' WHERE worktree LIKE '.trees/%';
        UPDATE chats SET scroll = 2147483647 WHERE scroll = 10000;
        UPDATE chats SET model = 'Default', status = 'ready' WHERE agent IN (1,2);
        DELETE FROM favorites WHERE agent = 1 AND model = 'GPT-5.2 Codex';
        UPDATE OR IGNORE favorites SET model = 'Default' WHERE agent IN (1,2);
        DELETE FROM favorites WHERE agent IN (1,2) AND model != 'Default';
        ALTER TABLE chats DROP COLUMN branch;
        ALTER TABLE chats DROP COLUMN changes;
        ALTER TABLE chats DROP COLUMN age;
	`, `
		ALTER TABLE chats ADD COLUMN thinking TEXT NOT NULL DEFAULT '';
	`, `
		ALTER TABLE chats ADD COLUMN parent_id INTEGER NOT NULL DEFAULT 0;
		CREATE TABLE receipts (
			chat_id INTEGER NOT NULL REFERENCES chats(id) ON DELETE CASCADE,
			run_id INTEGER NOT NULL,
			sender_id INTEGER NOT NULL,
			start_pos INTEGER NOT NULL,
			end_pos INTEGER NOT NULL,
			status TEXT NOT NULL,
			PRIMARY KEY (chat_id, run_id)
		);
	`, `
		ALTER TABLE chats ADD COLUMN auto_review INTEGER NOT NULL DEFAULT 0;
	`, `
		CREATE TABLE draft_attachments (
			chat_id INTEGER PRIMARY KEY REFERENCES chats(id) ON DELETE CASCADE,
			content BLOB NOT NULL
		);
	`, `
		-- Never wake parents for historical receipts on upgrade.
		ALTER TABLE receipts ADD COLUMN pending_delivery INTEGER NOT NULL DEFAULT 0;
	`, `
		-- Drafts and prompts can arrive in the same second.
		ALTER TABLE chats ADD COLUMN last_used_ns INTEGER;
	`, `
		CREATE TABLE mailboxes (
			chat_id INTEGER PRIMARY KEY REFERENCES chats(id) ON DELETE CASCADE,
			content BLOB NOT NULL
		);
	`, `
		ALTER TABLE chats RENAME COLUMN auto_review TO approval_mode;
	`, `
		ALTER TABLE chats ADD COLUMN usage BLOB;
	`, `
		ALTER TABLE chats ADD COLUMN speed TEXT NOT NULL DEFAULT '';
	`}
	var version int
	if err := s.db.QueryRowContext(ctx, `SELECT MAX(version) FROM schema_migrations`).Scan(&version); err != nil {
		return err
	}
	for i, migration := range migrations {
		migrationVersion := i + 2
		if migrationVersion <= version {
			continue
		}
		tx, err := s.db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, migration); err != nil {
			tx.Rollback()
			return fmt.Errorf("migration %d: %w", migrationVersion, err)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO schema_migrations(version) VALUES (?)`, migrationVersion); err != nil {
			tx.Rollback()
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	return nil
}

// Save writes a server snapshot and, if nonzero, removes deletedID in the same transaction.
// Transcripts are append-only except for the last, still-streaming block.
func (s *Store) Save(ctx context.Context, state *session.State, deletedID int) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if deletedID != 0 {
		if _, err := tx.ExecContext(ctx, `DELETE FROM chats WHERE id = ?`, deletedID); err != nil {
			return err
		}
	}
	for _, project := range state.Projects {
		if _, err := tx.ExecContext(ctx, `INSERT INTO projects(name, path) VALUES (?, ?)
			ON CONFLICT(name) DO UPDATE SET path = excluded.path`, project.Name, project.Path); err != nil {
			return err
		}
	}
	now := time.Now().UTC()
	for i := range state.Chats {
		c := &state.Chats[i]
		lastUsed := sql.NullInt64{}
		if !c.LastUsedAt.IsZero() {
			lastUsed = sql.NullInt64{Int64: c.LastUsedAt.UnixNano(), Valid: true}
		}
		var usage []byte
		if c.Usage != nil || len(c.UsageReports) > 0 {
			usage, err = json.Marshal(storedUsage{Usage: c.Usage, Reports: c.UsageReports})
			if err != nil {
				return fmt.Errorf("save usage for chat %d: %w", c.ID, err)
			}
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO chats(
			id, title, agent, model, worktree, status, draft, cursor, scroll, project, project_path,
			pinned, unread, run_id, session_id, thinking, speed, parent_id, approval_mode, updated_at, last_used_ns, usage
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET title=excluded.title, agent=excluded.agent, model=excluded.model,
			worktree=excluded.worktree, status=excluded.status, draft=excluded.draft, cursor=excluded.cursor,
			scroll=excluded.scroll, pinned=excluded.pinned, unread=excluded.unread, run_id=excluded.run_id,
			session_id=excluded.session_id, thinking=excluded.thinking, speed=excluded.speed, approval_mode=excluded.approval_mode,
			updated_at=excluded.updated_at, last_used_ns=excluded.last_used_ns, usage=excluded.usage`,
			c.ID, c.Title, c.Agent, c.Model, c.Worktree, c.Status, c.Draft, c.Cursor, c.Scroll, c.Project, c.ProjectPath,
			c.PinNumber, c.Unread, c.RunID, c.SessionID, c.Thinking, c.Speed, c.ParentID, c.ApprovalMode, now, lastUsed, usage); err != nil {
			return fmt.Errorf("save chat %q: %w", c.Title, err)
		}
		saved := s.saved[c.ID]
		if saved.mailbox != c.Mailbox {
			if c.Mailbox == nil {
				_, err = tx.ExecContext(ctx, "DELETE FROM mailboxes WHERE chat_id = ?", c.ID)
			} else {
				data, marshalErr := json.Marshal(c.Mailbox.Items)
				if marshalErr != nil {
					return marshalErr
				}
				_, err = tx.ExecContext(ctx, "INSERT OR REPLACE INTO mailboxes(chat_id,content) VALUES (?,?)", c.ID, data)
			}
			if err != nil {
				return fmt.Errorf("save queued messages: %w", err)
			}
		}
		// Keep long pastes out of the chat row rewritten on every checkpoint.
		if saved.attachments != c.Attachments {
			if c.Attachments == nil {
				_, err = tx.ExecContext(ctx, "DELETE FROM draft_attachments WHERE chat_id = ?", c.ID)
			} else {
				data, marshalErr := json.Marshal(c.Attachments)
				if marshalErr != nil {
					return marshalErr
				}
				_, err = tx.ExecContext(ctx, "INSERT OR REPLACE INTO draft_attachments(chat_id,content) VALUES (?,?)", c.ID, data)
			}
			if err != nil {
				return fmt.Errorf("save draft attachments: %w", err)
			}
		}
		for _, r := range c.Receipts[saved.receipts:] {
			if _, err := tx.ExecContext(ctx, `INSERT INTO receipts(chat_id,run_id,sender_id,start_pos,end_pos,status,pending_delivery)
				VALUES (?,?,?,?,?,?,?) ON CONFLICT(chat_id,run_id) DO UPDATE SET end_pos=excluded.end_pos,
				start_pos=excluded.start_pos, status=excluded.status, pending_delivery=excluded.pending_delivery`,
				c.ID, r.RunID, r.SenderID, r.Start, r.End, r.Status, r.PendingDelivery); err != nil {
				return fmt.Errorf("save turn receipt: %w", err)
			}
		}
		start := saved.count
		if start > 0 && c.Messages[start-1] != saved.last {
			start--
		}
		for pos := start; pos < len(c.Messages); pos++ {
			msg := c.Messages[pos]
			if _, err := tx.ExecContext(ctx, `INSERT INTO messages(chat_id,position,role,text) VALUES (?,?,?,?)
				ON CONFLICT(chat_id,position) DO UPDATE SET role=excluded.role, text=excluded.text`,
				c.ID, pos, msg.Role, msg.Text); err != nil {
				return fmt.Errorf("save messages for %q: %w", c.Title, err)
			}
		}
	}
	if state.SelectedID != 0 {
		if _, err := tx.ExecContext(ctx, `INSERT INTO app_state(key, value) VALUES ('selected_chat', ?)
			ON CONFLICT(key) DO UPDATE SET value = excluded.value`, state.SelectedID); err != nil {
			return err
		}
	} else if deletedID != 0 {
		if _, err := tx.ExecContext(ctx, `DELETE FROM app_state WHERE key = 'selected_chat'`); err != nil {
			return err
		}
	}
	// Keep chat IDs unique even after the newest chat is deleted.
	policies, err := json.Marshal(state.UpdatePolicies)
	if err != nil {
		return err
	}
	fast, err := json.Marshal(state.FastDefaults)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO app_state(key, value) VALUES
		('sidebar_width', ?), ('last_chat_id', ?), ('update_policies', ?), ('fast_defaults', ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value`, state.SidebarWidth, max(state.LastChatID, deletedID), string(policies), string(fast)); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	s.markSaved(state.Chats)
	return nil
}

func (s *Store) markSaved(chats []session.Chat) {
	clear(s.saved)
	for i := range chats {
		c := &chats[i]
		saved := checkpoint{attachments: c.Attachments, mailbox: c.Mailbox}
		if n := len(c.Messages); n > 0 {
			saved.count, saved.last = n, c.Messages[n-1]
			// Keep active and queued receipts writable even when another
			// receipt follows them. Recovery marks the previous run interrupted
			// in memory, so its first checkpoint must include that change too.
			saved.receipts = max(0, len(c.Receipts)-1)
			for j := range c.Receipts[:saved.receipts] {
				r := c.Receipts[j]
				if r.PendingDelivery || r.Status == "queued" || r.Status == "working" || r.RunID == c.RunID && r.Status == "interrupted" {
					saved.receipts = j
					break
				}
			}
		}
		s.saved[c.ID] = saved
	}
}

// Load restores saved sessions without adding the server's current project.
func (s *Store) Load(ctx context.Context) (session.State, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return session.State{}, err
	}
	defer tx.Rollback()
	state := session.State{SidebarWidth: 34}
	if err := load(ctx, tx, &state); err != nil {
		return session.State{}, err
	}
	if err := tx.Commit(); err != nil {
		return session.State{}, err
	}
	s.markSaved(state.Chats)
	return state, nil
}

func load(ctx context.Context, tx *sql.Tx, state *session.State) error {
	projects, err := tx.QueryContext(ctx, `SELECT name, path FROM projects ORDER BY name`)
	if err != nil {
		return err
	}
	defer projects.Close()
	for projects.Next() {
		var project session.Project
		if err := projects.Scan(&project.Name, &project.Path); err != nil {
			return err
		}
		if filepath.IsAbs(project.Path) {
			state.Projects = append(state.Projects, project)
		}
	}
	if err := projects.Err(); err != nil {
		return err
	}
	if err := tx.QueryRowContext(ctx, `SELECT COALESCE((SELECT value FROM app_state WHERE key = 'last_chat_id'), 0)`).Scan(&state.LastChatID); err != nil {
		return err
	}
	// Older versions changed updated_at on every checkpoint. For those
	// chats, use the latest prompt or the creation time of an unsent draft.
	rows, err := tx.QueryContext(ctx, `SELECT id, title, agent, model, worktree,
		status, draft, cursor, scroll, project, project_path, pinned, unread, run_id, session_id, thinking, speed, parent_id, approval_mode, a.content, q.content, chats.usage,
		COALESCE(last_used_ns,
			(SELECT unixepoch(created_at) * 1000000000 FROM messages WHERE chat_id = chats.id AND role = 'user' ORDER BY position DESC LIMIT 1),
			CASE WHEN run_id = 0 AND session_id = '' AND trim(draft) != '' THEN unixepoch(chats.created_at) * 1000000000 END)
		FROM chats LEFT JOIN draft_attachments a ON a.chat_id = chats.id
		LEFT JOIN mailboxes q ON q.chat_id = chats.id ORDER BY id`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var chat session.Chat
		var attachments, mailbox, usage []byte
		var lastUsed sql.NullInt64
		if err := rows.Scan(&chat.ID, &chat.Title, &chat.Agent, &chat.Model, &chat.Worktree,
			&chat.Status, &chat.Draft, &chat.Cursor, &chat.Scroll,
			&chat.Project, &chat.ProjectPath, &chat.PinNumber, &chat.Unread, &chat.RunID, &chat.SessionID, &chat.Thinking, &chat.Speed, &chat.ParentID, &chat.ApprovalMode, &attachments, &mailbox, &usage, &lastUsed); err != nil {
			return err
		}
		if usage != nil {
			var history storedUsage
			if err := json.Unmarshal(usage, &history); err != nil {
				return fmt.Errorf("load usage for chat %d: %w", chat.ID, err)
			}
			chat.Usage, chat.UsageReports = history.Usage, history.Reports
		}
		if lastUsed.Valid {
			chat.LastUsedAt = time.Unix(0, lastUsed.Int64).UTC()
		}
		if mailbox != nil {
			var items []session.QueuedPrompt
			if err := json.Unmarshal(mailbox, &items); err != nil {
				return fmt.Errorf("load queued messages for chat %d: %w", chat.ID, err)
			}
			chat.Mailbox = session.NewMailbox(items)
			for _, item := range items {
				state.LastRunID = max(state.LastRunID, item.RunID)
			}
		}
		if attachments != nil {
			if err := json.Unmarshal(attachments, &chat.Attachments); err != nil || !chat.Attachments.Valid(chat.Draft) {
				return fmt.Errorf("invalid draft attachments in chat %d", chat.ID)
			}
		}
		state.LastChatID = max(chat.ID, state.LastChatID)
		// Keep unsupported legacy sessions in SQLite, out of the picker.
		if chat.Agent < 0 || chat.Agent >= session.AgentCount || !filepath.IsAbs(chat.ProjectPath) {
			continue
		}
		if chat.Status == "working" {
			chat.Status = "ready"
		}
		// Older servers saved child completions as unread. Live approvals
		// are the only child updates that need attention and don't persist.
		if chat.ParentID != 0 {
			chat.Unread = false
		}
		if chat.Agent == session.Claude {
			chat.Model = harness.LegacyClaudeLabel(chat.Model)
		}
		state.Chats = append(state.Chats, chat)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for i := range state.Chats {
		c := &state.Chats[i]
		messages, err := tx.QueryContext(ctx, `SELECT role, text FROM messages WHERE chat_id = ? ORDER BY position`, c.ID)
		if err != nil {
			return err
		}
		for messages.Next() {
			var message session.Message
			if err := messages.Scan(&message.Role, &message.Text); err != nil {
				messages.Close()
				return err
			}
			c.Messages = append(c.Messages, message)
		}
		if err := messages.Err(); err != nil {
			return err
		}
		receipts, err := tx.QueryContext(ctx, `SELECT run_id,sender_id,start_pos,end_pos,status,pending_delivery FROM receipts WHERE chat_id = ? ORDER BY run_id`, c.ID)
		if err != nil {
			return err
		}
		for receipts.Next() {
			var r session.Receipt
			if err := receipts.Scan(&r.RunID, &r.SenderID, &r.Start, &r.End, &r.Status, &r.PendingDelivery); err != nil {
				receipts.Close()
				return err
			}
			c.Receipts = append(c.Receipts, r)
			state.LastRunID = max(state.LastRunID, r.RunID)
		}
		if err := receipts.Err(); err != nil {
			return err
		}
		c.FinishReceipt("interrupted")
	}
	// Older servers saved blank composers. Preserve their ID high-water
	// mark above, since their Git worktrees may still exist.
	state.Chats = slices.DeleteFunc(state.Chats, func(c session.Chat) bool {
		return c.Empty()
	})
	for i := range state.Chats {
		c := &state.Chats[i]
		state.LastRunID = max(state.LastRunID, c.RunID)
		if c.Title == "" || strings.HasPrefix(c.Title, "New session ") {
			c.Title = "New chat"
			if len(c.Messages) > 0 {
				c.Title = session.PromptTitle(c.Messages[0].Text)
			}
		}
	}
	if len(state.Chats) > 0 {
		var selected int
		err := tx.QueryRowContext(ctx, `SELECT value FROM app_state WHERE key = 'selected_chat'`).Scan(&selected)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		state.SelectedID = state.Chats[0].ID
		for i := range state.Chats {
			if state.Chats[i].ID == selected {
				state.SelectedID = selected
				break
			}
		}
	}
	var width int
	err = tx.QueryRowContext(ctx, `SELECT value FROM app_state WHERE key = 'sidebar_width'`).Scan(&width)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if width > 0 {
		state.SidebarWidth = width
	}
	var fast string
	err = tx.QueryRowContext(ctx, `SELECT value FROM app_state WHERE key = 'fast_defaults'`).Scan(&fast)
	if errors.Is(err, sql.ErrNoRows) {
		// Before per-harness defaults, only chats recorded the choice.
		// Chats are loaded in ID order, so the newest explicit speed wins.
		for i := range state.Chats {
			c := &state.Chats[i]
			if c.ParentID == 0 && session.SupportsFastMode(c.Agent) && c.Speed != "" {
				state.FastDefaults[c.Agent] = c.Speed == session.Fast
			}
		}
	} else if err != nil {
		return err
	} else if err := json.Unmarshal([]byte(fast), &state.FastDefaults); err != nil {
		return fmt.Errorf("load Fast defaults: %w", err)
	}
	var policies string
	err = tx.QueryRowContext(ctx, `SELECT value FROM app_state WHERE key = 'update_policies'`).Scan(&policies)
	if err == nil {
		return json.Unmarshal([]byte(policies), &state.UpdatePolicies)
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	return nil
}
