package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"unwritten/internal/config"
	"unwritten/internal/models"

	_ "modernc.org/sqlite"
)

type DB struct {
	conn *sql.DB
}

func New(ctx context.Context) (*DB, error) {
	cfg := config.Get()
	dbPath := fmt.Sprintf("%s/unwritten.db", cfg.App.DataDir)

	conn, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return nil, fmt.Errorf("failed to open database: %w", err)
	}

	if err := conn.PingContext(ctx); err != nil {
		return nil, fmt.Errorf("failed to ping database: %w", err)
	}

	db := &DB{conn: conn}
	if err := db.migrate(ctx); err != nil {
		return nil, fmt.Errorf("failed to migrate: %w", err)
	}

	return db, nil
}

func (db *DB) migrate(ctx context.Context) error {
	migrations := []string{
		`CREATE TABLE IF NOT EXISTS stories (
			id TEXT PRIMARY KEY,
			title TEXT NOT NULL,
			theme TEXT NOT NULL,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			updated_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			status TEXT DEFAULT 'active'
		)`,
		`CREATE TABLE IF NOT EXISTS sessions (
			id TEXT PRIMARY KEY,
			story_id TEXT NOT NULL,
			started_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			ended_at DATETIME,
			FOREIGN KEY (story_id) REFERENCES stories(id)
		)`,
		`CREATE TABLE IF NOT EXISTS characters (
			id TEXT PRIMARY KEY,
			name TEXT NOT NULL,
			class TEXT NOT NULL,
			stats TEXT NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS game_state (
			session_id TEXT PRIMARY KEY,
			current_scene TEXT NOT NULL,
			characters TEXT NOT NULL,
			FOREIGN KEY (session_id) REFERENCES sessions(id)
		)`,
		`CREATE TABLE IF NOT EXISTS memories (
			id         TEXT PRIMARY KEY,
			session_id TEXT NOT NULL,
			content    TEXT NOT NULL,
			type       TEXT NOT NULL,
			tags       TEXT,
			embedding  TEXT,
			importance REAL DEFAULT 0.5,
			created_at DATETIME NOT NULL,
			FOREIGN KEY (session_id) REFERENCES sessions(id)
		)`,
	}

	for _, m := range migrations {
		if _, err := db.conn.ExecContext(ctx, m); err != nil {
			return err
		}
	}

	// Add columns introduced after initial schema. SQLite returns an error if
	// a column already exists, which is safe to ignore.
	alterStmts := []string{
		`ALTER TABLE game_state ADD COLUMN choices TEXT`,
		`ALTER TABLE game_state ADD COLUMN location TEXT`,
		`ALTER TABLE characters ADD COLUMN inventory TEXT NOT NULL DEFAULT '[]'`,
	}
	for _, stmt := range alterStmts {
		if _, err := db.conn.ExecContext(ctx, stmt); err != nil {
			if !strings.Contains(err.Error(), "duplicate column name") {
				return err
			}
		}
	}

	return nil
}

func (db *DB) Close() error {
	return db.conn.Close()
}

func (db *DB) CreateStory(ctx context.Context, story *models.Story) error {
	query := `INSERT INTO stories (id, title, theme, created_at, updated_at, status) VALUES (?, ?, ?, ?, ?, ?)`
	_, err := db.conn.ExecContext(ctx, query, story.ID, story.Title, story.Theme, story.CreatedAt, story.UpdatedAt, story.Status)
	return err
}

func (db *DB) GetStory(ctx context.Context, id string) (*models.Story, error) {
	query := `SELECT id, title, theme, created_at, updated_at, status FROM stories WHERE id = ?`
	row := db.conn.QueryRowContext(ctx, query, id)

	var story models.Story
	err := row.Scan(&story.ID, &story.Title, &story.Theme, &story.CreatedAt, &story.UpdatedAt, &story.Status)
	if err != nil {
		return nil, err
	}
	return &story, nil
}

func (db *DB) ListStories(ctx context.Context) ([]models.Story, error) {
	query := `SELECT id, title, theme, created_at, updated_at, status FROM stories ORDER BY updated_at DESC`
	rows, err := db.conn.QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var stories []models.Story
	for rows.Next() {
		var story models.Story
		if err := rows.Scan(&story.ID, &story.Title, &story.Theme, &story.CreatedAt, &story.UpdatedAt, &story.Status); err != nil {
			return nil, err
		}
		stories = append(stories, story)
	}
	return stories, nil
}

