package meta

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode"

	storageerrors "github.com/kamijin-fanta/massive-storage/pkg/errors"
	"github.com/kamijin-fanta/massive-storage/pkg/storage/blob"
)

const (
	metadataSuffix = ".metadata.json"
)

// LocalFSMetaStore implements MetaStore interface using local filesystem
type LocalFSMetaStore struct {
	rootDir   string
	blobStore blob.BlobStore
}

// NewLocalFSMetaStore creates a new LocalFS meta store
func NewLocalFSMetaStore(rootDir string, blobStore blob.BlobStore) (*LocalFSMetaStore, error) {
	// Ensure root directory exists with secure permissions
	if err := os.MkdirAll(rootDir, 0o700); err != nil {
		return nil, fmt.Errorf("failed to create meta root directory: %w", err)
	}

	return &LocalFSMetaStore{
		rootDir:   rootDir,
		blobStore: blobStore,
	}, nil
}

// getBucketPath returns the filesystem path for a bucket
func (m *LocalFSMetaStore) getBucketPath(bucket string) string {
	path := filepath.Join(m.rootDir, bucket)
	// Ensure the resolved path is within rootDir
	absRoot, err := filepath.Abs(m.rootDir)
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

// getObjectMetaPath returns the filesystem path for object metadata
func (m *LocalFSMetaStore) getObjectMetaPath(bucket, key string) string {
	return filepath.Join(m.getBucketPath(bucket), "objects", key+metadataSuffix)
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
	if strings.HasPrefix(cleaned, "..") || strings.HasPrefix(cleaned, "/") {
		return storageerrors.ErrInvalidObjectKey
	}

	return nil
}

// CreateBucket creates a new bucket
func (m *LocalFSMetaStore) CreateBucket(ctx context.Context, bucket string) error {
	if err := validateBucketName(bucket); err != nil {
		return err
	}

	bucketPath := m.getBucketPath(bucket)

	// Check if bucket already exists
	if _, err := os.Stat(bucketPath); err == nil {
		return storageerrors.ErrBucketAlreadyExists
	}

	// Create bucket directory structure
	if err := os.MkdirAll(bucketPath, 0o700); err != nil {
		return fmt.Errorf("failed to create bucket: %w", err)
	}

	// Create objects directory
	objectsDir := filepath.Join(bucketPath, "objects")
	if err := os.MkdirAll(objectsDir, 0o700); err != nil {
		return fmt.Errorf("failed to create objects directory: %w", err)
	}

	// Save bucket metadata
	bucketMeta := struct {
		Name         string    `json:"name"`
		CreationDate time.Time `json:"creation_date"`
	}{
		Name:         bucket,
		CreationDate: time.Now().UTC(),
	}

	metaPath := filepath.Join(bucketPath, ".bucket.json")
	data, err := json.Marshal(bucketMeta)
	if err != nil {
		return fmt.Errorf("failed to marshal bucket metadata: %w", err)
	}

	if err := os.WriteFile(metaPath, data, 0o600); err != nil {
		return fmt.Errorf("failed to write bucket metadata: %w", err)
	}

	return nil
}

// DeleteBucket deletes a bucket
func (m *LocalFSMetaStore) DeleteBucket(ctx context.Context, bucket string) error {
	if err := validateBucketName(bucket); err != nil {
		return err
	}

	bucketPath := m.getBucketPath(bucket)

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

	// Check if bucket is empty
	objectsDir := filepath.Join(bucketPath, "objects")
	if entries, err := os.ReadDir(objectsDir); err == nil && len(entries) > 0 {
		return storageerrors.ErrBucketNotEmpty
	}

	// Delete bucket directory
	if err := os.RemoveAll(bucketPath); err != nil {
		return fmt.Errorf("failed to delete bucket: %w", err)
	}

	return nil
}

// ListBuckets lists all buckets
func (m *LocalFSMetaStore) ListBuckets(ctx context.Context) ([]BucketInfo, error) {
	entries, err := os.ReadDir(m.rootDir)
	if err != nil {
		return nil, fmt.Errorf("failed to read root directory: %w", err)
	}

	var buckets []BucketInfo
	for _, entry := range entries {
		if entry.IsDir() {
			metaPath := filepath.Join(m.rootDir, entry.Name(), ".bucket.json")
			data, err := os.ReadFile(metaPath)
			if err != nil {
				// Skip if no bucket metadata
				continue
			}

			var bucketMeta struct {
				Name         string    `json:"name"`
				CreationDate time.Time `json:"creation_date"`
			}
			if err := json.Unmarshal(data, &bucketMeta); err != nil {
				continue
			}

			buckets = append(buckets, BucketInfo{
				Name:         bucketMeta.Name,
				CreationDate: bucketMeta.CreationDate,
			})
		}
	}

	return buckets, nil
}

// BucketExists checks if a bucket exists
func (m *LocalFSMetaStore) BucketExists(ctx context.Context, bucket string) (bool, error) {
	if err := validateBucketName(bucket); err != nil {
		return false, err
	}

	bucketPath := m.getBucketPath(bucket)
	info, err := os.Stat(bucketPath)
	if os.IsNotExist(err) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("failed to stat bucket: %w", err)
	}

	return info.IsDir(), nil
}

