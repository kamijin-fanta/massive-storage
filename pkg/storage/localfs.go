package storage

import (
	"crypto/md5"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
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
	if err := os.MkdirAll(rootDir, 0o700); err != nil {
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
	absRoot, err := filepath.Abs(fs.rootDir)
	if err != nil {
		return ""
	}
	absPath, err := filepath.Abs(path)
	if err != nil {
		return ""
	}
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
	absRoot, err := filepath.Abs(fs.rootDir)
	if err != nil {
		return ""
	}
	absPath, err := filepath.Abs(path)
	if err != nil {
		return ""
	}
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
	if err := os.MkdirAll(bucketPath, 0o700); err != nil {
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
	if err := os.MkdirAll(filepath.Dir(metadataPath), 0o700); err != nil {
		return fmt.Errorf("failed to create metadata directory: %w", err)
	}

	data, err := json.Marshal(metadata)
	if err != nil {
		return fmt.Errorf("failed to marshal metadata: %w", err)
	}

	if err := os.WriteFile(metadataPath, data, 0o644); err != nil {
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
func (fs *LocalFS) PutObject(bucket, key string, data io.Reader, metadata ObjectMetadata) (*ObjectInfo, error) {
	if err := validateBucketName(bucket); err != nil {
		return nil, err
	}
	if err := validateObjectKey(key); err != nil {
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

	// Check versioning status
	versioningStatus, err := fs.GetBucketVersioning(bucket)
	if err != nil {
		return nil, err
	}

	// Generate version ID
	var versionID string
	if versioningStatus == VersioningEnabled {
		versionID, err = GenerateVersionID()
		if err != nil {
			return nil, fmt.Errorf("failed to generate version ID: %w", err)
		}
	} else {
		versionID = "null"
	}

	// Determine storage path (versioned or not)
	var versionDir string
	if versioningStatus == VersioningEnabled || versioningStatus == VersioningSuspended {
		// Store in .versions directory
		versionDir = fs.versionedObjectPath(bucket, key, versionID)
		if err := os.MkdirAll(versionDir, 0o700); err != nil {
			return nil, fmt.Errorf("failed to create version directory: %w", err)
		}
	}

	var objectPath string
	var tempDir string
	if versionDir != "" {
		objectPath = filepath.Join(versionDir, "data")
		tempDir = versionDir
	} else {
		objectPath = fs.getObjectPath(bucket, key)
		tempDir = filepath.Dir(objectPath)
		bucketPath := fs.getBucketPath(bucket)
		if tempDir != bucketPath {
			if err := os.MkdirAll(tempDir, 0o700); err != nil {
				return nil, fmt.Errorf("failed to create object directory: %w", err)
			}
		}
	}

	// Create temporary file
	tempFile, err := os.CreateTemp(tempDir, ".tmp-")
	if err != nil {
		return nil, fmt.Errorf("failed to create temp file: %w", err)
	}
	tempPath := tempFile.Name()
	defer os.Remove(tempPath) // Clean up temp file if something goes wrong

	// Calculate checksums while writing
	checksumCalc := checksum.NewCalculator("MD5", "CRC64NVME")
	multiWriter := io.MultiWriter(tempFile, checksumCalc)

	written, err := io.Copy(multiWriter, data)
	if err != nil {
		tempFile.Close()
		return nil, fmt.Errorf("failed to write object: %w", err)
	}

	if err := tempFile.Close(); err != nil {
		return nil, fmt.Errorf("failed to close temp file: %w", err)
	}

	// Update metadata
	metadata.Size = written
	metadata.ETag = checksumCalc.MD5Hex()
	metadata.LastModified = time.Now().UTC()

	if metadata.Checksums == nil {
		metadata.Checksums = &Checksums{}
	}
	metadata.Checksums.MD5 = checksumCalc.MD5Hex()
	metadata.Checksums.CRC64NVME = checksumCalc.CRC64NVMEBase64()

	// Save version metadata if versioning is enabled
	if versionDir != "" {
		vMeta := VersionMetadata{
			ContentType: metadata.ContentType,
			ETag:        metadata.ETag,
			Metadata:    metadata.CustomMetadata,
			VersionID:   versionID,
			Size:        metadata.Size,
		}
		metaJSON, err := json.Marshal(vMeta)
		if err != nil {
			return nil, fmt.Errorf("failed to marshal version metadata: %w", err)
		}
		metaPath := filepath.Join(versionDir, ".meta")
		if err := os.WriteFile(metaPath, metaJSON, 0o600); err != nil {
			return nil, fmt.Errorf("failed to write version metadata: %w", err)
		}
	} else {
		// Save regular metadata
		if err := fs.saveMetadata(bucket, key, metadata); err != nil {
			return nil, err
		}
	}

	// Move temp file to final location
	if err := os.Rename(tempPath, objectPath); err != nil {
		return nil, fmt.Errorf("failed to move object: %w", err)
	}

	// Update symlink for versioned objects
	if versionDir != "" {
		linkPath := fs.getObjectPath(bucket, key)
		// Remove old symlink if exists
		os.Remove(linkPath)
		// Create new symlink pointing to the version directory
		if err := os.Symlink(versionDir, linkPath); err != nil {
			return nil, fmt.Errorf("failed to create symlink: %w", err)
		}
	}

	return &ObjectInfo{
		Key:       key,
		Metadata:  metadata,
		VersionID: versionID,
		IsLatest:  true,
	}, nil
}

// GetObject retrieves an object (version-aware)
func (fs *LocalFS) GetObject(bucket, key string, versionID string) (io.ReadCloser, *ObjectMetadata, error) {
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

	// Check versioning status
	versioningStatus, err := fs.GetBucketVersioning(bucket)
	if err != nil {
		return nil, nil, err
	}

	var targetDir string

	// Determine which version to retrieve
	if versioningStatus == VersioningUnversioned && versionID == "" {
		// Non-versioned bucket - use regular path
		objectPath := fs.getObjectPath(bucket, key)
		metadata, err := fs.loadMetadata(bucket, key)
		if err != nil {
			return nil, nil, err
		}

		file, err := os.Open(objectPath)
		if os.IsNotExist(err) {
			return nil, nil, storageerrors.ErrObjectNotFound
		}
		if err != nil {
			return nil, nil, fmt.Errorf("failed to open object: %w", err)
		}

		return file, metadata, nil
	}

	// Versioned bucket
	if versionID == "" {
		// Get latest version via symlink
		linkPath := fs.getObjectPath(bucket, key)
		target, err := os.Readlink(linkPath)
		if err != nil {
			if os.IsNotExist(err) {
				return nil, nil, storageerrors.ErrObjectNotFound
			}
			return nil, nil, fmt.Errorf("failed to read symlink: %w", err)
		}
		targetDir = target
	} else {
		// Get specific version
		targetDir = fs.versionedObjectPath(bucket, key, versionID)
	}

	// Check if this is a delete marker
	dataPath := filepath.Join(targetDir, "data")
	if _, err := os.Stat(dataPath); os.IsNotExist(err) {
		// No data file means it's a delete marker
		return nil, nil, storageerrors.ErrObjectNotFound
	}

	// Load version metadata
	metaPath := filepath.Join(targetDir, ".meta")
	metaData, err := os.ReadFile(metaPath)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to read version metadata: %w", err)
	}

	var vMeta VersionMetadata
	if err := json.Unmarshal(metaData, &vMeta); err != nil {
		return nil, nil, fmt.Errorf("failed to unmarshal version metadata: %w", err)
	}

	// Open data file
	file, err := os.Open(dataPath)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to open object data: %w", err)
	}

	// Get file info for last modified time
	fileInfo, err := file.Stat()
	if err != nil {
		file.Close()
		return nil, nil, fmt.Errorf("failed to stat object: %w", err)
	}

	// Construct metadata
	metadata := &ObjectMetadata{
		ContentType:    vMeta.ContentType,
		ETag:           vMeta.ETag,
		Size:           vMeta.Size,
		LastModified:   fileInfo.ModTime().UTC(),
		CustomMetadata: vMeta.Metadata,
		VersionID:      vMeta.VersionID,
	}

	return file, metadata, nil
}

// rangeReadCloser combines io.LimitReader with Close
type rangeReadCloser struct {
	io.Reader
	io.Closer
}

// GetObjectRange retrieves a partial object content
// If rangeInfo is nil, returns the entire object (same as GetObject)
func (fs *LocalFS) GetObjectRange(bucket, key string, versionID string, rangeInfo *RangeInfo) (io.ReadCloser, *ObjectMetadata, error) {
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

	// Check versioning status
	versioningStatus, err := fs.GetBucketVersioning(bucket)
	if err != nil {
		return nil, nil, err
	}

	var dataPath string
	var metadata *ObjectMetadata

	// Determine which version to retrieve
	if versioningStatus == VersioningUnversioned && versionID == "" {
		// Non-versioned bucket - use regular path
		dataPath = fs.getObjectPath(bucket, key)
		metadata, err = fs.loadMetadata(bucket, key)
		if err != nil {
			return nil, nil, err
		}
	} else {
		// Versioned bucket
		var targetDir string
		if versionID == "" {
			// Get latest version via symlink
			linkPath := fs.getObjectPath(bucket, key)
			target, err := os.Readlink(linkPath)
			if err != nil {
				if os.IsNotExist(err) {
					return nil, nil, storageerrors.ErrObjectNotFound
				}
				return nil, nil, fmt.Errorf("failed to read symlink: %w", err)
			}
			targetDir = target
		} else {
			// Get specific version
			targetDir = fs.versionedObjectPath(bucket, key, versionID)
		}

		// Check if this is a delete marker
		dataPath = filepath.Join(targetDir, "data")
		if _, err := os.Stat(dataPath); os.IsNotExist(err) {
			// No data file means it's a delete marker
			return nil, nil, storageerrors.ErrObjectNotFound
		}

		// Load version metadata
		metaPath := filepath.Join(targetDir, ".meta")
		metaData, err := os.ReadFile(metaPath)
		if err != nil {
			return nil, nil, fmt.Errorf("failed to read version metadata: %w", err)
		}

		var vMeta VersionMetadata
		if err := json.Unmarshal(metaData, &vMeta); err != nil {
			return nil, nil, fmt.Errorf("failed to unmarshal version metadata: %w", err)
		}

		// Get file info for last modified time
		fileInfo, err := os.Stat(dataPath)
		if err != nil {
			return nil, nil, fmt.Errorf("failed to stat object: %w", err)
		}

		metadata = &ObjectMetadata{
			ContentType:    vMeta.ContentType,
			ETag:           vMeta.ETag,
			Size:           vMeta.Size,
			LastModified:   fileInfo.ModTime().UTC(),
			CustomMetadata: vMeta.Metadata,
			VersionID:      vMeta.VersionID,
		}
	}

	file, err := os.Open(dataPath)
	if os.IsNotExist(err) {
		return nil, nil, storageerrors.ErrObjectNotFound
	}
	if err != nil {
		return nil, nil, fmt.Errorf("failed to open object: %w", err)
	}

	// If no range specified, return entire object
	if rangeInfo == nil {
		return file, metadata, nil
	}

	// Validate range
	if rangeInfo.Start < 0 || rangeInfo.End >= metadata.Size || rangeInfo.Start > rangeInfo.End {
		file.Close()
		return nil, nil, storageerrors.ErrInvalidRange
	}

	// Seek to start position
	if _, err := file.Seek(rangeInfo.Start, io.SeekStart); err != nil {
		file.Close()
		return nil, nil, fmt.Errorf("failed to seek: %w", err)
	}

	// Create limited reader for the range
	rangeSize := rangeInfo.End - rangeInfo.Start + 1
	limitedReader := io.LimitReader(file, rangeSize)

	return &rangeReadCloser{
		Reader: limitedReader,
		Closer: file,
	}, metadata, nil
}

// HeadObject retrieves object metadata without the data
func (fs *LocalFS) HeadObject(bucket, key string, versionID string) (*ObjectMetadata, error) {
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

	// Check versioning status
	versioningStatus, err := fs.GetBucketVersioning(bucket)
	if err != nil {
		return nil, err
	}

	// Determine which version to retrieve
	if versioningStatus == VersioningUnversioned && versionID == "" {
		// Non-versioned bucket - use regular metadata
		return fs.loadMetadata(bucket, key)
	}

	// Versioned bucket
	var targetDir string
	if versionID == "" {
		// Get latest version via symlink
		linkPath := fs.getObjectPath(bucket, key)
		target, err := os.Readlink(linkPath)
		if err != nil {
			if os.IsNotExist(err) {
				return nil, storageerrors.ErrObjectNotFound
			}
			return nil, fmt.Errorf("failed to read symlink: %w", err)
		}
		targetDir = target
	} else {
		// Get specific version
		targetDir = fs.versionedObjectPath(bucket, key, versionID)
	}

	// Check if this is a delete marker
	dataPath := filepath.Join(targetDir, "data")
	if _, err := os.Stat(dataPath); os.IsNotExist(err) {
		// No data file means it's a delete marker
		return nil, storageerrors.ErrObjectNotFound
	}

	// Load version metadata
	metaPath := filepath.Join(targetDir, ".meta")
	metaData, err := os.ReadFile(metaPath)
	if err != nil {
		return nil, fmt.Errorf("failed to read version metadata: %w", err)
	}

	var vMeta VersionMetadata
	if err := json.Unmarshal(metaData, &vMeta); err != nil {
		return nil, fmt.Errorf("failed to unmarshal version metadata: %w", err)
	}

	// Get file info for last modified time
	fileInfo, err := os.Stat(dataPath)
	if err != nil {
		return nil, fmt.Errorf("failed to stat object: %w", err)
	}

	return &ObjectMetadata{
		ContentType:    vMeta.ContentType,
		ETag:           vMeta.ETag,
		Size:           vMeta.Size,
		LastModified:   fileInfo.ModTime().UTC(),
		CustomMetadata: vMeta.Metadata,
		VersionID:      vMeta.VersionID,
	}, nil
}

// DeleteObject deletes an object
func (fs *LocalFS) DeleteObject(bucket, key string, versionID string) (*VersionInfo, error) {
	if err := validateBucketName(bucket); err != nil {
		return nil, err
	}
	if err := validateObjectKey(key); err != nil {
		return nil, err
	}

	// Check versioning status
	versioningStatus, err := fs.GetBucketVersioning(bucket)
	if err != nil {
		return nil, err
	}

	if versioningStatus == VersioningEnabled && versionID == "" {
		// Create delete marker
		deleteMarkerID, err := GenerateVersionID()
		if err != nil {
			return nil, fmt.Errorf("failed to generate version ID: %w", err)
		}

		markerDir := fs.versionedObjectPath(bucket, key, deleteMarkerID)
		if err := os.MkdirAll(markerDir, 0o700); err != nil {
			return nil, fmt.Errorf("failed to create delete marker directory: %w", err)
		}

		// Create delete marker metadata (no data file)
		marker := DeleteMarkerMetadata{
			IsDeleteMarker: true,
			VersionID:      deleteMarkerID,
		}

		metaJSON, err := json.Marshal(marker)
		if err != nil {
			return nil, fmt.Errorf("failed to marshal delete marker metadata: %w", err)
		}

		metaPath := filepath.Join(markerDir, ".meta")
		if err := os.WriteFile(metaPath, metaJSON, 0o600); err != nil {
			return nil, fmt.Errorf("failed to write delete marker metadata: %w", err)
		}

		// Update symlink to point to delete marker
		linkPath := fs.getObjectPath(bucket, key)
		os.Remove(linkPath) // Remove old symlink
		if err := os.Symlink(markerDir, linkPath); err != nil {
			return nil, fmt.Errorf("failed to create symlink to delete marker: %w", err)
		}

		return &VersionInfo{
			VersionID:      deleteMarkerID,
			IsLatest:       true,
			IsDeleteMarker: true,
		}, nil
	}

	if versionID != "" {
		// Permanently delete specific version
		versionDir := fs.versionedObjectPath(bucket, key, versionID)

		// Check if version exists
		if _, err := os.Stat(versionDir); os.IsNotExist(err) {
			// Version doesn't exist, but S3 treats this as success
			return &VersionInfo{VersionID: versionID}, nil
		}

		// Remove the version directory
		if err := os.RemoveAll(versionDir); err != nil {
			return nil, fmt.Errorf("failed to delete version: %w", err)
		}

		// If this was the latest version (pointed to by symlink), we need to update the symlink
		// to point to the next most recent version, or remove it if no versions remain
		linkPath := fs.getObjectPath(bucket, key)
		if target, err := os.Readlink(linkPath); err == nil {
			if target == versionDir {
				// The deleted version was the latest, remove symlink for now
				// TODO: In a complete implementation, we should find the next version and update the symlink
				os.Remove(linkPath)
			}
		}

		return &VersionInfo{
			VersionID:      versionID,
			IsDeleteMarker: false,
		}, nil
	}

	// Non-versioned delete or versioning suspended
	objectPath := fs.getObjectPath(bucket, key)
	metadataPath := fs.getMetadataPath(bucket, key)

	// Delete object file
	if err := os.Remove(objectPath); err != nil && !os.IsNotExist(err) {
		return nil, fmt.Errorf("failed to delete object: %w", err)
	}

	// Delete metadata file
	if err := os.Remove(metadataPath); err != nil && !os.IsNotExist(err) {
		return nil, fmt.Errorf("failed to delete metadata: %w", err)
	}

	// Clean up empty parent directories
	fs.cleanupEmptyDirs(bucket, key)

	return &VersionInfo{VersionID: "null"}, nil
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

// ListObjects lists objects in a bucket with pagination support
// Returns: objects, isTruncated, error
func (fs *LocalFS) ListObjects(bucket, prefix, startAfter string, maxKeys int) ([]ObjectInfo, bool, error) {
	if err := validateBucketName(bucket); err != nil {
		return nil, false, err
	}

	// Check if bucket exists
	exists, err := fs.BucketExists(bucket)
	if err != nil {
		return nil, false, err
	}
	if !exists {
		return nil, false, storageerrors.ErrBucketNotFound
	}

	// Default maxKeys if not specified
	if maxKeys <= 0 {
		maxKeys = 1000
	}

	bucketPath := fs.getBucketPath(bucket)
	var objects []ObjectInfo
	isTruncated := false

	// Optimize search root based on prefix
	searchRoot := bucketPath
	if prefix != "" {
		// Check if prefix represents a directory
		prefixPath := filepath.Join(bucketPath, prefix)
		if info, err := os.Stat(prefixPath); err == nil && info.IsDir() {
			searchRoot = prefixPath
		} else {
			// Use parent directory of prefix
			prefixDir := filepath.Dir(prefix)
			if prefixDir != "." && prefixDir != "" {
				searchRoot = filepath.Join(bucketPath, prefixDir)
			}
		}
	}

	// Walk filesystem with streaming approach
	err = filepath.WalkDir(searchRoot, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			// Ignore errors and continue walking
			return nil
		}

		// Skip directories
		if d.IsDir() {
			return nil
		}

		// Skip internal files (.metadata.json, .versioning, .versions, .uploads, etc.)
		name := d.Name()
		if strings.HasPrefix(name, ".") {
			return nil
		}

		// Get relative path from bucket (this is the object key)
		relPath, err := filepath.Rel(bucketPath, path)
		if err != nil {
			return nil
		}

		// Normalize path separators to forward slashes (S3 uses forward slashes)
		relPath = filepath.ToSlash(relPath)

		// Skip if path is in special directories
		if strings.HasPrefix(relPath, ".versions/") ||
			strings.HasPrefix(relPath, ".uploads/") ||
			strings.Contains(relPath, "/.") {
			return nil
		}

		// Apply prefix filter
		if prefix != "" && !strings.HasPrefix(relPath, prefix) {
			return nil
		}

		// Apply startAfter filter
		if startAfter != "" && relPath <= startAfter {
			return nil
		}

		// Load metadata
		metadata, err := fs.loadMetadata(bucket, relPath)
		if err != nil {
			// Skip objects without metadata (may be internal files)
			return nil
		}

		objects = append(objects, ObjectInfo{
			Key:      relPath,
			Metadata: *metadata,
		})

		// Check if we've reached maxKeys
		if len(objects) >= maxKeys {
			isTruncated = true
			return filepath.SkipAll // Stop walking
		}

		return nil
	})

	if err != nil && err != filepath.SkipAll {
		return nil, false, fmt.Errorf("failed to walk bucket: %w", err)
	}

	// Sort objects by key (WalkDir order is not guaranteed to be sorted)
	sort.Slice(objects, func(i, j int) bool {
		return objects[i].Key < objects[j].Key
	})

	return objects, isTruncated, nil
}

// Multipart upload helper functions

// generateUploadID generates a secure random upload ID
func generateUploadID() (string, error) {
	// Generate 16 random bytes (128 bits)
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("failed to generate upload ID: %w", err)
	}
	// Format as UUID v4
	return fmt.Sprintf("%x-%x-%x-%x-%x",
		b[0:4], b[4:6], b[6:8], b[8:10], b[10:16]), nil
}

// validateUploadID validates an upload ID format
func validateUploadID(uploadID string) error {
	if uploadID == "" {
		return storageerrors.ErrInvalidArgument
	}
	// Allow only alphanumeric characters, hyphens, and tildes
	for _, r := range uploadID {
		if !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') ||
			(r >= '0' && r <= '9') || r == '-' || r == '~') {
			return storageerrors.ErrInvalidArgument
		}
	}
	return nil
}

