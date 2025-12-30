package storage

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"

	"github.com/kamijin-fanta/massive-storage/pkg/checksum"
	storageerrors "github.com/kamijin-fanta/massive-storage/pkg/errors"
)

const (
	metadataSuffix = ".metadata.json"
)

// LocalFS implements Storage interface using local filesystem
type LocalFS struct {
	rootDir string
}

// NewLocalFS creates a new LocalFS storage
func NewLocalFS(rootDir string) (*LocalFS, error) {
	// Ensure root directory exists with secure permissions
	if err := os.MkdirAll(rootDir, 0700); err != nil {
		return nil, fmt.Errorf("failed to create root directory: %w", err)
	}

	return &LocalFS{
		rootDir: rootDir,
	}, nil
}

// getBucketPath returns the filesystem path for a bucket
// Returns empty string if the path would escape rootDir
func (fs *LocalFS) getBucketPath(bucket string) string {
	path := filepath.Join(fs.rootDir, bucket)
	// Ensure the resolved path is within rootDir
	absRoot, _ := filepath.Abs(fs.rootDir)
	absPath, _ := filepath.Abs(path)
	if !strings.HasPrefix(absPath, absRoot+string(filepath.Separator)) && absPath != absRoot {
		return ""
	}
	return path
}

// getObjectPath returns the filesystem path for an object
// Returns empty string if the path would escape rootDir
func (fs *LocalFS) getObjectPath(bucket, key string) string {
	path := filepath.Join(fs.rootDir, bucket, key)
	// Ensure the resolved path is within rootDir
	absRoot, _ := filepath.Abs(fs.rootDir)
	absPath, _ := filepath.Abs(path)
	if !strings.HasPrefix(absPath, absRoot+string(filepath.Separator)) && absPath != absRoot {
		return ""
	}
	return path
}

// getMetadataPath returns the filesystem path for object metadata
func (fs *LocalFS) getMetadataPath(bucket, key string) string {
	return fs.getObjectPath(bucket, key) + metadataSuffix
}

// isDirEmpty checks if a directory is empty recursively
func isDirEmpty(path string) (bool, error) {
	entries, err := os.ReadDir(path)
	if err != nil {
		return false, err
	}

	for _, entry := range entries {
		if !entry.IsDir() {
			// Found a file
			return false, nil
		}
		// Recursively check subdirectories
		subDirPath := filepath.Join(path, entry.Name())
		isEmpty, err := isDirEmpty(subDirPath)
		if err != nil {
			return false, err
		}
		if !isEmpty {
			return false, nil
		}
	}

	return true, nil
}

// validateBucketName validates a bucket name
func validateBucketName(bucket string) error {
	if bucket == "" {
		return storageerrors.ErrInvalidBucketName
	}

	// Check for path traversal attempts
	if strings.Contains(bucket, "..") || strings.Contains(bucket, "/") ||
	   strings.Contains(bucket, "\\") || strings.HasPrefix(bucket, ".") ||
	   strings.HasSuffix(bucket, ".") {
		return storageerrors.ErrInvalidBucketName
	}

	// Check for null bytes and control characters
	for _, r := range bucket {
		if r == 0 || unicode.IsControl(r) {
			return storageerrors.ErrInvalidBucketName
		}
	}

	// Check for absolute paths
	if filepath.IsAbs(bucket) {
		return storageerrors.ErrInvalidBucketName
	}

	return nil
}

// validateObjectKey validates an object key
func validateObjectKey(key string) error {
	if key == "" {
		return storageerrors.ErrInvalidObjectKey
	}

	// Check for path traversal attempts
	if strings.Contains(key, "..") {
		return storageerrors.ErrInvalidObjectKey
	}

	// Check for null bytes and control characters (except newlines which S3 allows)
	for _, r := range key {
		if r == 0 || (unicode.IsControl(r) && r != '\n' && r != '\r' && r != '\t') {
			return storageerrors.ErrInvalidObjectKey
		}
	}

	// Check for absolute paths
	if filepath.IsAbs(key) {
		return storageerrors.ErrInvalidObjectKey
	}

	// Additional safety: clean the path and ensure it hasn't changed
	cleaned := filepath.Clean(key)
	// If cleaning changes the path significantly, it's suspicious
	if strings.HasPrefix(cleaned, "..") || strings.HasPrefix(cleaned, "/") {
		return storageerrors.ErrInvalidObjectKey
	}

	return nil
}

