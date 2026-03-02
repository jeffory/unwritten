package config

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/spf13/viper"
)

type Config struct {
	App   AppConfig   `mapstructure:"app"`
	LLM   LLMConfig   `mapstructure:"llm"`
	Story StoryConfig `mapstructure:"story"`
}

type AppConfig struct {
	Name     string `mapstructure:"name"`
	DataDir  string `mapstructure:"data_dir"`
	LogLevel string `mapstructure:"log_level"`
}

type LLMConfig struct {
	DefaultProvider string                    `mapstructure:"default_provider"`
	Providers       map[string]ProviderConfig `mapstructure:"providers"`
}

type ProviderConfig struct {
	APIKey         string `mapstructure:"api_key"`
	Model          string `mapstructure:"model"`
	BaseURL        string `mapstructure:"base_url"`
	EmbeddingModel string `mapstructure:"embedding_model"`
}

type StoryConfig struct {
	MaxContextTokens       int `mapstructure:"max_context_tokens"`
	DiceAdvantageThreshold int `mapstructure:"dice_advantage_threshold"`
}

var cfg *Config

func Load() (*Config, error) {
	homeDir, err := os.UserHomeDir()
	if err != nil {
		return nil, fmt.Errorf("failed to get home directory: %w", err)
	}

	viper.SetDefault("app.name", "unwritten")
	viper.SetDefault("app.data_dir", filepath.Join(homeDir, ".unwritten"))
	viper.SetDefault("app.log_level", "info")

	viper.SetDefault("llm.default_provider", "openai")
	viper.SetDefault("llm.providers.openai.model", "gpt-4")
	viper.SetDefault("llm.providers.openai.base_url", "https://api.openai.com/v1")
	viper.SetDefault("llm.providers.ollama.base_url", "http://localhost:11434")
	viper.SetDefault("llm.providers.ollama.model", "llama3")
	viper.SetDefault("llm.providers.nim.base_url", "http://localhost:8000")

	viper.SetDefault("story.max_context_tokens", 4000)
	viper.SetDefault("story.dice_advantage_threshold", 15)

	viper.SetConfigName("config")
	viper.SetConfigType("yaml")
	viper.AddConfigPath(".")
	viper.AddConfigPath(filepath.Join(homeDir, ".unwritten"))

	viper.BindEnv("llm.providers.openai.api_key", "OPENAI_API_KEY")
	viper.BindEnv("llm.providers.ollama.api_key", "OLLAMA_API_KEY")
	viper.BindEnv("llm.providers.nim.api_key", "NIM_API_KEY")

	if err := viper.ReadInConfig(); err != nil {
		if _, ok := err.(viper.ConfigFileNotFoundError); !ok {
			return nil, fmt.Errorf("failed to read config: %w", err)
		}
	}

	cfg = &Config{}
	if err := viper.Unmarshal(cfg); err != nil {
		return nil, fmt.Errorf("failed to unmarshal config: %w", err)
	}

	// Expand a leading "~/" to the real home directory; Go does not do this.
	if cfg.App.DataDir == "~" {
		cfg.App.DataDir = homeDir
	} else if strings.HasPrefix(cfg.App.DataDir, "~/") {
		cfg.App.DataDir = filepath.Join(homeDir, cfg.App.DataDir[2:])
	}

	if err := os.MkdirAll(cfg.App.DataDir, 0755); err != nil {
		return nil, fmt.Errorf("failed to create data directory: %w", err)
	}

	processEnvVars(cfg)

	return cfg, nil
}

var envVarPattern = regexp.MustCompile(`\{env:([^}]+)\}`)

func processEnvVars(cfg *Config) {
	if cfg.LLM.Providers != nil {
		for name, provider := range cfg.LLM.Providers {
			provider.APIKey = replaceEnvVars(provider.APIKey)
			cfg.LLM.Providers[name] = provider
		}
	}
}

func replaceEnvVars(value string) string {
	if value == "" {
		return value
	}

	result := envVarPattern.ReplaceAllStringFunc(value, func(match string) string {
		envVar := match[5 : len(match)-1]
		envValue := os.Getenv(envVar)
		if envValue != "" {
			return envValue
		}
		return match
	})

	return result
}

func Get() *Config {
	return cfg
}

func GetProviderConfig(provider string) ProviderConfig {
	if cfg == nil {
		return ProviderConfig{}
	}
	return cfg.LLM.Providers[provider]
}
