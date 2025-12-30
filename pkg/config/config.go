package config

import (
	"os"
)

// Config holds the application configuration
type Config struct {
	// DataDir is the root directory for storing buckets and objects
	DataDir string
	// ListenAddr is the address to listen on (e.g., ":8080")
	ListenAddr string
}

// LoadConfig loads configuration from environment variables or uses defaults
func LoadConfig() *Config {
	dataDir := os.Getenv("DATA_DIR")
	if dataDir == "" {
		dataDir = "./data"
	}

	listenAddr := os.Getenv("LISTEN_ADDR")
	if listenAddr == "" {
		listenAddr = ":8080"
	}

	return &Config{
		DataDir:    dataDir,
		ListenAddr: listenAddr,
	}
}