// getUploadPath returns the filesystem path for a multipart upload session
func (fs *LocalFS) getUploadPath(bucket, uploadID string) string {
	return filepath.Join(fs.getBucketPath(bucket), ".uploads", uploadID)
}

// getUploadSessionPath returns the path to session.json
func (fs *LocalFS) getUploadSessionPath(bucket, uploadID string) string {
	return filepath.Join(fs.getUploadPath(bucket, uploadID), "session.json")
}

// getPartPath returns the filesystem path for a part
func (fs *LocalFS) getPartPath(bucket, uploadID string, partNumber int) string {
	return filepath.Join(fs.getUploadPath(bucket, uploadID), "parts", fmt.Sprintf("part-%05d", partNumber))
}

// getPartMetadataPath returns the path to part metadata
func (fs *LocalFS) getPartMetadataPath(bucket, uploadID string, partNumber int) string {
	return fs.getPartPath(bucket, uploadID, partNumber) + ".metadata.json"
}

// calculateMultipartETag calculates the ETag for a multipart upload
func calculateMultipartETag(parts []PartInfo) string {
	h := md5.New()
	for _, part := range parts {
		// Decode hex ETag to binary
		etag, err := hex.DecodeString(part.ETag)
		if err != nil {
			// If ETag is not valid hex, use it as-is
			h.Write([]byte(part.ETag))
		} else {
			h.Write(etag)
		}
	}
	hash := hex.EncodeToString(h.Sum(nil))
	return fmt.Sprintf("%s-%d", hash, len(parts))
}

