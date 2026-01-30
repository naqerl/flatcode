package config

import (
	"fmt"
	"os"
)

// Config holds all application configuration
type Config struct {
	ServerURL string
}

// Load loads configuration from environment variables with defaults
func Load() (*Config, error) {
	serverURL := os.Getenv("FLATCODE_SERVER_URL")
	if serverURL == "" {
		serverURL = "http://127.0.0.1:4096"
	}

	return &Config{
		ServerURL: serverURL,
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