// CreateBucket creates a new bucket
func (fs *LocalFS) CreateBucket(bucket string) error {
	if err := validateBucketName(bucket); err != nil {
		return err
	}

	bucketPath := fs.getBucketPath(bucket)

	// Check if bucket already exists
	if _, err := os.Stat(bucketPath); err == nil {
		return storageerrors.ErrBucketAlreadyExists
	}

	// Create bucket directory with secure permissions
	if err := os.MkdirAll(bucketPath, 0700); err != nil {
		return fmt.Errorf("failed to create bucket: %w", err)
	}

	return nil
}

// DeleteBucket deletes a bucket
func (fs *LocalFS) DeleteBucket(bucket string) error {
	if err := validateBucketName(bucket); err != nil {
		return err
	}

	bucketPath := fs.getBucketPath(bucket)

	// Check if bucket exists
	info, err := os.Stat(bucketPath)
	if os.IsNotExist(err) {
		return storageerrors.ErrBucketNotFound
	}
	if err != nil {
		return fmt.Errorf("failed to stat bucket: %w", err)
	}
	if !info.IsDir() {
		return storageerrors.ErrBucketNotFound
	}

	// Check if bucket is empty (contains actual objects, not just empty directories)
	entries, err := os.ReadDir(bucketPath)
	if err != nil {
		return fmt.Errorf("failed to read bucket directory: %w", err)
	}

	// Check if there are any non-directory entries or non-empty directories
	hasContent := false
	for _, entry := range entries {
		if !entry.IsDir() {
			// Found a file, bucket is not empty
			hasContent = true
			break
		}
		// For directories, check if they contain anything recursively
		dirPath := filepath.Join(bucketPath, entry.Name())
		isEmpty, err := isDirEmpty(dirPath)
		if err != nil {
			return fmt.Errorf("failed to check directory: %w", err)
		}
		if !isEmpty {
			hasContent = true
			break
		}
	}

	if hasContent {
		return storageerrors.ErrBucketNotEmpty
	}

	// Delete bucket directory (use RemoveAll to remove empty subdirectories too)
	if err := os.RemoveAll(bucketPath); err != nil {
		return fmt.Errorf("failed to delete bucket: %w", err)
	}

	return nil
}

// ListBuckets lists all buckets
func (fs *LocalFS) ListBuckets() ([]BucketInfo, error) {
	entries, err := os.ReadDir(fs.rootDir)
	if err != nil {
		return nil, fmt.Errorf("failed to read root directory: %w", err)
	}

	var buckets []BucketInfo
	for _, entry := range entries {
		if entry.IsDir() {
			info, err := entry.Info()
			if err != nil {
				continue
			}
			buckets = append(buckets, BucketInfo{
				Name:         entry.Name(),
				CreationDate: info.ModTime(),
			})
		}
	}

	return buckets, nil
}

// BucketExists checks if a bucket exists
func (fs *LocalFS) BucketExists(bucket string) (bool, error) {
	if err := validateBucketName(bucket); err != nil {
		return false, err
	}

	bucketPath := fs.getBucketPath(bucket)
	info, err := os.Stat(bucketPath)
	if os.IsNotExist(err) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("failed to stat bucket: %w", err)
	}

	return info.IsDir(), nil
}

