package story

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"time"

	"unwritten/internal/db/sqlite"
	"unwritten/internal/models"
)

type Engine struct {
	db *sqlite.DB
}

func NewEngine(db *sqlite.DB) *Engine {
	return &Engine{db: db}
}

func GenerateID() string {
	b := make([]byte, 8)
	rand.Read(b)
	return hex.EncodeToString(b)
}

func (e *Engine) CreateStory(ctx context.Context, title, theme string) (*models.Story, error) {
	now := time.Now()
	story := &models.Story{
		ID:        GenerateID(),
		Title:     title,
		Theme:     theme,
		CreatedAt: now,
		UpdatedAt: now,
		Status:    models.StoryStatusActive,
	}

	if err := e.db.CreateStory(ctx, story); err != nil {
		return nil, fmt.Errorf("failed to create story: %w", err)
	}

	return story, nil
}

func (e *Engine) GetStory(ctx context.Context, id string) (*models.Story, error) {
	return e.db.GetStory(ctx, id)
}

func (e *Engine) ListStories(ctx context.Context) ([]models.Story, error) {
	return e.db.ListStories(ctx)
}

func (e *Engine) StartSession(ctx context.Context, storyID string) (*models.Session, error) {
	activeSession, err := e.db.GetActiveSession(ctx, storyID)
	if err != nil {
		return nil, err
	}
	if activeSession != nil {
		return activeSession, nil
	}

	session := &models.Session{
		ID:        GenerateID(),
		StoryID:   storyID,
		StartedAt: time.Now(),
	}

	if err := e.db.CreateSession(ctx, session); err != nil {
		return nil, fmt.Errorf("failed to create session: %w", err)
	}

	return session, nil
}

func (e *Engine) EndSession(ctx context.Context, sessionID string) error {
	return e.db.EndSession(ctx, sessionID)
}

func (e *Engine) GetActiveSession(ctx context.Context, storyID string) (*models.Session, error) {
	return e.db.GetActiveSession(ctx, storyID)
}

func (e *Engine) SaveGameState(ctx context.Context, state *models.GameState) error {
	return e.db.SaveGameState(ctx, state)
}

func (e *Engine) GetGameState(ctx context.Context, sessionID string) (*models.GameState, error) {
	return e.db.GetGameState(ctx, sessionID)
}

func (e *Engine) GetCharacters(ctx context.Context) ([]models.Character, error) {
	return e.db.ListCharacters(ctx)
}

func (e *Engine) GetCharacter(ctx context.Context, id string) (*models.Character, error) {
	return e.db.GetCharacter(ctx, id)
}

func (e *Engine) CompleteStory(ctx context.Context, storyID string) error {
	story, err := e.db.GetStory(ctx, storyID)
	if err != nil {
		return err
	}
	story.Status = models.StoryStatusCompleted
	return e.db.UpdateStory(ctx, story)
}

func (e *Engine) AbandonStory(ctx context.Context, storyID string) error {
	story, err := e.db.GetStory(ctx, storyID)
	if err != nil {
		return err
	}
	story.Status = models.StoryStatusAbandoned
	return e.db.UpdateStory(ctx, story)
}

func (e *Engine) DeleteStory(ctx context.Context, storyID string) error {
	return e.db.DeleteStory(ctx, storyID)
}
