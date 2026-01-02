package storage

import (
	"fmt"
	"strings"

	"github.com/kamijin-fanta/massive-storage/pkg/config"
	"github.com/kamijin-fanta/massive-storage/pkg/storage/blob"
	"github.com/kamijin-fanta/massive-storage/pkg/storage/meta"
)

// newDistributedStorage creates TiKV + SeaweedFS based storage backend
func newDistributedStorage(cfg *config.Config) (*StorageBackend, error) {
	// Validate configuration
	if cfg.TiKV.PDAddrs == "" {
		return nil, fmt.Errorf("TiKV PD addresses are required for distributed mode")
	}
	if cfg.SeaweedFS.MasterURL == "" {
		return nil, fmt.Errorf("SeaweedFS master URL is required for distributed mode")
	}

	// Parse PD addresses (comma-separated)
	pdAddrs := strings.Split(cfg.TiKV.PDAddrs, ",")
	for i, addr := range pdAddrs {
		pdAddrs[i] = strings.TrimSpace(addr)
	}

	// Create TiKV MetaStore
	metaStore, err := meta.NewTiKVMetaStore(pdAddrs)
	if err != nil {
		return nil, fmt.Errorf("failed to create TiKV meta store: %w", err)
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
