package tui

import (
	"context"
	"fmt"
	"math"
	"math/rand"
	"os"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"

	"unwritten/internal/ai"
	"unwritten/internal/config"
	"unwritten/internal/db/sqlite"
	"unwritten/internal/db/vector"
	"unwritten/internal/models"
	"unwritten/internal/story"

	tea "github.com/charmbracelet/bubbletea"
)

type tickMsg time.Time

type DiceRollMsg struct {
	value    int
	rollStr  string
	isCrit   bool
	isFumble bool
}

type AIResponseMsg struct {
	sessionID       string
	scene           string
	location        string
	choices         []string
	choicesNeedRoll []bool
	roll            string
	damage          int
	heal            int
	loot            string
	consumed        bool // item was expended
	fromItemUse     bool // response originated from generateUseItemCmd
	err             error
}

type HistoryEntry struct {
	scene  string
	choice string
	roll   string
}

type MemorySummarisedMsg struct {
	removedIDs []string
	summary    models.Memory
	err        error
}

type TagsExtractedMsg struct {
	memoryID  string
	sessionID string
	tags      []string
}

type EmbeddingComputedMsg struct {
	memoryID  string
	sessionID string
	embedding []float32
}

func tickCmd() tea.Cmd {
	return tea.Tick(80*time.Millisecond, func(t time.Time) tea.Msg {
		return tickMsg(t)
	})
}

func (m *Model) buildCharContext() string {
	if m.currentCharacter == nil {
		return "HP: unknown | Inventory: none"
	}
	inv := "none"
	if len(m.currentCharacter.Inventory) > 0 {
		names := make([]string, len(m.currentCharacter.Inventory))
		for i, item := range m.currentCharacter.Inventory {
			names[i] = item.Name
		}
		inv = strings.Join(names, ", ")
	}
	return fmt.Sprintf("HP: %d/%d | Inventory: %s",
		m.currentCharacter.Stats.HP, m.currentCharacter.Stats.MaxHP, inv)
}

func (m *Model) rollOnlyCmd() tea.Cmd {
	diceTypes := []story.DiceType{story.D20, story.D12, story.D10, story.D8, story.D6, story.D4}
	diceType := diceTypes[m.selectedDiceType]
	return func() tea.Msg {
		result, err := story.Roll(diceType, 0)
		if err != nil {
			return DiceRollMsg{}
		}
		return DiceRollMsg{
			value:    result.Total,
			rollStr:  result.String(),
			isCrit:   story.IsCriticalSuccess(result.Total),
			isFumble: story.IsCriticalFailure(result.Total),
		}
	}
}

func (m *Model) generateWithRollCmd() tea.Cmd {
	rollStr := m.pendingRollStr
	choice := m.choices[m.selectedChoice]
	scene := m.currentScene
	sessionID := m.currentSession.ID
	charContext := m.buildCharContext()
	return func() tea.Msg {
		memories, _ := m.memoryStore.BuildContext(context.Background(), sessionID, scene)
		response, err := m.generator.GenerateSceneOutcome(context.Background(), scene, choice, rollStr, memories, charContext)
		if err != nil {
			return AIResponseMsg{err: err}
		}
		parsed := ai.ParseSceneResponse(response)

		memory := &models.Memory{
			ID:        story.GenerateID(),
			Content:   fmt.Sprintf("Player chose: %s (rolled %s)", choice, rollStr),
			Type:      models.MemoryTypeChoice,
			SessionID: sessionID,
			Timestamp: time.Now(),
		}
		m.memoryStore.AddMemory(context.Background(), memory)

		return AIResponseMsg{
			sessionID:       sessionID,
			scene:           parsed.Scene,
			location:        parsed.Location,
			choices:         parsed.Choices,
			choicesNeedRoll: parsed.ChoicesNeedRoll,
			roll:            rollStr,
			damage:          parsed.Damage,
			heal:            parsed.Heal,
			loot:            parsed.Loot,
		}
	}
}

func (m *Model) generateNoRollCmd() tea.Cmd {
	choice := m.choices[m.selectedChoice]
	scene := m.currentScene
	sessionID := m.currentSession.ID
	charContext := m.buildCharContext()
	return func() tea.Msg {
		memories, _ := m.memoryStore.BuildContext(context.Background(), sessionID, scene)
		response, err := m.generator.GenerateSceneOutcome(context.Background(), scene, choice, "Auto-success", memories, charContext)
		if err != nil {
			return AIResponseMsg{err: err}
		}
		parsed := ai.ParseSceneResponse(response)

		memory := &models.Memory{
			ID:        story.GenerateID(),
			Content:   fmt.Sprintf("Player chose: %s (auto-success)", choice),
			Type:      models.MemoryTypeChoice,
			SessionID: sessionID,
			Timestamp: time.Now(),
		}
		m.memoryStore.AddMemory(context.Background(), memory)

		return AIResponseMsg{
			sessionID:       sessionID,
			scene:           parsed.Scene,
			location:        parsed.Location,
			choices:         parsed.Choices,
			choicesNeedRoll: parsed.ChoicesNeedRoll,
			roll:            "Auto-success",
			damage:          parsed.Damage,
			heal:            parsed.Heal,
			loot:            parsed.Loot,
		}
	}
}

func (m *Model) generateUseItemCmd(itemName string) tea.Cmd {
	scene := m.currentScene
	sessionID := m.currentSession.ID
	charContext := m.buildCharContext()
	return func() tea.Msg {
		memories, _ := m.memoryStore.BuildContext(context.Background(), sessionID, scene)
		response, err := m.generator.GenerateSceneOutcome(context.Background(), scene, "Use "+itemName, "Auto-success", memories, charContext)
		if err != nil {
			return AIResponseMsg{err: err}
		}
		parsed := ai.ParseSceneResponse(response)

		memory := &models.Memory{
			ID:        story.GenerateID(),
			Content:   fmt.Sprintf("Player used item: %s", itemName),
			Type:      models.MemoryTypeChoice,
			SessionID: sessionID,
			Timestamp: time.Now(),
		}
		m.memoryStore.AddMemory(context.Background(), memory)

		return AIResponseMsg{
			sessionID:       sessionID,
			scene:           parsed.Scene,
			location:        parsed.Location,
			choices:         parsed.Choices,
			choicesNeedRoll: parsed.ChoicesNeedRoll,
			roll:            "Auto-success",
			damage:          parsed.Damage,
			heal:            parsed.Heal,
			loot:            parsed.Loot,
			consumed:        parsed.Consumed,
			fromItemUse:     true,
		}
	}
}

func (m *Model) generateOpeningSceneCmd() tea.Cmd {
	return func() tea.Msg {
		charInfo := "A brave adventurer"
		if m.currentCharacter != nil {
			charInfo = fmt.Sprintf("%s the %s: STR %d, DEX %d, CON %d, INT %d, WIS %d, CHA %d",
				m.currentCharacter.Name,
				m.currentCharacter.Class,
				m.currentCharacter.Stats.STR,
				m.currentCharacter.Stats.DEX,
				m.currentCharacter.Stats.CON,
				m.currentCharacter.Stats.INT,
				m.currentCharacter.Stats.WIS,
				m.currentCharacter.Stats.CHA,
			)
		}
		response, err := m.generator.GenerateOpeningScene(context.Background(), m.currentStory.Theme, charInfo)
		if err != nil {
			scene := fmt.Sprintf("Your adventure begins: %s\n\nYou find yourself at the entrance of a mysterious place. The air is thick with anticipation. What will you do?", m.currentStory.Theme)
			choices := []string{
				"Step forward bravely",
				"Look for another way",
				"Call out to see if anyone is there",
				"Wait and observe",
			}
			return AIResponseMsg{sessionID: m.currentSession.ID, scene: scene, choices: choices}
		}

		parsed := ai.ParseSceneResponse(response)
		return AIResponseMsg{
			sessionID:       m.currentSession.ID,
			scene:           parsed.Scene,
			location:        parsed.Location,
			choices:         parsed.Choices,
			choicesNeedRoll: parsed.ChoicesNeedRoll,
		}
	}
}