// InitiateMultipartUpload starts a new multipart upload session
func (fs *LocalFS) InitiateMultipartUpload(bucket, key string, metadata ObjectMetadata) (string, error) {
	if err := validateBucketName(bucket); err != nil {
		return "", err
	}
	if err := validateObjectKey(key); err != nil {
		return "", err
	}

	// Check if bucket exists
	exists, err := fs.BucketExists(bucket)
	if err != nil {
		return "", err
	}
	if !exists {
		return "", storageerrors.ErrBucketNotFound
	}

	// Generate upload ID
	uploadID, err := generateUploadID()
	if err != nil {
		return "", err
	}

	// Create upload directory structure
	uploadPath := fs.getUploadPath(bucket, uploadID)
	partsPath := filepath.Join(uploadPath, "parts")
	if err := os.MkdirAll(partsPath, 0o700); err != nil {
		return "", fmt.Errorf("failed to create upload directory: %w", err)
	}

	// Create session metadata
	session := MultipartUploadSession{
		UploadID:      uploadID,
		Bucket:        bucket,
		Key:           key,
		InitiatedTime: time.Now().UTC(),
		Metadata:      metadata,
	}

	// Save session metadata
	sessionPath := fs.getUploadSessionPath(bucket, uploadID)
	data, err := json.Marshal(session)
	if err != nil {
		return "", fmt.Errorf("failed to marshal session: %w", err)
	}

	if err := os.WriteFile(sessionPath, data, 0o644); err != nil {
		return "", fmt.Errorf("failed to write session: %w", err)
	}

	return uploadID, nil
}