func (db *DB) UpdateStory(ctx context.Context, story *models.Story) error {
	story.UpdatedAt = time.Now()
	query := `UPDATE stories SET title = ?, theme = ?, updated_at = ?, status = ? WHERE id = ?`
	_, err := db.conn.ExecContext(ctx, query, story.Title, story.Theme, story.UpdatedAt, story.Status, story.ID)
	return err
}

func (db *DB) CreateSession(ctx context.Context, session *models.Session) error {
	query := `INSERT INTO sessions (id, story_id, started_at, ended_at) VALUES (?, ?, ?, ?)`
	_, err := db.conn.ExecContext(ctx, query, session.ID, session.StoryID, session.StartedAt, session.EndedAt)
	return err
}

func (db *DB) GetSession(ctx context.Context, id string) (*models.Session, error) {
	query := `SELECT id, story_id, started_at, ended_at FROM sessions WHERE id = ?`
	row := db.conn.QueryRowContext(ctx, query, id)

	var session models.Session
	var endedAt sql.NullTime
	if err := row.Scan(&session.ID, &session.StoryID, &session.StartedAt, &endedAt); err != nil {
		return nil, err
	}
	if endedAt.Valid {
		session.EndedAt = &endedAt.Time
	}
	return &session, nil
}

func (db *DB) EndSession(ctx context.Context, id string) error {
	query := `UPDATE sessions SET ended_at = ? WHERE id = ?`
	_, err := db.conn.ExecContext(ctx, query, time.Now(), id)
	return err
}

func (db *DB) SaveGameState(ctx context.Context, state *models.GameState) error {
	charsJSON, _ := json.Marshal(state.CharacterIDs)
	choicesJSON, _ := json.Marshal(state.Choices)
	query := `INSERT OR REPLACE INTO game_state
		(session_id, current_scene, characters, choices, location)
		VALUES (?, ?, ?, ?, ?)`
	_, err := db.conn.ExecContext(ctx, query,
		state.SessionID, state.CurrentScene,
		string(charsJSON), string(choicesJSON), state.Location)
	return err
}

func (db *DB) GetGameState(ctx context.Context, sessionID string) (*models.GameState, error) {
	query := `SELECT session_id, current_scene, characters, choices, location
		FROM game_state WHERE session_id = ?`
	row := db.conn.QueryRowContext(ctx, query, sessionID)

	var state models.GameState
	var charsStr, choicesStr string
	var location sql.NullString
	if err := row.Scan(&state.SessionID, &state.CurrentScene,
		&charsStr, &choicesStr, &location); err != nil {
		return nil, err
	}
	_ = json.Unmarshal([]byte(charsStr), &state.CharacterIDs)
	_ = json.Unmarshal([]byte(choicesStr), &state.Choices)
	if location.Valid {
		state.Location = location.String
	}
	return &state, nil
}

func (db *DB) CreateCharacter(ctx context.Context, char *models.Character) error {
	statsJSON, err := json.Marshal(char.Stats)
	if err != nil {
		return fmt.Errorf("failed to marshal stats: %w", err)
	}
	inv := char.Inventory
	if inv == nil {
		inv = []models.Item{}
	}
	invJSON, _ := json.Marshal(inv)
	query := `INSERT INTO characters (id, name, class, stats, inventory) VALUES (?, ?, ?, ?, ?)`
	_, err = db.conn.ExecContext(ctx, query, char.ID, char.Name, char.Class, string(statsJSON), string(invJSON))
	return err
}

func (db *DB) GetCharacter(ctx context.Context, id string) (*models.Character, error) {
	row := db.conn.QueryRowContext(ctx,
		`SELECT id, name, class, stats, inventory FROM characters WHERE id = ?`, id)

	var char models.Character
	var statsStr, invStr string
	if err := row.Scan(&char.ID, &char.Name, &char.Class, &statsStr, &invStr); err != nil {
		return nil, err
	}
	if err := json.Unmarshal([]byte(statsStr), &char.Stats); err != nil {
		return nil, fmt.Errorf("failed to unmarshal stats: %w", err)
	}
	if err := json.Unmarshal([]byte(invStr), &char.Inventory); err != nil {
		char.Inventory = []models.Item{}
	}
	return &char, nil
}

func (db *DB) UpdateCharacter(ctx context.Context, char *models.Character) error {
	statsJSON, _ := json.Marshal(char.Stats)
	inv := char.Inventory
	if inv == nil {
		inv = []models.Item{}
	}
	invJSON, _ := json.Marshal(inv)
	_, err := db.conn.ExecContext(ctx,
		`UPDATE characters SET stats = ?, inventory = ? WHERE id = ?`,
		string(statsJSON), string(invJSON), char.ID)
	return err
}