func (m *Model) summariseMemoriesCmd() tea.Cmd {
	sessionID := m.currentSession.ID
	oldest := m.memoryStore.GetOldestMemories(sessionID, vector.SummaryBatchSize)
	return func() tea.Msg {
		if len(oldest) == 0 {
			return MemorySummarisedMsg{err: nil}
		}
		summaryText, err := m.generator.SummarizeMemories(context.Background(), oldest)
		if err != nil {
			return MemorySummarisedMsg{err: err}
		}
		removedIDs := make([]string, len(oldest))
		for i, mem := range oldest {
			removedIDs[i] = mem.ID
		}
		summary := models.Memory{
			ID:         story.GenerateID(),
			Content:    summaryText,
			Type:       models.MemoryTypeSummary,
			SessionID:  sessionID,
			Timestamp:  time.Now(),
			Importance: 1.0,
		}
		return MemorySummarisedMsg{removedIDs: removedIDs, summary: summary}
	}
}

func (m *Model) extractTagsCmd(memory models.Memory) tea.Cmd {
	return func() tea.Msg {
		tags, err := m.generator.ExtractKeyEntities(context.Background(), memory.Content)
		if err != nil {
			return TagsExtractedMsg{memoryID: memory.ID, sessionID: memory.SessionID}
		}
		return TagsExtractedMsg{memoryID: memory.ID, sessionID: memory.SessionID, tags: tags}
	}
}

func (m *Model) computeEmbeddingCmd(memory models.Memory, ep ai.EmbeddingProvider) tea.Cmd {
	return func() tea.Msg {
		embeddings, err := ep.Embed(context.Background(), []string{memory.Content}, "passage")
		if err != nil || len(embeddings) == 0 {
			return EmbeddingComputedMsg{memoryID: memory.ID, sessionID: memory.SessionID}
		}
		return EmbeddingComputedMsg{memoryID: memory.ID, sessionID: memory.SessionID, embedding: embeddings[0]}
	}
}

var titleArt = []string{
	` __   __  __    _  _     _  ______    ______    ___   _______  _______  __    _ `,
	`|  | |  ||  |  | || | _ | ||    _ |  |    _ |  |   | |       ||       ||  |  | |`,
	`|  | |  ||   |_| || || || ||   | ||  |   | ||  |   | |_     _||    ___||   |_| |`,
	`|  |_|  ||       ||       ||   |_||_ |   |_||_ |   |   |   |  |   |___ |       |`,
	`|       ||  _    ||       ||    __  ||    __  ||   |   |   |  |    ___||  _    |`,
	`|       || | |   ||   _   ||   |  | ||   |  | ||   |   |   |  |   |___ | | |   |`,
	`|_______||_|  |__||__| |__||___|  |_||___|  |_||___|   |___|  |_______||_|  |__|`,
}

var titleColors = []string{
	"#ff3366", "#ff6633", "#ff9900", "#ffcc00",
	"#99ff00", "#00ff66", "#00ffcc", "#00ccff",
	"#0066ff", "#6600ff", "#cc00ff", "#ff0099",
}

var (
	headerStyle = lipgloss.NewStyle().
			Bold(true)

	subtleStyle = lipgloss.NewStyle().
			Faint(true)

	choiceStyle = lipgloss.NewStyle()

	selectedChoiceStyle = lipgloss.NewStyle().
				Bold(true)

	errorStyle = lipgloss.NewStyle().
			Foreground(lipgloss.Color("red"))

	successStyle = lipgloss.NewStyle().
			Foreground(lipgloss.Color("green"))

	promptStyle = lipgloss.NewStyle().
			Bold(true)

	hpLossStyle = lipgloss.NewStyle().
			Bold(true).
			Foreground(lipgloss.Color("white")).
			Background(lipgloss.Color("red")).
			Padding(0, 1)

	hpGainStyle = lipgloss.NewStyle().
			Bold(true).
			Foreground(lipgloss.Color("white")).
			Background(lipgloss.Color("10")).
			Padding(0, 1)
)

type AppState int

const (
	StateMenu AppState = iota
	StateNewStory
	StateSelectCharacter
	StatePlaying
	StateRolling
	StateSettings
	StateLoading
	StateStoryList
	StateGenerating
	StateHistory
	StateMemoryDebug
	StateInventory
	StateUseItem
	StateDead
)

type Model struct {
	state AppState
	ready bool
	err   error

	db          *sqlite.DB
	engine      *story.Engine
	generator   *ai.StoryGenerator
	memoryStore *vector.MemoryStore

	stories          []models.Story
	currentStory     *models.Story
	currentSession   *models.Session
	currentScene     string
	choices          []string
	selectedChoice   int
	selectedDiceType int

	themeInput    string
	apiKeyInput   string
	providerIndex int
	storyTitle    string
	diceResult    string

	characters []models.Character

	currentCharacter *models.Character
	width            int
	height           int
	history          []HistoryEntry
	historyScroll    int
	viewportOffset   int

	sceneCount       int
	currentLocation  string
	animFrame        int
	pendingRollStr   string
	lastRollValue    int
	lastRollIsCrit   bool
	lastRollIsFumble bool

	choiceNeedsRoll   []bool // parallel to choices; true = dice check required
	rollReady         bool   // DiceRollMsg received, value available
	rollAnimCountdown int    // frames left in roll animation (15 → 0)

	summarising       bool
	memoryDebugScroll int
	embeddingProvider ai.EmbeddingProvider

	deathScene      string
	inventoryScroll int

	useItemScroll       int
	pendingUseItemIndex int // -1 = none pending

	deleteConfirmIdx int // index of story pending delete (-1 = none, 0 = first)

	lastDamage int
	lastHeal   int
}

func NewApp(ctx context.Context) (*Model, error) {
	cfg, err := config.Load()
	if err != nil {
		return nil, fmt.Errorf("failed to load config: %w", err)
	}

	db, err := sqlite.New(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to initialize database: %w", err)
	}

	engine := story.NewEngine(db)

	provider, err := ai.NewProvider(cfg.LLM.DefaultProvider)
	if err != nil {
		return nil, fmt.Errorf("failed to initialize AI provider: %w", err)
	}
	generator := ai.NewStoryGenerator(provider)

	memStore, err := vector.NewMemoryStore(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to initialize memory store: %w", err)
	}

	// Wire optional embedding provider.
	var embeddingProvider ai.EmbeddingProvider
	if ep, ok := ai.NewEmbeddingProvider(cfg.LLM.DefaultProvider); ok {
		embeddingProvider = ep
		memStore.SetEmbeddingProvider(ep)
	}

	// Set initial provider index
	providerIndex := 0
	providers := []string{"openai", "ollama", "nim"}
	for i, p := range providers {
		if p == cfg.LLM.DefaultProvider {
			providerIndex = i
			break
		}
	}

	return &Model{
		state:               StateMenu,
		db:                  db,
		engine:              engine,
		generator:           generator,
		memoryStore:         memStore,
		providerIndex:       providerIndex,
		embeddingProvider:   embeddingProvider,
		deleteConfirmIdx:    -1,
		pendingUseItemIndex: -1,
	}, nil
}