// UploadPart uploads a part for a multipart upload
func (fs *LocalFS) UploadPart(bucket, key, uploadID string, partNumber int, data io.Reader) (*PartInfo, error) {
	if err := validateBucketName(bucket); err != nil {
		return nil, err
	}
	if err := validateObjectKey(key); err != nil {
		return nil, err
	}
	if err := validateUploadID(uploadID); err != nil {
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

	// Validate part number (1-10000)
	if partNumber < 1 || partNumber > 10000 {
		return nil, storageerrors.ErrInvalidArgument
	}

	// Verify session exists
	sessionPath := fs.getUploadSessionPath(bucket, uploadID)
	if _, err := os.Stat(sessionPath); os.IsNotExist(err) {
		return nil, storageerrors.ErrNoSuchUpload
	}

	// Create part file
	partPath := fs.getPartPath(bucket, uploadID, partNumber)
	if err := os.MkdirAll(filepath.Dir(partPath), 0o700); err != nil {
		return nil, fmt.Errorf("failed to create part directory: %w", err)
	}

	// Create temporary file
	tempFile, err := os.CreateTemp(filepath.Dir(partPath), ".tmp-part-")
	if err != nil {
		return nil, fmt.Errorf("failed to create temp file: %w", err)
	}
	tempPath := tempFile.Name()
	defer os.Remove(tempPath)

	// Calculate checksums while writing
	checksumCalc := checksum.NewCalculator("MD5", "CRC64NVME")
	multiWriter := io.MultiWriter(tempFile, checksumCalc)

	written, err := io.Copy(multiWriter, data)
	if err != nil {
		tempFile.Close()
		return nil, fmt.Errorf("failed to write part: %w", err)
	}

	if err := tempFile.Close(); err != nil {
		return nil, fmt.Errorf("failed to close temp file: %w", err)
	}

	// Create part info
	partInfo := PartInfo{
		PartNumber:   partNumber,
		ETag:         checksumCalc.MD5Hex(),
		Size:         written,
		LastModified: time.Now().UTC(),
		Checksums: &Checksums{
			MD5:       checksumCalc.MD5Hex(),
			CRC64NVME: checksumCalc.CRC64NVMEBase64(),
		},
	}

	// Save part metadata
	metadataPath := fs.getPartMetadataPath(bucket, uploadID, partNumber)
	metadataData, err := json.Marshal(partInfo)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal part metadata: %w", err)
	}

	if err := os.WriteFile(metadataPath, metadataData, 0o644); err != nil {
		return nil, fmt.Errorf("failed to write part metadata: %w", err)
	}

	// Move temp file to final location
	if err := os.Rename(tempPath, partPath); err != nil {
		return nil, fmt.Errorf("failed to move part: %w", err)
	}

	return &partInfo, nil
}

