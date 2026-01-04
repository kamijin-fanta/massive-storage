package blob

import (
	"context"
	"io"

	"github.com/kamijin-fanta/massive-storage/pkg/storage/types"
)

// RangeInfo is an alias for types.RangeInfo for backward compatibility
type RangeInfo = types.RangeInfo

// BlobStore defines the interface for blob storage operations
type BlobStore interface {
	// Put stores a blob and returns its locator and ETag
	// The ETag is typically the MD5 hash of the content
	Put(ctx context.Context, r io.Reader, size int64, contentType string) (types.BlobLocator, string, error)

	// Get retrieves a blob by its locator
	Get(ctx context.Context, loc types.BlobLocator) (io.ReadCloser, error)

	// GetRange retrieves a partial blob content
	// If rangeInfo is nil, returns the entire blob (same as Get)
	GetRange(ctx context.Context, loc types.BlobLocator, rangeInfo *RangeInfo) (io.ReadCloser, error)

	// Delete removes a blob by its locator
	Delete(ctx context.Context, loc types.BlobLocator) error

	// Head retrieves blob metadata without the content
	Head(ctx context.Context, loc types.BlobLocator) (size int64, err error)
}