// PutObject stores object metadata
func (m *LocalFSMetaStore) PutObject(ctx context.Context, bucket, key string, input PutObjectMetaInput) (*VersionInfo, error) {
	if err := validateBucketName(bucket); err != nil {
		return nil, err
	}
	if err := validateObjectKey(key); err != nil {
		return nil, err
	}

	// Check if bucket exists
	exists, err := m.BucketExists(ctx, bucket)
	if err != nil {
		return nil, err
	}
	if !exists {
		return nil, storageerrors.ErrBucketNotFound
	}

	// Get versioning status
	versioningStatus, err := m.GetBucketVersioning(ctx, bucket)
	if err != nil {
		return nil, err
	}

	// Generate version ID if versioning is enabled
	var versionID string
	if versioningStatus == VersioningEnabled {
		versionID, err = GenerateVersionID()
		if err != nil {
			return nil, fmt.Errorf("failed to generate version ID: %w", err)
		}
	} else {
		versionID = "null"
	}

	// Create object metadata
	objMeta := ObjectMeta{
		Key:            key,
		VersionID:      versionID,
		BlobLocator:    input.BlobLocator,
		ETag:           input.ETag,
		Size:           input.Size,
		ContentType:    input.ContentType,
		CustomMetadata: input.CustomMetadata,
		Checksums:      input.Checksums,
		LastModified:   time.Now().UTC(),
		IsDeleteMarker: false,
		IsLatest:       true,
	}

	// Save metadata
	metaPath := m.getObjectMetaPath(bucket, key)
	if err := os.MkdirAll(filepath.Dir(metaPath), 0o700); err != nil {
		return nil, fmt.Errorf("failed to create metadata directory: %w", err)
	}

	data, err := json.Marshal(objMeta)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal object metadata: %w", err)
	}

	if err := os.WriteFile(metaPath, data, 0o600); err != nil {
		return nil, fmt.Errorf("failed to write object metadata: %w", err)
	}

	// If versioning is enabled, also save version-specific metadata
	if versioningStatus == VersioningEnabled {
		versionPath := m.getVersionPath(bucket, key, versionID)
		if err := os.MkdirAll(filepath.Dir(versionPath), 0o700); err != nil {
			return nil, fmt.Errorf("failed to create version directory: %w", err)
		}

		if err := os.WriteFile(versionPath, data, 0o600); err != nil {
			return nil, fmt.Errorf("failed to write version metadata: %w", err)
		}
	}

	return &VersionInfo{
		VersionID:      versionID,
		IsLatest:       true,
		IsDeleteMarker: false,
	}, nil
}