// CompleteMultipartUpload completes a multipart upload
func (fs *LocalFS) CompleteMultipartUpload(bucket, key, uploadID string, parts []CompletedPart) (*ObjectInfo, error) {
	if err := validateBucketName(bucket); err != nil {
		return nil, err
	}
	if err := validateObjectKey(key); err != nil {
		return nil, err
	}
	if err := validateUploadID(uploadID); err != nil {
		return nil, err
	}

	// Load session
	sessionPath := fs.getUploadSessionPath(bucket, uploadID)
	sessionData, err := os.ReadFile(sessionPath)
	if os.IsNotExist(err) {
		return nil, storageerrors.ErrNoSuchUpload
	}
	if err != nil {
		return nil, fmt.Errorf("failed to read session: %w", err)
	}

	var session MultipartUploadSession
	if err := json.Unmarshal(sessionData, &session); err != nil {
		return nil, fmt.Errorf("failed to unmarshal session: %w", err)
	}

	// Validate parts are in order
	for i := 0; i < len(parts)-1; i++ {
		if parts[i].PartNumber >= parts[i+1].PartNumber {
			return nil, storageerrors.ErrInvalidPartOrder
		}
	}

	// Load and verify all parts
	var partInfos []PartInfo
	var totalSize int64
	for _, part := range parts {
		// Load part metadata
		metadataPath := fs.getPartMetadataPath(bucket, uploadID, part.PartNumber)
		metadataData, err := os.ReadFile(metadataPath)
		if os.IsNotExist(err) {
			return nil, storageerrors.ErrInvalidPart
		}
		if err != nil {
			return nil, fmt.Errorf("failed to read part metadata: %w", err)
		}

		var partInfo PartInfo
		if err := json.Unmarshal(metadataData, &partInfo); err != nil {
			return nil, fmt.Errorf("failed to unmarshal part metadata: %w", err)
		}

		// Verify ETag matches
		if partInfo.ETag != part.ETag {
			return nil, storageerrors.ErrInvalidPart
		}

		// Verify part file exists
		partPath := fs.getPartPath(bucket, uploadID, part.PartNumber)
		if _, err := os.Stat(partPath); os.IsNotExist(err) {
			return nil, storageerrors.ErrInvalidPart
		}

		partInfos = append(partInfos, partInfo)
		totalSize += partInfo.Size
	}

	// Validate part sizes (all except last must be >= 5MB)
	for i := 0; i < len(partInfos)-1; i++ {
		if partInfos[i].Size < 5*1024*1024 {
			return nil, storageerrors.ErrEntityTooSmall
		}
	}

	// Check versioning status
	versioningStatus, err := fs.GetBucketVersioning(bucket)
	if err != nil {
		return nil, err
	}

	// Generate version ID if versioning is enabled
	versionID := "null"
	if versioningStatus == VersioningEnabled {
		versionID, err = GenerateVersionID()
		if err != nil {
			return nil, fmt.Errorf("failed to generate version ID: %w", err)
		}
	}

	// Calculate multipart ETag
	multipartETag := calculateMultipartETag(partInfos)

	// Create object metadata
	metadata := session.Metadata
	metadata.ETag = multipartETag
	metadata.Size = totalSize
	metadata.LastModified = time.Now().UTC()

	var finalObjectPath string
	var finalDataPath string

	if versioningStatus == VersioningEnabled {
		// Versioned storage: save to .versions/{key}/{versionID}/
		versionDir := fs.versionedObjectPath(bucket, key, versionID)
		if err := os.MkdirAll(versionDir, 0o700); err != nil {
			return nil, fmt.Errorf("failed to create version directory: %w", err)
		}

		finalDataPath = filepath.Join(versionDir, "data")

		// Create temporary file for combining parts
		tempFile, err := os.CreateTemp(versionDir, ".tmp-")
		if err != nil {
			return nil, fmt.Errorf("failed to create temp file: %w", err)
		}
		tempPath := tempFile.Name()
		defer os.Remove(tempPath)

		// Combine parts
		for _, part := range parts {
			partPath := fs.getPartPath(bucket, uploadID, part.PartNumber)
			partFile, err := os.Open(partPath)
			if err != nil {
				tempFile.Close()
				return nil, fmt.Errorf("failed to open part: %w", err)
			}

			if _, err := io.Copy(tempFile, partFile); err != nil {
				partFile.Close()
				tempFile.Close()
				return nil, fmt.Errorf("failed to copy part: %w", err)
			}
			partFile.Close()
		}

		if err := tempFile.Close(); err != nil {
			return nil, fmt.Errorf("failed to close temp file: %w", err)
		}

		// Move temp file to final data location
		if err := os.Rename(tempPath, finalDataPath); err != nil {
			return nil, fmt.Errorf("failed to move object: %w", err)
		}

		// Save version metadata
		vMeta := VersionMetadata{
			ContentType: metadata.ContentType,
			ETag:        metadata.ETag,
			Size:        metadata.Size,
			Metadata:    metadata.CustomMetadata,
			VersionID:   versionID,
		}

		metaJSON, err := json.Marshal(vMeta)
		if err != nil {
			return nil, fmt.Errorf("failed to marshal version metadata: %w", err)
		}

		metaPath := filepath.Join(versionDir, ".meta")
		if err := os.WriteFile(metaPath, metaJSON, 0o600); err != nil {
			return nil, fmt.Errorf("failed to write version metadata: %w", err)
		}

		// Update symlink to point to the new version
		linkPath := fs.getObjectPath(bucket, key)
		os.Remove(linkPath) // Remove old symlink if exists
		if err := os.Symlink(versionDir, linkPath); err != nil {
			return nil, fmt.Errorf("failed to create symlink: %w", err)
		}
	} else {
		// Non-versioned storage: save to regular path
		finalObjectPath = fs.getObjectPath(bucket, key)
		if err := os.MkdirAll(filepath.Dir(finalObjectPath), 0o700); err != nil {
			return nil, fmt.Errorf("failed to create object directory: %w", err)
		}

		// Create temporary file for combining parts
		tempFile, err := os.CreateTemp(filepath.Dir(finalObjectPath), ".tmp-")
		if err != nil {
			return nil, fmt.Errorf("failed to create temp file: %w", err)
		}
		tempPath := tempFile.Name()
		defer os.Remove(tempPath)

		// Combine parts
		for _, part := range parts {
			partPath := fs.getPartPath(bucket, uploadID, part.PartNumber)
			partFile, err := os.Open(partPath)
			if err != nil {
				tempFile.Close()
				return nil, fmt.Errorf("failed to open part: %w", err)
			}

			if _, err := io.Copy(tempFile, partFile); err != nil {
				partFile.Close()
				tempFile.Close()
				return nil, fmt.Errorf("failed to copy part: %w", err)
			}
			partFile.Close()
		}

		if err := tempFile.Close(); err != nil {
			return nil, fmt.Errorf("failed to close temp file: %w", err)
		}

		// Move temp file to final location
		if err := os.Rename(tempPath, finalObjectPath); err != nil {
			return nil, fmt.Errorf("failed to move object: %w", err)
		}

		// Save object metadata
		if err := fs.saveMetadata(bucket, key, metadata); err != nil {
			return nil, err
		}
	}

	// Clean up multipart upload
	uploadPath := fs.getUploadPath(bucket, uploadID)
	os.RemoveAll(uploadPath)

	return &ObjectInfo{
		Key:       key,
		Metadata:  metadata,
		VersionID: versionID,
		IsLatest:  true,
	}, nil
}

