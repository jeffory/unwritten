package vector

import (
	"context"
	"fmt"
	"math"
	"sort"
	"strings"
	"sync"
	"time"

	"unwritten/internal/ai"
	"unwritten/internal/models"
)

const (
	summaryThreshold = 10 // trigger summarisation when non-summary memories exceed this
	SummaryBatchSize = 6  // how many oldest memories to collapse (exported for TUI use)
	contextSlots     = 5  // total memories passed to AI
)

// stopWords are filtered out during tag-overlap scoring.
var stopWords = map[string]bool{
	"a": true, "an": true, "the": true, "and": true, "or": true, "but": true,
	"in": true, "on": true, "at": true, "to": true, "for": true, "of": true,
	"with": true, "by": true, "from": true, "is": true, "was": true, "are": true,
	"were": true, "be": true, "been": true, "being": true, "have": true, "has": true,
	"had": true, "do": true, "does": true, "did": true, "will": true, "would": true,
	"could": true, "should": true, "may": true, "might": true, "that": true,
	"this": true, "it": true, "its": true, "i": true, "you": true, "he": true,
	"she": true, "they": true, "we": true, "your": true, "my": true, "his": true,
	"her": true, "their": true, "our": true, "not": true, "no": true,
}

type MemoryStore struct {
	mu             sync.RWMutex
	documents      map[string]map[string]models.Memory
	linkedMemories map[string][]string

	embeddingProvider ai.EmbeddingProvider // nil if not configured
	db                dbPersister          // nil if not configured
}

// dbPersister is a minimal interface so the memory store does not import sqlite directly.
type dbPersister interface {
	SaveMemory(ctx context.Context, m *models.Memory) error
}

func NewMemoryStore(ctx context.Context) (*MemoryStore, error) {
	return &MemoryStore{
		documents:      make(map[string]map[string]models.Memory),
		linkedMemories: make(map[string][]string),
	}, nil
}

func (m *MemoryStore) SetEmbeddingProvider(ep ai.EmbeddingProvider) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.embeddingProvider = ep
}

func (m *MemoryStore) SetDB(db dbPersister) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.db = db
}

func (m *MemoryStore) AddMemory(ctx context.Context, memory *models.Memory) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.documents[memory.SessionID] == nil {
		m.documents[memory.SessionID] = make(map[string]models.Memory)
	}
	m.documents[memory.SessionID][memory.ID] = *memory

	return nil
}

// GetMemories returns up to limit memories, sorted by timestamp descending.
func (m *MemoryStore) GetMemories(ctx context.Context, sessionID string, limit int) ([]models.Memory, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	sessionMemories, ok := m.documents[sessionID]
	if !ok {
		return []models.Memory{}, nil
	}

	all := make([]models.Memory, 0, len(sessionMemories))
	for _, mem := range sessionMemories {
		all = append(all, mem)
	}
	sort.Slice(all, func(i, j int) bool {
		return all[i].Timestamp.After(all[j].Timestamp)
	})

	if limit > 0 && len(all) > limit {
		all = all[:limit]
	}
	return all, nil
}

// GetAllMemories returns all memories for a session sorted by timestamp descending.
func (m *MemoryStore) GetAllMemories(sessionID string) []models.Memory {
	m.mu.RLock()
	defer m.mu.RUnlock()

	sessionMemories, ok := m.documents[sessionID]
	if !ok {
		return nil
	}

	all := make([]models.Memory, 0, len(sessionMemories))
	for _, mem := range sessionMemories {
		all = append(all, mem)
	}
	sort.Slice(all, func(i, j int) bool {
		return all[i].Timestamp.After(all[j].Timestamp)
	})
	return all
}

// ShouldSummarize returns true when non-summary memory count >= summaryThreshold.
func (m *MemoryStore) ShouldSummarize(sessionID string) bool {
	m.mu.RLock()
	defer m.mu.RUnlock()

	sessionMemories := m.documents[sessionID]
	count := 0
	for _, mem := range sessionMemories {
		if mem.Type != models.MemoryTypeSummary {
			count++
		}
	}
	return count >= summaryThreshold
}

// GetOldestMemories returns the n oldest non-summary memories.
func (m *MemoryStore) GetOldestMemories(sessionID string, n int) []models.Memory {
	m.mu.RLock()
	defer m.mu.RUnlock()

	sessionMemories := m.documents[sessionID]
	var all []models.Memory
	for _, mem := range sessionMemories {
		if mem.Type != models.MemoryTypeSummary {
			all = append(all, mem)
		}
	}
	sort.Slice(all, func(i, j int) bool {
		return all[i].Timestamp.Before(all[j].Timestamp)
	})

	if n > 0 && len(all) > n {
		all = all[:n]
	}
	return all
}