// GetObject retrieves object metadata
func (m *LocalFSMetaStore) GetObject(ctx context.Context, bucket, key, versionID string) (*ObjectMeta, error) {
	if err := validateBucketName(bucket); err != nil {
		return nil, err
	}
	if err := validateObjectKey(key); err != nil {
		return nil, err
	}

	// Check if bucket exists
	exists, err := m.BucketExists(ctx, bucket)
	if err != nil {
		return nil, err
	}
	if !exists {
		return nil, storageerrors.ErrBucketNotFound
	}

	var metaPath string
	if versionID != "" && versionID != "null" {
		// Get specific version
		metaPath = m.getVersionPath(bucket, key, versionID)
	} else {
		// Get latest version
		metaPath = m.getObjectMetaPath(bucket, key)
	}

	data, err := os.ReadFile(metaPath)
	if os.IsNotExist(err) {
		return nil, storageerrors.ErrObjectNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("failed to read object metadata: %w", err)
	}

	var objMeta ObjectMeta
	if err := json.Unmarshal(data, &objMeta); err != nil {
		return nil, fmt.Errorf("failed to unmarshal object metadata: %w", err)
	}

	// Check if it's a delete marker
	if objMeta.IsDeleteMarker {
		return nil, storageerrors.ErrObjectNotFound
	}

	return &objMeta, nil
}

// HeadObject retrieves object metadata (same as GetObject for local implementation)
func (m *LocalFSMetaStore) HeadObject(ctx context.Context, bucket, key, versionID string) (*ObjectMeta, error) {
	return m.GetObject(ctx, bucket, key, versionID)
}

// DeleteObject deletes an object or creates a delete marker
func (m *LocalFSMetaStore) DeleteObject(ctx context.Context, bucket, key, versionID string) (*VersionInfo, error) {
	if err := validateBucketName(bucket); err != nil {
		return nil, err
	}
	if err := validateObjectKey(key); err != nil {
		return nil, err
	}

	// Get versioning status
	versioningStatus, err := m.GetBucketVersioning(ctx, bucket)
	if err != nil {
		return nil, err
	}

	if versioningStatus == VersioningEnabled && versionID == "" {
		// Create delete marker
		deleteMarkerID, err := GenerateVersionID()
		if err != nil {
			return nil, fmt.Errorf("failed to generate version ID: %w", err)
		}

		// Create delete marker metadata
		objMeta := ObjectMeta{
			Key:            key,
			VersionID:      deleteMarkerID,
			IsDeleteMarker: true,
			LastModified:   time.Now().UTC(),
			IsLatest:       true,
		}

		// Save delete marker as latest
		metaPath := m.getObjectMetaPath(bucket, key)
		if err := os.MkdirAll(filepath.Dir(metaPath), 0o700); err != nil {
			return nil, fmt.Errorf("failed to create metadata directory: %w", err)
		}

		data, err := json.Marshal(objMeta)
		if err != nil {
			return nil, fmt.Errorf("failed to marshal delete marker: %w", err)
		}

		if err := os.WriteFile(metaPath, data, 0o600); err != nil {
			return nil, fmt.Errorf("failed to write delete marker: %w", err)
		}

		// Also save version-specific delete marker
		versionPath := m.getVersionPath(bucket, key, deleteMarkerID)
		if err := os.MkdirAll(filepath.Dir(versionPath), 0o700); err != nil {
			return nil, fmt.Errorf("failed to create version directory: %w", err)
		}

		if err := os.WriteFile(versionPath, data, 0o600); err != nil {
			return nil, fmt.Errorf("failed to write version delete marker: %w", err)
		}

		return &VersionInfo{
			VersionID:      deleteMarkerID,
			IsLatest:       true,
			IsDeleteMarker: true,
		}, nil
	}

	if versionID != "" {
		// Permanently delete specific version
		versionPath := m.getVersionPath(bucket, key, versionID)
		if err := os.Remove(versionPath); err != nil && !os.IsNotExist(err) {
			return nil, fmt.Errorf("failed to delete version: %w", err)
		}

		return &VersionInfo{
			VersionID:      versionID,
			IsDeleteMarker: false,
		}, nil
	}

	// Non-versioned delete
	metaPath := m.getObjectMetaPath(bucket, key)
	if err := os.Remove(metaPath); err != nil && !os.IsNotExist(err) {
		return nil, fmt.Errorf("failed to delete object metadata: %w", err)
	}

	return &VersionInfo{VersionID: "null"}, nil
}