func (m *Model) Init() tea.Cmd {
	return tickCmd()
}

func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.ready = true
		m.width = msg.Width
		m.height = msg.Height
	case tea.KeyMsg:
		if m.err != nil {
			keyStr := msg.String()
			if keyStr == "escape" || keyStr == "esc" || keyStr == "ctrl+[" {
				m.err = nil
				m.state = StateMenu
			}
			return m, nil
		}
		return m.handleKey(msg)
	case tickMsg:
		m.animFrame++
		if m.state == StateRolling && m.rollAnimCountdown > 0 {
			m.rollAnimCountdown--
		}
		return m, tickCmd()

	case DiceRollMsg:
		m.pendingRollStr = msg.rollStr
		m.lastRollValue = msg.value
		m.lastRollIsCrit = msg.isCrit
		m.lastRollIsFumble = msg.isFumble
		m.rollReady = true
		m.rollAnimCountdown = 15 // ~1.2 s at 80 ms/tick
		// stay in StateRolling — renderRollingModal shows animation then result

	case AIResponseMsg:
		if msg.err != nil {
			m.err = msg.err
			m.state = StatePlaying
		} else {
			// Track history before updating state (opening scene has empty currentScene).
			// Skip item-use responses — they don't represent a numbered choice selection.
			if !msg.fromItemUse && m.currentScene != "" && m.selectedChoice >= 0 && m.selectedChoice < len(m.choices) {
				m.history = append(m.history, HistoryEntry{
					scene:  m.currentScene,
					choice: m.choices[m.selectedChoice],
					roll:   msg.roll,
				})
			}

			m.currentScene = msg.scene
			m.currentLocation = msg.location
			m.sceneCount++
			m.pendingRollStr = ""
			m.choices = msg.choices
			m.choiceNeedsRoll = msg.choicesNeedRoll
			m.rollReady = false
			m.rollAnimCountdown = 0
			m.selectedChoice = 0
			m.viewportOffset = 0
			m.state = StatePlaying

			m.lastDamage = msg.damage
			m.lastHeal = msg.heal

			// Apply damage, then healing.
			if msg.damage > 0 && m.currentCharacter != nil {
				m.currentCharacter.Stats.HP -= msg.damage
				if m.currentCharacter.Stats.HP < 0 {
					m.currentCharacter.Stats.HP = 0
				}
			}
			if msg.heal > 0 && m.currentCharacter != nil {
				m.currentCharacter.Stats.HP += msg.heal
				if m.currentCharacter.Stats.HP > m.currentCharacter.Stats.MaxHP {
					m.currentCharacter.Stats.HP = m.currentCharacter.Stats.MaxHP
				}
			}

			// Add loot to inventory.
			if msg.loot != "none" && msg.loot != "" && m.currentCharacter != nil {
				m.currentCharacter.Inventory = append(m.currentCharacter.Inventory,
					models.Item{Name: msg.loot})
			}

			// Remove consumed item from inventory.
			if msg.consumed && m.pendingUseItemIndex >= 0 && m.currentCharacter != nil {
				idx := m.pendingUseItemIndex
				inv := m.currentCharacter.Inventory
				if idx < len(inv) {
					m.currentCharacter.Inventory = append(inv[:idx], inv[idx+1:]...)
				}
			}
			m.pendingUseItemIndex = -1 // always reset

			// Persist HP + inventory.
			if m.currentCharacter != nil {
				_ = m.db.UpdateCharacter(context.Background(), m.currentCharacter)
			}

			// Death check — after persisting, before setting final state.
			if m.currentCharacter != nil && m.currentCharacter.Stats.HP <= 0 {
				m.deathScene = msg.scene
				m.state = StateDead
				if m.currentSession != nil {
					_ = m.engine.EndSession(context.Background(), m.currentSession.ID)
				}
				m.diceResult = ""
				return m, nil
			}

			// Persist game state so "Continue" can resume here.
			if m.currentSession != nil && m.currentCharacter != nil {
				gs := &models.GameState{
					SessionID:    m.currentSession.ID,
					CurrentScene: m.currentScene,
					Choices:      m.choices,
					Location:     m.currentLocation,
					CharacterIDs: []string{m.currentCharacter.ID},
				}
				_ = m.db.SaveGameState(context.Background(), gs)
			}

			var latestMemory *models.Memory
			if msg.sessionID != "" {
				mem := &models.Memory{
					ID:        story.GenerateID(),
					Content:   "Story began: " + m.currentStory.Theme,
					Type:      models.MemoryTypeScene,
					SessionID: msg.sessionID,
					Timestamp: time.Now(),
				}
				m.memoryStore.AddMemory(context.Background(), mem)
				latestMemory = mem
			}

			// Fire background enrichment and (if needed) summarisation.
			var bgCmds []tea.Cmd
			if latestMemory != nil {
				bgCmds = append(bgCmds, m.extractTagsCmd(*latestMemory))
				if m.embeddingProvider != nil {
					bgCmds = append(bgCmds, m.computeEmbeddingCmd(*latestMemory, m.embeddingProvider))
				}
			}
			if !m.summarising && m.memoryStore.ShouldSummarize(m.currentSession.ID) {
				m.summarising = true
				bgCmds = append(bgCmds, m.summariseMemoriesCmd())
			}
			if len(bgCmds) > 0 {
				m.diceResult = ""
				return m, tea.Batch(bgCmds...)
			}
		}
		m.diceResult = ""

	case MemorySummarisedMsg:
		m.summarising = false
		if msg.err == nil && len(msg.removedIDs) > 0 {
			m.memoryStore.ReplaceWithSummary(m.currentSession.ID, msg.removedIDs, msg.summary)
			ctx := context.Background()
			_ = m.db.SaveMemory(ctx, &msg.summary)
			_ = m.db.DeleteMemories(ctx, msg.removedIDs)
		}

	case TagsExtractedMsg:
		if len(msg.tags) > 0 {
			m.memoryStore.UpdateMemoryTags(msg.memoryID, msg.sessionID, msg.tags)
			// Persist updated tags.
			mems := m.memoryStore.GetAllMemories(msg.sessionID)
			for _, mem := range mems {
				if mem.ID == msg.memoryID {
					_ = m.db.SaveMemory(context.Background(), &mem)
					break
				}
			}
		}

	case EmbeddingComputedMsg:
		if len(msg.embedding) > 0 {
			m.memoryStore.UpdateMemoryEmbedding(msg.memoryID, msg.sessionID, msg.embedding)
			mems := m.memoryStore.GetAllMemories(msg.sessionID)
			for _, mem := range mems {
				if mem.ID == msg.memoryID {
					_ = m.db.SaveMemory(context.Background(), &mem)
					break
				}
			}
		}
	}
	return m, nil
}

func (m *Model) handleKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch m.state {
	case StateMenu:
		return m.handleMenuKey(msg)
	case StateNewStory:
		return m.handleNewStoryKey(msg)
	case StateStoryList:
		return m.handleStoryListKey(msg)
	case StatePlaying:
		return m.handlePlayingKey(msg)
	case StateRolling:
		return m.handleRollingKey(msg)
	case StateSettings:
		return m.handleSettingsKey(msg)
	case StateHistory:
		return m.handleHistoryKey(msg)
	case StateMemoryDebug:
		return m.handleMemoryDebugKey(msg)
	case StateInventory:
		return m.handleInventoryKey(msg)
	case StateUseItem:
		return m.handleUseItemKey(msg)
	case StateDead:
		return m.handleDeadKey(msg)
	case StateGenerating:
		// Ignore keys while generating
		return m, nil
	}
	return m, nil
}

