package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

type store struct {
	db *sql.DB
}

func openStore(ctx context.Context) (*store, error) {
	dataDir := os.Getenv("ORCHESTRA_DATA_DIR")
	if dataDir == "" {
		configDir, err := os.UserConfigDir()
		if err != nil {
			return nil, fmt.Errorf("locate application-data directory: %w", err)
		}
		dataDir = filepath.Join(configDir, "orchestra")
	}
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return nil, fmt.Errorf("create data directory: %w", err)
	}
	return openStoreAt(ctx, filepath.Join(dataDir, "orchestra.db"))
}

func openStoreAt(ctx context.Context, path string) (*store, error) {
	db, err := sql.Open("sqlite", path+"?_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	s := &store{db: db}
	if err := s.migrate(ctx); err != nil {
		db.Close()
		return nil, fmt.Errorf("initialize SQLite: %w", err)
	}
	return s, nil
}

func (s *store) close() error { return s.db.Close() }

func (s *store) migrate(ctx context.Context) error {
	if _, err := s.db.ExecContext(ctx, `
		PRAGMA foreign_keys = ON;
		PRAGMA journal_mode = WAL;
		PRAGMA busy_timeout = 5000;
	`); err != nil {
		return err
	}
	migrations := []string{`
		CREATE TABLE schema_migrations (
			version INTEGER PRIMARY KEY,
			applied_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
		);
	`, `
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
	`}
	if _, err := s.db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (
		version INTEGER PRIMARY KEY,
		applied_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
	)`); err != nil {
		return err
	}
	var bootstrapVersion int
	err := s.db.QueryRowContext(ctx, `SELECT version FROM schema_migrations WHERE version = 1`).Scan(&bootstrapVersion)
	if errors.Is(err, sql.ErrNoRows) {
		if _, err := s.db.ExecContext(ctx, `INSERT INTO schema_migrations(version) VALUES (1)`); err != nil {
			return err
		}
	} else if err != nil {
		return err
	}
	var version int
	if err := s.db.QueryRowContext(ctx, `SELECT COALESCE(MAX(version), 0) FROM schema_migrations`).Scan(&version); err != nil {
		return err
	}
	for i, migration := range migrations[1:] {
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

func (s *store) save(ctx context.Context, m model) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if m.deletedID != 0 {
		if _, err := tx.ExecContext(ctx, `DELETE FROM chats WHERE id = ?`, m.deletedID); err != nil {
			return err
		}
		// Worktrees outlive their chats. Never reuse their session numbers.
		if _, err := tx.ExecContext(ctx, `INSERT INTO app_state(key, value) VALUES ('last_chat_id', ?)
			ON CONFLICT(key) DO UPDATE SET value = excluded.value`, m.nextChatID); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM favorites`); err != nil {
		return err
	}
	for _, project := range m.projects {
		if _, err := tx.ExecContext(ctx, `INSERT INTO projects(name, path) VALUES (?, ?)
			ON CONFLICT(name) DO UPDATE SET path = excluded.path`, project.name, project.path); err != nil {
			return err
		}
	}
	for _, c := range m.chats {
		if _, err := tx.ExecContext(ctx, `INSERT INTO chats(
            id, title, agent, model, worktree, status, draft, cursor, scroll, project, project_path,
            pinned, unread, run_id, session_id, updated_at
        ) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
        ON CONFLICT(id) DO UPDATE SET title=excluded.title, agent=excluded.agent, model=excluded.model,
            worktree=excluded.worktree, status=excluded.status, draft=excluded.draft, cursor=excluded.cursor,
            scroll=excluded.scroll, pinned=excluded.pinned, unread=excluded.unread, run_id=excluded.run_id,
            session_id=excluded.session_id, updated_at=excluded.updated_at`,
			c.id, c.title, c.agent, c.model, c.worktree, c.status, c.draft, c.cursor, c.scroll, c.project, c.projectPath,
			c.pinned, c.unread, c.runID, c.sessionID, time.Now().UTC()); err != nil {
			return fmt.Errorf("save chat %q: %w", c.title, err)
		}
		// History is append-only except for the last, still-streaming block.
		start := c.saved
		if start > 0 && c.messages[start-1] != c.savedLast {
			start--
		}
		for pos := start; pos < len(c.messages); pos++ {
			msg := c.messages[pos]
			if _, err := tx.ExecContext(ctx, `INSERT INTO messages(chat_id,position,role,text) VALUES (?,?,?,?)
                ON CONFLICT(chat_id,position) DO UPDATE SET role=excluded.role, text=excluded.text`,
				c.id, pos, msg.role, msg.text); err != nil {
				return fmt.Errorf("save messages for %q: %w", c.title, err)
			}
		}
	}
	for _, favorite := range m.favorites {
		if _, err := tx.ExecContext(ctx, `INSERT INTO favorites(agent, model) VALUES (?, ?)`, favorite.agent, favorite.model); err != nil {
			return err
		}
	}
	if len(m.chats) > 0 {
		if _, err := tx.ExecContext(ctx, `INSERT INTO app_state(key, value) VALUES ('selected_chat', ?)
            ON CONFLICT(key) DO UPDATE SET value = excluded.value`, m.chat().id); err != nil {
			return err
		}
	} else if m.deletedID != 0 {
		if _, err := tx.ExecContext(ctx, `DELETE FROM app_state WHERE key = 'selected_chat'`); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO app_state(key, value) VALUES ('sidebar_width', ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value`, m.sidebarWidth); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	for i := range m.chats {
		m.chats[i].markSaved()
	}
	return nil
}

func (c *chat) markSaved() {
	c.saved = len(c.messages)
	if c.saved > 0 {
		c.savedLast = c.messages[c.saved-1]
	}
}

func (s *store) load(ctx context.Context, m *model) error {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return err
	}
	defer tx.Rollback()
	projects, err := tx.QueryContext(ctx, `SELECT name, path FROM projects ORDER BY name`)
	if err != nil {
		return err
	}
	current := m.projects[0]
	for projects.Next() {
		var project project
		if err := projects.Scan(&project.name, &project.path); err != nil {
			projects.Close()
			return err
		}
		if !filepath.IsAbs(project.path) {
			continue
		}
		if project.path == current.path {
			m.projects[0] = project
			continue
		}
		if project.name == current.name {
			m.projects[0].name = current.path
		}
		m.projects = append(m.projects, project)
	}
	if err := projects.Close(); err != nil {
		return err
	}
	if err := tx.QueryRowContext(ctx, `SELECT COALESCE((SELECT value FROM app_state WHERE key = 'last_chat_id'), 0)`).Scan(&m.nextChatID); err != nil {
		return err
	}
	rows, err := tx.QueryContext(ctx, `SELECT id, title, agent, model, worktree,
		status, draft, cursor, scroll, project, project_path, pinned, unread, run_id, session_id
		FROM chats ORDER BY id`)
	if err != nil {
		return err
	}
	defer rows.Close()
	m.chats = m.chats[:0]
	for rows.Next() {
		var chat chat
		var id int
		if err := rows.Scan(&id, &chat.title, &chat.agent, &chat.model, &chat.worktree,
			&chat.status, &chat.draft, &chat.cursor, &chat.scroll,
			&chat.project, &chat.projectPath, &chat.pinned, &chat.unread, &chat.runID, &chat.sessionID); err != nil {
			return err
		}
		m.nextChatID = max(id, m.nextChatID)
		// Keep unsupported legacy sessions in SQLite, out of the picker.
		if chat.agent < 0 || chat.agent >= agentCount || !filepath.IsAbs(chat.projectPath) {
			continue
		}
		chat.id = id
		if chat.status == "working" {
			chat.status = "ready"
		}
		if chat.agent == claude {
			chat.model = legacyClaudeLabel(chat.model)
		}
		m.chats = append(m.chats, chat)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for i := range m.chats {
		id := m.chats[i].id
		messages, err := tx.QueryContext(ctx, `SELECT role, text FROM messages WHERE chat_id = ? ORDER BY position`, id)
		if err != nil {
			return err
		}
		for messages.Next() {
			var message message
			if err := messages.Scan(&message.role, &message.text); err != nil {
				messages.Close()
				return err
			}
			m.chats[i].messages = append(m.chats[i].messages, message)
		}
		if err := messages.Close(); err != nil {
			return err
		}
		m.chats[i].markSaved()
	}
	// Older versions created a default Claude chat on every empty launch.
	// Ignore only that unused placeholder. Keep drafts, pins and real sessions.
	m.chats = slices.DeleteFunc(m.chats, func(c chat) bool {
		return c.id == 1 && c.agent == claude && c.title == "New session 1" && c.model == defaultModel &&
			c.worktree == "Current directory" && !c.pinned && c.draft == "" && c.sessionID == "" && len(c.messages) == 0
	})
	for i := range m.chats {
		c := &m.chats[i]
		if c.title == "" || strings.HasPrefix(c.title, "New session ") {
			c.title = "New chat"
			if len(c.messages) > 0 {
				c.title = promptTitle(c.messages[0].text)
			}
		}
	}
	favorites, err := tx.QueryContext(ctx, `SELECT agent, model FROM favorites ORDER BY created_at, agent, model`)
	if err != nil {
		return err
	}
	m.favorites = m.favorites[:0]
	for favorites.Next() {
		var favorite favorite
		if err := favorites.Scan(&favorite.agent, &favorite.model); err != nil {
			favorites.Close()
			return err
		}
		if favorite.agent < 0 || favorite.agent >= agentCount {
			continue
		}
		if favorite.agent == claude {
			favorite.model = legacyClaudeLabel(favorite.model)
		}
		if !slices.Contains(m.models[favorite.agent], favorite.model) {
			m.models[favorite.agent] = append(m.models[favorite.agent], favorite.model)
		}
		if !slices.Contains(m.favorites, favorite) {
			m.favorites = append(m.favorites, favorite)
		}
	}
	if err := favorites.Close(); err != nil {
		return err
	}
	if len(m.chats) > 0 {
		var selected int
		err := tx.QueryRowContext(ctx, `SELECT value FROM app_state WHERE key = 'selected_chat'`).Scan(&selected)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		for i, c := range m.chats {
			if c.id == selected {
				m.selected = i
			}
		}
	}
	var width int
	err = tx.QueryRowContext(ctx, `SELECT value FROM app_state WHERE key = 'sidebar_width'`).Scan(&width)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if width > 0 {
		m.sidebarWidth = width
	}
	for _, chat := range m.chats {
		m.nextRunID = max(m.nextRunID, chat.runID)
	}
	return tx.Commit()
}
