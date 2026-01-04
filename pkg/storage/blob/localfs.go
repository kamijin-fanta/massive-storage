package blob

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/kamijin-fanta/massive-storage/pkg/storage/types"
)

// LocalFSBlobStore implements BlobStore interface using local filesystem
type LocalFSBlobStore struct {
	rootDir string
}

// NewLocalFSBlobStore creates a new LocalFS blob store
func NewLocalFSBlobStore(rootDir string) (*LocalFSBlobStore, error) {
	// Ensure root directory exists with secure permissions
	if err := os.MkdirAll(rootDir, 0o700); err != nil {
		return nil, fmt.Errorf("failed to create blob root directory: %w", err)
	}

	return &LocalFSBlobStore{
		rootDir: rootDir,
	}, nil
}

// Put stores a blob and returns its locator and ETag
func (b *LocalFSBlobStore) Put(ctx context.Context, r io.Reader, size int64, contentType string) (types.BlobLocator, string, error) {
	// Create a temporary file
	tempFile, err := os.CreateTemp(b.rootDir, ".blob-tmp-")
	if err != nil {
		return "", "", fmt.Errorf("failed to create temp file: %w", err)
	}
	tempPath := tempFile.Name()
	defer os.Remove(tempPath) // Clean up temp file if something goes wrong

	// Calculate MD5 while writing
	hash := md5.New()
	multiWriter := io.MultiWriter(tempFile, hash)

	_, err = io.Copy(multiWriter, r)
	if err != nil {
		tempFile.Close()
		return "", "", fmt.Errorf("failed to write blob: %w", err)
	}

	if err := tempFile.Close(); err != nil {
		return "", "", fmt.Errorf("failed to close temp file: %w", err)
	}

	// Calculate ETag (MD5 hex)
	etag := hex.EncodeToString(hash.Sum(nil))

	// Create final path based on hash (content-addressable storage)
	// Use first 2 chars of hash for directory sharding
	blobDir := filepath.Join(b.rootDir, etag[:2])
	if err := os.MkdirAll(blobDir, 0o700); err != nil {
		return "", "", fmt.Errorf("failed to create blob directory: %w", err)
	}

	finalPath := filepath.Join(blobDir, etag)

	// Check if blob already exists (deduplication)
	if _, err := os.Stat(finalPath); err == nil {
		// Blob already exists, just return the locator
		return types.BlobLocator(finalPath), etag, nil
	}

	// Move temp file to final location
	if err := os.Rename(tempPath, finalPath); err != nil {
		return "", "", fmt.Errorf("failed to move blob: %w", err)
	}

	return types.BlobLocator(finalPath), etag, nil
}

// Get retrieves a blob by its locator
func (b *LocalFSBlobStore) Get(ctx context.Context, loc types.BlobLocator) (io.ReadCloser, error) {
	path := string(loc)

	file, err := os.Open(path)
	if os.IsNotExist(err) {
		return nil, fmt.Errorf("blob not found: %s", loc)
	}
	if err != nil {
		return nil, fmt.Errorf("failed to open blob: %w", err)
	}

	return file, nil
}

// GetRange retrieves a partial blob content
func (b *LocalFSBlobStore) GetRange(ctx context.Context, loc types.BlobLocator, rangeInfo *RangeInfo) (io.ReadCloser, error) {
	path := string(loc)

	file, err := os.Open(path)
	if os.IsNotExist(err) {
		return nil, fmt.Errorf("blob not found: %s", loc)
	}
	if err != nil {
		return nil, fmt.Errorf("failed to open blob: %w", err)
	}

	// If no range specified, return entire blob
	if rangeInfo == nil {
		return file, nil
	}

	// Get file size for validation
	stat, err := file.Stat()
	if err != nil {
		file.Close()
		return nil, fmt.Errorf("failed to stat blob: %w", err)
	}

	// Validate range
	if rangeInfo.Start < 0 || rangeInfo.End >= stat.Size() || rangeInfo.Start > rangeInfo.End {
		file.Close()
		return nil, fmt.Errorf("invalid range: start=%d, end=%d, size=%d", rangeInfo.Start, rangeInfo.End, stat.Size())
	}

	// Seek to start position
	if _, err := file.Seek(rangeInfo.Start, io.SeekStart); err != nil {
		file.Close()
		return nil, fmt.Errorf("failed to seek: %w", err)
	}

	// Create limited reader for the range
	rangeSize := rangeInfo.End - rangeInfo.Start + 1
	limitedReader := io.LimitReader(file, rangeSize)

	return &rangeReadCloser{
		Reader: limitedReader,
		Closer: file,
	}, nil
}

// Delete removes a blob by its locator
func (b *LocalFSBlobStore) Delete(ctx context.Context, loc types.BlobLocator) error {
	path := string(loc)

	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("failed to delete blob: %w", err)
	}

	return nil
}

// Head retrieves blob metadata without the content
func (b *LocalFSBlobStore) Head(ctx context.Context, loc types.BlobLocator) (size int64, err error) {
	path := string(loc)

	stat, err := os.Stat(path)
	if os.IsNotExist(err) {
		return 0, fmt.Errorf("blob not found: %s", loc)
	}
	if err != nil {
		return 0, fmt.Errorf("failed to stat blob: %w", err)
	}

	return stat.Size(), nil
}

// rangeReadCloser combines io.LimitReader with Close
type rangeReadCloser struct {
	io.Reader
	io.Closer
}
