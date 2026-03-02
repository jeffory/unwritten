package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"unwritten/internal/config"
)

func NewProvider(providerName string) (Provider, error) {
	cfg := config.Get()
	providerConfig, ok := cfg.LLM.Providers[providerName]
	if !ok {
		return nil, fmt.Errorf("unknown provider: %s", providerName)
	}

	switch providerName {
	case "openai":
		return NewOpenAIProvider(providerConfig)
	case "ollama":
		return NewOllamaProvider(providerConfig)
	case "nim":
		return NewNIMProvider(providerConfig)
	default:
		return nil, fmt.Errorf("unsupported provider: %s", providerName)
	}
}

type OpenAIProvider struct {
	model   string
	apiKey  string
	baseURL string
	client  *http.Client
}

type OpenAIRequest struct {
	Model       string    `json:"model"`
	Messages    []Message `json:"messages"`
	Temperature float64   `json:"temperature,omitempty"`
	MaxTokens   int       `json:"max_tokens,omitempty"`
}

type OpenAIResponse struct {
	Choices []struct {
		Message Message `json:"message"`
	} `json:"choices"`
}

func NewOpenAIProvider(cfg config.ProviderConfig) (*OpenAIProvider, error) {
	apiKey := cfg.APIKey
	if apiKey == "" {
		apiKey = os.Getenv("OPENAI_API_KEY")
	}
	if apiKey == "" {
		return nil, fmt.Errorf("OpenAI API key not configured")
	}

	return &OpenAIProvider{
		model:   cfg.Model,
		apiKey:  apiKey,
		baseURL: cfg.BaseURL,
		client: &http.Client{
			Timeout: 60 * time.Second,
		},
	}, nil
}

