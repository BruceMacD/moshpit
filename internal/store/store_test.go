package store

import (
	"database/sql"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
	"time"

	"moshpit/internal/session"
)

func openTestStore(t *testing.T) *Store {
	t.Helper()
	s, err := Open(t.Context(), filepath.Join(t.TempDir(), "pit.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func loadState(t *testing.T, s *Store) session.State {
	t.Helper()
	state, err := s.Load(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return state
}

func oneChat() session.State {
	return session.State{
		Projects: []session.Project{{Name: "pit", Path: "/repo"}},
		Chats: []session.Chat{{
			ID: 1, Title: "New chat", Agent: session.Claude, Model: session.DefaultModel,
			Worktree: "Current directory", Status: "ready", Project: "pit", ProjectPath: "/repo",
		}},
		SelectedID: 1, LastChatID: 1, SidebarWidth: 34,
	}
}

func TestSQLitePersistsSessionsAcrossRestart(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "pit.db")
	s, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	state := oneChat()
	state.Projects = append(state.Projects, session.Project{Name: "website", Path: "/website"})
	state.Chats[0].Title = "Persist this session"
	state.Chats[0].PinNumber = 7
	state.Chats[0].Unread = true
	state.Chats[0].Status = "done"
	state.Chats[0].SessionID = "claude-session-123"
	state.Chats[0].Usage = &session.Usage{
		Turn:    &session.Tokens{Input: new(int64(30)), Output: new(int64(2)), Total: 32},
		Total:   &session.Tokens{Input: new(int64(350)), Output: new(int64(40)), Total: 390, CacheRead: new(int64(100)), CacheWrite: new(int64(14)), Reasoning: new(int64(5))},
		Context: &session.ContextUsage{Used: 32, Size: 200000},
		Cost:    &session.Cost{Amount: 0.0123, Currency: "USD"},
	}
	state.Chats[0].Model = "claude-opus-5-5[1m]"
	state.Chats[0].Thinking = "high"
	state.Chats[0].Speed = session.Fast
	state.Chats[0].ApprovalMode = session.NoApprovals
	state.Chats[0].Draft = "unfinished résumé"
	state.Chats[0].Cursor = len(state.Chats[0].Draft)
	state.Chats[0].Messages = []session.Message{{Role: "user", Text: "Save me"}}
	state.SidebarWidth = 42
	if err := s.Save(ctx, &state, 0); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}

	reopened, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	got := loadState(t, reopened)
	if len(got.Chats) != 1 || got.SelectedID != 1 || got.SidebarWidth != 42 {
		t.Fatalf("wrong restored state: %+v", got)
	}
	chat := got.Chats[0]
	if !reflect.DeepEqual(chat.Usage, state.Chats[0].Usage) {
		t.Errorf("wrong usage after restart: %+v", chat.Usage)
	}
	if chat.ApprovalMode != session.NoApprovals {
		t.Error("lost No approvals mode after reopening the chat")
	}
	if chat.Title != "Persist this session" || chat.PinNumber != 7 || !chat.Unread || chat.Status != "done" || chat.SessionID != "claude-session-123" {
		t.Errorf("wrong chat state: %+v", chat)
	}
	if chat.Thinking != "high" {
		t.Errorf("restored thinking = %q, want high", chat.Thinking)
	}
	if chat.Speed != session.Fast {
		t.Errorf("restored speed = %q, want fast", chat.Speed)
	}
	if chat.Model != state.Chats[0].Model {
		t.Errorf("restored model = %q", chat.Model)
	}
	if chat.Draft != "unfinished résumé" || chat.Cursor != len(chat.Draft) {
		t.Errorf("wrong draft: %q at %d", chat.Draft, chat.Cursor)
	}
	if !slices.Equal(chat.Messages, state.Chats[0].Messages) {
		t.Errorf("messages were not restored: %+v", chat.Messages)
	}
	if !slices.Equal(got.Projects, state.Projects) {
		t.Errorf("projects were not restored: %+v", got.Projects)
	}
}

func TestFastDefaultsFromPriorChats(t *testing.T) {
	s := openTestStore(t)
	state := oneChat()
	template := state.Chats[0]
	state.Chats = nil
	add := func(id, agent, parent int, speed session.Speed) {
		c := template
		c.ID, c.Agent, c.ParentID, c.Speed, c.Draft = id, agent, parent, speed, "saved"
		state.Chats = append(state.Chats, c)
	}
	add(5, session.Claude, 0, session.Standard)
	add(1, session.Claude, 0, session.Fast)
	add(2, session.Codex, 0, session.Fast)
	add(6, session.Codex, 0, "")
	add(7, session.Claude, 2, session.Fast)
	add(8, session.Codex, 1, session.Standard)
	if err := s.Save(t.Context(), &state, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec("DELETE FROM app_state WHERE key='fast_defaults'"); err != nil {
		t.Fatal(err)
	}
	restored := loadState(t, s)
	if restored.FastDefaults != [session.AgentCount]bool{session.Codex: true} {
		t.Fatalf("expected the last explicit, top-level choice per harness, got %v", restored.FastDefaults)
	}
	// A later explicit opt-out must win even if all saved Codex chats used Fast.
	restored.FastDefaults[session.Codex] = false
	if err := s.Save(t.Context(), &restored, 0); err != nil {
		t.Fatal(err)
	}
	if got := loadState(t, s).FastDefaults; got != restored.FastDefaults {
		t.Fatalf("saved off setting lost on restart: %v", got)
	}
}

func TestLastUseComesFromLatestPrompt(t *testing.T) {
	s := openTestStore(t)
	state := oneChat()
	state.Chats[0].Messages = []session.Message{
		{Role: "user", Text: "first"}, {Role: "agent", Text: "reply"},
		{Role: "user", Text: "next"}, {Role: "agent", Text: "another reply"},
	}
	if err := s.Save(t.Context(), &state, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`UPDATE messages SET created_at = datetime('2026-01-01', '+' || position || ' minutes')`); err != nil {
		t.Fatal(err)
	}
	state.Chats[0].Draft = "unsent"
	if err := s.Save(t.Context(), &state, 0); err != nil {
		t.Fatal(err)
	}
	if got := loadState(t, s).Chats[0].LastUsedAt; !got.Equal(time.Date(2026, 1, 1, 0, 2, 0, 0, time.UTC)) {
		t.Fatalf("last use changed with a reply or unrelated checkpoint: %v", got)
	}
}

func TestOlderDraftUsesCreationTimeAcrossCheckpoints(t *testing.T) {
	s := openTestStore(t)
	state := oneChat()
	state.Chats[0].Draft = "unsent"
	if err := s.Save(t.Context(), &state, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`UPDATE chats SET created_at = '2026-01-01 12:34:56', updated_at = '2026-02-01 00:00:00'`); err != nil {
		t.Fatal(err)
	}
	want := time.Date(2026, 1, 1, 12, 34, 56, 0, time.UTC)
	state = loadState(t, s)
	if got := state.Chats[0].LastUsedAt; !got.Equal(want) {
		t.Fatalf("old draft timestamp = %v, want %v", got, want)
	}
	state.Chats[0].Cursor++
	if err := s.Save(t.Context(), &state, 0); err != nil {
		t.Fatal(err)
	}
	if got := loadState(t, s).Chats[0].LastUsedAt; !got.Equal(want) {
		t.Fatalf("checkpoint moved draft to %v", got)
	}
}

func TestSQLiteMigrationsAreIdempotent(t *testing.T) {
	s := openTestStore(t)
	if err := s.migrate(t.Context()); err != nil {
		t.Fatal(err)
	}
	var version int
	if err := s.db.QueryRow(`SELECT MAX(version) FROM schema_migrations`).Scan(&version); err != nil {
		t.Fatal(err)
	}
	if version != 14 {
		t.Fatalf("schema version = %d, want 14", version)
	}
	for _, table := range []string{"projects", "chats", "messages", "app_state", "receipts", "draft_attachments", "mailboxes"} {
		var name string
		if err := s.db.QueryRow(`SELECT name FROM sqlite_master WHERE type = 'table' AND name = ?`, table).Scan(&name); err != nil {
			t.Errorf("missing %s: %v", table, err)
		}
	}
}

func TestSQLiteAddsProviderSessionIDToExistingDatabase(t *testing.T) {
	path := filepath.Join(t.TempDir(), "pit.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`CREATE TABLE schema_migrations (version INTEGER PRIMARY KEY, applied_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP);
		INSERT INTO schema_migrations(version) VALUES (2);
		CREATE TABLE projects (name TEXT PRIMARY KEY, path TEXT NOT NULL UNIQUE);
		CREATE TABLE chats (id INTEGER PRIMARY KEY, title TEXT NOT NULL, agent INTEGER NOT NULL,
			model TEXT NOT NULL, branch TEXT NOT NULL, worktree TEXT NOT NULL, status TEXT NOT NULL,
			age TEXT NOT NULL, changes TEXT NOT NULL, draft TEXT NOT NULL DEFAULT '', cursor INTEGER NOT NULL DEFAULT 0,
			scroll INTEGER NOT NULL DEFAULT 0, project TEXT NOT NULL REFERENCES projects(name), project_path TEXT NOT NULL,
			pinned INTEGER NOT NULL DEFAULT 0, unread INTEGER NOT NULL DEFAULT 0, run_id INTEGER NOT NULL DEFAULT 0,
			created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP, updated_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP);
		CREATE TABLE messages (id INTEGER PRIMARY KEY, chat_id INTEGER NOT NULL REFERENCES chats(id) ON DELETE CASCADE,
			position INTEGER NOT NULL, role TEXT NOT NULL, text TEXT NOT NULL, created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
			UNIQUE(chat_id, position));
		CREATE TABLE favorites (agent INTEGER NOT NULL, model TEXT NOT NULL, created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
			PRIMARY KEY(agent, model));
		CREATE TABLE app_state (key TEXT PRIMARY KEY, value TEXT NOT NULL);`)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`
        INSERT INTO projects VALUES ('pit','/repo'),('website','~/git/website');
        INSERT INTO favorites(agent,model) VALUES (1,'GPT-5.2 Codex');
        INSERT INTO chats(id,title,agent,model,branch,worktree,status,age,changes,project,project_path,draft)
        VALUES (1,'Trace the auth regression',1,'GPT-5.2 Codex','fix','.trees/session-refresh','working','2m','','pit','',''),
               (3,'Tidy the session renderer',2,'Claude Sonnet 4.6','main','Current directory','ready','1h','','pit','','draft'),
               (4,'Normalize CLI events',3,'Kimi','main','Current directory','ready','3h','','pit','','');
        INSERT INTO messages(chat_id,position,role,text) VALUES
            (1,0,'user','Seed prompt'),(1,5,'agent','Seed reply'),
            (1,6,'user','Keep this prompt'),
            (1,7,'agent','This is a static preview. Connect an asynchronous agent backend to receive a response.'),
            (3,0,'user','Seed prompt'),(4,0,'user','Seed prompt');
        INSERT INTO app_state VALUES ('selected_chat','3');
    `)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	s, err := Open(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	var version int
	if err := s.db.QueryRow(`SELECT MAX(version) FROM schema_migrations`).Scan(&version); err != nil {
		t.Fatal(err)
	}
	if version != 14 {
		t.Fatalf("schema version = %d, want 14", version)
	}
	state := loadState(t, s)
	if len(state.Chats) != 2 || len(state.Projects) != 1 || state.SelectedID != 3 ||
		state.Chats[1].ID != 3 || state.Chats[1].Draft != "draft" || len(state.Chats[1].Messages) != 0 {
		t.Fatalf("seed removal damaged real state: %+v", state)
	}
	c := &state.Chats[0]
	if c.Title != "Keep this prompt" || len(c.Messages) != 1 || c.ProjectPath != "/repo" || c.SessionID != "" || c.Model != session.DefaultModel {
		t.Fatalf("migration: %+v", c)
	}
	if c.Thinking != "" {
		t.Fatalf("migrated thinking = %q, want Auto", c.Thinking)
	}
	if c.Speed != "" {
		t.Fatalf("migration changed existing chat speed to %q", c.Speed)
	}
	c.Thinking = "medium"
	if c.ApprovalMode != session.Ask {
		t.Fatal("existing chats must migrate to Ask")
	}
	c.ApprovalMode = session.AutoReview
	c.Messages = append(c.Messages, session.Message{Role: "agent", Text: "First"})
	if err := s.Save(t.Context(), &state, 0); err != nil {
		t.Fatal(err)
	}
	c.Messages[1].Text += " reply"
	c.Messages = append(c.Messages, session.Message{Role: "tool", Text: "Read"})
	if err := s.Save(t.Context(), &state, 0); err != nil {
		t.Fatal(err)
	}
	restored := loadState(t, s)
	if restored.Chats[0].ApprovalMode != session.AutoReview || restored.Chats[1].ApprovalMode != session.Ask {
		t.Fatal("approval mode should be saved separately for each chat")
	}
	if restored.Chats[0].Thinking != "medium" || restored.Chats[1].Thinking != "" {
		t.Fatalf("wrong per-chat thinking after update: %+v", restored.Chats)
	}
	if got := restored.Chats[0].Messages; len(got) != 3 || got[0].Text != "Keep this prompt" || got[1].Text != "First reply" || got[2].Role != "tool" {
		t.Fatalf("saved history: %+v", got)
	}
}

func TestSQLiteSavesCommandsAndCompletion(t *testing.T) {
	s := openTestStore(t)
	state := oneChat()
	state.Chats = append(state.Chats, state.Chats[0])
	state.Chats[0].Messages = []session.Message{{Role: "user", Text: "other chat"}}
	chat := &state.Chats[1]
	chat.ID = 7
	state.SelectedID, state.LastChatID = 7, 7
	chat.Draft = "persist this prompt"
	if err := s.Save(t.Context(), &state, 0); err != nil {
		t.Fatal(err)
	}
	chat.Messages = []session.Message{{Role: "user", Text: chat.Draft}}
	chat.Draft = ""
	chat.Status = "working"
	if err := s.Save(t.Context(), &state, 0); err != nil {
		t.Fatal(err)
	}
	state.SelectedID = 1
	chat.Status, chat.Unread = "done", true
	if err := s.Save(t.Context(), &state, 0); err != nil {
		t.Fatal(err)
	}
	got := loadState(t, s)
	if len(got.Chats) != 2 || got.SelectedID != 1 || got.LastChatID != 7 {
		t.Fatalf("wrong selection after completion: %+v", got)
	}
	completed := got.Chats[1]
	if completed.Draft != "" || completed.Status != "done" || !completed.Unread || !slices.Equal(completed.Messages, chat.Messages) {
		t.Fatalf("saved run state = %+v", completed)
	}
}

func TestRestoreMarksInterruptedClaudeRunReady(t *testing.T) {
	s := openTestStore(t)
	state := oneChat()
	state.Chats[0].Status = "working"
	state.Chats[0].RunID = 23
	state.Chats[0].SessionID = "resume-after-close"
	state.Chats[0].Messages = []session.Message{{Role: "user", Text: "delegated prompt"}}
	state.Chats[0].Receipts = []session.Receipt{{SenderID: 2, RunID: 23, Status: "working"}}
	if err := s.Save(t.Context(), &state, 0); err != nil {
		t.Fatal(err)
	}
	restored := loadState(t, s)
	if restored.LastRunID != 23 || restored.Chats[0].Status != "ready" || restored.Chats[0].SessionID != "resume-after-close" {
		t.Fatalf("restored Claude state = %+v", restored)
	}
	want := session.Receipt{SenderID: 2, RunID: 23, End: 1, Status: "interrupted"}
	if !slices.Equal(restored.Chats[0].Receipts, []session.Receipt{want}) {
		t.Fatalf("interrupted turn still pending: %+v", restored.Chats[0].Receipts)
	}
}

func TestSQLiteSaveFailureIsReported(t *testing.T) {
	s := openTestStore(t)
	state := oneChat()
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if err := s.Save(t.Context(), &state, 0); err == nil {
		t.Fatal("closed database did not surface a save error")
	}
}

func TestFailedSaveDoesNotSkipTranscriptOnRetry(t *testing.T) {
	s := openTestStore(t)
	state := oneChat()
	c := &state.Chats[0]
	c.Messages = []session.Message{{Role: "user", Text: "help"}, {Role: "agent", Text: "First"}}
	if err := s.Save(t.Context(), &state, 0); err != nil {
		t.Fatal(err)
	}
	c.Messages[1].Text += " reply"
	c.Messages = append(c.Messages, session.Message{Role: "tool", Text: "Read"})
	// Fail after writing the changed tail and the new block.
	if _, err := s.db.Exec(`CREATE TRIGGER reject_save BEFORE INSERT ON app_state
		BEGIN SELECT RAISE(ABORT, 'write failed'); END`); err != nil {
		t.Fatal(err)
	}
	if err := s.Save(t.Context(), &state, 0); err == nil {
		t.Fatal("save unexpectedly succeeded")
	}
	if _, err := s.db.Exec(`DROP TRIGGER reject_save`); err != nil {
		t.Fatal(err)
	}
	if err := s.Save(t.Context(), &state, 0); err != nil {
		t.Fatal(err)
	}
	if got := loadState(t, s).Chats[0].Messages; !slices.Equal(got, c.Messages) {
		t.Fatalf("lost transcript after retry: %+v", got)
	}
}

func TestDeleteLastChatRetainsProjectAndHighWaterMark(t *testing.T) {
	s := openTestStore(t)
	state := oneChat()
	state.Chats[0].Messages = []session.Message{{Role: "user", Text: "remove me"}}
	if err := s.Save(t.Context(), &state, 0); err != nil {
		t.Fatal(err)
	}
	state.Chats, state.SelectedID = nil, 0
	if err := s.Save(t.Context(), &state, 1); err != nil {
		t.Fatal(err)
	}
	got := loadState(t, s)
	if len(got.Chats) != 0 || got.LastChatID != 1 || !slices.Equal(got.Projects, state.Projects) {
		t.Fatalf("wrong state after deletion: %+v", got)
	}
	var messages, selected int
	if err := s.db.QueryRow(`SELECT (SELECT count(*) FROM messages),
		(SELECT count(*) FROM app_state WHERE key='selected_chat')`).Scan(&messages, &selected); err != nil {
		t.Fatal(err)
	}
	if messages != 0 || selected != 0 {
		t.Fatalf("found %d messages and %d selections after deletion", messages, selected)
	}
}

func TestWelcomeIgnoresOnlyUnusedLegacyPlaceholder(t *testing.T) {
	s := openTestStore(t)
	state := oneChat()
	state.Chats[0].Title = "New session 1"
	for _, draft := range []string{"", "keep my work"} {
		state.Chats[0].Draft = draft
		if err := s.Save(t.Context(), &state, 0); err != nil {
			t.Fatal(err)
		}
		restored := loadState(t, s)
		if draft == "" {
			if len(restored.Chats) != 0 || restored.SelectedID != 0 || restored.LastChatID != 1 {
				t.Fatalf("legacy placeholder mishandled: %+v", restored)
			}
		} else if len(restored.Chats) != 1 || restored.Chats[0].Draft != draft || restored.Chats[0].Title != "New chat" {
			t.Fatal("legacy draft lost")
		}
	}
}

func TestRestoreSkipsOldEmptyChatsAcrossProjectsAndAgents(t *testing.T) {
	s := openTestStore(t)
	state := oneChat()
	for i := 2; i <= 6; i++ {
		c := state.Chats[0]
		c.ID, c.Agent = i, i%session.AgentCount
		state.Chats = append(state.Chats, c)
	}
	state.Chats[1].Draft = "keep this"
	state.Chats[2].PinNumber = 1
	state.Chats[3].SessionID = "resume"
	state.Chats[4].Messages = []session.Message{{Role: "user", Text: "New chat"}}
	state.Chats[5].Worktree = "/tmp/worktree"
	state.Projects = append(state.Projects, session.Project{Name: "other", Path: "/other"})
	state.Chats[5].Project, state.Chats[5].ProjectPath = "other", "/other"
	state.Chats[5].Draft = " \t "
	state.SelectedID = 6
	if err := s.Save(t.Context(), &state, 0); err != nil {
		t.Fatal(err)
	}
	got := loadState(t, s)
	if len(got.Chats) != 4 || got.SelectedID != 2 || got.LastChatID != 6 || got.Chats[3].ID != 5 {
		t.Fatalf("wrong restored history: %+v", got)
	}
}

func TestDatabaseEnforcesMessageForeignKeys(t *testing.T) {
	s := openTestStore(t)
	_, err := s.db.Exec(`INSERT INTO messages(chat_id, position, role, text) VALUES (999, 0, 'user', 'orphan')`)
	if err == nil {
		t.Fatal("orphaned message was accepted")
	}
}

func TestDeliveryAndParentPromptCommitTogether(t *testing.T) {
	s := openTestStore(t)
	state := oneChat()
	parent := &state.Chats[0]
	parent.Status, parent.RunID = "waiting", 1
	parent.Append(session.Message{Role: "user", Text: "delegate"})
	child := session.Chat{
		ID: 2, ParentID: 1, Project: "pit", ProjectPath: "/repo", Status: "done", RunID: 3,
		Messages: []session.Message{
			{Role: "user", Text: "task"}, {Role: "agent", Text: "result"},
			{Role: "user", Text: "follow-up"}, {Role: "agent", Text: "later reply"},
		},
		Receipts: []session.Receipt{
			{RunID: 2, SenderID: 1, End: 2, Status: "done", PendingDelivery: true},
			{RunID: 3, SenderID: 1, Start: 2, End: 4, Status: "done"},
		},
	}
	state.Chats = append(state.Chats, child)
	if err := s.Save(t.Context(), &state, 0); err != nil {
		t.Fatal(err)
	}
	state = loadState(t, s)
	state.Chats[1].Receipts[0].PendingDelivery = false
	state.Chats[0].Append(session.Message{Role: "user", Text: "result"})
	state.Chats[0].RunID, state.Chats[0].Status = 4, "working"

	// Reject the checkpoint after both the transcript and the receipt write.
	if _, err := s.db.Exec(`CREATE TRIGGER reject_delivery BEFORE INSERT ON app_state
		BEGIN SELECT RAISE(ABORT, 'write failed'); END`); err != nil {
		t.Fatal(err)
	}
	if err := s.Save(t.Context(), &state, 0); err == nil {
		t.Fatal("expected delivery failure")
	}
	if got := loadState(t, s); !got.Chats[1].Receipts[0].PendingDelivery || len(got.Chats[0].Messages) != 1 {
		t.Fatalf("partial delivery persisted: %+v", got)
	}
	if _, err := s.db.Exec("DROP TRIGGER reject_delivery"); err != nil {
		t.Fatal(err)
	}
	if err := s.Save(t.Context(), &state, 0); err != nil {
		t.Fatal(err)
	}
	if got := loadState(t, s); got.Chats[1].Receipts[0].PendingDelivery || len(got.Chats[0].Messages) != 2 {
		t.Fatalf("retry did not commit the pending result: %+v", got)
	}
}