// AbortMultipartUpload aborts a multipart upload
func (fs *LocalFS) AbortMultipartUpload(bucket, key, uploadID string) error {
	if err := validateBucketName(bucket); err != nil {
		return err
	}
	if err := validateObjectKey(key); err != nil {
		return err
	}
	if err := validateUploadID(uploadID); err != nil {
		return err
	}

	// Check if session exists
	sessionPath := fs.getUploadSessionPath(bucket, uploadID)
	if _, err := os.Stat(sessionPath); os.IsNotExist(err) {
		return storageerrors.ErrNoSuchUpload
	}

	// Remove upload directory
	uploadPath := fs.getUploadPath(bucket, uploadID)
	if err := os.RemoveAll(uploadPath); err != nil {
		return fmt.Errorf("failed to remove upload: %w", err)
	}

	return nil
}

// ListParts lists uploaded parts for a multipart upload
func (fs *LocalFS) ListParts(bucket, key, uploadID string, partNumberMarker int, maxParts int) ([]PartInfo, bool, error) {
	if err := validateBucketName(bucket); err != nil {
		return nil, false, err
	}
	if err := validateObjectKey(key); err != nil {
		return nil, false, err
	}
	if err := validateUploadID(uploadID); err != nil {
		return nil, false, err
	}

	// Check if bucket exists
	exists, err := fs.BucketExists(bucket)
	if err != nil {
		return nil, false, err
	}
	if !exists {
		return nil, false, storageerrors.ErrBucketNotFound
	}

	// Verify session exists
	sessionPath := fs.getUploadSessionPath(bucket, uploadID)
	if _, err := os.Stat(sessionPath); os.IsNotExist(err) {
		return nil, false, storageerrors.ErrNoSuchUpload
	}

	// Get parts directory
	partsDir := filepath.Join(fs.getUploadPath(bucket, uploadID), "parts")
	if _, err := os.Stat(partsDir); os.IsNotExist(err) {
		// No parts uploaded yet
		return []PartInfo{}, false, nil
	}

	// Read parts directory
	entries, err := os.ReadDir(partsDir)
	if err != nil {
		return nil, false, fmt.Errorf("failed to read parts directory: %w", err)
	}

	// Collect part metadata
	var parts []PartInfo
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}

		// Only process metadata files
		if !strings.HasSuffix(entry.Name(), ".metadata.json") {
			continue
		}

		// Load part metadata
		metadataPath := filepath.Join(partsDir, entry.Name())
		metadataData, err := os.ReadFile(metadataPath)
		if err != nil {
			continue
		}

		var partInfo PartInfo
		if err := json.Unmarshal(metadataData, &partInfo); err != nil {
			continue
		}

		// Filter by part number marker
		if partInfo.PartNumber <= partNumberMarker {
			continue
		}

		parts = append(parts, partInfo)
	}

	// Sort by part number
	// Sort parts by part number
	for i := 0; i < len(parts); i++ {
		for j := i + 1; j < len(parts); j++ {
			if parts[i].PartNumber > parts[j].PartNumber {
				parts[i], parts[j] = parts[j], parts[i]
			}
		}
	}

	// Apply pagination
	isTruncated := false
	if len(parts) > maxParts {
		parts = parts[:maxParts]
		isTruncated = true
	}

	return parts, isTruncated, nil
}

