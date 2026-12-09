package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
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

func (s *store) hasChats(ctx context.Context) (bool, error) {
	var count int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM chats`).Scan(&count); err != nil {
		return false, err
	}
	return count > 0, nil
}

func (s *store) save(ctx context.Context, m model) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `DELETE FROM chats`); err != nil {
		return err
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
	for i, chat := range m.chats {
		id := i + 1
		if _, err := tx.ExecContext(ctx, `INSERT INTO chats(
			id, title, agent, model, branch, worktree, status, age, changes,
			draft, cursor, scroll, project, project_path, pinned, unread, run_id, session_id, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			id, chat.title, chat.agent, chat.model, chat.branch, chat.worktree,
			chat.status, chat.age, chat.changes, chat.draft, chat.cursor, chat.scroll,
			chat.project, chat.projectPath, chat.pinned, chat.unread, chat.runID, chat.sessionID, time.Now().UTC(),
		); err != nil {
			return fmt.Errorf("save chat %q: %w", chat.title, err)
		}
		for position, message := range chat.messages {
			if _, err := tx.ExecContext(ctx, `INSERT INTO messages(chat_id, position, role, text) VALUES (?, ?, ?, ?)`,
				id, position, message.role, message.text); err != nil {
				return fmt.Errorf("save messages for %q: %w", chat.title, err)
			}
		}
	}
	for _, favorite := range m.favorites {
		if _, err := tx.ExecContext(ctx, `INSERT INTO favorites(agent, model) VALUES (?, ?)`, favorite.agent, favorite.model); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO app_state(key, value) VALUES ('selected_chat', ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value`, m.selected+1); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO app_state(key, value) VALUES ('sidebar_width', ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value`, m.sidebarWidth); err != nil {
		return err
	}
	return tx.Commit()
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
	m.projects = m.projects[:0]
	for projects.Next() {
		var project project
		if err := projects.Scan(&project.name, &project.path); err != nil {
			projects.Close()
			return err
		}
		m.projects = append(m.projects, project)
	}
	if err := projects.Close(); err != nil {
		return err
	}
	rows, err := tx.QueryContext(ctx, `SELECT id, title, agent, model, branch, worktree,
		status, age, changes, draft, cursor, scroll, project, project_path, pinned, unread, run_id, session_id
		FROM chats ORDER BY id`)
	if err != nil {
		return err
	}
	defer rows.Close()
	m.chats = m.chats[:0]
	ids := []int{}
	for rows.Next() {
		var chat chat
		var id int
		if err := rows.Scan(&id, &chat.title, &chat.agent, &chat.model, &chat.branch, &chat.worktree,
			&chat.status, &chat.age, &chat.changes, &chat.draft, &chat.cursor, &chat.scroll,
			&chat.project, &chat.projectPath, &chat.pinned, &chat.unread, &chat.runID, &chat.sessionID); err != nil {
			return err
		}
		m.chats = append(m.chats, chat)
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for i, id := range ids {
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
		m.favorites = append(m.favorites, favorite)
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
		if selected > 0 {
			m.selected = min(selected-1, len(m.chats)-1)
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