func (m *Model) handleMenuKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "1":
		m.state = StateNewStory
	case "2":
		stories, _ := m.engine.ListStories(context.Background())
		m.stories = stories
		m.selectedChoice = 0
		m.state = StateStoryList
	case "3":
		m.state = StateSettings
	case "4", "q", "ctrl+c":
		return m, tea.Quit
	}
	return m, nil
}

func (m *Model) handleNewStoryKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	keyStr := msg.String()
	if keyStr == "escape" || keyStr == "esc" || keyStr == "ctrl+[" {
		m.state = StateMenu
		m.themeInput = ""
		m.storyTitle = ""
		return m, nil
	}

	if msg.String() == "enter" {
		if m.themeInput == "" {
			m.themeInput = "adventure"
		}
		ctx := context.Background()
		title := m.themeInput
		if len(title) > 30 {
			title = title[:30] + "..."
		}
		story, err := m.engine.CreateStory(ctx, title, m.themeInput)
		if err != nil {
			m.err = err
			return m, nil
		}
		m.currentStory = story
		m.themeInput = ""
		m.storyTitle = ""
		return m, m.startSession()
	}

	if msg.String() == "backspace" || msg.String() == "ctrl+h" {
		if len(m.themeInput) > 0 {
			m.themeInput = m.themeInput[:len(m.themeInput)-1]
		}
		return m, nil
	}

	// Handle printable characters
	r := []rune(msg.String())
	if len(r) == 1 && r[0] >= 32 && r[0] <= 126 {
		m.themeInput += msg.String()
	}

	return m, nil
}

func (m *Model) handleStoryListKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if m.deleteConfirmIdx >= 0 {
		return m.handleDeleteConfirmKey(msg)
	}

	keyStr := msg.String()
	if keyStr == "escape" || keyStr == "esc" || keyStr == "ctrl+[" {
		m.state = StateMenu
		m.selectedChoice = 0
		return m, nil
	}

	switch msg.String() {
	case "up", "k", "↑":
		if m.selectedChoice > 0 {
			m.selectedChoice--
		}
	case "down", "j", "↓":
		if m.selectedChoice < len(m.stories)-1 {
			m.selectedChoice++
		}
	case "d":
		if m.selectedChoice >= 0 && m.selectedChoice < len(m.stories) {
			m.deleteConfirmIdx = m.selectedChoice
		}
	case "enter":
		if m.selectedChoice >= 0 && m.selectedChoice < len(m.stories) {
			m.currentStory = &m.stories[m.selectedChoice]
			return m, m.startSession()
		}
	default:
		num := int(msg.String()[0] - '1')
		if num >= 0 && num < len(m.stories) {
			m.selectedChoice = num
			m.currentStory = &m.stories[num]
			return m, m.startSession()
		}
	}
	return m, nil
}

func (m *Model) handleDeleteConfirmKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "y", "Y":
		storyID := m.stories[m.deleteConfirmIdx].ID
		_ = m.engine.DeleteStory(context.Background(), storyID)
		stories, _ := m.engine.ListStories(context.Background())
		m.stories = stories
		m.selectedChoice = 0
		m.deleteConfirmIdx = -1
		if len(m.stories) == 0 {
			m.state = StateMenu
		}
	default:
		m.deleteConfirmIdx = -1
	}
	return m, nil
}

func (m *Model) handlePlayingKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	keyStr := msg.String()
	if keyStr == "escape" || keyStr == "esc" || keyStr == "ctrl+[" {
		m.state = StateMenu
		m.selectedChoice = 0
		return m, nil
	}

	if len(m.choices) == 0 {
		return m, nil
	}

	vpH := m.playingVPHeight()

	switch msg.String() {
	case "up", "k", "↑":
		if m.selectedChoice > 0 {
			m.selectedChoice--
		}
	case "down", "j", "↓":
		if m.selectedChoice < len(m.choices)-1 {
			m.selectedChoice++
		}
	case "1", "2", "3", "4", "5":
		idx := int(msg.String()[0] - '1')
		if idx >= 0 && idx < len(m.choices) {
			m.selectedChoice = idx
		}
	case "enter":
		if m.selectedChoice >= 0 && m.selectedChoice < len(m.choices) {
			needsRoll := m.selectedChoice < len(m.choiceNeedsRoll) &&
				m.choiceNeedsRoll[m.selectedChoice]
			if needsRoll {
				m.selectedDiceType = 0 // default d20
				m.pendingRollStr = ""
				m.rollReady = false
				m.rollAnimCountdown = 0
				m.state = StateRolling
			} else {
				m.state = StateGenerating
				return m, m.generateNoRollCmd()
			}
		}
	case "r":
		// Manual dice selection — only for choices that need a roll
		if m.selectedChoice >= 0 && m.selectedChoice < len(m.choices) {
			needsRoll := m.selectedChoice < len(m.choiceNeedsRoll) &&
				m.choiceNeedsRoll[m.selectedChoice]
			if needsRoll {
				m.selectedDiceType = 0
				m.pendingRollStr = ""
				m.rollReady = false
				m.rollAnimCountdown = 0
				m.state = StateRolling
			}
		}
	case "h":
		m.state = StateHistory
	case "m":
		m.state = StateMemoryDebug
		m.memoryDebugScroll = 0
	case "i":
		m.state = StateInventory
		m.inventoryScroll = 0
	case "u":
		if m.currentCharacter != nil && len(m.currentCharacter.Inventory) > 0 {
			m.state = StateUseItem
			m.useItemScroll = 0
		}
	case "pgup", "ctrl+b":
		m.viewportOffset -= vpH - 1
		if m.viewportOffset < 0 {
			m.viewportOffset = 0
		}
	case "pgdown", "ctrl+f", " ":
		m.viewportOffset += vpH - 1
		// upper clamp happens in renderPlaying
	}
	return m, nil
}

func (m *Model) handleRollingKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	keyStr := msg.String()
	if keyStr == "escape" || keyStr == "esc" || keyStr == "ctrl+[" {
		m.state = StatePlaying
		m.diceResult = ""
		m.selectedDiceType = 0
		m.pendingRollStr = ""
		m.rollReady = false
		m.rollAnimCountdown = 0
		return m, nil
	}

	switch msg.String() {
	case "1":
		if !m.rollReady {
			m.selectedDiceType = 0
		}
	case "2":
		if !m.rollReady {
			m.selectedDiceType = 1
		}
	case "3":
		if !m.rollReady {
			m.selectedDiceType = 2
		}
	case "4":
		if !m.rollReady {
			m.selectedDiceType = 3
		}
	case "5":
		if !m.rollReady {
			m.selectedDiceType = 4
		}
	case "6":
		if !m.rollReady {
			m.selectedDiceType = 5
		}
	case "r":
		// Change die type before rolling (only before roll is triggered)
		if !m.rollReady {
			m.selectedDiceType = (m.selectedDiceType + 1) % 6
		}
	case " ", "enter":
		if !m.rollReady {
			// Phase 1: trigger the roll
			return m, m.rollOnlyCmd()
		} else if m.rollAnimCountdown == 0 {
			// Phase 2: animation done — confirm and generate
			m.state = StateGenerating
			return m, m.generateWithRollCmd()
		}
		// Ignore keypress while animation is still running
	}
	return m, nil
}

func (m *Model) handleHistoryKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "escape", "esc", "ctrl+[", "h", "q":
		m.state = StatePlaying
	case "up", "k":
		if m.historyScroll > 0 {
			m.historyScroll--
		}
	case "down", "j":
		if m.historyScroll < len(m.history)-1 {
			m.historyScroll++
		}
	}
	return m, nil
}