// CopyObject copies an object within the same bucket or across buckets
func (fs *LocalFS) CopyObject(srcBucket, srcKey, destBucket, destKey string, opts *CopyObjectOptions) (*ObjectMetadata, error) {
	// Validate source
	if err := validateBucketName(srcBucket); err != nil {
		return nil, err
	}
	if err := validateObjectKey(srcKey); err != nil {
		return nil, err
	}

	// Validate destination
	if err := validateBucketName(destBucket); err != nil {
		return nil, err
	}
	if err := validateObjectKey(destKey); err != nil {
		return nil, err
	}

	// Check if source bucket exists
	srcExists, err := fs.BucketExists(srcBucket)
	if err != nil {
		return nil, err
	}
	if !srcExists {
		return nil, storageerrors.ErrBucketNotFound
	}

	// Check if destination bucket exists
	destExists, err := fs.BucketExists(destBucket)
	if err != nil {
		return nil, err
	}
	if !destExists {
		return nil, storageerrors.ErrBucketNotFound
	}

	// Load source metadata (this also checks if source object exists)
	srcMetadata, err := fs.loadMetadata(srcBucket, srcKey)
	if err != nil {
		return nil, err
	}

	// Check if source object file exists
	srcPath := fs.getObjectPath(srcBucket, srcKey)
	srcStat, err := os.Stat(srcPath)
	if os.IsNotExist(err) {
		return nil, storageerrors.ErrObjectNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("failed to stat source object: %w", err)
	}
	if srcStat.IsDir() {
		return nil, storageerrors.ErrObjectNotFound
	}

	// Prepare destination path
	destPath := fs.getObjectPath(destBucket, destKey)
	destDir := filepath.Dir(destPath)
	bucketPath := fs.getBucketPath(destBucket)

	// Create destination directory if needed
	if destDir != bucketPath {
		if err := os.MkdirAll(destDir, 0o700); err != nil {
			return nil, fmt.Errorf("failed to create destination directory: %w", err)
		}
	}

	// Open source file
	srcFile, err := os.Open(srcPath)
	if err != nil {
		return nil, fmt.Errorf("failed to open source object: %w", err)
	}
	defer srcFile.Close()

	// Create temporary file for destination
	tempFile, err := os.CreateTemp(filepath.Dir(destPath), ".tmp-")
	if err != nil {
		return nil, fmt.Errorf("failed to create temp file: %w", err)
	}
	tempPath := tempFile.Name()
	defer os.Remove(tempPath)

	// Calculate checksum while copying
	hash := md5.New()
	multiWriter := io.MultiWriter(tempFile, hash)

	written, err := io.Copy(multiWriter, srcFile)
	if err != nil {
		tempFile.Close()
		return nil, fmt.Errorf("failed to copy object: %w", err)
	}

	if err := tempFile.Close(); err != nil {
		return nil, fmt.Errorf("failed to close temp file: %w", err)
	}

	// Prepare destination metadata
	var destMetadata ObjectMetadata

	if opts != nil && opts.MetadataDirective == "REPLACE" {
		// Replace metadata with new values
		destMetadata.ContentType = opts.ContentType
		destMetadata.CustomMetadata = opts.Metadata
		// Note: Size, ETag, LastModified will be set below
	} else {
		// Copy metadata from source (default behavior)
		destMetadata = *srcMetadata
		// Note: Size, ETag, LastModified will be overwritten below
	}

	// Update destination metadata with actual values
	destMetadata.Size = written
	destMetadata.ETag = hex.EncodeToString(hash.Sum(nil))
	destMetadata.LastModified = time.Now().UTC()

	// Update checksums
	if destMetadata.Checksums == nil {
		destMetadata.Checksums = &Checksums{}
	}
	destMetadata.Checksums.MD5 = destMetadata.ETag

	// Save destination metadata
	if err := fs.saveMetadata(destBucket, destKey, destMetadata); err != nil {
		return nil, err
	}

	// Atomically move temp file to destination
	if err := os.Rename(tempPath, destPath); err != nil {
		return nil, fmt.Errorf("failed to move object: %w", err)
	}

	return &destMetadata, nil
}

// Versioning-related helper methods

// versioningConfigPath returns the path to the versioning configuration file
func (fs *LocalFS) versioningConfigPath(bucket string) string {
	return filepath.Join(fs.getBucketPath(bucket), ".versioning")
}

// versionedObjectDir returns the directory path for versioned objects
func (fs *LocalFS) versionedObjectDir(bucket, key string) string {
	return filepath.Join(fs.getBucketPath(bucket), ".versions", key)
}

// versionedObjectPath returns the directory path for a specific version
func (fs *LocalFS) versionedObjectPath(bucket, key, versionID string) string {
	return filepath.Join(fs.versionedObjectDir(bucket, key), versionID)
}

// PutBucketVersioning sets the versioning state for a bucket
func (fs *LocalFS) PutBucketVersioning(bucket string, status VersioningStatus) error {
	if err := validateBucketName(bucket); err != nil {
		return err
	}

	bucketPath := fs.getBucketPath(bucket)
	if bucketPath == "" {
		return storageerrors.ErrInvalidBucketName
	}

	// Check if bucket exists
	if _, err := os.Stat(bucketPath); os.IsNotExist(err) {
		return storageerrors.ErrBucketNotFound
	}

	// Validate status
	if status != VersioningEnabled && status != VersioningSuspended {
		return fmt.Errorf("invalid versioning status: %s", status)
	}

	// Save versioning configuration
	configPath := fs.versioningConfigPath(bucket)
	data := []byte(status)
	if err := os.WriteFile(configPath, data, 0o600); err != nil {
		return fmt.Errorf("failed to write versioning config: %w", err)
	}

	return nil
}

// GetBucketVersioning retrieves the versioning state for a bucket
func (fs *LocalFS) GetBucketVersioning(bucket string) (VersioningStatus, error) {
	if err := validateBucketName(bucket); err != nil {
		return VersioningUnversioned, err
	}

	configPath := fs.versioningConfigPath(bucket)
	data, err := os.ReadFile(configPath)
	if os.IsNotExist(err) {
		// No versioning configured, return default (unversioned)
		return VersioningUnversioned, nil
	}
	if err != nil {
		return VersioningUnversioned, fmt.Errorf("failed to read versioning config: %w", err)
	}

	return VersioningStatus(data), nil
}

