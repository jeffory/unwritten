package ai

import (
	"context"
	"fmt"
	"strings"

	"unwritten/internal/models"
)

type Message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type GenerateOptions struct {
	Temperature float64
	MaxTokens   int
}

type Provider interface {
	Generate(ctx context.Context, messages []Message, opts *GenerateOptions) (string, error)
	Name() string
}

type StoryGenerator struct {
	provider Provider
}

func NewStoryGenerator(provider Provider) *StoryGenerator {
	return &StoryGenerator{provider: provider}
}

func (sg *StoryGenerator) GenerateOpeningScene(ctx context.Context, theme, characterInfo string) (string, error) {
	systemPrompt := `You are a master storyteller for a D&D-style choose your own adventure game. 
Generate an engaging opening scene based on the provided theme.
The scene should:
- Establish the setting and atmosphere
- Introduce initial tension or conflict
- End with 2-4 clear choices for the player
- Be immersive and descriptive but concise

Format your response as:
[SCENE]
<your scene description here>

[LOCATION]
<current location name, 1–5 words>

[CHOICES]
1. <first choice>
2. <second choice>
...

Only append [ROLL] to choices where the outcome is genuinely uncertain: combat,
difficult skill checks, risky actions, contested social interactions.
Do NOT add [ROLL] to passive choices, observations, or sure-thing actions.
Example: "1. Attack the guard [ROLL]" vs "2. Walk down the corridor"
`

	userPrompt := `Theme: %s

Characters:
%s`

	messages := []Message{
		{Role: "system", Content: systemPrompt},
		{Role: "user", Content: fmt.Sprintf(userPrompt, theme, characterInfo)},
	}

	return sg.provider.Generate(ctx, messages, &GenerateOptions{
		Temperature: 0.8,
		MaxTokens:   1000,
	})
}

func (sg *StoryGenerator) GenerateSceneOutcome(ctx context.Context, scene, choice, rollResult, memories, charContext string) (string, error) {
	systemPrompt := `You are a master storyteller for a D&D-style choose your own adventure game.
Based on the current scene, the player's choice, and the dice roll result, generate the outcome.
The outcome should:
- Naturally follow from the choice and roll
- Be exciting and dramatic
- Consider any relevant memories from the story
- Lead to the next scene with new choices
- For critical failures (1), create dramatic complications
- For critical successes (20), create amazing moments

Format your response as:
[OUTCOME]
<the outcome description>

[LOCATION]
<current location name, 1–5 words>

[DAMAGE]
<integer 0-15: HP lost this scene. 0 for exploration/dialogue, 1-4 minor wounds, 5-9 serious, 10-15 near-fatal. Scale with dice roll: critical success (20) = 0, critical failure (1) = high damage. Only use in combat/dangerous situations.>

[HEAL]
<integer 0-10: HP recovered. Use for rest, potions, healing magic. Use 0 for all other scenes. Do not emit both DAMAGE and HEAL.>

[LOOT]
<single item name 1-5 words, or the word "none">

[CONSUMED]
<"yes" if the player's choice was to use a consumable item (potion, scroll, food, one-time object) and it is now expended; "no" if it is a reusable/permanent item or this is not an item-use choice. Only emit this tag when the player's choice begins with "Use ".>

[CHOICES]
1. <next choice>
2. <next choice>
...

Only append [ROLL] to choices where the outcome is genuinely uncertain: combat,
difficult skill checks, risky actions, contested social interactions.
Do NOT add [ROLL] to passive choices, observations, or sure-thing actions.
Example: "1. Attack the guard [ROLL]" vs "2. Look around the room"
`

	userPrompt := `Current Scene: %s

Player Choice: %s

Dice Roll: %s

Character: %s

Relevant Memories:
%s`

	messages := []Message{
		{Role: "system", Content: systemPrompt},
		{Role: "user", Content: fmt.Sprintf(userPrompt, scene, choice, rollResult, charContext, memories)},
	}

	return sg.provider.Generate(ctx, messages, &GenerateOptions{
		Temperature: 0.7,
		MaxTokens:   1000,
	})
}

func (sg *StoryGenerator) SummarizeMemories(ctx context.Context, memories []models.Memory) (string, error) {
	systemPrompt := `You are a story memory compressor. Given a list of story memories, compress them into at most 3 sentences that preserve the key NPCs, locations, and decisions made. Output only the summary inside a [SUMMARY] tag.

Format:
[SUMMARY]
<compressed summary here>`

	var parts []string
	for _, m := range memories {
		parts = append(parts, fmt.Sprintf("[%s] %s", m.Type, m.Content))
	}

	messages := []Message{
		{Role: "system", Content: systemPrompt},
		{Role: "user", Content: "Memories to compress:\n" + strings.Join(parts, "\n")},
	}

	response, err := sg.provider.Generate(ctx, messages, &GenerateOptions{
		Temperature: 0.5,
		MaxTokens:   300,
	})
	if err != nil {
		return "", fmt.Errorf("summarize failed: %w", err)
	}

	// Extract text between [SUMMARY] and end
	if idx := strings.Index(response, "[SUMMARY]"); idx >= 0 {
		summary := strings.TrimSpace(response[idx+len("[SUMMARY]"):])
		return summary, nil
	}
	return strings.TrimSpace(response), nil
}

func (sg *StoryGenerator) ExtractKeyEntities(ctx context.Context, content string) ([]string, error) {
	systemPrompt := `You are a keyword extractor for a story memory system. Extract up to 8 important tags from the given text. Tags should be character names, locations, objects, or key actions (1–3 words each). Return only a comma-separated list, no explanations.`

	messages := []Message{
		{Role: "system", Content: systemPrompt},
		{Role: "user", Content: content},
	}

	response, err := sg.provider.Generate(ctx, messages, &GenerateOptions{
		Temperature: 0.3,
		MaxTokens:   80,
	})
	if err != nil {
		return nil, fmt.Errorf("entity extraction failed: %w", err)
	}

	var tags []string
	for _, tag := range strings.Split(response, ",") {
		t := strings.TrimSpace(tag)
		if t != "" {
			tags = append(tags, t)
		}
	}
	return tags, nil
}

func (sg *StoryGenerator) ContinueStory(ctx context.Context, scene, memories string) (string, error) {
	systemPrompt := `You are a master storyteller for a D&D-style choose your own adventure game.
Continue the story from the current scene, considering the memories and context.
Generate the next portion of the story with new choices.

Format your response as:
[SCENE]
<continuation description>

[CHOICES]
1. <choice>
2. <choice>
...`

	userPrompt := `Current Scene: %s

Recent Memories:
%s`

	messages := []Message{
		{Role: "system", Content: systemPrompt},
		{Role: "user", Content: fmt.Sprintf(userPrompt, scene, memories)},
	}

	return sg.provider.Generate(ctx, messages, &GenerateOptions{
		Temperature: 0.7,
		MaxTokens:   800,
	})
}