func (m *Model) handleMemoryDebugKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "escape", "esc", "ctrl+[", "m", "q":
		m.state = StatePlaying
	case "up", "k":
		if m.memoryDebugScroll > 0 {
			m.memoryDebugScroll--
		}
	case "down", "j":
		m.memoryDebugScroll++
	}
	return m, nil
}

func (m *Model) handleInventoryKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "i", "escape", "esc", "ctrl+[", "q":
		m.state = StatePlaying
	case "up", "k":
		if m.inventoryScroll > 0 {
			m.inventoryScroll--
		}
	case "down", "j":
		if m.currentCharacter != nil {
			maxScroll := len(m.currentCharacter.Inventory) - 1
			if maxScroll < 0 {
				maxScroll = 0
			}
			if m.inventoryScroll < maxScroll {
				m.inventoryScroll++
			}
		}
	}
	return m, nil
}

func (m *Model) handleUseItemKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "up", "k":
		if m.useItemScroll > 0 {
			m.useItemScroll--
		}
	case "down", "j":
		if m.currentCharacter != nil {
			max := len(m.currentCharacter.Inventory) - 1
			if m.useItemScroll < max {
				m.useItemScroll++
			}
		}
	case "enter":
		if m.currentCharacter != nil && m.useItemScroll < len(m.currentCharacter.Inventory) {
			itemName := m.currentCharacter.Inventory[m.useItemScroll].Name
			m.pendingUseItemIndex = m.useItemScroll
			m.useItemScroll = 0
			m.state = StateGenerating
			return m, m.generateUseItemCmd(itemName)
		}
	case "u", "q", "escape", "esc":
		m.state = StatePlaying
		m.useItemScroll = 0
	}
	return m, nil
}

func (m *Model) handleDeadKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	_ = msg
	m.state = StateMenu
	m.currentSession = nil
	m.currentCharacter = nil
	m.currentScene = ""
	m.choices = nil
	m.deathScene = ""
	return m, nil
}

func (m *Model) handleSettingsKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	providers := []string{"openai", "ollama", "nim"}

	keyStr := msg.String()
	switch keyStr {
	case "escape", "esc", "ctrl+[":
		m.state = StateMenu
	case "up", "k", "↑":
		if m.providerIndex > 0 {
			m.providerIndex--
		}
	case "down", "j", "↓":
		if m.providerIndex < len(providers)-1 {
			m.providerIndex++
		}
	case "enter":
		cfg := config.Get()
		cfg.LLM.DefaultProvider = providers[m.providerIndex]
		m.state = StateMenu
	default:
		num := int(keyStr[0] - '1')
		if num >= 0 && num < len(providers) {
			m.providerIndex = num
			cfg := config.Get()
			cfg.LLM.DefaultProvider = providers[m.providerIndex]
			m.state = StateMenu
		}
	}
	return m, nil
}

var (
	characterNames   = []string{"Kael", "Lyra", "Brom", "Sera", "Thane", "Mira", "Dax", "Rin"}
	characterClasses = []string{"Warrior", "Mage", "Rogue", "Ranger", "Cleric"}
)

func generateCharacter() *models.Character {
	name := characterNames[rand.Intn(len(characterNames))]
	class := characterClasses[rand.Intn(len(characterClasses))]

	stats := models.CharacterStats{
		STR: 8 + rand.Intn(10),
		DEX: 8 + rand.Intn(10),
		CON: 8 + rand.Intn(10),
		INT: 8 + rand.Intn(10),
		WIS: 8 + rand.Intn(10),
		CHA: 8 + rand.Intn(10),
	}
	conMod := (stats.CON - 10) / 2
	hp := 20 + conMod
	if hp < 1 {
		hp = 1
	}
	stats.HP = hp
	stats.MaxHP = hp

	return &models.Character{
		ID:    story.GenerateID(),
		Name:  name,
		Class: class,
		Stats: stats,
	}
}

func (m *Model) startSession() tea.Cmd {
	ctx := context.Background()
	session, err := m.engine.StartSession(ctx, m.currentStory.ID)
	if err != nil {
		m.err = fmt.Errorf("failed to start session: %w", err)
		return nil
	}
	m.currentSession = session

	// Reset session state
	m.currentScene = ""
	m.history = nil
	m.historyScroll = 0
	m.memoryDebugScroll = 0
	m.summarising = false

	// Load persisted memories for this session (best-effort).
	if memories, err := m.db.LoadMemories(ctx, session.ID); err == nil {
		for i := range memories {
			_ = m.memoryStore.AddMemory(ctx, &memories[i])
		}
	}

	// Try to restore saved game state.
	if savedState, err := m.db.GetGameState(ctx, session.ID); err == nil && savedState.CurrentScene != "" {
		m.currentScene = savedState.CurrentScene
		m.choices = savedState.Choices
		m.currentLocation = savedState.Location
		m.selectedChoice = 0
		m.sceneCount = 1

		// Restore character from saved ID.
		if len(savedState.CharacterIDs) > 0 {
			if char, err := m.db.GetCharacter(ctx, savedState.CharacterIDs[0]); err == nil {
				m.currentCharacter = char
			}
		}
		// Fall back to a fresh character if restore failed.
		if m.currentCharacter == nil {
			char := generateCharacter()
			m.currentCharacter = char
			_ = m.db.CreateCharacter(ctx, char)
		}

		m.state = StatePlaying
		return nil
	}

	// No saved state — fresh start.
	char := generateCharacter()
	m.currentCharacter = char
	_ = m.db.CreateCharacter(ctx, char)

	m.state = StateGenerating
	return m.generateOpeningSceneCmd()
}

func (m *Model) View() string {
	return m.renderView()
}

func (m *Model) GetState() int {
	return int(m.state)
}

func (m *Model) renderView() string {
	if !m.ready {
		return "Loading..."
	}

	if m.err != nil {
		return errorStyle.Render(fmt.Sprintf("Error: %v\n\nPress Escape to return", m.err))
	}

	switch m.state {
	case StateMenu:
		return m.renderMenu()
	case StateNewStory:
		return m.renderNewStory()
	case StateStoryList:
		return m.renderStoryList()
	case StatePlaying:
		return m.renderPlaying()
	case StateRolling:
		return m.renderRollingModal()
	case StateSettings:
		return m.renderSettings()
	case StateGenerating:
		return m.renderGenerating()
	case StateHistory:
		return m.renderHistory()
	case StateMemoryDebug:
		return m.renderMemoryDebug()
	case StateInventory:
		return m.renderInventory()
	case StateUseItem:
		return m.renderUseItem()
	case StateDead:
		return m.renderDead()
	default:
		return "Unknown state"
	}
}

func (m *Model) renderMenu() string {
	n := len(titleColors)

	// Center the art block if the terminal is wide enough.
	artWidth := 0
	for _, line := range titleArt {
		if len(line) > artWidth {
			artWidth = len(line)
		}
	}
	w := m.width
	if w <= 0 {
		w = 80
	}
	pad := (w - artWidth) / 2
	if pad < 0 {
		pad = 0
	}
	prefix := strings.Repeat(" ", pad)

	var sb strings.Builder
	for i, line := range titleArt {
		colorIdx := (m.animFrame/4 + i) % n
		style := lipgloss.NewStyle().Foreground(lipgloss.Color(titleColors[colorIdx]))
		sb.WriteString(prefix)
		sb.WriteString(style.Render(line))
		sb.WriteString("\n")
	}
	sb.WriteString("\n")
	sb.WriteString(choiceStyle.Render("  1. New Story") + "\n")
	sb.WriteString(choiceStyle.Render("  2. Load Story") + "\n")
	sb.WriteString(choiceStyle.Render("  3. Settings") + "\n")
	sb.WriteString(choiceStyle.Render("  4. Quit") + "\n\n")
	sb.WriteString(subtleStyle.Render("  Press number to select"))
	return sb.String()
}

