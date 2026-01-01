package blob

import (
	"context"
	"io"

	"github.com/kamijin-fanta/massive-storage/pkg/storage/meta"
)

// RangeInfo represents a byte range for partial content
type RangeInfo struct {
	Start int64 // Starting byte position (0-based)
	End   int64 // Ending byte position (inclusive)
}

// BlobStore defines the interface for blob storage operations
type BlobStore interface {
	// Put stores a blob and returns its locator and ETag
	// The ETag is typically the MD5 hash of the content
	Put(ctx context.Context, r io.Reader, size int64, contentType string) (meta.BlobLocator, string, error)

	// Get retrieves a blob by its locator
	Get(ctx context.Context, loc meta.BlobLocator) (io.ReadCloser, error)

	// GetRange retrieves a partial blob content
	// If rangeInfo is nil, returns the entire blob (same as Get)
	GetRange(ctx context.Context, loc meta.BlobLocator, rangeInfo *RangeInfo) (io.ReadCloser, error)

	// Delete removes a blob by its locator
	Delete(ctx context.Context, loc meta.BlobLocator) error

	// Head retrieves blob metadata without the content
	Head(ctx context.Context, loc meta.BlobLocator) (size int64, err error)
}