// saveMetadata saves object metadata to a JSON file
func (fs *LocalFS) saveMetadata(bucket, key string, metadata ObjectMetadata) error {
	metadataPath := fs.getMetadataPath(bucket, key)

	// Ensure parent directory exists with secure permissions
	if err := os.MkdirAll(filepath.Dir(metadataPath), 0700); err != nil {
		return fmt.Errorf("failed to create metadata directory: %w", err)
	}

	data, err := json.Marshal(metadata)
	if err != nil {
		return fmt.Errorf("failed to marshal metadata: %w", err)
	}

	if err := os.WriteFile(metadataPath, data, 0644); err != nil {
		return fmt.Errorf("failed to write metadata: %w", err)
	}

	return nil
}

// loadMetadata loads object metadata from a JSON file
func (fs *LocalFS) loadMetadata(bucket, key string) (*ObjectMetadata, error) {
	metadataPath := fs.getMetadataPath(bucket, key)

	data, err := os.ReadFile(metadataPath)
	if os.IsNotExist(err) {
		return nil, storageerrors.ErrObjectNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("failed to read metadata: %w", err)
	}

	var metadata ObjectMetadata
	if err := json.Unmarshal(data, &metadata); err != nil {
		return nil, fmt.Errorf("failed to unmarshal metadata: %w", err)
	}

	return &metadata, nil
}

// PutObject stores an object
func (fs *LocalFS) PutObject(bucket, key string, data io.Reader, metadata ObjectMetadata) error {
	if err := validateBucketName(bucket); err != nil {
		return err
	}
	if err := validateObjectKey(key); err != nil {
		return err
	}

	// Check if bucket exists
	exists, err := fs.BucketExists(bucket)
	if err != nil {
		return err
	}
	if !exists {
		return storageerrors.ErrBucketNotFound
	}

	objectPath := fs.getObjectPath(bucket, key)

	// Ensure parent directory exists with secure permissions
	if err := os.MkdirAll(filepath.Dir(objectPath), 0700); err != nil {
		return fmt.Errorf("failed to create object directory: %w", err)
	}

	// Create temporary file
	tempFile, err := os.CreateTemp(filepath.Dir(objectPath), ".tmp-")
	if err != nil {
		return fmt.Errorf("failed to create temp file: %w", err)
	}
	tempPath := tempFile.Name()
	defer os.Remove(tempPath) // Clean up temp file if something goes wrong

	// Calculate checksums while writing (always calculate MD5 and CRC64NVME)
	checksumCalc := checksum.NewCalculator("MD5", "CRC64NVME")
	multiWriter := io.MultiWriter(tempFile, checksumCalc)

	written, err := io.Copy(multiWriter, data)
	if err != nil {
		tempFile.Close()
		return fmt.Errorf("failed to write object: %w", err)
	}

	if err := tempFile.Close(); err != nil {
		return fmt.Errorf("failed to close temp file: %w", err)
	}

	// Update metadata
	metadata.Size = written
	metadata.ETag = checksumCalc.MD5Hex()
	metadata.LastModified = time.Now().UTC()

	// Store additional checksums
	if metadata.Checksums == nil {
		metadata.Checksums = &Checksums{}
	}
	metadata.Checksums.MD5 = checksumCalc.MD5Hex()
	metadata.Checksums.CRC64NVME = checksumCalc.CRC64NVMEBase64()

	// Save metadata
	if err := fs.saveMetadata(bucket, key, metadata); err != nil {
		return err
	}

	// Move temp file to final location
	if err := os.Rename(tempPath, objectPath); err != nil {
		return fmt.Errorf("failed to move object: %w", err)
	}

	return nil
}