func (m *Model) renderNewStory() string {
	s := headerStyle.Render("New Story") + "\n\n"
	s += "Enter a theme for your adventure:\n"
	s += "(e.g., 'dragon heist', 'haunted mansion', 'space exploration')\n\n"
	s += promptStyle.Render("> ") + m.themeInput + "_\n\n"
	s += subtleStyle.Render("Press Enter to start, Escape to cancel")
	return s
}

func (m *Model) renderStoryList() string {
	s := headerStyle.Render("Your Stories") + "\n\n"

	if len(m.stories) == 0 {
		s += "No stories yet. Start a new adventure!\n\n"
	} else {
		for i, story := range m.stories {
			status := string(story.Status)
			if i == m.selectedChoice {
				s += selectedChoiceStyle.Render(fmt.Sprintf("%d. %s [%s]", i+1, story.Title, status)) + "\n"
			} else {
				s += choiceStyle.Render(fmt.Sprintf("%d. %s [%s]", i+1, story.Title, status)) + "\n"
			}
		}
	}

	s += "\n"
	if m.deleteConfirmIdx >= 0 {
		title := m.stories[m.deleteConfirmIdx].Title
		s += errorStyle.Render(fmt.Sprintf("Delete \"%s\" and all its data? [y/N]", title))
	} else {
		s += subtleStyle.Render("Enter: load  │  d: delete  │  j/k: navigate  │  Esc: back")
	}
	return s
}

// playingSceneWidth returns the usable column width for scene/choice text.
func (m *Model) playingSceneWidth() int {
	const charPanelWidth = 24
	w := m.width
	if w <= 0 {
		w = 80
	}
	if w >= 64 && m.currentCharacter != nil {
		w = w - charPanelWidth - 1
	}
	if w < 20 {
		w = 20
	}
	return w
}

// playingVPHeight returns the number of content lines that fit on screen.
func (m *Model) playingVPHeight() int {
	h := m.height
	if h <= 0 {
		h = 24
	}
	const headerLines = 3 // "Adventure: Title" + blank line
	footerLines := 3      // hint + status bar + gap
	if m.state == StateRolling {
		footerLines += 4 // dice panel: border-top + 2 content lines + border-bottom
	}
	vp := h - headerLines - footerLines
	if vp < 5 {
		vp = 5
	}
	return vp
}

// buildPlayingContent returns the fully word-wrapped content string
// (scene + choices) for the current state. All lines are pre-wrapped to
// playingSceneWidth so the viewport can do pure vertical slicing.
func (m *Model) buildPlayingContent() string {
	w := m.playingSceneWidth()
	style := lipgloss.NewStyle().Width(w)

	var b strings.Builder
	b.WriteString(style.Render(m.currentScene))
	b.WriteString("\n\n")

	// Health change banner
	if m.lastDamage > 0 {
		banner := hpLossStyle.Render(fmt.Sprintf("▼  -%d HP", m.lastDamage))
		b.WriteString(banner + "\n\n")
	} else if m.lastHeal > 0 {
		banner := hpGainStyle.Render(fmt.Sprintf("▲  +%d HP", m.lastHeal))
		b.WriteString(banner + "\n\n")
	}

	if len(m.choices) > 0 {
		b.WriteString("What do you do?\n\n")
		for i, choice := range m.choices {
			choiceText := fmt.Sprintf("%d. %s", i+1, choice)
			if i == m.selectedChoice {
				b.WriteString(selectedChoiceStyle.Width(w).Render(choiceText))
			} else {
				b.WriteString(choiceStyle.Width(w).Render(choiceText))
			}
			b.WriteString("\n")
		}
	} else {
		b.WriteString(successStyle.Render("The End"))
		b.WriteString("\n")
	}

	return b.String()
}

func (m *Model) renderPlaying() string {
	const charPanelWidth = 24
	showPanel := m.width >= 64 && m.currentCharacter != nil

	// Build the full word-wrapped content and slice to viewport height.
	content := m.buildPlayingContent()
	allLines := strings.Split(content, "\n")

	vpH := m.playingVPHeight()
	maxOffset := len(allLines) - vpH
	if maxOffset < 0 {
		maxOffset = 0
	}
	offset := m.viewportOffset
	if offset > maxOffset {
		offset = maxOffset
	}
	if offset < 0 {
		offset = 0
	}

	end := offset + vpH
	if end > len(allLines) {
		end = len(allLines)
	}
	visible := allLines[offset:end]
	// Pad so the left column is always exactly vpH lines tall (keeps the
	// character panel aligned when content is shorter than the viewport).
	for len(visible) < vpH {
		visible = append(visible, "")
	}

	header := headerStyle.Render("Adventure: " + m.currentStory.Title)

	// Scroll indicator shown only when content overflows.
	hint := "Enter: confirm | r: roll die | h: history | m: memory | i: inventory | u: use item | PgUp/PgDn: scroll | Esc: menu"
	if maxOffset > 0 {
		pct := 0
		if maxOffset > 0 {
			pct = offset * 100 / maxOffset
		}
		hint += fmt.Sprintf(" [%d%%]", pct)
	}

	left := header + "\n\n" + strings.Join(visible, "\n") + "\n" +
		subtleStyle.Render(hint) + "\n" + m.renderStatusBar()

	if !showPanel {
		return left
	}

	right := m.renderCharacterPanel(charPanelWidth)
	return lipgloss.JoinHorizontal(lipgloss.Top, left, " ", right)
}

func (m *Model) renderCharacterPanel(width int) string {
	c := m.currentCharacter
	contentWidth := width - 4 // border (2) + padding (2)
	if contentWidth < 8 {
		contentWidth = 8
	}

	pad := func(s string) string {
		if len(s) > contentWidth {
			return s[:contentWidth]
		}
		return s + strings.Repeat(" ", contentWidth-len(s))
	}

	lines := []string{
		pad(c.Name),
		pad(c.Class),
		pad(fmt.Sprintf("HP: %d/%d", c.Stats.HP, c.Stats.MaxHP)),
		pad(fmt.Sprintf("Items %2d", len(c.Inventory))),
		pad(""),
		pad(fmt.Sprintf("STR  %2d", c.Stats.STR)),
		pad(fmt.Sprintf("DEX  %2d", c.Stats.DEX)),
		pad(fmt.Sprintf("CON  %2d", c.Stats.CON)),
		pad(fmt.Sprintf("INT  %2d", c.Stats.INT)),
		pad(fmt.Sprintf("WIS  %2d", c.Stats.WIS)),
		pad(fmt.Sprintf("CHA  %2d", c.Stats.CHA)),
	}

	panelStyle := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		Padding(0, 1).
		BorderForeground(lipgloss.Color("240"))

	return panelStyle.Render(strings.Join(lines, "\n"))
}

func dieGlyph(value int) rune {
	switch {
	case value == 1:
		return '⚀'
	case value <= 3:
		return '⚁'
	case value <= 7:
		return '⚂'
	case value <= 12:
		return '⚃'
	case value <= 17:
		return '⚄'
	default:
		return '⚅'
	}
}

func rollCategory(value int) string {
	switch {
	case value == 1:
		return "Critical fumble!"
	case value <= 5:
		return "Poor result"
	case value <= 10:
		return "Mixed outcome"
	case value <= 15:
		return "Good result"
	case value <= 19:
		return "Great success!"
	default:
		return "Critical success!"
	}
}

