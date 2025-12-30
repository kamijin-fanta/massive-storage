package config

import (
	"flag"
	"os"
	"testing"

	"github.com/urfave/cli/v2"
)

// createTestContext creates a CLI context for testing
func createTestContext(flags map[string]interface{}) *cli.Context {
	app := &cli.App{
		Flags: []cli.Flag{
			&cli.StringFlag{Name: "config", Value: "config.json"},
			&cli.StringFlag{Name: "data-dir", Value: "./data"},
			&cli.StringFlag{Name: "listen", Value: ":8080"},
			&cli.StringFlag{Name: "access-key"},
			&cli.StringFlag{Name: "secret-key"},
			&cli.BoolFlag{Name: "enable-auth"},
			&cli.Int64Flag{Name: "max-object-size", Value: 5368709120},
		},
	}

	set := flag.NewFlagSet("test", 0)
	for key, value := range flags {
		switch v := value.(type) {
		case string:
			set.String(key, v, "")
			set.Set(key, v)
		case bool:
			set.Bool(key, v, "")
			if v {
				set.Set(key, "true")
			}
		case int64:
			set.Int64(key, v, "")
			set.Set(key, string(rune(v)))
		}
	}

	return cli.NewContext(app, set, nil)
}

func TestLoadConfigWithCLI_DefaultValues(t *testing.T) {
	// Clear environment variables
	os.Clearenv()

	c := createTestContext(map[string]interface{}{})
	cfg, err := LoadConfigWithCLI(c)
	if err != nil {
		t.Fatalf("LoadConfigWithCLI failed: %v", err)
	}

	if cfg.DataDir != "./data" {
		t.Errorf("Expected DataDir './data', got '%s'", cfg.DataDir)
	}
	if cfg.ListenAddr != ":8080" {
		t.Errorf("Expected ListenAddr ':8080', got '%s'", cfg.ListenAddr)
	}
	if cfg.MaxObjectSize != 5368709120 {
		t.Errorf("Expected MaxObjectSize 5368709120, got %d", cfg.MaxObjectSize)
	}
	if cfg.EnableAuth {
		t.Error("Expected EnableAuth false (no credentials), got true")
	}
}

func TestLoadConfigWithCLI_ConfigFileNotFound(t *testing.T) {
	os.Clearenv()

	tests := []struct {
		name        string
		flags       map[string]interface{}
		expectError bool
	}{
		{
			name:        "Default config path doesn't exist - should succeed",
			flags:       map[string]interface{}{},
			expectError: false,
		},
		{
			name: "Explicitly set config path doesn't exist - should fail",
			flags: map[string]interface{}{
				"config": "/nonexistent/config.json",
			},
			expectError: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := createTestContext(tt.flags)
			_, err := LoadConfigWithCLI(c)

			if tt.expectError {
				if err == nil {
					t.Error("Expected error for non-existent config file, got nil")
				}
			} else {
				if err != nil {
					t.Errorf("Expected no error, got: %v", err)
				}
			}
		})
	}
}

func TestLoadConfigWithCLI_CLIFlagsPriority(t *testing.T) {
	// Set environment variables
	os.Setenv("DATA_DIR", "/env/data")
	os.Setenv("LISTEN_ADDR", ":9000")
	defer os.Clearenv()

	// CLI flags should override environment variables
	c := createTestContext(map[string]interface{}{
		"data-dir": "/cli/data",
		"listen":   ":8080",
	})

	cfg, err := LoadConfigWithCLI(c)
	if err != nil {
		t.Fatalf("LoadConfigWithCLI failed: %v", err)
	}

	if cfg.DataDir != "/cli/data" {
		t.Errorf("Expected DataDir '/cli/data' (from CLI), got '%s'", cfg.DataDir)
	}
	if cfg.ListenAddr != ":8080" {
		t.Errorf("Expected ListenAddr ':8080' (from CLI), got '%s'", cfg.ListenAddr)
	}
}

func TestLoadConfigWithCLI_EnvironmentVariables(t *testing.T) {
	os.Setenv("DATA_DIR", "/env/data")
	os.Setenv("LISTEN_ADDR", ":9000")
	os.Setenv("ACCESS_KEY", "AKIAIOSFODNN7EXAMPLE")
	os.Setenv("SECRET_KEY", "wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY")
	defer os.Clearenv()

	c := createTestContext(map[string]interface{}{})
	cfg, err := LoadConfigWithCLI(c)
	if err != nil {
		t.Fatalf("LoadConfigWithCLI failed: %v", err)
	}

	if cfg.DataDir != "/env/data" {
		t.Errorf("Expected DataDir '/env/data', got '%s'", cfg.DataDir)
	}
	if cfg.ListenAddr != ":9000" {
		t.Errorf("Expected ListenAddr ':9000', got '%s'", cfg.ListenAddr)
	}
	if cfg.AccessKey != "AKIAIOSFODNN7EXAMPLE" {
		t.Errorf("Expected AccessKey from env, got '%s'", cfg.AccessKey)
	}
	if cfg.SecretKey != "wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY" {
		t.Errorf("Expected SecretKey from env, got '%s'", cfg.SecretKey)
	}
	if !cfg.EnableAuth {
		t.Error("Expected EnableAuth true (keys provided), got false")
	}
}

