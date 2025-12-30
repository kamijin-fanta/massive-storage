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
	cfg := config.LoadConfig()
	log.Printf("Starting massive-storage S3-compatible server")
	log.Printf("Data directory: %s", cfg.DataDir)
	log.Printf("Listen address: %s", cfg.ListenAddr)

	// Initialize storage
	store, err := storage.NewLocalFS(cfg.DataDir)
	if err != nil {
		log.Fatalf("Failed to initialize storage: %v", err)
	}

	// Create S3 API handler
	handler := s3.NewHandler(store)

	// Start HTTP server
	log.Printf("Server listening on %s", cfg.ListenAddr)
	log.Printf("S3-compatible API is ready (Path Style only)")
	if err := http.ListenAndServe(cfg.ListenAddr, handler); err != nil {
		log.Fatalf("Server failed: %v", err)
	}
}