func (m *Model) renderStatusBar() string {
	if m.currentCharacter == nil {
		return ""
	}

	c := m.currentCharacter
	filled := 0
	if c.Stats.MaxHP > 0 {
		filled = c.Stats.HP * 10 / c.Stats.MaxHP
	}
	bar := "[" + strings.Repeat("█", filled) + strings.Repeat("░", 10-filled) + "]"
	hp := fmt.Sprintf("♥ %s %d/%d", bar, c.Stats.HP, c.Stats.MaxHP)

	sceneStr := fmt.Sprintf("Scene %d", m.sceneCount)
	loc := m.currentLocation
	title := ""
	if m.currentStory != nil {
		title = m.currentStory.Title
	}

	parts := []string{hp, sceneStr}
	if loc != "" {
		parts = append(parts, loc)
	}
	if title != "" {
		parts = append(parts, title)
	}
	if m.summarising {
		parts = append(parts, "⟳ mem")
	}

	content := strings.Join(parts, "  │  ")

	return lipgloss.NewStyle().
		Background(lipgloss.Color("235")).
		Foreground(lipgloss.Color("252")).
		Width(m.width).
		Render(" " + content)
}

func (m *Model) renderRollingModal() string {
	diceNames := []string{"D20", "D12", "D10", "D8", "D6", "D4"}
	dieName := diceNames[m.selectedDiceType]

	// Determine the displayed die value.
	diceMaxVals := []int{20, 12, 10, 8, 6, 4}
	maxVal := diceMaxVals[m.selectedDiceType]

	// Choice text (truncated if needed)
	choiceText := ""
	if m.selectedChoice >= 0 && m.selectedChoice < len(m.choices) {
		choiceText = m.choices[m.selectedChoice]
		if len(choiceText) > 44 {
			choiceText = choiceText[:41] + "..."
		}
	}

	var valueLine, hintLine string

	switch {
	case !m.rollReady:
		// Phase 0: waiting for player to press Space/Enter
		valueLine = fmt.Sprintf("   🎲  %s   ", dieName)
		hintLine = "[r / 1-6] change die   SPACE / ENTER to roll"

	case m.rollAnimCountdown > 0:
		// Phase 1: animating — cycle through random-looking values
		animVal := (m.animFrame%maxVal + 1)
		glyph := dieGlyph(animVal)
		valueLine = fmt.Sprintf("   🎲  %s  →  %c %2d   ", dieName, glyph, animVal)
		hintLine = "Rolling..."

	default:
		// Phase 2: animation done, show result
		glyph := dieGlyph(m.lastRollValue)
		cat := rollCategory(m.lastRollValue)
		if m.lastRollIsCrit {
			valueLine = successStyle.Render(fmt.Sprintf("   🎲  %s  →  %c %2d  —  %s   ", dieName, glyph, m.lastRollValue, cat))
		} else if m.lastRollIsFumble {
			valueLine = errorStyle.Render(fmt.Sprintf("   🎲  %s  →  %c %2d  —  %s   ", dieName, glyph, m.lastRollValue, cat))
		} else {
			valueLine = fmt.Sprintf("   🎲  %s  →  %c %2d  —  %s   ", dieName, glyph, m.lastRollValue, cat)
		}
		hintLine = "ENTER to continue"
	}

	modalW := 50
	if m.width > 0 && m.width-4 < modalW {
		modalW = m.width - 4
	}

	boxContent := "SKILL CHECK\n\n" +
		fmt.Sprintf("%q\n\n", choiceText) +
		valueLine + "\n\n" +
		subtleStyle.Render(hintLine)

	boxStyle := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		Padding(1, 2).
		Width(modalW).
		Align(lipgloss.Center)

	box := boxStyle.Render(boxContent)
	return lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center, box)
}

func (m *Model) renderSettings() string {
	providers := []string{"OpenAI", "Ollama", "NIM"}

	s := headerStyle.Render("Settings") + "\n\n"
	s += "Select LLM Provider:\n\n"

	for i, provider := range providers {
		current := ""
		if config.Get().LLM.DefaultProvider == strings.ToLower(provider) {
			current = " (current)"
		}
		if i == m.providerIndex {
			s += selectedChoiceStyle.Render(fmt.Sprintf("%d. %s%s", i+1, provider, current)) + "\n"
		} else {
			s += choiceStyle.Render(fmt.Sprintf("%d. %s%s", i+1, provider, current)) + "\n"
		}
	}

	s += "\n" + subtleStyle.Render("Press number/Enter to select, j/k or arrows to navigate, Escape to cancel")
	return s
}

const brailleWave = "⠿⠾⠼⠸⠰⠠ ⠤⠦⠧⠇⠏⠟⠻⠹⠸⠼⠿"

func (m *Model) renderGenerating() string {
	w := m.width
	if w <= 0 {
		w = 80
	}

	msg := "  Crafting your story...  "
	msgLen := len([]rune(msg))
	side := (w - msgLen) / 2
	if side < 0 {
		side = 0
	}

	runes := []rune(brailleWave)
	n := len(runes)
	waveLine := func(offset int) string {
		var b strings.Builder
		for i := 0; i < side; i++ {
			b.WriteRune(runes[(i+offset)%n])
		}
		b.WriteString(msg)
		remaining := w - side - msgLen
		for i := 0; i < remaining; i++ {
			b.WriteRune(runes[(side+msgLen+i+offset)%n])
		}
		return b.String()
	}

	darkBar := strings.Repeat("▓", w)

	bannerStyle := lipgloss.NewStyle().
		Background(lipgloss.Color("237")).
		Foreground(lipgloss.Color("250")).
		Bold(true)

	topBar := lipgloss.NewStyle().Faint(true).Render(darkBar)
	midLine := bannerStyle.Render(waveLine(m.animFrame))
	bottomBar := lipgloss.NewStyle().Faint(true).Render(darkBar)

	vpad := (m.height - 3) / 2
	if vpad < 0 {
		vpad = 0
	}
	pad := strings.Repeat("\n", vpad)

	return pad + topBar + "\n" + midLine + "\n" + bottomBar
}

func (m *Model) renderHistory() string {
	s := headerStyle.Render("Story History") + "\n\n"
	if len(m.history) == 0 {
		s += "No history yet.\n"
	} else {
		for i, entry := range m.history {
			s += fmt.Sprintf("Scene %d:\n", i+1)
			preview := entry.scene
			if len(preview) > 80 {
				preview = preview[:80] + "..."
			}
			s += subtleStyle.Render(preview) + "\n"
			s += selectedChoiceStyle.Render("→ " + entry.choice)
			if entry.roll != "" {
				s += subtleStyle.Render(" (" + entry.roll + ")")
			}
			s += "\n\n"
		}
	}
	s += subtleStyle.Render("h/q/Esc: back | j/k: scroll")
	return s
}

func memoryTypeIcon(t models.MemoryType) string {
	switch t {
	case models.MemoryTypeSummary:
		return "★"
	case models.MemoryTypeChoice:
		return "🎯"
	case models.MemoryTypeScene:
		return "📍"
	case models.MemoryTypeNPC:
		return "🧙"
	case models.MemoryTypeLocation:
		return "🏠"
	case models.MemoryTypeEvent:
		return "⚡"
	default:
		return "·"
	}
}