func (db *DB) ListCharacters(ctx context.Context) ([]models.Character, error) {
	query := `SELECT id, name, class, stats FROM characters`
	rows, err := db.conn.QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var chars []models.Character
	for rows.Next() {
		var char models.Character
		var stats string
		if err := rows.Scan(&char.ID, &char.Name, &char.Class, &stats); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(stats), &char.Stats); err != nil {
			return nil, fmt.Errorf("failed to unmarshal stats: %w", err)
		}
		chars = append(chars, char)
	}
	return chars, nil
}

func (db *DB) SaveMemory(ctx context.Context, m *models.Memory) error {
	tagsJSON, err := json.Marshal(m.Tags)
	if err != nil {
		return fmt.Errorf("failed to marshal tags: %w", err)
	}

	var embeddingJSON []byte
	if len(m.Embedding) > 0 {
		embeddingJSON, err = json.Marshal(m.Embedding)
		if err != nil {
			return fmt.Errorf("failed to marshal embedding: %w", err)
		}
	}

	query := `INSERT OR REPLACE INTO memories (id, session_id, content, type, tags, embedding, importance, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`
	_, err = db.conn.ExecContext(ctx, query,
		m.ID, m.SessionID, m.Content, string(m.Type),
		string(tagsJSON), nullableString(embeddingJSON),
		m.Importance, m.Timestamp,
	)
	return err
}

func nullableString(b []byte) interface{} {
	if b == nil {
		return nil
	}
	return string(b)
}

func (db *DB) LoadMemories(ctx context.Context, sessionID string) ([]models.Memory, error) {
	query := `SELECT id, session_id, content, type, tags, embedding, importance, created_at
		FROM memories WHERE session_id = ? ORDER BY created_at ASC`
	rows, err := db.conn.QueryContext(ctx, query, sessionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var memories []models.Memory
	for rows.Next() {
		var m models.Memory
		var memType string
		var tagsStr string
		var embeddingStr sql.NullString
		if err := rows.Scan(&m.ID, &m.SessionID, &m.Content, &memType,
			&tagsStr, &embeddingStr, &m.Importance, &m.Timestamp); err != nil {
			return nil, err
		}
		m.Type = models.MemoryType(memType)

		if tagsStr != "" && tagsStr != "null" {
			_ = json.Unmarshal([]byte(tagsStr), &m.Tags)
		}
		if embeddingStr.Valid && embeddingStr.String != "" {
			_ = json.Unmarshal([]byte(embeddingStr.String), &m.Embedding)
		}
		memories = append(memories, m)
	}
	return memories, rows.Err()
}

func (db *DB) DeleteMemories(ctx context.Context, ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	placeholders := make([]string, len(ids))
	args := make([]interface{}, len(ids))
	for i, id := range ids {
		placeholders[i] = "?"
		args[i] = id
	}
	query := fmt.Sprintf("DELETE FROM memories WHERE id IN (%s)",
		strings.Join(placeholders, ","))
	_, err := db.conn.ExecContext(ctx, query, args...)
	return err
}

func (db *DB) DeleteStory(ctx context.Context, storyID string) error {
	steps := []string{
		`DELETE FROM memories   WHERE session_id IN (SELECT id FROM sessions WHERE story_id = ?)`,
		`DELETE FROM game_state WHERE session_id IN (SELECT id FROM sessions WHERE story_id = ?)`,
		`DELETE FROM sessions   WHERE story_id = ?`,
		`DELETE FROM stories    WHERE id = ?`,
	}
	for _, q := range steps {
		if _, err := db.conn.ExecContext(ctx, q, storyID); err != nil {
			return err
		}
	}
	return nil
}

func (db *DB) GetActiveSession(ctx context.Context, storyID string) (*models.Session, error) {
	query := `SELECT id, story_id, started_at, ended_at FROM sessions WHERE story_id = ? AND ended_at IS NULL ORDER BY started_at DESC LIMIT 1`
	row := db.conn.QueryRowContext(ctx, query, storyID)

	var session models.Session
	var endedAt sql.NullTime
	err := row.Scan(&session.ID, &session.StoryID, &session.StartedAt, &endedAt)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if endedAt.Valid {
		session.EndedAt = &endedAt.Time
	}
	return &session, nil
}