// ListObjectsV2 lists objects in a bucket
func (m *LocalFSMetaStore) ListObjectsV2(ctx context.Context, bucket string, opts ListObjectsV2Opts) (*ListObjectsV2Result, error) {
	if err := validateBucketName(bucket); err != nil {
		return nil, err
	}

	// Check if bucket exists
	exists, err := m.BucketExists(ctx, bucket)
	if err != nil {
		return nil, err
	}
	if !exists {
		return nil, storageerrors.ErrBucketNotFound
	}

	// Default maxKeys if not specified
	if opts.MaxKeys <= 0 {
		opts.MaxKeys = 1000
	}

	objectsDir := filepath.Join(m.getBucketPath(bucket), "objects")
	var objects []ObjectMeta
	var commonPrefixes []string
	commonPrefixMap := make(map[string]bool)

	// Walk objects directory
	err = filepath.Walk(objectsDir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return nil // Skip errors
		}

		if info.IsDir() || !strings.HasSuffix(path, metadataSuffix) {
			return nil
		}

		// Get relative path from objects directory
		relPath, err := filepath.Rel(objectsDir, path)
		if err != nil {
			return nil
		}

		// Remove metadata suffix to get key
		key := strings.TrimSuffix(relPath, metadataSuffix)
		key = filepath.ToSlash(key)

		// Apply prefix filter
		if opts.Prefix != "" && !strings.HasPrefix(key, opts.Prefix) {
			return nil
		}

		// Apply startAfter/continuation filter
		startKey := opts.StartAfter
		if opts.ContinuationToken != "" {
			startKey = opts.ContinuationToken // Simplified: use token as key
		}
		if startKey != "" && key <= startKey {
			return nil
		}

		// Handle delimiter (common prefixes)
		if opts.Delimiter != "" {
			// Find delimiter after prefix
			searchStart := len(opts.Prefix)
			delimPos := strings.Index(key[searchStart:], opts.Delimiter)
			if delimPos >= 0 {
				// This is a common prefix
				commonPrefix := key[:searchStart+delimPos+len(opts.Delimiter)]
				if !commonPrefixMap[commonPrefix] {
					commonPrefixMap[commonPrefix] = true
					commonPrefixes = append(commonPrefixes, commonPrefix)
				}
				return nil
			}
		}

		// Load object metadata
		data, err := os.ReadFile(path)
		if err != nil {
			return nil
		}

		var objMeta ObjectMeta
		if err := json.Unmarshal(data, &objMeta); err != nil {
			return nil
		}

		// Skip delete markers
		if objMeta.IsDeleteMarker {
			return nil
		}

		objects = append(objects, objMeta)
		return nil
	})

	if err != nil {
		return nil, fmt.Errorf("failed to walk objects directory: %w", err)
	}

	// Sort objects by key
	sort.Slice(objects, func(i, j int) bool {
		return objects[i].Key < objects[j].Key
	})

	// Sort common prefixes
	sort.Strings(commonPrefixes)

	// Apply maxKeys limit
	isTruncated := false
	var nextToken string

	totalCount := len(objects) + len(commonPrefixes)
	if totalCount > opts.MaxKeys {
		isTruncated = true
		if len(objects) > opts.MaxKeys {
			nextToken = objects[opts.MaxKeys-1].Key
			objects = objects[:opts.MaxKeys]
			commonPrefixes = nil
		} else {
			remaining := opts.MaxKeys - len(objects)
			if len(commonPrefixes) > remaining {
				nextToken = commonPrefixes[remaining-1]
				commonPrefixes = commonPrefixes[:remaining]
			}
		}
	}

	return &ListObjectsV2Result{
		Objects:               objects,
		CommonPrefixes:        commonPrefixes,
		IsTruncated:           isTruncated,
		NextContinuationToken: nextToken,
		KeyCount:              len(objects) + len(commonPrefixes),
	}, nil
}

