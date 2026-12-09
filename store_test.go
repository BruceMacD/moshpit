package main

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

func openTestStore(t *testing.T) *store {
	t.Helper()
	s, err := openStoreAt(context.Background(), filepath.Join(t.TempDir(), "orchestra.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.close() })
	return s
}

func TestSQLitePersistsSessionsAcrossRestart(t *testing.T) {
	ctx := context.Background()
	s := openTestStore(t)
	persistent, err := newPersistentModel(ctx, "/repo", s)
	if err != nil {
		t.Fatal(err)
	}
	m := persistent.model
	m.chats = m.chats[:1]
	m.chats[0].title = "Persist this session"
	m.chats[0].pinned = true
	m.chats[0].unread = true
	m.chats[0].status = "done"
	m.chats[0].draft = "unfinished résumé"
	m.chats[0].cursor = len(m.chats[0].draft)
	m.chats[0].messages = append(m.chats[0].messages, message{role: "user", text: "Save me"})
	m.favorites = []favorite{{agent: 3, model: "Kimi K2.5"}}
	m.selected, m.sidebarWidth = 0, 42
	if err := s.save(ctx, m); err != nil {
		t.Fatal(err)
	}
	databasePath := testStorePath(t, s)
	if err := s.close(); err != nil {
		t.Fatal(err)
	}

	reopened, err := openStoreAt(ctx, databasePath)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.close()
	restored, err := newPersistentModel(ctx, "/different-repo", reopened)
	if err != nil {
		t.Fatal(err)
	}
	got := restored.model
	if len(got.chats) != 1 || got.selected != 0 || got.sidebarWidth != 42 {
		t.Fatalf("wrong restored state: %+v", got)
	}
	chat := got.chats[0]
	if chat.title != "Persist this session" || !chat.pinned || !chat.unread || chat.status != "done" {
		t.Errorf("wrong chat state: %+v", chat)
	}
	if chat.draft != "unfinished résumé" || chat.cursor != len(chat.draft) {
		t.Errorf("wrong draft: %q at %d", chat.draft, chat.cursor)
	}
	if len(chat.messages) != 7 || chat.messages[6].text != "Save me" {
		t.Errorf("messages were not restored: %+v", chat.messages)
	}
	if len(got.favorites) != 1 || got.favorites[0].agent != 3 {
		t.Errorf("favorites were not restored: %+v", got.favorites)
	}
	if len(got.projects) != 3 {
		t.Errorf("projects were not restored: %+v", got.projects)
	}
}

func TestSQLiteMigrationsAreIdempotent(t *testing.T) {
	s := openTestStore(t)
	if err := s.migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	var version int
	if err := s.db.QueryRow(`SELECT MAX(version) FROM schema_migrations`).Scan(&version); err != nil {
		t.Fatal(err)
	}
	if version != 2 {
		t.Fatalf("schema version = %d, want 2", version)
	}
	for _, table := range []string{"projects", "chats", "messages", "favorites", "app_state"} {
		var name string
		if err := s.db.QueryRow(`SELECT name FROM sqlite_master WHERE type = 'table' AND name = ?`, table).Scan(&name); err != nil {
			t.Errorf("missing %s: %v", table, err)
		}
	}
}

func TestPersistentModelSavesCommandsAndCompletion(t *testing.T) {
	ctx := context.Background()
	s := openTestStore(t)
	persistent, err := newPersistentModel(ctx, "/repo", s)
	if err != nil {
		t.Fatal(err)
	}
	persistent.model.selected = 1
	persistent.model.chats[1].status = "ready"
	persistent.model.chats[1].unread = false
	persistent.model.focus = focusComposer
	persistent.model.chats[1].draft = "persist this prompt"
	updated, _ := persistent.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	persistent = updated.(persistentModel)
	if persistent.saveErr != nil {
		t.Fatal(persistent.saveErr)
	}
	persistent.model.selected = 0
	updated, _ = persistent.Update(activityTickMsg{runID: persistent.model.chats[1].runID, remaining: 0})
	persistent = updated.(persistentModel)
	if err := persistent.Close(); err != nil {
		t.Fatal(err)
	}
	var draft, status string
	var unread bool
	if err := s.db.QueryRow(`SELECT draft, status, unread FROM chats WHERE id = 2`).Scan(&draft, &status, &unread); err != nil {
		t.Fatal(err)
	}
	if draft != "" || status != "done" || !unread {
		t.Fatalf("saved run state = draft %q, status %q, unread %v", draft, status, unread)
	}
	var count int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM messages WHERE chat_id = 2 AND text = 'persist this prompt'`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("prompt saved %d times", count)
	}
}

func TestSQLiteSaveFailureIsReported(t *testing.T) {
	s := openTestStore(t)
	persistent, err := newPersistentModel(context.Background(), "/repo", s)
	if err != nil {
		t.Fatal(err)
	}
	s.close()
	updated, _ := persistent.Update(keyPress("p"))
	persistent = updated.(persistentModel)
	if persistent.saveErr == nil || !strings.Contains(persistent.model.notice, "SQLite save failed") {
		t.Fatal("closed database did not surface a save error")
	}
}

func testStorePath(t *testing.T, s *store) string {
	t.Helper()
	var sequence int
	var name, path string
	if err := s.db.QueryRow(`PRAGMA database_list`).Scan(&sequence, &name, &path); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestDatabaseEnforcesMessageForeignKeys(t *testing.T) {
	s := openTestStore(t)
	_, err := s.db.Exec(`INSERT INTO messages(chat_id, position, role, text) VALUES (999, 0, 'user', 'orphan')`)
	if err == nil {
		t.Fatal("orphaned message was accepted")
	}
}
