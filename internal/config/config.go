// Package config loads Edition's runtime configuration from environment
// variables. Unset or empty variables fall back to the documented defaults.
package config

import (
	"fmt"
	"os"
	"strconv"
)

// Config holds Edition's runtime configuration.
type Config struct {
	DatabasePath         string
	Addr                 string
	Password             string
	PasswordHash         string
	SessionSecret        string
	APIToken             string
	LunaRouteBaseURL     string
	LunaRouteAPIKey      string
	EmbedModel           string
	DeciderModel         string
	LLMModel             string
	AllowPrivateFeeds    bool
	PollerWorkers        int
	ClusterWindowDays    int
	StorySimThreshold    float32
	StoryDecideThreshold float64
	TopicDecideThreshold float64
	DimThreshold         float64
	EmbedBackfill        bool
	Timezone             string
}

const (
	defaultDatabasePath     = "edition.db"
	defaultAddr             = ":8080"
	defaultLunaRouteBaseURL = "https://gw.lunaroute.com/v1"
	defaultEmbedModel       = "emb-qwen3"
	defaultDeciderModel     = "pplx-decider-v1.3"
	defaultLLMModel         = "deepseek-4.1-flash-background"
	defaultTimezone         = "UTC"
)

// Load reads the configuration from the environment.
func Load() (Config, error) {
	cfg := Config{
		DatabasePath:     stringEnv("EDITION_DB_PATH", defaultDatabasePath),
		Addr:             stringEnv("EDITION_ADDR", defaultAddr),
		Password:         os.Getenv("EDITION_PASSWORD"),
		PasswordHash:     os.Getenv("EDITION_PASSWORD_HASH"),
		SessionSecret:    os.Getenv("EDITION_SESSION_SECRET"),
		APIToken:         os.Getenv("EDITION_API_TOKEN"),
		LunaRouteBaseURL: stringEnv("LUNAROUTE_BASE_URL", defaultLunaRouteBaseURL),
		LunaRouteAPIKey:  os.Getenv("LUNAROUTE_API_KEY"),
		EmbedModel:       stringEnv("EDITION_EMBED_MODEL", defaultEmbedModel),
		DeciderModel:     stringEnv("EDITION_DECIDER_MODEL", defaultDeciderModel),
		LLMModel:         stringEnv("EDITION_LLM_MODEL", defaultLLMModel),
		Timezone:         stringEnv("EDITION_TIMEZONE", defaultTimezone),
	}

	var err error
	if cfg.AllowPrivateFeeds, err = boolEnv("EDITION_ALLOW_PRIVATE_FEEDS", false); err != nil {
		return Config{}, err
	}
	if cfg.PollerWorkers, err = intEnv("EDITION_POLLER_WORKERS", 8); err != nil {
		return Config{}, err
	}
	if cfg.ClusterWindowDays, err = intEnv("EDITION_CLUSTER_WINDOW_DAYS", 30); err != nil {
		return Config{}, err
	}
	if cfg.StorySimThreshold, err = float32Env("EDITION_STORY_SIM_THRESHOLD", 0.72); err != nil {
		return Config{}, err
	}
	if cfg.StoryDecideThreshold, err = float64Env("EDITION_STORY_DECIDE_THRESHOLD", 0.70); err != nil {
		return Config{}, err
	}
	if cfg.TopicDecideThreshold, err = float64Env("EDITION_TOPIC_DECIDE_THRESHOLD", 0.65); err != nil {
		return Config{}, err
	}
	if cfg.DimThreshold, err = float64Env("EDITION_DIM_THRESHOLD", -0.35); err != nil {
		return Config{}, err
	}
	if cfg.EmbedBackfill, err = boolEnv("EDITION_EMBED_BACKFILL", true); err != nil {
		return Config{}, err
	}

	return cfg, nil
}

func stringEnv(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}

func boolEnv(key string, fallback bool) (bool, error) {
	raw := os.Getenv(key)
	if raw == "" {
		return fallback, nil
	}
	value, err := strconv.ParseBool(raw)
	if err != nil {
		return false, fmt.Errorf("%s: %w", key, err)
	}
	return value, nil
}

func intEnv(key string, fallback int) (int, error) {
	raw := os.Getenv(key)
	if raw == "" {
		return fallback, nil
	}
	value, err := strconv.Atoi(raw)
	if err != nil {
		return 0, fmt.Errorf("%s: %w", key, err)
	}
	return value, nil
}

func float32Env(key string, fallback float32) (float32, error) {
	raw := os.Getenv(key)
	if raw == "" {
		return fallback, nil
	}
	value, err := strconv.ParseFloat(raw, 32)
	if err != nil {
		return 0, fmt.Errorf("%s: %w", key, err)
	}
	return float32(value), nil
}

func float64Env(key string, fallback float64) (float64, error) {
	raw := os.Getenv(key)
	if raw == "" {
		return fallback, nil
	}
	value, err := strconv.ParseFloat(raw, 64)
	if err != nil {
		return 0, fmt.Errorf("%s: %w", key, err)
	}
	return value, nil
}