// ReplaceWithSummary atomically removes memories with given IDs and adds a summary memory.
func (m *MemoryStore) ReplaceWithSummary(sessionID string, removeIDs []string, summary models.Memory) {
	m.mu.Lock()
	defer m.mu.Unlock()

	sessionMemories := m.documents[sessionID]
	if sessionMemories == nil {
		return
	}
	for _, id := range removeIDs {
		delete(sessionMemories, id)
	}
	sessionMemories[summary.ID] = summary
}

// UpdateMemoryTags sets Tags on an existing memory.
func (m *MemoryStore) UpdateMemoryTags(memoryID, sessionID string, tags []string) {
	m.mu.Lock()
	defer m.mu.Unlock()

	sessionMemories := m.documents[sessionID]
	if sessionMemories == nil {
		return
	}
	if mem, ok := sessionMemories[memoryID]; ok {
		mem.Tags = tags
		sessionMemories[memoryID] = mem
	}
}

// UpdateMemoryEmbedding sets Embedding on an existing memory.
func (m *MemoryStore) UpdateMemoryEmbedding(memoryID, sessionID string, embedding []float32) {
	m.mu.Lock()
	defer m.mu.Unlock()

	sessionMemories := m.documents[sessionID]
	if sessionMemories == nil {
		return
	}
	if mem, ok := sessionMemories[memoryID]; ok {
		mem.Embedding = embedding
		sessionMemories[memoryID] = mem
	}
}

func (m *MemoryStore) SearchMemories(ctx context.Context, sessionID, query string, limit int) ([]models.Memory, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	sessionMemories, ok := m.documents[sessionID]
	if !ok {
		return []models.Memory{}, nil
	}

	queryLower := strings.ToLower(query)
	var memories []models.Memory
	count := 0
	for _, mem := range sessionMemories {
		if count >= limit {
			break
		}
		if strings.Contains(strings.ToLower(mem.Content), queryLower) {
			memories = append(memories, mem)
			count++
		}
	}

	return memories, nil
}

func (m *MemoryStore) LinkMemories(ctx context.Context, memoryID1, memoryID2 string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.linkedMemories[memoryID1] = append(m.linkedMemories[memoryID1], memoryID2)
	m.linkedMemories[memoryID2] = append(m.linkedMemories[memoryID2], memoryID1)

	return nil
}

func (m *MemoryStore) GetLinkedMemories(ctx context.Context, memoryID string) ([]string, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	return m.linkedMemories[memoryID], nil
}

// BuildContext selects the most relevant memories using a scoring algorithm.
//
// Score = 0.5*semantic + 0.3*recency + 0.1*typeWeight + 0.1*summaryBonus
//
// If embeddings are present, semantic similarity uses cosine similarity.
// Otherwise, tag-overlap (stop-word filtered word intersection) is used.
// The most recent summary is always included in slot 0.
func (m *MemoryStore) BuildContext(ctx context.Context, sessionID string, currentScene string) (string, error) {
	m.mu.RLock()
	sessionMemories := m.documents[sessionID]
	if len(sessionMemories) == 0 {
		m.mu.RUnlock()
		return "No previous memories.", nil
	}

	all := make([]models.Memory, 0, len(sessionMemories))
	for _, mem := range sessionMemories {
		all = append(all, mem)
	}
	m.mu.RUnlock()

	// Sort all by timestamp descending so recency scoring works correctly.
	sort.Slice(all, func(i, j int) bool {
		return all[i].Timestamp.After(all[j].Timestamp)
	})

	// Find the most recent summary (if any).
	var latestSummary *models.Memory
	for i := range all {
		if all[i].Type == models.MemoryTypeSummary {
			latestSummary = &all[i]
			break
		}
	}

	// Build a current-scene word set for tag-overlap fallback.
	sceneWords := tokenize(currentScene)

	// Try to get the scene embedding for semantic similarity.
	m.mu.RLock()
	ep := m.embeddingProvider
	m.mu.RUnlock()

	var sceneEmbedding []float32
	if ep != nil {
		embeddings, err := ep.Embed(ctx, []string{currentScene}, "query")
		if err == nil && len(embeddings) > 0 {
			sceneEmbedding = embeddings[0]
		}
	}

	now := time.Now()

	type scored struct {
		mem   models.Memory
		score float32
	}

	var candidates []scored
	for _, mem := range all {
		if latestSummary != nil && mem.ID == latestSummary.ID {
			continue // handled separately
		}

		semantic := semanticScore(mem, sceneWords, sceneEmbedding)
		recency := recencyScore(mem, now)
		typeW := typeWeight(mem.Type)
		sumBonus := float32(0)
		if mem.Type == models.MemoryTypeSummary {
			sumBonus = 1.0
		}

		total := 0.5*semantic + 0.3*recency + 0.1*typeW + 0.1*sumBonus
		candidates = append(candidates, scored{mem, total})
	}

	sort.Slice(candidates, func(i, j int) bool {
		return candidates[i].score > candidates[j].score
	})

	slots := contextSlots
	var selected []models.Memory

	if latestSummary != nil {
		selected = append(selected, *latestSummary)
		slots--
	}

	for _, c := range candidates {
		if slots <= 0 {
			break
		}
		selected = append(selected, c.mem)
		slots--
	}

	if len(selected) == 0 {
		return "No previous memories.", nil
	}

	var contextBuilder strings.Builder
	contextBuilder.WriteString("Previous events in the story:\n")
	for _, mem := range selected {
		contextBuilder.WriteString(fmt.Sprintf("- [%s] %s\n", mem.Type, mem.Content))
	}

	return contextBuilder.String(), nil
}