// ListObjectVersions lists all versions of objects
func (m *LocalFSMetaStore) ListObjectVersions(ctx context.Context, bucket string, opts ListObjectVersionsOpts) (*ListObjectVersionsResult, error) {
	if err := validateBucketName(bucket); err != nil {
		return nil, err
	}

	// Check if bucket exists
	exists, err := m.BucketExists(ctx, bucket)
	if err != nil {
		return nil, err
	}
	if !exists {
		return nil, storageerrors.ErrBucketNotFound
	}

	// Default maxKeys if not specified
	if opts.MaxKeys <= 0 {
		opts.MaxKeys = 1000
	}

	versionsDir := filepath.Join(m.getBucketPath(bucket), "versions")
	var objects []ObjectMeta
	var deleteMarkers []VersionInfo

	// Walk versions directory
	err = filepath.Walk(versionsDir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return nil // Skip errors
		}

		if info.IsDir() || !strings.HasSuffix(path, ".json") {
			return nil
		}

		// Load version metadata
		data, err := os.ReadFile(path)
		if err != nil {
			return nil
		}

		var objMeta ObjectMeta
		if err := json.Unmarshal(data, &objMeta); err != nil {
			return nil
		}

		// Apply prefix filter
		if opts.Prefix != "" && !strings.HasPrefix(objMeta.Key, opts.Prefix) {
			return nil
		}

		if objMeta.IsDeleteMarker {
			deleteMarkers = append(deleteMarkers, VersionInfo{
				VersionID:      objMeta.VersionID,
				IsDeleteMarker: true,
				Key:            objMeta.Key,
				LastModified:   objMeta.LastModified,
			})
		} else {
			objects = append(objects, objMeta)
		}

		return nil
	})

	if err != nil {
		return nil, fmt.Errorf("failed to walk versions directory: %w", err)
	}

	// Sort by key and then by modification time (newest first)
	sort.Slice(objects, func(i, j int) bool {
		if objects[i].Key != objects[j].Key {
			return objects[i].Key < objects[j].Key
		}
		return objects[i].LastModified.After(objects[j].LastModified)
	})

	sort.Slice(deleteMarkers, func(i, j int) bool {
		if deleteMarkers[i].Key != deleteMarkers[j].Key {
			return deleteMarkers[i].Key < deleteMarkers[j].Key
		}
		return deleteMarkers[i].LastModified.After(deleteMarkers[j].LastModified)
	})

	// Apply pagination
	isTruncated := false
	if len(objects)+len(deleteMarkers) > opts.MaxKeys {
		isTruncated = true
		if len(objects) > opts.MaxKeys {
			objects = objects[:opts.MaxKeys]
			deleteMarkers = nil
		} else {
			remaining := opts.MaxKeys - len(objects)
			if len(deleteMarkers) > remaining {
				deleteMarkers = deleteMarkers[:remaining]
			}
		}
	}

	return &ListObjectVersionsResult{
		Objects:       objects,
		DeleteMarkers: deleteMarkers,
		IsTruncated:   isTruncated,
		KeyCount:      len(objects) + len(deleteMarkers),
	}, nil
}

// PutBucketVersioning sets the versioning state for a bucket
func (m *LocalFSMetaStore) PutBucketVersioning(ctx context.Context, bucket string, status VersioningStatus) error {
	if err := validateBucketName(bucket); err != nil {
		return err
	}

	bucketPath := m.getBucketPath(bucket)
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
	configPath := filepath.Join(bucketPath, ".versioning")
	data := []byte(status)
	if err := os.WriteFile(configPath, data, 0o600); err != nil {
		return fmt.Errorf("failed to write versioning config: %w", err)
	}

	return nil
}

// GetBucketVersioning retrieves the versioning state for a bucket
func (m *LocalFSMetaStore) GetBucketVersioning(ctx context.Context, bucket string) (VersioningStatus, error) {
	if err := validateBucketName(bucket); err != nil {
		return VersioningUnversioned, err
	}

	configPath := filepath.Join(m.getBucketPath(bucket), ".versioning")
	data, err := os.ReadFile(configPath)
	if os.IsNotExist(err) {
		return VersioningUnversioned, nil
	}
	if err != nil {
		return VersioningUnversioned, fmt.Errorf("failed to read versioning config: %w", err)
	}

	return VersioningStatus(data), nil
}

// Multipart upload operations

// generateUploadID generates a secure random upload ID
func generateUploadID() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("failed to generate upload ID: %w", err)
	}
	return fmt.Sprintf("%x-%x-%x-%x-%x",
		b[0:4], b[4:6], b[6:8], b[8:10], b[10:16]), nil
}