// GetObject retrieves an object
func (fs *LocalFS) GetObject(bucket, key string) (io.ReadCloser, *ObjectMetadata, error) {
	if err := validateBucketName(bucket); err != nil {
		return nil, nil, err
	}
	if err := validateObjectKey(key); err != nil {
		return nil, nil, err
	}

	// Check if bucket exists first
	exists, err := fs.BucketExists(bucket)
	if err != nil {
		return nil, nil, err
	}
	if !exists {
		return nil, nil, storageerrors.ErrBucketNotFound
	}

	// Load metadata first
	metadata, err := fs.loadMetadata(bucket, key)
	if err != nil {
		return nil, nil, err
	}

	objectPath := fs.getObjectPath(bucket, key)
	file, err := os.Open(objectPath)
	if os.IsNotExist(err) {
		return nil, nil, storageerrors.ErrObjectNotFound
	}
	if err != nil {
		return nil, nil, fmt.Errorf("failed to open object: %w", err)
	}

	return file, metadata, nil
}

// HeadObject retrieves object metadata without the data
func (fs *LocalFS) HeadObject(bucket, key string) (*ObjectMetadata, error) {
	if err := validateBucketName(bucket); err != nil {
		return nil, err
	}
	if err := validateObjectKey(key); err != nil {
		return nil, err
	}

	// Check if bucket exists first
	exists, err := fs.BucketExists(bucket)
	if err != nil {
		return nil, err
	}
	if !exists {
		return nil, storageerrors.ErrBucketNotFound
	}

	return fs.loadMetadata(bucket, key)
}

// DeleteObject deletes an object
func (fs *LocalFS) DeleteObject(bucket, key string) error {
	if err := validateBucketName(bucket); err != nil {
		return err
	}
	if err := validateObjectKey(key); err != nil {
		return err
	}

	objectPath := fs.getObjectPath(bucket, key)
	metadataPath := fs.getMetadataPath(bucket, key)

	// Delete object file
	if err := os.Remove(objectPath); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("failed to delete object: %w", err)
	}

	// Delete metadata file
	if err := os.Remove(metadataPath); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("failed to delete metadata: %w", err)
	}

	// Clean up empty parent directories
	fs.cleanupEmptyDirs(bucket, key)

	return nil
}

// cleanupEmptyDirs removes empty parent directories after deleting an object
func (fs *LocalFS) cleanupEmptyDirs(bucket, key string) {
	// Get the parent directory of the object
	objectPath := fs.getObjectPath(bucket, key)
	dir := filepath.Dir(objectPath)
	bucketPath := fs.getBucketPath(bucket)

	// Walk up the directory tree and remove empty directories
	for dir != bucketPath && strings.HasPrefix(dir, bucketPath) {
		entries, err := os.ReadDir(dir)
		if err != nil || len(entries) > 0 {
			// Directory is not empty or error occurred, stop
			break
		}
		// Directory is empty, remove it
		if err := os.Remove(dir); err != nil {
			break
		}
		// Move to parent directory
		dir = filepath.Dir(dir)
	}
}

// ListObjects lists objects in a bucket with a given prefix
func (fs *LocalFS) ListObjects(bucket, prefix string) ([]ObjectInfo, error) {
	if err := validateBucketName(bucket); err != nil {
		return nil, err
	}

	// Check if bucket exists
	exists, err := fs.BucketExists(bucket)
	if err != nil {
		return nil, err
	}
	if !exists {
		return nil, storageerrors.ErrBucketNotFound
	}

	bucketPath := fs.getBucketPath(bucket)
	var objects []ObjectInfo

	err = filepath.Walk(bucketPath, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}

		// Skip directories and metadata files
		if info.IsDir() || strings.HasSuffix(path, metadataSuffix) {
			return nil
		}

		// Get relative path from bucket
		relPath, err := filepath.Rel(bucketPath, path)
		if err != nil {
			return err
		}

		// Check prefix
		if prefix != "" && !strings.HasPrefix(relPath, prefix) {
			return nil
		}

		// Load metadata
		metadata, err := fs.loadMetadata(bucket, relPath)
		if err != nil {
			// Skip objects without metadata
			return nil
		}

		objects = append(objects, ObjectInfo{
			Key:      relPath,
			Metadata: *metadata,
		})

		return nil
	})

	if err != nil {
		return nil, fmt.Errorf("failed to walk bucket: %w", err)
	}

	return objects, nil
}
