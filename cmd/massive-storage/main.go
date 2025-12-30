package main

import (
	"log"
	"net/http"

	"github.com/kamijin-fanta/massive-storage/pkg/config"
	"github.com/kamijin-fanta/massive-storage/pkg/s3"
	"github.com/kamijin-fanta/massive-storage/pkg/storage"
)

func main() {
	// Load configuration
	cfg, err := config.LoadConfig()
	if err != nil {
		log.Fatalf("Failed to load configuration: %v", err)
	}
	log.Printf("Starting massive-storage S3-compatible server")
	log.Printf("Data directory: %s", cfg.DataDir)
	log.Printf("Listen address: %s", cfg.ListenAddr)

	// Initialize storage
	store, err := storage.NewLocalFS(cfg.DataDir)
	if err != nil {
		log.Fatalf("Failed to initialize storage: %v", err)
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
		log.Fatalf("Server failed: %v", err)
	}
}
