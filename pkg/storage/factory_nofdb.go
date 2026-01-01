// +build !fdb

package storage

import (
	"fmt"

	"github.com/kamijin-fanta/massive-storage/pkg/config"
)

// newDistributedStorage returns an error when FDB is not available
func newDistributedStorage(cfg *config.Config) (*StorageBackend, error) {
	return nil, fmt.Errorf("distributed mode requires FoundationDB support. Rebuild with 'go build -tags fdb' to enable")
}
