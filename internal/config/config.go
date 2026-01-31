package config

import (
	"fmt"
	"os"
)

// ProviderType represents the type of AI provider to use
type ProviderType string

const (
	// ProviderOpenCode uses the OpenCode backend
	ProviderOpenCode ProviderType = "opencode"
)

// Config holds all application configuration
type Config struct {
	ServerURL    string
	ProviderType ProviderType
	DiffRenderer string // "delta", "native", or "" for auto
}

// Load loads configuration from environment variables with defaults
func Load() (*Config, error) {
	serverURL := os.Getenv("FLATCODE_SERVER_URL")
	if serverURL == "" {
		serverURL = "http://127.0.0.1:4096"
	}

	providerType := ProviderType(os.Getenv("FLATCODE_PROVIDER"))
	if providerType == "" {
		providerType = ProviderOpenCode
	}

	diffRenderer := os.Getenv("FLATCODE_DIFF_RENDERER")
	// Empty string means auto-detect

	return &Config{
		ServerURL:    serverURL,
		ProviderType: providerType,
		DiffRenderer: diffRenderer,
	}, nil
}

// MustLoad loads configuration and panics on error
func MustLoad() *Config {
	cfg, err := Load()
	if err != nil {
		panic(fmt.Sprintf("failed to load config: %v", err))
	}
	return cfg
}
