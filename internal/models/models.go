package models

import "time"

type StoryStatus string

const (
	StoryStatusActive    StoryStatus = "active"
	StoryStatusCompleted StoryStatus = "completed"
	StoryStatusAbandoned StoryStatus = "abandoned"
)

type Story struct {
	ID        string      `json:"id"`
	Title     string      `json:"title"`
	Theme     string      `json:"theme"`
	CreatedAt time.Time   `json:"created_at"`
	UpdatedAt time.Time   `json:"updated_at"`
	Status    StoryStatus `json:"status"`
}

type Session struct {
	ID        string     `json:"id"`
	StoryID   string     `json:"story_id"`
	StartedAt time.Time  `json:"started_at"`
	EndedAt   *time.Time `json:"ended_at,omitempty"`
}

type Item struct {
	Name string `json:"name"`
}

type Character struct {
	ID        string         `json:"id"`
	Name      string         `json:"name"`
	Class     string         `json:"class"`
	Stats     CharacterStats `json:"stats"`
	Inventory []Item         `json:"inventory"`
}

type CharacterStats struct {
	STR   int `json:"str"`
	DEX   int `json:"dex"`
	CON   int `json:"con"`
	INT   int `json:"int"`
	WIS   int `json:"wis"`
	CHA   int `json:"cha"`
	HP    int `json:"hp"`
	MaxHP int `json:"max_hp"`
}

type GameState struct {
	SessionID    string   `json:"session_id"`
	CurrentScene string   `json:"current_scene"`
	CharacterIDs []string `json:"character_ids"`
	Choices      []string `json:"choices"`
	Location     string   `json:"location"`
}

type Scene struct {
	ID          string   `json:"id"`
	Description string   `json:"description"`
	Choices     []Choice `json:"choices"`
}

type Choice struct {
	ID          string `json:"id"`
	Description string `json:"description"`
	Action      string `json:"action"`
}

type DiceRoll struct {
	DieType  string `json:"die_type"`
	Result   int    `json:"result"`
	Modifier int    `json:"modifier"`
	Total    int    `json:"total"`
}

type MemoryType string

const (
	MemoryTypeScene    MemoryType = "scene"
	MemoryTypeEvent    MemoryType = "event"
	MemoryTypeChoice   MemoryType = "choice"
	MemoryTypeNPC      MemoryType = "npc"
	MemoryTypeLocation MemoryType = "location"
	MemoryTypeSummary  MemoryType = "summary"
)

type Memory struct {
	ID         string     `json:"id"`
	Content    string     `json:"content"`
	Type       MemoryType `json:"type"`
	SessionID  string     `json:"session_id"`
	Timestamp  time.Time  `json:"timestamp"`
	Links      []string   `json:"links"`
	Tags       []string   `json:"tags,omitempty"`
	Embedding  []float32  `json:"embedding,omitempty"`
	Importance float32    `json:"importance,omitempty"`
}
