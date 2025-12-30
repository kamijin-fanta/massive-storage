package main

import (
	"bytes"
	"fmt"
	"io"
	"log"

	"github.com/kamijin-fanta/massive-storage/pkg/config"
	"github.com/kamijin-fanta/massive-storage/pkg/storage"
)

func main() {
	// Load configuration
	cfg := config.LoadConfig()
	log.Printf("Starting massive-storage")
	log.Printf("Data directory: %s", cfg.DataDir)
	log.Printf("Listen address: %s", cfg.ListenAddr)

	// Initialize storage
	store, err := storage.NewLocalFS(cfg.DataDir)
	if err != nil {
		log.Fatalf("Failed to initialize storage: %v", err)
	}

	// Demo: Create a bucket and put an object
	log.Println("Creating demo bucket...")
	if err := store.CreateBucket("demo-bucket"); err != nil {
		log.Printf("Bucket creation error (may already exist): %v", err)
	}

	// Put a test object
	log.Println("Putting test object...")
	testData := []byte("Hello from massive-storage!")
	if err := store.PutObject("demo-bucket", "test.txt", bytes.NewReader(testData), storage.ObjectMetadata{
		ContentType: "text/plain",
	}); err != nil {
		log.Fatalf("Failed to put object: %v", err)
	}

	// Get the object back
	log.Println("Retrieving test object...")
	reader, metadata, err := store.GetObject("demo-bucket", "test.txt")
	if err != nil {
		log.Fatalf("Failed to get object: %v", err)
	}
	defer reader.Close()

	data, err := io.ReadAll(reader)
	if err != nil {
		log.Fatalf("Failed to read object: %v", err)
	}

	log.Printf("Retrieved object:")
	log.Printf("  Content: %s", string(data))
	log.Printf("  Size: %d bytes", metadata.Size)
	log.Printf("  ETag: %s", metadata.ETag)
	log.Printf("  Content-Type: %s", metadata.ContentType)

	// List buckets
	log.Println("Listing buckets...")
	buckets, err := store.ListBuckets()
	if err != nil {
		log.Fatalf("Failed to list buckets: %v", err)
	}

	for _, bucket := range buckets {
		log.Printf("  Bucket: %s (created: %s)", bucket.Name, bucket.CreationDate.Format("2006-01-02 15:04:05"))
	}

	// List objects
	log.Println("Listing objects in demo-bucket...")
	objects, err := store.ListObjects("demo-bucket", "")
	if err != nil {
		log.Fatalf("Failed to list objects: %v", err)
	}

	for _, obj := range objects {
		log.Printf("  Object: %s (size: %d, etag: %s)", obj.Key, obj.Metadata.Size, obj.Metadata.ETag)
	}

	fmt.Println("\nStorage layer is working correctly!")
	fmt.Println("Data is persisted in:", cfg.DataDir)
}
