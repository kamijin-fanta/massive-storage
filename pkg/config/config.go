package config

import (
	"encoding/json"
	"fmt"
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
	// MaxObjectSize is the maximum allowed object size in bytes (0 = unlimited)
	MaxObjectSize int64
}

// LoadConfig loads configuration from file, environment variables, or uses defaults
func LoadConfig() (*Config, error) {
	// First, try to load from config file
	configPath := os.Getenv("CONFIG_FILE")
	if configPath == "" {
		configPath = "config.json"
	}

	// Try to load from file
	config, err := loadFromFile(configPath)
	if err != nil && !os.IsNotExist(err) {
		return nil, fmt.Errorf("failed to load config file: %w", err)
	}

	// If file doesn't exist or failed to load, create default config
	if config == nil {
		config = &Config{}
	}

	// Override with environment variables
	if dataDir := os.Getenv("DATA_DIR"); dataDir != "" {
		config.DataDir = dataDir
	}
	if config.DataDir == "" {
		config.DataDir = "./data"
	}

	if listenAddr := os.Getenv("LISTEN_ADDR"); listenAddr != "" {
		config.ListenAddr = listenAddr
	}
	if config.ListenAddr == "" {
		config.ListenAddr = ":8080"
	}

	if accessKey := os.Getenv("ACCESS_KEY"); accessKey != "" {
		config.AccessKey = accessKey
	}

	if secretKey := os.Getenv("SECRET_KEY"); secretKey != "" {
		config.SecretKey = secretKey
	}

	if maxSize := os.Getenv("MAX_OBJECT_SIZE"); maxSize != "" {
		var size int64
		if _, err := fmt.Sscanf(maxSize, "%d", &size); err == nil {
			config.MaxObjectSize = size
		}
	}
	// Default: 5GB max object size (similar to S3 PUT limit)
	if config.MaxObjectSize == 0 {
		config.MaxObjectSize = 5 * 1024 * 1024 * 1024 // 5GB
	}

	// Secure by default: enable authentication unless explicitly disabled
	if envAuth := os.Getenv("ENABLE_AUTH"); envAuth != "" {
		config.EnableAuth = envAuth == "true"
	} else if config.AccessKey == "" || config.SecretKey == "" {
		// If no credentials are set, disable auth (for development)
		config.EnableAuth = false
	} else {
		// Default to enabled if credentials are available
		config.EnableAuth = true
	}

	// Validate configuration
	if config.EnableAuth && (config.AccessKey == "" || config.SecretKey == "") {
		return nil, fmt.Errorf("authentication is enabled but ACCESS_KEY or SECRET_KEY is not set")
	}

	return config, nil
}

// loadFromFile loads configuration from a JSON file
func loadFromFile(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}

	var config Config
	if err := json.Unmarshal(data, &config); err != nil {
		return nil, fmt.Errorf("failed to parse config file: %w", err)
	}

	return &config, nil
}

// SaveToFile saves the configuration to a JSON file
func (c *Config) SaveToFile(path string) error {
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return fmt.Errorf("failed to marshal config: %w", err)
	}

	if err := os.WriteFile(path, data, 0600); err != nil {
		return fmt.Errorf("failed to write config file: %w", err)
	}

	return nil
}