// getLatestVersion returns the version ID of the latest version by following the symlink
//
//nolint:unused // Reserved for future use
func (fs *LocalFS) getLatestVersion(bucket, key string) (versionID string, isDeleteMarker bool, err error) {
	linkPath := fs.getObjectPath(bucket, key)
	target, err := os.Readlink(linkPath)
	if err != nil {
		return "", false, err
	}

	// Extract version ID from the symlink target
	versionID = filepath.Base(target)

	// Check if data file exists to determine if it's a delete marker
	dataPath := filepath.Join(target, "data")
	if _, err := os.Stat(dataPath); os.IsNotExist(err) {
		// No data file means it's a delete marker
		return versionID, true, nil
	}

	return versionID, false, nil
}

// versionEntry represents a version for sorting
type versionEntry struct {
	key            string
	versionID      string
	isDeleteMarker bool
	lastModified   time.Time
	objectInfo     *ObjectInfo
	deleteInfo     *VersionInfo
}

// ListObjectVersions lists all versions of objects in a bucket
func (fs *LocalFS) ListObjectVersions(bucket, prefix, keyMarker, versionIDMarker string, maxKeys int) ([]ObjectInfo, []VersionInfo, bool, error) {
	if err := validateBucketName(bucket); err != nil {
		return nil, nil, false, err
	}

	versionsDir := filepath.Join(fs.getBucketPath(bucket), ".versions")

	// Collect all versions
	var entries []versionEntry

	// Check if .versions directory exists
	if _, err := os.Stat(versionsDir); os.IsNotExist(err) {
		// No versions yet
		return []ObjectInfo{}, []VersionInfo{}, false, nil
	}

	// Walk through the .versions directory
	err := filepath.Walk(versionsDir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return nil // Skip errors
		}

		if !info.IsDir() {
			return nil // Skip files
		}

		// Check if this is a version directory (contains .meta)
		metaPath := filepath.Join(path, ".meta")
		if _, err := os.Stat(metaPath); err != nil {
			return nil // No .meta file, skip
		}

		// Extract key and version ID from path
		rel, err := filepath.Rel(versionsDir, path)
		if err != nil {
			return nil // Skip if we can't get relative path
		}
		parts := strings.Split(rel, string(filepath.Separator))
		if len(parts) < 2 {
			return nil
		}

		key := strings.Join(parts[:len(parts)-1], "/")
		versionID := parts[len(parts)-1]

		// Apply prefix filter
		if prefix != "" && !strings.HasPrefix(key, prefix) {
			return nil
		}

		// Read metadata
		metaData, err := os.ReadFile(metaPath)
		if err != nil {
			return nil
		}

		// Use .meta file's modification time for accurate version ordering
		metaInfo, err := os.Stat(metaPath)
		if err != nil {
			return nil
		}

		// Check if data file exists to determine if it's a delete marker
		dataPath := filepath.Join(path, "data")
		_, dataErr := os.Stat(dataPath)
		isDeleteMarker := os.IsNotExist(dataErr)

		entry := versionEntry{
			key:            key,
			versionID:      versionID,
			isDeleteMarker: isDeleteMarker,
			lastModified:   metaInfo.ModTime().UTC(),
		}

		if isDeleteMarker {
			// This is a delete marker
			var dmMeta DeleteMarkerMetadata
			if err := json.Unmarshal(metaData, &dmMeta); err != nil {
				return nil
			}

			entry.deleteInfo = &VersionInfo{
				VersionID:      versionID,
				IsDeleteMarker: true,
				Key:            key,
				LastModified:   metaInfo.ModTime().UTC(),
			}
		} else {
			// This is a regular version
			var vMeta VersionMetadata
			if err := json.Unmarshal(metaData, &vMeta); err != nil {
				return nil
			}

			entry.objectInfo = &ObjectInfo{
				Key:       key,
				VersionID: versionID,
				Metadata: ObjectMetadata{
					Size:         vMeta.Size,
					ETag:         vMeta.ETag,
					ContentType:  vMeta.ContentType,
					LastModified: metaInfo.ModTime().UTC(),
				},
			}
		}

		entries = append(entries, entry)
		return nil
	})

	if err != nil {
		return nil, nil, false, err
	}

	// Sort entries: first by key (ascending), then by lastModified (descending - newest first)
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].key != entries[j].key {
			return entries[i].key < entries[j].key
		}
		return entries[i].lastModified.After(entries[j].lastModified)
	})

	// Determine IsLatest for each key by following the symlinks
	// (more reliable than timestamps which can be identical in rapid operations)
	latestVersions := make(map[string]string)
	for _, entry := range entries {
		if _, exists := latestVersions[entry.key]; !exists {
			// Check what the symlink points to for this key
			linkPath := fs.getObjectPath(bucket, entry.key)
			if target, err := os.Readlink(linkPath); err == nil {
				// Extract version ID from symlink target
				versionID := filepath.Base(target)
				latestVersions[entry.key] = versionID
			} else {
				// No symlink exists, fall back to first entry (newest by timestamp)
				latestVersions[entry.key] = entry.versionID
			}
		}
	}

	// Apply pagination (keyMarker and versionIDMarker)
	var filteredEntries []versionEntry
	skipUntilAfterMarker := keyMarker != "" || versionIDMarker != ""

	for _, entry := range entries {
		if skipUntilAfterMarker {
			// Skip entries until we pass the marker
			if entry.key < keyMarker {
				continue
			}
			if entry.key == keyMarker && versionIDMarker != "" && entry.versionID <= versionIDMarker {
				continue
			}
			skipUntilAfterMarker = false
		}

		filteredEntries = append(filteredEntries, entry)
	}

	// Apply maxKeys limit
	isTruncated := false
	if maxKeys > 0 && len(filteredEntries) > maxKeys {
		filteredEntries = filteredEntries[:maxKeys]
		isTruncated = true
	}

	// Build result lists
	var objects []ObjectInfo
	var deleteMarkers []VersionInfo

	for _, entry := range filteredEntries {
		isLatest := latestVersions[entry.key] == entry.versionID

		if entry.isDeleteMarker {
			entry.deleteInfo.IsLatest = isLatest
			deleteMarkers = append(deleteMarkers, *entry.deleteInfo)
		} else {
			entry.objectInfo.IsLatest = isLatest
			objects = append(objects, *entry.objectInfo)
		}
	}

	return objects, deleteMarkers, isTruncated, nil
}
