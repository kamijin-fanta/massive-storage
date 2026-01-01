package main

import (
	"fmt"
	"log"
	"net/http"
	"os"

	"github.com/urfave/cli/v2"

	"github.com/kamijin-fanta/massive-storage/pkg/config"
	"github.com/kamijin-fanta/massive-storage/pkg/s3"
	"github.com/kamijin-fanta/massive-storage/pkg/storage"
)

var (
	// Version information (set via ldflags during build)
	Version   = "dev"
	GitCommit = "unknown"
	BuildDate = "unknown"
)

func main() {
	app := &cli.App{
		Name:  "massive-storage",
		Usage: "S3-compatible object storage server",
		Version: fmt.Sprintf("%s (commit: %s, built: %s)", Version, GitCommit, BuildDate),
		Commands: []*cli.Command{
			serverCommand(),
		},
		// Default action: run server
		Action: func(c *cli.Context) error {
			return serverCommand().Run(c)
		},
	}

	if err := app.Run(os.Args); err != nil {
		log.Fatal(err)
	}
}

func serverCommand() *cli.Command {
	return &cli.Command{
		Name:    "server",
		Aliases: []string{"s", "serve"},
		Usage:   "Start S3-compatible API server",
		Flags: []cli.Flag{
			&cli.StringFlag{
				Name:    "config",
				Aliases: []string{"c"},
				Usage:   "Load configuration from JSON `FILE`",
				EnvVars: []string{"CONFIG_FILE"},
				Value:   "config.json",
			},
			&cli.StringFlag{
				Name:    "data-dir",
				Aliases: []string{"d"},
				Usage:   "Storage data `DIRECTORY`",
				EnvVars: []string{"DATA_DIR"},
				Value:   "./data",
			},
			&cli.StringFlag{
				Name:    "listen",
				Aliases: []string{"l"},
				Usage:   "HTTP server listen `ADDRESS`",
				EnvVars: []string{"LISTEN_ADDR"},
				Value:   ":8080",
			},
			&cli.StringFlag{
				Name:    "access-key",
				Usage:   "AWS access key for authentication",
				EnvVars: []string{"ACCESS_KEY"},
			},
			&cli.StringFlag{
				Name:    "secret-key",
				Usage:   "AWS secret key for authentication",
				EnvVars: []string{"SECRET_KEY"},
			},
			&cli.BoolFlag{
				Name:    "enable-auth",
				Usage:   "Enable authentication (auto-detected if keys are set)",
				EnvVars: []string{"ENABLE_AUTH"},
			},
			&cli.Int64Flag{
				Name:    "max-object-size",
				Usage:   "Maximum object size in bytes",
				EnvVars: []string{"MAX_OBJECT_SIZE"},
				Value:   5368709120, // 5GB
			},
		},
		Action: runServer,
	}
}

func runServer(c *cli.Context) error {
	// Load configuration with CLI context
	cfg, err := config.LoadConfigWithCLI(c)
	if err != nil {
		return fmt.Errorf("failed to load configuration: %w", err)
	}

	log.Printf("Starting massive-storage S3-compatible server")
	log.Printf("Storage mode: %s", cfg.StorageMode)
	log.Printf("Listen address: %s", cfg.ListenAddr)

	// Initialize storage backend based on mode
	var store storage.Storage
	if cfg.StorageMode == config.StorageModeDistributed {
		log.Printf("Using distributed storage:")
		log.Printf("  - FoundationDB: %s", cfg.FoundationDB.ClusterFile)
		log.Printf("  - SeaweedFS Master: %s", cfg.SeaweedFS.MasterURL)

		backend, err := storage.NewStorageBackend(cfg)
		if err != nil {
			return fmt.Errorf("failed to initialize distributed storage: %w", err)
		}

		store = storage.NewStorageAdapter(backend)
	} else {
		log.Printf("Using local filesystem storage")
		log.Printf("Data directory: %s", cfg.DataDir)

		backend, err := storage.NewStorageBackend(cfg)
		if err != nil {
			return fmt.Errorf("failed to initialize local storage: %w", err)
		}

		store = storage.NewStorageAdapter(backend)
	}

	// Create S3 API handler with full configuration
	handler := s3.NewHandlerWithConfig(store, cfg.AccessKey, cfg.SecretKey, cfg.EnableAuth, cfg.MaxObjectSize)
	if cfg.EnableAuth {
		log.Printf("Authentication enabled (Access Key: %s)", cfg.AccessKey)
	} else {
		log.Printf("Authentication disabled (anonymous access allowed)")
	}
	log.Printf("Max object size: %d bytes (%.2f GB)", cfg.MaxObjectSize, float64(cfg.MaxObjectSize)/(1024*1024*1024))

	// Start HTTP server
	log.Printf("Server listening on %s", cfg.ListenAddr)
	log.Printf("S3-compatible API is ready (Path Style only)")
	if err := http.ListenAndServe(cfg.ListenAddr, handler); err != nil {
		return fmt.Errorf("server failed: %w", err)
	}

	return nil
}