func (p *OpenAIProvider) Generate(ctx context.Context, messages []Message, opts *GenerateOptions) (string, error) {
	reqBody := OpenAIRequest{
		Model:       p.model,
		Messages:    messages,
		Temperature: opts.Temperature,
		MaxTokens:   opts.MaxTokens,
	}

	jsonBody, err := json.Marshal(reqBody)
	if err != nil {
		return "", fmt.Errorf("failed to marshal request: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, "POST", p.baseURL+"/chat/completions", bytes.NewBuffer(jsonBody))
	if err != nil {
		return "", fmt.Errorf("failed to create request: %w", err)
	}

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+p.apiKey)

	resp, err := p.client.Do(req)
	if err != nil {
		return "", fmt.Errorf("request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return "", fmt.Errorf("API returned status %d: %s", resp.StatusCode, string(body))
	}

	var response OpenAIResponse
	if err := json.NewDecoder(resp.Body).Decode(&response); err != nil {
		return "", fmt.Errorf("failed to decode response: %w", err)
	}

	if len(response.Choices) == 0 {
		return "", fmt.Errorf("no choices returned")
	}

	return response.Choices[0].Message.Content, nil
}

func (p *OpenAIProvider) Name() string {
	return "openai"
}

type OllamaProvider struct {
	model   string
	baseURL string
	client  *http.Client
}

type OllamaRequest struct {
	Model    string    `json:"model"`
	Messages []Message `json:"messages"`
	Stream   bool      `json:"stream"`
}

type OllamaResponse struct {
	Message Message `json:"message"`
}

func NewOllamaProvider(cfg config.ProviderConfig) (*OllamaProvider, error) {
	return &OllamaProvider{
		model:   cfg.Model,
		baseURL: cfg.BaseURL,
		client: &http.Client{
			Timeout: 120 * time.Second,
		},
	}, nil
}

func (p *OllamaProvider) Generate(ctx context.Context, messages []Message, opts *GenerateOptions) (string, error) {
	reqBody := OllamaRequest{
		Model:    p.model,
		Messages: messages,
		Stream:   false,
	}

	jsonBody, err := json.Marshal(reqBody)
	if err != nil {
		return "", fmt.Errorf("failed to marshal request: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, "POST", p.baseURL+"/api/chat", bytes.NewBuffer(jsonBody))
	if err != nil {
		return "", fmt.Errorf("failed to create request: %w", err)
	}

	req.Header.Set("Content-Type", "application/json")

	resp, err := p.client.Do(req)
	if err != nil {
		return "", fmt.Errorf("request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return "", fmt.Errorf("API returned status %d: %s", resp.StatusCode, string(body))
	}

	var response OllamaResponse
	if err := json.NewDecoder(resp.Body).Decode(&response); err != nil {
		return "", fmt.Errorf("failed to decode response: %w", err)
	}

	return response.Message.Content, nil
}

func (p *OllamaProvider) Name() string {
	return "ollama"
}

type NIMProvider struct {
	model   string
	apiKey  string
	baseURL string
	client  *http.Client
}

type NIMRequest struct {
	Model       string    `json:"model"`
	Messages    []Message `json:"messages"`
	Temperature float64   `json:"temperature,omitempty"`
	MaxTokens   int       `json:"max_tokens,omitempty"`
}

type NIMResponse struct {
	Choices []struct {
		Message Message `json:"message"`
	} `json:"choices"`
}

func NewNIMProvider(cfg config.ProviderConfig) (*NIMProvider, error) {
	apiKey := cfg.APIKey
	if apiKey == "" {
		apiKey = os.Getenv("NIM_API_KEY")
	}

	return &NIMProvider{
		model:   cfg.Model,
		apiKey:  apiKey,
		baseURL: cfg.BaseURL,
		client: &http.Client{
			Timeout: 120 * time.Second,
		},
	}, nil
}

func (p *NIMProvider) Generate(ctx context.Context, messages []Message, opts *GenerateOptions) (string, error) {
	reqBody := NIMRequest{
		Model:       p.model,
		Messages:    messages,
		Temperature: opts.Temperature,
		MaxTokens:   opts.MaxTokens,
	}

	jsonBody, err := json.Marshal(reqBody)
	if err != nil {
		return "", fmt.Errorf("failed to marshal request: %w", err)
	}

	url := p.baseURL + "/chat/completions"
	//fmt.Fprintf(os.Stderr, "DEBUG NIM: URL=%s model=%s apiKey=%q\n", url, p.model, p.apiKey)
	req, err := http.NewRequestWithContext(ctx, "POST", url, bytes.NewBuffer(jsonBody))
	if err != nil {
		return "", fmt.Errorf("failed to create request: %w", err)
	}

	req.Header.Set("Content-Type", "application/json")
	if p.apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+p.apiKey)
	}

	resp, err := p.client.Do(req)
	if err != nil {
		return "", fmt.Errorf("request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return "", fmt.Errorf("API returned status %d: %s", resp.StatusCode, string(body))
	}

	var response NIMResponse
	if err := json.NewDecoder(resp.Body).Decode(&response); err != nil {
		return "", fmt.Errorf("failed to decode response: %w", err)
	}

	if len(response.Choices) == 0 {
		return "", fmt.Errorf("no choices returned")
	}

	return response.Choices[0].Message.Content, nil
}

func (p *NIMProvider) Name() string {
	return "nim"
}

// EmbeddingProvider generates vector embeddings for text.
// inputType hints the role of the text: "passage" when storing, "query" when searching.
// Symmetric models (OpenAI, Ollama) ignore inputType.
type EmbeddingProvider interface {
	Embed(ctx context.Context, texts []string, inputType string) ([][]float32, error)
}

// NewEmbeddingProvider returns an EmbeddingProvider for the named LLM provider.
// Returns (nil, false) if the provider's EmbeddingModel is empty.
func NewEmbeddingProvider(providerName string) (EmbeddingProvider, bool) {
	cfg := config.Get()
	if cfg == nil {
		return nil, false
	}
	providerConfig, ok := cfg.LLM.Providers[providerName]
	if !ok || providerConfig.EmbeddingModel == "" {
		return nil, false
	}

	switch providerName {
	case "openai":
		ep, err := NewOpenAIEmbeddingProvider(providerConfig)
		if err != nil {
			return nil, false
		}
		return ep, true
	case "ollama":
		return NewOllamaEmbeddingProvider(providerConfig), true
	case "nim":
		ep, err := NewNIMEmbeddingProvider(providerConfig)
		if err != nil {
			return nil, false
		}
		return ep, true
	default:
		return nil, false
	}
}

// OpenAIEmbeddingProvider calls the OpenAI embeddings endpoint.
type OpenAIEmbeddingProvider struct {
	model   string
	apiKey  string
	baseURL string
	client  *http.Client
}

type openAIEmbedRequest struct {
	Model string   `json:"model"`
	Input []string `json:"input"`
}

type openAIEmbedResponse struct {
	Data []struct {
		Embedding []float32 `json:"embedding"`
	} `json:"data"`
}

func NewOpenAIEmbeddingProvider(cfg config.ProviderConfig) (*OpenAIEmbeddingProvider, error) {
	apiKey := cfg.APIKey
	if apiKey == "" {
		apiKey = os.Getenv("OPENAI_API_KEY")
	}
	if apiKey == "" {
		return nil, fmt.Errorf("OpenAI API key not configured")
	}
	return &OpenAIEmbeddingProvider{
		model:   cfg.EmbeddingModel,
		apiKey:  apiKey,
		baseURL: cfg.BaseURL,
		client:  &http.Client{Timeout: 60 * time.Second},
	}, nil
}

func (p *OpenAIEmbeddingProvider) Embed(ctx context.Context, texts []string, _ string) ([][]float32, error) {
	reqBody := openAIEmbedRequest{Model: p.model, Input: texts}
	jsonBody, err := json.Marshal(reqBody)
	if err != nil {
		return nil, err
	}

	req, err := http.NewRequestWithContext(ctx, "POST", p.baseURL+"/embeddings", bytes.NewBuffer(jsonBody))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+p.apiKey)

	resp, err := p.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("embeddings API returned %d: %s", resp.StatusCode, string(body))
	}

	var result openAIEmbedResponse
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, err
	}

	out := make([][]float32, len(result.Data))
	for i, d := range result.Data {
		out[i] = d.Embedding
	}
	return out, nil
}

// NIMEmbeddingProvider calls the NIM embeddings endpoint (OpenAI-compatible).
type NIMEmbeddingProvider struct {
	model   string
	apiKey  string
	baseURL string
	client  *http.Client
}

func NewNIMEmbeddingProvider(cfg config.ProviderConfig) (*NIMEmbeddingProvider, error) {
	apiKey := cfg.APIKey
	if apiKey == "" {
		apiKey = os.Getenv("NIM_API_KEY")
	}
	return &NIMEmbeddingProvider{
		model:   cfg.EmbeddingModel,
		apiKey:  apiKey,
		baseURL: cfg.BaseURL,
		client:  &http.Client{Timeout: 60 * time.Second},
	}, nil
}

type nimEmbedRequest struct {
	Model     string   `json:"model"`
	Input     []string `json:"input"`
	InputType string   `json:"input_type,omitempty"`
}

func (p *NIMEmbeddingProvider) Embed(ctx context.Context, texts []string, inputType string) ([][]float32, error) {
	body, err := json.Marshal(nimEmbedRequest{Model: p.model, Input: texts, InputType: inputType})
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.baseURL+"/embeddings", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if p.apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+p.apiKey)
	}
	resp, err := p.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("NIM embeddings API returned %d: %s", resp.StatusCode, string(b))
	}
	var result openAIEmbedResponse
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, err
	}
	out := make([][]float32, len(result.Data))
	for i, d := range result.Data {
		out[i] = d.Embedding
	}
	return out, nil
}