func (m *Model) renderMemoryDebug() string {
	w := m.width
	if w <= 0 {
		w = 80
	}

	var sessionID string
	if m.currentSession != nil {
		sessionID = m.currentSession.ID
	}

	all := m.memoryStore.GetAllMemories(sessionID)

	// Count non-summary memories.
	nonSummary := 0
	for _, mem := range all {
		if mem.Type != models.MemoryTypeSummary {
			nonSummary++
		}
	}

	epStatus := "✗ disabled"
	if m.embeddingProvider != nil {
		epStatus = "✓ enabled"
	}

	// Header row
	headerInfo := fmt.Sprintf("Total: %d  │  Non-summary: %d  │  Threshold: %d  │  Embeddings: %s",
		len(all), nonSummary, vector.SummaryBatchSize+4 /* summaryThreshold is private */, epStatus)

	// Build rows per memory
	innerW := w - 4 // border+padding
	if innerW < 20 {
		innerW = 20
	}

	var rows []string
	for _, mem := range all {
		icon := memoryTypeIcon(mem.Type)
		age := formatMemoryAge(mem.Timestamp)
		// Truncate content to fit width
		content := mem.Content
		maxContentW := innerW - 20
		if maxContentW < 20 {
			maxContentW = 20
		}
		if len(content) > maxContentW {
			content = content[:maxContentW] + "…"
		}

		line1 := fmt.Sprintf("%s [%s]  %s  %q", icon, mem.Type, age, content)
		rows = append(rows, line1)

		tagStr := strings.Join(mem.Tags, ", ")
		if tagStr == "" {
			tagStr = "(no tags)"
		}
		line2 := fmt.Sprintf("              tags: %s", tagStr)
		rows = append(rows, line2)

		if len(mem.Embedding) == 0 {
			rows = append(rows, "              embed: ✗")
		} else {
			var norm float64
			for _, v := range mem.Embedding {
				norm += float64(v) * float64(v)
			}
			norm = math.Sqrt(norm)
			n := 5
			if len(mem.Embedding) < n {
				n = len(mem.Embedding)
			}
			var vals []string
			for _, v := range mem.Embedding[:n] {
				vals = append(vals, fmt.Sprintf("%.4f", v))
			}
			rows = append(rows, fmt.Sprintf("              embed: ✓  dim=%-5d  ‖v‖=%.4f  [%s …]",
				len(mem.Embedding), norm, strings.Join(vals, "  ")))
		}
		rows = append(rows, "")
	}

	// Apply scroll
	totalRows := len(rows)
	vpH := m.height - 8
	if vpH < 3 {
		vpH = 3
	}
	maxScroll := totalRows - vpH
	if maxScroll < 0 {
		maxScroll = 0
	}
	scroll := m.memoryDebugScroll
	if scroll > maxScroll {
		scroll = maxScroll
	}
	if scroll < 0 {
		scroll = 0
	}
	end := scroll + vpH
	if end > len(rows) {
		end = len(rows)
	}
	visible := rows[scroll:end]

	panelStyle := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		Padding(0, 1).
		Width(w - 2)

	footer := "m/q/Esc: back  │  ↑/↓ or j/k: scroll"
	if m.summarising {
		footer += "  │  ⟳ summarising..."
	}

	content := fmt.Sprintf("Session │ %s\n%s\n%s\n%s",
		headerInfo,
		strings.Repeat("─", innerW),
		strings.Join(visible, "\n"),
		strings.Repeat("─", innerW),
	)

	return panelStyle.Render(content) + "\n" + subtleStyle.Render(footer)
}

func (m *Model) renderInventory() string {
	header := headerStyle.Render("Inventory")
	if m.currentCharacter == nil {
		return header + "\n\nNo character loaded."
	}
	var sb strings.Builder
	sb.WriteString(header + "\n")
	sb.WriteString(subtleStyle.Render(m.currentCharacter.Name+" the "+m.currentCharacter.Class) + "\n\n")
	if len(m.currentCharacter.Inventory) == 0 {
		sb.WriteString("  (empty)\n")
	} else {
		for i, item := range m.currentCharacter.Inventory {
			if i == m.inventoryScroll {
				sb.WriteString(selectedChoiceStyle.Render("▶ "+item.Name) + "\n")
			} else {
				sb.WriteString("  " + item.Name + "\n")
			}
		}
	}
	sb.WriteString("\n" + subtleStyle.Render("i/q/Esc: close  │  j/k: scroll"))
	return sb.String()
}

func (m *Model) renderUseItem() string {
	header := headerStyle.Render("Use Which Item?")
	if m.currentCharacter == nil {
		return header + "\n\nNo character loaded."
	}
	var sb strings.Builder
	sb.WriteString(header + "\n")
	sb.WriteString(subtleStyle.Render(m.currentCharacter.Name+" the "+m.currentCharacter.Class) + "\n\n")
	if len(m.currentCharacter.Inventory) == 0 {
		sb.WriteString("  (empty)\n")
	} else {
		for i, item := range m.currentCharacter.Inventory {
			if i == m.useItemScroll {
				sb.WriteString(selectedChoiceStyle.Render("▶ "+item.Name) + "\n")
			} else {
				sb.WriteString("  " + item.Name + "\n")
			}
		}
	}
	sb.WriteString("\n" + subtleStyle.Render("Enter: use  │  j/k: scroll  │  u/q/Esc: cancel"))
	return sb.String()
}

func (m *Model) renderDead() string {
	var sb strings.Builder
	sb.WriteString(errorStyle.Render("YOU HAVE DIED") + "\n\n")
	if m.deathScene != "" {
		w := m.width
		if w <= 0 {
			w = 80
		}
		sb.WriteString(lipgloss.NewStyle().Width(w).Render(m.deathScene))
		sb.WriteString("\n\n")
	}
	sb.WriteString(subtleStyle.Render("Press any key to return to the menu."))
	return sb.String()
}

func formatMemoryAge(ts time.Time) string {
	ago := time.Since(ts)
	switch {
	case ago < time.Minute:
		return "just now"
	case ago < time.Hour:
		return fmt.Sprintf("%dm ago", int(ago.Minutes()))
	case ago < 24*time.Hour:
		return fmt.Sprintf("%dh ago", int(ago.Hours()))
	default:
		return fmt.Sprintf("%dd ago", int(ago.Hours()/24))
	}
}

func (m *Model) Close() {
	if m.db != nil {
		m.db.Close()
	}
	if m.memoryStore != nil {
		m.memoryStore.Close()
	}
}

func Run() {
	ctx := context.Background()

	app, err := NewApp(ctx)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Failed to initialize app: %v\n", err)
		os.Exit(1)
	}

	cfg := config.Get()
	fmt.Printf("Using LLM provider: %s\n", cfg.LLM.DefaultProvider)

	p := tea.NewProgram(app, tea.WithAltScreen())
	if _, err := p.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "Error running app: %v\n", err)
		os.Exit(1)
	}

	app.Close()
}

func NewAppForTest(width, height int) (*Model, error) {
	ctx := context.Background()

	cfg, err := config.Load()
	if err != nil {
		return nil, fmt.Errorf("failed to load config: %w", err)
	}

	db, err := sqlite.New(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to initialize database: %w", err)
	}

	engine := story.NewEngine(db)

	// Use mock provider for testing
	provider := ai.NewMockProvider()
	generator := ai.NewStoryGenerator(provider)

	memStore, err := vector.NewMemoryStore(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to initialize memory store: %w", err)
	}

	providerIndex := 0
	providers := []string{"openai", "ollama", "nim"}
	for i, p := range providers {
		if p == cfg.LLM.DefaultProvider {
			providerIndex = i
			break
		}
	}

	m := &Model{
		state:               StateMenu,
		db:                  db,
		engine:              engine,
		generator:           generator,
		memoryStore:         memStore,
		providerIndex:       providerIndex,
		ready:               true,
		width:               width,
		height:              height,
		deleteConfirmIdx:    -1,
		pendingUseItemIndex: -1,
	}

	return m, nil
}