func (m *MemoryStore) Close() error {
	return nil
}

// ─── Scoring helpers ────────────────────────────────────────────────────────

func semanticScore(mem models.Memory, sceneWords map[string]bool, sceneEmbedding []float32) float32 {
	if sceneEmbedding != nil && mem.Embedding != nil {
		return cosineSimilarity(mem.Embedding, sceneEmbedding)
	}
	// Fall back to tag overlap.
	return tagOverlapScore(mem, sceneWords)
}

func tagOverlapScore(mem models.Memory, sceneWords map[string]bool) float32 {
	if len(sceneWords) == 0 {
		return 0
	}

	// Combine memory content and tags into a single word set.
	memWords := tokenize(mem.Content)
	for _, tag := range mem.Tags {
		for _, w := range strings.Fields(strings.ToLower(tag)) {
			if !stopWords[w] {
				memWords[w] = true
			}
		}
	}

	if len(memWords) == 0 {
		return 0
	}

	overlap := 0
	for w := range sceneWords {
		if memWords[w] {
			overlap++
		}
	}

	// Jaccard-like normalisation.
	union := len(sceneWords) + len(memWords) - overlap
	if union == 0 {
		return 0
	}
	return float32(overlap) / float32(union)
}

func recencyScore(mem models.Memory, now time.Time) float32 {
	ageDays := float64(now.Sub(mem.Timestamp)) / float64(24*time.Hour)
	// Treat age in "scene-equivalents" (assume ~5 min per scene) → ageDays * 288 scenes/day
	// Simpler: just use hours as proxy. exp(-age_hours / 120) gives half-life ≈ 5 days.
	ageHours := float64(now.Sub(mem.Timestamp)) / float64(time.Hour)
	_ = ageDays
	v := math.Exp(-ageHours / 120.0)
	return float32(v)
}

func typeWeight(t models.MemoryType) float32 {
	switch t {
	case models.MemoryTypeSummary:
		return 1.0
	case models.MemoryTypeEvent:
		return 0.8
	case models.MemoryTypeNPC:
		return 0.7
	case models.MemoryTypeChoice:
		return 0.6
	case models.MemoryTypeScene:
		return 0.5
	case models.MemoryTypeLocation:
		return 0.4
	default:
		return 0.5
	}
}

func tokenize(text string) map[string]bool {
	words := make(map[string]bool)
	for _, w := range strings.Fields(strings.ToLower(text)) {
		// Strip simple punctuation.
		w = strings.Trim(w, ".,!?;:\"'()-")
		if w != "" && !stopWords[w] && len(w) > 2 {
			words[w] = true
		}
	}
	return words
}

// cosineSimilarity computes the cosine similarity between two float32 vectors.
// Returns 0 if either vector is nil or zero-length.
func cosineSimilarity(a, b []float32) float32 {
	if len(a) == 0 || len(b) == 0 || len(a) != len(b) {
		return 0
	}

	var dot, normA, normB float64
	for i := range a {
		dot += float64(a[i]) * float64(b[i])
		normA += float64(a[i]) * float64(a[i])
		normB += float64(b[i]) * float64(b[i])
	}

	denom := math.Sqrt(normA) * math.Sqrt(normB)
	if denom == 0 {
		return 0
	}
	return float32(dot / denom)
}