// OllamaEmbeddingProvider calls the Ollama embed endpoint.
// Ollama's /api/embed takes a single string per call, so we loop.
type OllamaEmbeddingProvider struct {
	model   string
	baseURL string
	client  *http.Client
}

type ollamaEmbedRequest struct {
	Model string `json:"model"`
	Input string `json:"input"`
}

type ollamaEmbedResponse struct {
	Embeddings [][]float32 `json:"embeddings"`
}

func NewOllamaEmbeddingProvider(cfg config.ProviderConfig) *OllamaEmbeddingProvider {
	return &OllamaEmbeddingProvider{
		model:   cfg.EmbeddingModel,
		baseURL: cfg.BaseURL,
		client:  &http.Client{Timeout: 60 * time.Second},
	}
}

func (p *OllamaEmbeddingProvider) Embed(ctx context.Context, texts []string, _ string) ([][]float32, error) {
	out := make([][]float32, 0, len(texts))
	for _, text := range texts {
		reqBody := ollamaEmbedRequest{Model: p.model, Input: text}
		jsonBody, err := json.Marshal(reqBody)
		if err != nil {
			return nil, err
		}

		req, err := http.NewRequestWithContext(ctx, "POST", p.baseURL+"/api/embed", bytes.NewBuffer(jsonBody))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Content-Type", "application/json")

		resp, err := p.client.Do(req)
		if err != nil {
			return nil, err
		}
		defer resp.Body.Close()

		if resp.StatusCode != http.StatusOK {
			body, _ := io.ReadAll(resp.Body)
			return nil, fmt.Errorf("ollama embed returned %d: %s", resp.StatusCode, string(body))
		}

		var result ollamaEmbedResponse
		if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
			return nil, err
		}
		if len(result.Embeddings) > 0 {
			out = append(out, result.Embeddings[0])
		}
	}
	return out, nil
}

