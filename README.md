# Unwritten

An AI-powered, D&D-style choose-your-own-adventure game that runs in your terminal. You set the theme, pick a character, and the LLM narrates an evolving story — complete with dice rolls, inventory, and a memory system that keeps the world coherent across scenes.

## Requirements

- Go 1.25+
- One of the supported LLM backends (see [Providers](#providers))

## Installation

```bash
git clone <repo>
cd unwritten
go build -o unwritten ./cmd/unwritten
```

Or run directly without building:

```bash
go run ./cmd/unwritten
```

## Setup

### 1. Create a config file

Copy the example config to `~/.unwritten/config.yaml` (or place `config.yaml` in the directory you run the binary from):

```yaml
app:
  data_dir: "~/.unwritten"

llm:
  default_provider: "openai"   # openai | ollama | nim
  providers:
    openai:
      api_key: "{env:OPENAI_API_KEY}"
      model: "gpt-4o"
      base_url: "https://api.openai.com/v1"
      embedding_model: "text-embedding-3-small"   # optional
    ollama:
      base_url: "http://localhost:11434"
      model: "llama3"
      embedding_model: "nomic-embed-text"          # optional
    nim:
      api_key: "{env:NVIDIA_API_KEY}"
      base_url: "https://integrate.api.nvidia.com/v1"
      model: "meta/llama-3.1-70b-instruct"

story:
  max_context_tokens: 4000
  dice_advantage_threshold: 15
```

### 2. Set your API key

API keys can be provided via environment variables using the `{env:VAR_NAME}` syntax in the config, or set directly as a string value:

```bash
# OpenAI
export OPENAI_API_KEY=sk-...

# NVIDIA NIM
export NVIDIA_API_KEY=nvapi-...
```

Ollama requires no key.

### 3. Run

```bash
./unwritten
```

Your save data and database are stored in `~/.unwritten/`.

---

## Providers

| Provider | Requires | Notes |
|----------|----------|-------|
| **OpenAI** | API key | Supports optional embeddings for better memory recall |
| **Ollama** | Local Ollama install | Fully offline; supports embeddings via `nomic-embed-text` or similar |
| **NVIDIA NIM** | API key | Hosted Llama models; no embedding support |

You can switch provider at any time from the in-game **Settings** screen — the change takes effect for the next scene.

### Embeddings (optional)

If you set `embedding_model` for your provider, the game will generate vector embeddings for each memory and use cosine similarity for more relevant context recall. Without it the game falls back to tag-overlap (Jaccard) scoring, which still works well.

---

## Gameplay

### Starting a story

1. Launch the game and select **New Story** from the main menu.
2. Enter a theme — anything goes: *"gothic vampire court"*, *"post-apocalyptic trading outpost"*, *"underwater heist"*.
3. Choose a character class (Warrior, Mage, Rogue, etc.).
4. The AI generates your opening scene and three choices.

### Playing

Each turn:
1. Navigate to a choice with `j`/`k` or arrow keys, then press `Enter` — this auto-rolls a d20.
2. Or press `r` to pick your dice type manually before rolling.
3. The roll result (plus your character's relevant stats) is sent to the AI, which narrates the outcome and presents new choices.

**Critical rolls:**
- **Natural 20** — exceptional success, bonus narrative
- **Natural 1** — fumble, things go wrong

### Combat & survival

- Certain choices trigger **damage** or **healing** based on the scene outcome.
- Your HP is shown in the character panel. If it hits zero, you get a death scene.
- **Loot** can appear after encounters and is added to your inventory.

### Saving & loading

Stories are saved automatically to SQLite after every scene. From the main menu, select **Load Story** to resume any previous adventure.

---

## Key Bindings

### Main menu / navigation

| Key | Action |
|-----|--------|
| `j` / `↓` | Move down |
| `k` / `↑` | Move up |
| `Enter` | Select |
| `Esc` | Back |

### While playing

| Key | Action |
|-----|--------|
| `Enter` | Auto-roll d20 and generate next scene |
| `r` | Open dice selector (d4–d20) |
| `h` | Scene history |
| `m` | Memory debug panel |
| `i` | Inventory |
| `j` / `k` | Navigate choices |
| `1`–`5` | Select choice by number |
| `PgUp` / `Ctrl+B` | Scroll scene up |
| `PgDn` / `Ctrl+F` / `Space` | Scroll scene down |
| `Esc` | Return to main menu |

### Story list

| Key | Action |
|-----|--------|
| `j` / `k` | Navigate |
| `Enter` | Load story |
| `d` | Delete story (confirms before deleting) |
| `Esc` | Back |

---

## Features

### Memory system

The game maintains a per-session memory store that feeds relevant context to the AI on every generation. This keeps the world consistent — the AI remembers the inn you stayed at, the NPC who betrayed you, the item you picked up three scenes ago.

**How it works:**

- Every generated scene is stored as a typed memory (scene, event, choice, NPC, location).
- In the background, key entities are extracted from the scene text and stored as tags.
- If embeddings are enabled, a vector is computed and stored alongside the tags.
- Before each AI call, the top 5 most relevant memories are selected using a weighted score:
  - **50%** semantic similarity (cosine if embeddings available, tag Jaccard otherwise)
  - **30%** recency (~5-day half-life decay)
  - **10%** memory type (summaries and events ranked higher than location notes)
  - **10%** summary bonus

**Automatic summarisation:**

Once a session accumulates 10+ non-summary memories, the 6 oldest are compressed by the AI into a single summary memory. This keeps the context window from growing unbounded while preserving the story's long-term narrative.

Press `m` during play to open the memory debug panel and see exactly what the AI is remembering.

### Character system

Characters have full D&D-style stats: STR, DEX, CON, INT, WIS, CHA, HP, and MaxHP. Relevant stats are included in every AI prompt so the narrative reflects your character's abilities. A character panel is shown alongside the scene while your terminal is wide enough.

### Dice mechanics

- Default action: auto-roll d20 on `Enter`
- Manual mode (`r`): choose from d4, d6, d8, d10, d12, d20
- Roll result and dice type are passed to the AI — a d4 roll on a combat check leads to a different outcome than a d20 roll
- The `dice_advantage_threshold` config controls the roll value above which the AI is prompted to give favourable outcomes

### Settings

Accessible from the main menu. You can switch the active LLM provider without restarting — useful for comparing models or switching from cloud to local.

---

## Data & Privacy

All story data (scenes, memories, character state) is stored locally in `~/.unwritten/unwritten.db` (SQLite). Nothing is sent anywhere except the prompts to your configured LLM provider.

---

## Configuration Reference

| Key | Default | Description |
|-----|---------|-------------|
| `app.data_dir` | `~/.unwritten` | Where the SQLite database is stored |
| `app.log_level` | `info` | Log verbosity |
| `llm.default_provider` | `openai` | Active provider (`openai`, `ollama`, `nim`) |
| `llm.providers.<name>.api_key` | — | API key; supports `{env:VAR}` expansion |
| `llm.providers.<name>.model` | varies | Model name to use for generation |
| `llm.providers.<name>.base_url` | varies | API base URL |
| `llm.providers.<name>.embedding_model` | — | Embedding model (omit to disable) |
| `story.max_context_tokens` | `4000` | Token budget for story context |
| `story.dice_advantage_threshold` | `15` | Roll value that triggers favourable outcomes |
