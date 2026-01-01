package config

import (
	"encoding/json"
	"fmt"
	"os"

	"github.com/urfave/cli/v2"
)

// StorageMode represents the storage backend mode
type StorageMode string

const (
	// StorageModeLocal uses local filesystem for both metadata and blob storage
	StorageModeLocal StorageMode = "local"
	// StorageModeDistributed uses FoundationDB for metadata and SeaweedFS for blob storage
	StorageModeDistributed StorageMode = "distributed"
)

// Config holds the application configuration
type Config struct {
	// DataDir is the root directory for storing buckets and objects (used in local mode)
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
	// StorageMode selects the storage backend (local or distributed)
	StorageMode StorageMode
	// FoundationDB configuration (used when StorageMode is distributed)
	FoundationDB FoundationDBConfig
	// SeaweedFS configuration (used when StorageMode is distributed)
	SeaweedFS SeaweedFSConfig
}

// FoundationDBConfig holds FoundationDB connection settings
type FoundationDBConfig struct {
	// ClusterFile is the path to the FDB cluster file
	ClusterFile string
	// APIVersion is the FDB API version to use (default: 710)
	APIVersion int
}

// SeaweedFSConfig holds SeaweedFS connection settings
type SeaweedFSConfig struct {
	// MasterURL is the URL of the SeaweedFS master server (e.g., "http://localhost:9333")
	MasterURL string
	// FilerURL is the URL of the SeaweedFS filer server (optional, e.g., "http://localhost:8888")
	FilerURL string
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

// LoadConfigWithCLI loads configuration with CLI context priority:
// 1. CLI flags (highest priority)
// 2. Environment variables
// 3. JSON config file
// 4. Default values (lowest priority)
func LoadConfigWithCLI(c *cli.Context) (*Config, error) {
	// Check if config flag was explicitly set by user
	configExplicitlySet := c.IsSet("config")
	configPath := c.String("config")
	if configPath == "" {
		configPath = "config.json"
	}

	// Try to load from file
	config, err := loadFromFile(configPath)
	if err != nil {
		if os.IsNotExist(err) {
			// If config was explicitly set but file doesn't exist, return error
			if configExplicitlySet {
				return nil, fmt.Errorf("config file not found: %s", configPath)
			}
			// If using default path and file doesn't exist, continue without error
			config = &Config{}
		} else {
			// Other errors (permission denied, parse error, etc.) are always errors
			return nil, fmt.Errorf("failed to load config file: %w", err)
		}
	}

	// If file doesn't exist and wasn't explicitly set, create default config
	if config == nil {
		config = &Config{}
	}

	// Apply environment variables
	applyEnvironmentVariables(config)

	// Apply CLI flags (highest priority)
	applyCLIFlags(config, c)

	// Set defaults for unset values
	applyDefaults(config)

	// Validate configuration
	if err := validateConfig(config); err != nil {
		return nil, err
	}

	return config, nil
}

// applyDefaults sets default values for configuration fields that are not set
func applyDefaults(config *Config) {
	if config.DataDir == "" {
		config.DataDir = "./data"
	}
	if config.ListenAddr == "" {
		config.ListenAddr = ":8080"
	}
	if config.MaxObjectSize == 0 {
		config.MaxObjectSize = 5 * 1024 * 1024 * 1024 // 5GB
	}
	if config.StorageMode == "" {
		config.StorageMode = StorageModeLocal
	}
	// FoundationDB defaults
	if config.FoundationDB.APIVersion == 0 {
		config.FoundationDB.APIVersion = 710
	}
	if config.FoundationDB.ClusterFile == "" {
		config.FoundationDB.ClusterFile = "/etc/foundationdb/fdb.cluster"
	}
}

// applyEnvironmentVariables applies environment variable overrides
func applyEnvironmentVariables(config *Config) {
	if dataDir := os.Getenv("DATA_DIR"); dataDir != "" {
		config.DataDir = dataDir
	}

	if listenAddr := os.Getenv("LISTEN_ADDR"); listenAddr != "" {
		config.ListenAddr = listenAddr
	}

	if accessKey := os.Getenv("ACCESS_KEY"); accessKey != "" {
		config.AccessKey = accessKey
	}

	if secretKey := os.Getenv("SECRET_KEY"); secretKey != "" {
		config.SecretKey = secretKey
	}

	if maxSize := os.Getenv("MAX_OBJECT_SIZE"); maxSize != "" {
		var size int64
		if _, err := fmt.Sscanf(maxSize, "%d", &size); err == nil && size > 0 {
			config.MaxObjectSize = size
		}
	}

	// Storage mode
	if storageMode := os.Getenv("STORAGE_MODE"); storageMode != "" {
		config.StorageMode = StorageMode(storageMode)
	}

	// FoundationDB configuration
	if fdbCluster := os.Getenv("FDB_CLUSTER_FILE"); fdbCluster != "" {
		config.FoundationDB.ClusterFile = fdbCluster
	}
	if fdbAPIVersion := os.Getenv("FDB_API_VERSION"); fdbAPIVersion != "" {
		var version int
		if _, err := fmt.Sscanf(fdbAPIVersion, "%d", &version); err == nil && version > 0 {
			config.FoundationDB.APIVersion = version
		}
	}

	// SeaweedFS configuration
	if masterURL := os.Getenv("SEAWEEDFS_MASTER_URL"); masterURL != "" {
		config.SeaweedFS.MasterURL = masterURL
	}
	if filerURL := os.Getenv("SEAWEEDFS_FILER_URL"); filerURL != "" {
		config.SeaweedFS.FilerURL = filerURL
	}

	// Handle ENABLE_AUTH environment variable
	if envAuth := os.Getenv("ENABLE_AUTH"); envAuth != "" {
		config.EnableAuth = envAuth == "true"
	} else if config.AccessKey == "" || config.SecretKey == "" {
		config.EnableAuth = false
	} else {
		config.EnableAuth = true
	}
}

// applyCLIFlags applies CLI flag overrides (highest priority)
func applyCLIFlags(config *Config, c *cli.Context) {
	if c.IsSet("data-dir") {
		config.DataDir = c.String("data-dir")
	}
	if c.IsSet("listen") {
		config.ListenAddr = c.String("listen")
	}
	if c.IsSet("access-key") {
		config.AccessKey = c.String("access-key")
	}
	if c.IsSet("secret-key") {
		config.SecretKey = c.String("secret-key")
	}
	if c.IsSet("max-object-size") {
		config.MaxObjectSize = c.Int64("max-object-size")
	}

	// Handle enable-auth flag
	if c.IsSet("enable-auth") {
		config.EnableAuth = c.Bool("enable-auth")
	} else if config.AccessKey != "" && config.SecretKey != "" {
		// Auto-detect: enable if both keys are present
		config.EnableAuth = true
	}
}

// validateConfig validates the configuration
func validateConfig(config *Config) error {
	if config.EnableAuth && (config.AccessKey == "" || config.SecretKey == "") {
		return fmt.Errorf("authentication is enabled but ACCESS_KEY or SECRET_KEY is not set")
	}
	if config.MaxObjectSize <= 0 {
		return fmt.Errorf("max-object-size must be positive, got %d", config.MaxObjectSize)
	}
	return nil
}
