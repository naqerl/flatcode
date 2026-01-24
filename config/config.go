// Package config provides environment-based configuration for the OpenCode CLI client.
//
// Configuration is loaded from environment variables with sensible defaults.
// Use config.LoadFromEnv() to initialize configuration.
//
// Environment variables:
//   - OPENCODE_SERVER_URL: Server base URL (default: http://127.0.0.1)
//   - OPENCODE_SERVER_PORT: Server port (default: 4096)
//   - OPENCODE_EVENT_BUFFER: Event channel buffer size (default: 100)
//   - OPENCODE_VERBOSE_EVENTS: Show all events including noise (default: false)
//   - OPENCODE_LOG_LEVEL: Logging level (default: info)
package config

import (
	"fmt"
	"os"
	"strconv"
)

// Config holds all application configuration
type Config struct {
	ServerURL       string
	ServerPort      int
	EventBufferSize int
	VerboseEvents   bool
	LogLevel        string
}

// LoadFromEnv loads configuration from environment variables with sensible defaults
func LoadFromEnv() *Config {
	return &Config{
		ServerURL:       getEnvOrDefault("OPENCODE_SERVER_URL", "http://127.0.0.1"),
		ServerPort:      getEnvIntOrDefault("OPENCODE_SERVER_PORT", 4096),
		EventBufferSize: getEnvIntOrDefault("OPENCODE_EVENT_BUFFER", 100),
		VerboseEvents:   getEnvBoolOrDefault("OPENCODE_VERBOSE_EVENTS", false),
		LogLevel:        getEnvOrDefault("OPENCODE_LOG_LEVEL", "info"),
	}
}

// GetServerAddress returns the full server address
func (c *Config) GetServerAddress() string {
	return fmt.Sprintf("%s:%d", c.ServerURL, c.ServerPort)
}

// Helper functions

func getEnvOrDefault(key, defaultValue string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return defaultValue
}

func getEnvIntOrDefault(key string, defaultValue int) int {
	if value := os.Getenv(key); value != "" {
		if intValue, err := strconv.Atoi(value); err == nil {
			return intValue
		}
	}
	return defaultValue
}

func getEnvBoolOrDefault(key string, defaultValue bool) bool {
	if value := os.Getenv(key); value != "" {
		if value == "true" || value == "1" || value == "yes" {
			return true
		}
		if value == "false" || value == "0" || value == "no" {
			return false
		}
	}
	return defaultValue
}