func TestLoadConfigWithCLI_AuthAutoDetection(t *testing.T) {
	os.Clearenv()

	tests := []struct {
		name       string
		accessKey  string
		secretKey  string
		enableAuth bool
		wantAuth   bool
		wantError  bool
	}{
		{
			name:       "No keys, no auth flag -> auth disabled",
			accessKey:  "",
			secretKey:  "",
			enableAuth: false,
			wantAuth:   false,
			wantError:  false,
		},
		{
			name:       "Both keys -> auth enabled",
			accessKey:  "AKIAIOSFODNN7EXAMPLE",
			secretKey:  "wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY",
			enableAuth: false,
			wantAuth:   true,
			wantError:  false,
		},
		{
			name:       "Enable auth without keys -> error",
			accessKey:  "",
			secretKey:  "",
			enableAuth: true,
			wantAuth:   false,
			wantError:  true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			flags := map[string]interface{}{}
			if tt.accessKey != "" {
				flags["access-key"] = tt.accessKey
			}
			if tt.secretKey != "" {
				flags["secret-key"] = tt.secretKey
			}
			if tt.enableAuth {
				flags["enable-auth"] = true
			}

			c := createTestContext(flags)
			cfg, err := LoadConfigWithCLI(c)

			if tt.wantError {
				if err == nil {
					t.Error("Expected error, got nil")
				}
				return
			}

			if err != nil {
				t.Fatalf("Unexpected error: %v", err)
			}

			if cfg.EnableAuth != tt.wantAuth {
				t.Errorf("Expected EnableAuth %v, got %v", tt.wantAuth, cfg.EnableAuth)
			}
		})
	}
}

func TestLoadConfigWithCLI_Validation(t *testing.T) {
	os.Clearenv()

	tests := []struct {
		name      string
		flags     map[string]interface{}
		wantError bool
		errorMsg  string
	}{
		{
			name: "Valid config",
			flags: map[string]interface{}{
				"data-dir":        "/data",
				"listen":          ":8080",
				"max-object-size": int64(1000000),
			},
			wantError: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := createTestContext(tt.flags)
			_, err := LoadConfigWithCLI(c)

			if tt.wantError {
				if err == nil {
					t.Error("Expected error, got nil")
				}
			} else {
				if err != nil {
					t.Errorf("Unexpected error: %v", err)
				}
			}
		})
	}
}

func TestApplyEnvironmentVariables(t *testing.T) {
	os.Setenv("DATA_DIR", "/test/data")
	os.Setenv("LISTEN_ADDR", ":9999")
	os.Setenv("MAX_OBJECT_SIZE", "1234567890")
	defer os.Clearenv()

	cfg := &Config{}
	applyEnvironmentVariables(cfg)

	if cfg.DataDir != "/test/data" {
		t.Errorf("Expected DataDir '/test/data', got '%s'", cfg.DataDir)
	}
	if cfg.ListenAddr != ":9999" {
		t.Errorf("Expected ListenAddr ':9999', got '%s'", cfg.ListenAddr)
	}
	if cfg.MaxObjectSize != 1234567890 {
		t.Errorf("Expected MaxObjectSize 1234567890, got %d", cfg.MaxObjectSize)
	}
}

func TestValidateConfig(t *testing.T) {
	tests := []struct {
		name      string
		config    *Config
		wantError bool
	}{
		{
			name: "Valid config",
			config: &Config{
				DataDir:       "/data",
				ListenAddr:    ":8080",
				EnableAuth:    false,
				MaxObjectSize: 5000000000,
			},
			wantError: false,
		},
		{
			name: "Auth enabled with keys",
			config: &Config{
				DataDir:       "/data",
				ListenAddr:    ":8080",
				AccessKey:     "AKIAIOSFODNN7EXAMPLE",
				SecretKey:     "wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY",
				EnableAuth:    true,
				MaxObjectSize: 5000000000,
			},
			wantError: false,
		},
		{
			name: "Auth enabled without access key",
			config: &Config{
				DataDir:       "/data",
				ListenAddr:    ":8080",
				SecretKey:     "wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY",
				EnableAuth:    true,
				MaxObjectSize: 5000000000,
			},
			wantError: true,
		},
		{
			name: "Auth enabled without secret key",
			config: &Config{
				DataDir:       "/data",
				ListenAddr:    ":8080",
				AccessKey:     "AKIAIOSFODNN7EXAMPLE",
				EnableAuth:    true,
				MaxObjectSize: 5000000000,
			},
			wantError: true,
		},
		{
			name: "Invalid max object size",
			config: &Config{
				DataDir:       "/data",
				ListenAddr:    ":8080",
				EnableAuth:    false,
				MaxObjectSize: 0,
			},
			wantError: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateConfig(tt.config)
			if (err != nil) != tt.wantError {
				t.Errorf("validateConfig() error = %v, wantError %v", err, tt.wantError)
			}
		})
	}
}