// SceneResult holds all structured data parsed from one LLM scene response.
// Missing tags degrade to zero values — absence is never an error.
type SceneResult struct {
	Scene           string
	Location        string
	Choices         []string
	ChoicesNeedRoll []bool // parallel to Choices; true = dice check required
	Damage          int    // 0-15; 0 = no damage
	Heal            int    // 0-10; 0 = no healing
	Loot            string // item name, or "none"
	Consumed        bool   // true if the used item was expended (potions, scrolls, etc.)
}

// numberedItemRe matches "1. " / "2. " etc. at a word boundary.
var numberedItemRe = regexp.MustCompile(`\b\d+\.\s+`)

// splitNumberedItems extracts choice texts from a string that may contain
// one or more inline numbered items ("1. foo  2. bar  3. baz").
func splitNumberedItems(s string) []string {
	locs := numberedItemRe.FindAllStringIndex(s, -1)
	if len(locs) == 0 {
		return nil
	}
	var out []string
	for i, loc := range locs {
		start := loc[1]
		end := len(s)
		if i+1 < len(locs) {
			end = locs[i+1][0]
		}
		text := strings.TrimSpace(s[start:end])
		if text != "" {
			out = append(out, text)
		}
	}
	return out
}

func ParseSceneResponse(response string) SceneResult {
	var result SceneResult
	result.Loot = "none"

	// Normalise: ensure each section tag starts on its own line so the
	// line-by-line parser always sees them at position 0.
	for _, tag := range []string{"[SCENE]", "[OUTCOME]", "[CHOICES]", "[LOCATION]",
		"[DAMAGE]", "[HEAL]", "[LOOT]", "[CONSUMED]"} {
		response = strings.ReplaceAll(response, tag, "\n"+tag+"\n")
	}

	lines := strings.Split(response, "\n")
	var currentSection string
	var sceneBuilder strings.Builder

	for _, line := range lines {
		trimmed := strings.TrimSpace(line)

		switch {
		case strings.HasPrefix(trimmed, "[SCENE]"):
			currentSection = "scene"
			rest := strings.TrimSpace(strings.TrimPrefix(trimmed, "[SCENE]"))
			if rest != "" {
				sceneBuilder.WriteString(rest)
			}

		case strings.HasPrefix(trimmed, "[OUTCOME]"):
			currentSection = "outcome"
			rest := strings.TrimSpace(strings.TrimPrefix(trimmed, "[OUTCOME]"))
			if rest != "" {
				sceneBuilder.WriteString(rest)
			}

		case strings.HasPrefix(trimmed, "[LOCATION]"):
			currentSection = "location"
			rest := strings.TrimSpace(strings.TrimPrefix(trimmed, "[LOCATION]"))
			if rest != "" {
				result.Location = rest
			}

		case strings.HasPrefix(trimmed, "[CHOICES]"):
			currentSection = "choices"
			rest := strings.TrimSpace(strings.TrimPrefix(trimmed, "[CHOICES]"))
			if rest != "" {
				result.Choices = append(result.Choices, splitNumberedItems(rest)...)
			}

		case strings.HasPrefix(trimmed, "[DAMAGE]"):
			currentSection = "damage"
			rest := strings.TrimSpace(strings.TrimPrefix(trimmed, "[DAMAGE]"))
			if v, err := strconv.Atoi(rest); err == nil && v >= 0 && v <= 15 {
				result.Damage = v
			}

		case strings.HasPrefix(trimmed, "[HEAL]"):
			currentSection = "heal"
			rest := strings.TrimSpace(strings.TrimPrefix(trimmed, "[HEAL]"))
			if v, err := strconv.Atoi(rest); err == nil && v >= 0 && v <= 10 {
				result.Heal = v
			}

		case strings.HasPrefix(trimmed, "[LOOT]"):
			currentSection = "loot"
			rest := strings.TrimSpace(strings.TrimPrefix(trimmed, "[LOOT]"))
			if rest != "" && rest != "none" {
				result.Loot = rest
			}

		case strings.HasPrefix(trimmed, "[CONSUMED]"):
			currentSection = "consumed"
			rest := strings.TrimSpace(strings.TrimPrefix(trimmed, "[CONSUMED]"))
			if rest != "" {
				result.Consumed = strings.ToLower(rest) == "yes"
			}

		case trimmed == "":
			// blank lines: preserve paragraph breaks in scene text
			if currentSection == "scene" || currentSection == "outcome" {
				sceneBuilder.WriteString("\n")
			}

		case currentSection == "location":
			if result.Location == "" {
				result.Location = trimmed
			}

		case currentSection == "scene" || currentSection == "outcome":
			sceneBuilder.WriteString("\n")
			sceneBuilder.WriteString(trimmed)

		case currentSection == "choices":
			extracted := splitNumberedItems(trimmed)
			if len(extracted) > 0 {
				result.Choices = append(result.Choices, extracted...)
			} else if len(result.Choices) > 0 {
				// Continuation of the previous choice (line-wrapped by the model)
				result.Choices[len(result.Choices)-1] += " " + trimmed
			}

		case currentSection == "damage":
			if v, err := strconv.Atoi(trimmed); err == nil && v >= 0 && v <= 15 {
				result.Damage = v
			}

		case currentSection == "heal":
			if v, err := strconv.Atoi(trimmed); err == nil && v >= 0 && v <= 10 {
				result.Heal = v
			}

		case currentSection == "loot":
			if result.Loot == "none" && trimmed != "" && trimmed != "none" {
				result.Loot = trimmed
			}

		case currentSection == "consumed":
			if strings.ToLower(trimmed) == "yes" {
				result.Consumed = true
			}
		}
	}

	result.Scene = strings.TrimSpace(sceneBuilder.String())

	// Fallback: no scene text found — use everything before [CHOICES]
	if result.Scene == "" {
		if idx := strings.Index(response, "[CHOICES]"); idx >= 0 {
			pre := strings.TrimSpace(response[:idx])
			for _, tag := range []string{"[SCENE]", "[OUTCOME]", "[LOCATION]"} {
				pre = strings.TrimPrefix(pre, tag)
			}
			result.Scene = strings.TrimSpace(pre)
		} else {
			result.Scene = strings.TrimSpace(response)
		}
	}

	// Fallback: no choices parsed — scan the whole response for numbered items
	if len(result.Choices) == 0 {
		result.Choices = splitNumberedItems(response)
	}

	// Strip [ROLL] tags from choices and populate ChoicesNeedRoll.
	result.ChoicesNeedRoll = make([]bool, len(result.Choices))
	for i, c := range result.Choices {
		trimmed := strings.TrimSpace(c)
		if strings.HasSuffix(trimmed, "[ROLL]") {
			result.Choices[i] = strings.TrimSpace(strings.TrimSuffix(trimmed, "[ROLL]"))
			result.ChoicesNeedRoll[i] = true
		}
	}

	return result
}
