// +build fdb

package storage

import (
	"fmt"

	"github.com/kamijin-fanta/massive-storage/pkg/config"
	"github.com/kamijin-fanta/massive-storage/pkg/storage/blob"
	"github.com/kamijin-fanta/massive-storage/pkg/storage/meta"
)

// newDistributedStorage creates FoundationDB + SeaweedFS based storage backend
func newDistributedStorage(cfg *config.Config) (*StorageBackend, error) {
	// Validate configuration
	if cfg.FoundationDB.ClusterFile == "" {
		return nil, fmt.Errorf("FoundationDB cluster file is required for distributed mode")
	}
	if cfg.SeaweedFS.MasterURL == "" {
		return nil, fmt.Errorf("SeaweedFS master URL is required for distributed mode")
	}

	// Create FoundationDB MetaStore
	metaStore, err := meta.NewFDBMetaStore(cfg.FoundationDB.ClusterFile, cfg.FoundationDB.APIVersion)
	if err != nil {
		return nil, fmt.Errorf("failed to create FDB meta store: %w", err)
	}

	// Create SeaweedFS BlobStore
	blobStore, err := blob.NewSeaweedFSBlobStore(cfg.SeaweedFS.MasterURL)
	if err != nil {
		return nil, fmt.Errorf("failed to create SeaweedFS blob store: %w", err)
	}

	return &StorageBackend{
		Meta: metaStore,
		Blob: blobStore,
	}, nil
}
