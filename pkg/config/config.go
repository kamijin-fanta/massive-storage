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
	// AccessKey for AWS Signature V4 authentication
	AccessKey string
	// SecretKey for AWS Signature V4 authentication
	SecretKey string
	// EnableAuth toggles signature verification (true = require signatures, false = allow anonymous)
	EnableAuth bool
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

	accessKey := os.Getenv("ACCESS_KEY")
	if accessKey == "" {
		accessKey = "minioadmin"
	}

	secretKey := os.Getenv("SECRET_KEY")
	if secretKey == "" {
		secretKey = "minioadmin"
	}

	enableAuth := os.Getenv("ENABLE_AUTH") == "true"

	return &Config{
		DataDir:    dataDir,
		ListenAddr: listenAddr,
		AccessKey:  accessKey,
		SecretKey:  secretKey,
		EnableAuth: enableAuth,
	}
}