// InitiateMultipartUpload starts a new multipart upload session
func (m *LocalFSMetaStore) InitiateMultipartUpload(ctx context.Context, bucket, key string, metadata ObjectMetadata) (string, error) {
	if err := validateBucketName(bucket); err != nil {
		return "", err
	}
	if err := validateObjectKey(key); err != nil {
		return "", err
	}

	// Check if bucket exists
	exists, err := m.BucketExists(ctx, bucket)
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

	// Create session
	session := MultipartSessionInfo{
		UploadID:      uploadID,
		Bucket:        bucket,
		Key:           key,
		InitiatedTime: time.Now().UTC(),
		Metadata:      metadata,
	}

	// Save session
	sessionPath := m.getUploadSessionPath(bucket, uploadID)
	if err := os.MkdirAll(filepath.Dir(sessionPath), 0o700); err != nil {
		return "", fmt.Errorf("failed to create upload directory: %w", err)
	}

	data, err := json.Marshal(session)
	if err != nil {
		return "", fmt.Errorf("failed to marshal session: %w", err)
	}

	if err := os.WriteFile(sessionPath, data, 0o600); err != nil {
		return "", fmt.Errorf("failed to write session: %w", err)
	}

	return uploadID, nil
}

// ListMultipartParts lists uploaded parts
func (m *LocalFSMetaStore) ListMultipartParts(ctx context.Context, bucket, key, uploadID string, partNumberMarker int, maxParts int) ([]MultipartPartInfo, bool, error) {
	if err := validateBucketName(bucket); err != nil {
		return nil, false, err
	}
	if err := validateObjectKey(key); err != nil {
		return nil, false, err
	}

	// Check if session exists
	sessionPath := m.getUploadSessionPath(bucket, uploadID)
	if _, err := os.Stat(sessionPath); os.IsNotExist(err) {
		return nil, false, storageerrors.ErrNoSuchUpload
	}

	// Load parts
	partsDir := m.getUploadPartsDir(bucket, uploadID)
	entries, err := os.ReadDir(partsDir)
	if os.IsNotExist(err) {
		return []MultipartPartInfo{}, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("failed to read parts directory: %w", err)
	}

	var parts []MultipartPartInfo
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}

		partPath := filepath.Join(partsDir, entry.Name())
		data, err := os.ReadFile(partPath)
		if err != nil {
			continue
		}

		var part MultipartPartInfo
		if err := json.Unmarshal(data, &part); err != nil {
			continue
		}

		if part.PartNumber <= partNumberMarker {
			continue
		}

		parts = append(parts, part)
	}

	// Sort by part number
	sort.Slice(parts, func(i, j int) bool {
		return parts[i].PartNumber < parts[j].PartNumber
	})

	// Apply pagination
	isTruncated := false
	if maxParts > 0 && len(parts) > maxParts {
		parts = parts[:maxParts]
		isTruncated = true
	}

	return parts, isTruncated, nil
}

// PutMultipartPart stores a multipart part metadata
func (m *LocalFSMetaStore) PutMultipartPart(ctx context.Context, bucket, key, uploadID string, partNumber int, locator BlobLocator, etag string, size int64) error {
	if err := validateBucketName(bucket); err != nil {
		return err
	}
	if err := validateObjectKey(key); err != nil {
		return err
	}

	// Validate part number
	if partNumber < 1 || partNumber > 10000 {
		return storageerrors.ErrInvalidArgument
	}

	// Check if session exists
	sessionPath := m.getUploadSessionPath(bucket, uploadID)
	if _, err := os.Stat(sessionPath); os.IsNotExist(err) {
		return storageerrors.ErrNoSuchUpload
	}

	// Create part info
	partInfo := MultipartPartInfo{
		PartNumber:   partNumber,
		BlobLocator:  locator,
		ETag:         etag,
		Size:         size,
		LastModified: time.Now().UTC(),
	}

	// Save part metadata
	partPath := m.getUploadPartPath(bucket, uploadID, partNumber)
	if err := os.MkdirAll(filepath.Dir(partPath), 0o700); err != nil {
		return fmt.Errorf("failed to create parts directory: %w", err)
	}

	data, err := json.Marshal(partInfo)
	if err != nil {
		return fmt.Errorf("failed to marshal part info: %w", err)
	}

	if err := os.WriteFile(partPath, data, 0o600); err != nil {
		return fmt.Errorf("failed to write part metadata: %w", err)
	}

	return nil
}

// CompleteMultipartUpload completes a multipart upload
func (m *LocalFSMetaStore) CompleteMultipartUpload(ctx context.Context, bucket, key, uploadID string, parts []CompletedPart) (*VersionInfo, string, int64, error) {
	if err := validateBucketName(bucket); err != nil {
		return nil, "", 0, err
	}
	if err := validateObjectKey(key); err != nil {
		return nil, "", 0, err
	}

	// Load session
	sessionPath := m.getUploadSessionPath(bucket, uploadID)
	sessionData, err := os.ReadFile(sessionPath)
	if os.IsNotExist(err) {
		return nil, "", 0, storageerrors.ErrNoSuchUpload
	}
	if err != nil {
		return nil, "", 0, fmt.Errorf("failed to read session: %w", err)
	}

	var session MultipartSessionInfo
	if err := json.Unmarshal(sessionData, &session); err != nil {
		return nil, "", 0, fmt.Errorf("failed to unmarshal session: %w", err)
	}

	// Validate and load parts
	var partInfos []MultipartPartInfo
	var totalSize int64

	for _, part := range parts {
		partPath := m.getUploadPartPath(bucket, uploadID, part.PartNumber)
		partData, err := os.ReadFile(partPath)
		if os.IsNotExist(err) {
			return nil, "", 0, storageerrors.ErrInvalidPart
		}
		if err != nil {
			return nil, "", 0, fmt.Errorf("failed to read part metadata: %w", err)
		}

		var partInfo MultipartPartInfo
		if err := json.Unmarshal(partData, &partInfo); err != nil {
			return nil, "", 0, fmt.Errorf("failed to unmarshal part metadata: %w", err)
		}

		if partInfo.ETag != part.ETag {
			return nil, "", 0, storageerrors.ErrInvalidPart
		}

		partInfos = append(partInfos, partInfo)
		totalSize += partInfo.Size
	}

	// Concatenate all part blobs into a single blob
	var mergedBlob bytes.Buffer
	var oldBlobLocators []BlobLocator

	for _, partInfo := range partInfos {
		// Read part blob
		reader, err := m.blobStore.Get(ctx, partInfo.BlobLocator)
		if err != nil {
			return nil, "", 0, fmt.Errorf("failed to read part blob %s: %w", partInfo.BlobLocator, err)
		}

		// Copy to merged blob
		_, err = io.Copy(&mergedBlob, reader)
		reader.Close()
		if err != nil {
			return nil, "", 0, fmt.Errorf("failed to merge part blob: %w", err)
		}

		oldBlobLocators = append(oldBlobLocators, partInfo.BlobLocator)
	}

	// Upload merged blob
	mergedBlobLocator, _, err := m.blobStore.Put(ctx, &mergedBlob, totalSize, session.Metadata.ContentType)
	if err != nil {
		return nil, "", 0, fmt.Errorf("failed to upload merged blob: %w", err)
	}

	// Delete old part blobs (cleanup)
	for _, oldLocator := range oldBlobLocators {
		if err := m.blobStore.Delete(ctx, oldLocator); err != nil { //nolint:staticcheck // SA9003: best effort cleanup, error intentionally ignored
			// Best effort cleanup - log but don't fail the operation
			// In a production system, you might want to use a proper logger here
		}
	}

	// Get versioning status
	versioningStatus, err := m.GetBucketVersioning(ctx, bucket)
	if err != nil {
		return nil, "", 0, err
	}

	// Generate version ID if versioning is enabled
	versionID := "null"
	if versioningStatus == VersioningEnabled {
		versionID, err = GenerateVersionID()
		if err != nil {
			return nil, "", 0, fmt.Errorf("failed to generate version ID: %w", err)
		}
	}

	// Calculate composite ETag
	compositeETag := fmt.Sprintf("%s-%d", partInfos[0].ETag, len(partInfos))

	// Create object metadata
	objMeta := ObjectMeta{
		Key:            key,
		VersionID:      versionID,
		BlobLocator:    mergedBlobLocator,
		ETag:           compositeETag,
		Size:           totalSize,
		ContentType:    session.Metadata.ContentType,
		CustomMetadata: session.Metadata.CustomMetadata,
		Checksums:      session.Metadata.Checksums,
		LastModified:   time.Now().UTC(),
		IsDeleteMarker: false,
		IsLatest:       true,
	}

	// Save metadata
	metaPath := m.getObjectMetaPath(bucket, key)
	if err := os.MkdirAll(filepath.Dir(metaPath), 0o700); err != nil {
		return nil, "", 0, fmt.Errorf("failed to create metadata directory: %w", err)
	}

	data, err := json.Marshal(objMeta)
	if err != nil {
		return nil, "", 0, fmt.Errorf("failed to marshal object metadata: %w", err)
	}

	if err := os.WriteFile(metaPath, data, 0o600); err != nil {
		return nil, "", 0, fmt.Errorf("failed to write object metadata: %w", err)
	}

	// If versioning is enabled, also save version-specific metadata
	if versioningStatus == VersioningEnabled {
		versionPath := m.getVersionPath(bucket, key, versionID)
		if err := os.MkdirAll(filepath.Dir(versionPath), 0o700); err != nil {
			return nil, "", 0, fmt.Errorf("failed to create version directory: %w", err)
		}

		if err := os.WriteFile(versionPath, data, 0o600); err != nil {
			return nil, "", 0, fmt.Errorf("failed to write version metadata: %w", err)
		}
	}

	// Clean up multipart upload
	uploadsDir := filepath.Join(m.getBucketPath(bucket), "uploads", uploadID)
	os.RemoveAll(uploadsDir)

	return &VersionInfo{
		VersionID:      versionID,
		IsLatest:       true,
		IsDeleteMarker: false,
	}, compositeETag, totalSize, nil
}

// AbortMultipartUpload aborts a multipart upload
func (m *LocalFSMetaStore) AbortMultipartUpload(ctx context.Context, bucket, key, uploadID string) ([]BlobLocator, error) {
	if err := validateBucketName(bucket); err != nil {
		return nil, err
	}
	if err := validateObjectKey(key); err != nil {
		return nil, err
	}

	// Check if session exists
	sessionPath := m.getUploadSessionPath(bucket, uploadID)
	if _, err := os.Stat(sessionPath); os.IsNotExist(err) {
		return nil, storageerrors.ErrNoSuchUpload
	}

	// Collect blob locators for cleanup
	var blobLocators []BlobLocator
	partsDir := m.getUploadPartsDir(bucket, uploadID)
	entries, err := os.ReadDir(partsDir)
	if err == nil {
		for _, entry := range entries {
			if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
				continue
			}

			partPath := filepath.Join(partsDir, entry.Name())
			data, err := os.ReadFile(partPath)
			if err != nil {
				continue
			}

			var part MultipartPartInfo
			if err := json.Unmarshal(data, &part); err != nil {
				continue
			}

			blobLocators = append(blobLocators, part.BlobLocator)
		}
	}

	// Remove upload directory
	uploadsDir := filepath.Join(m.getBucketPath(bucket), "uploads", uploadID)
	if err := os.RemoveAll(uploadsDir); err != nil {
		return nil, fmt.Errorf("failed to remove upload: %w", err)
	}

	return blobLocators, nil
}

// GetObjectParts is a stub for LocalFS as it merges parts into a single file during completion.
func (s *LocalFSMetaStore) GetObjectParts(ctx context.Context, bucket, key, versionID string, byteOffset int64, limit int) ([]ObjectPartInfo, bool, error) {
	return nil, false, nil
}

// Helper methods for paths

func (m *LocalFSMetaStore) getVersionPath(bucket, key, versionID string) string {
	return filepath.Join(m.getBucketPath(bucket), "versions", key, versionID+".json")
}

func (m *LocalFSMetaStore) getUploadSessionPath(bucket, uploadID string) string {
	return filepath.Join(m.getBucketPath(bucket), "uploads", uploadID, "session.json")
}

func (m *LocalFSMetaStore) getUploadPartsDir(bucket, uploadID string) string {
	return filepath.Join(m.getBucketPath(bucket), "uploads", uploadID, "parts")
}

func (m *LocalFSMetaStore) getUploadPartPath(bucket, uploadID string, partNumber int) string {
	return filepath.Join(m.getUploadPartsDir(bucket, uploadID), fmt.Sprintf("part-%05d.json", partNumber))
}
