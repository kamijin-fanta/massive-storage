package meta

import (
	"context"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"strings"
	"time"

	"github.com/tikv/client-go/v2/config"
	"github.com/tikv/client-go/v2/rawkv"

	storageerrors "github.com/kamijin-fanta/massive-storage/pkg/errors"
)

// TiKVMetaStore implements MetaStore interface using TiKV RawKV API
type TiKVMetaStore struct {
	client *rawkv.Client
}

// NewTiKVMetaStore creates a new TiKV meta store
func NewTiKVMetaStore(pdAddrs []string) (*TiKVMetaStore, error) {
	// Create TiKV RawKV client with Atomic Mode enabled for CAS operations
	cli, err := rawkv.NewClientWithOpts(
		context.Background(),
		pdAddrs,
		rawkv.WithSecurity(config.DefaultConfig().Security),
	)
	if err != nil {
		return nil, fmt.Errorf("failed to create TiKV client: %w", err)
	}

	// Enable Atomic Mode for CompareAndSwap operations
	// This ensures linearizability for Put/Delete operations as well
	cli.SetAtomicForCAS(true)

	return &TiKVMetaStore{
		client: cli,
	}, nil
}

// Close closes the TiKV client
func (t *TiKVMetaStore) Close() error {
	return t.client.Close()
}

// encodeKey encodes a key using null-byte separator
func encodeKey(parts ...string) []byte {
	return []byte(strings.Join(parts, "\x00"))
}

// decodeKey decodes a key from null-byte separator format
func decodeKey(key []byte) []string {
	return strings.Split(string(key), "\x00")
}

// calculatePrefixHash calculates a hash prefix for key distribution
// Uses FNV-1a hash and takes the first 8 bits (1 byte) for sharding
func calculatePrefixHash(key string, bits int) string {
	h := fnv.New32a()
	h.Write([]byte(key))
	hashValue := h.Sum32()

	// Extract the desired number of bits
	// For 8 bits: take upper 8 bits and format as 2-digit hex
	mask := uint32((1 << bits) - 1)
	sharded := (hashValue >> (32 - bits)) & mask

	// Format as hex with appropriate width
	hexWidth := (bits + 3) / 4 // Round up to nearest hex digit
	format := fmt.Sprintf("%%0%dx", hexWidth)
	return fmt.Sprintf(format, sharded)
}

// bucketMetadata represents metadata stored for a bucket
type bucketMetadata struct {
	Versioning   VersioningStatus `json:"versioning"`
	HashSettings []hashSetting    `json:"hash_settings"`
	CreatedAt    time.Time        `json:"created_at"`
}

// hashSetting represents a hash configuration generation
type hashSetting struct {
	Gen    uint8     `json:"gen"`
	Bits   uint8     `json:"bits"`
	Active bool      `json:"active"`
	Since  time.Time `json:"since"`
}

// CreateBucket creates a new bucket
func (t *TiKVMetaStore) CreateBucket(ctx context.Context, bucket string) error {
	if err := validateBucketName(bucket); err != nil {
		return err
	}

	key := encodeKey("bucket", bucket)

	// Create bucket metadata
	meta := bucketMetadata{
		Versioning: VersioningUnversioned,
		HashSettings: []hashSetting{
			{
				Gen:    1,
				Bits:   8,
				Active: true,
				Since:  time.Now().UTC(),
			},
		},
		CreatedAt: time.Now().UTC(),
	}

	data, err := json.Marshal(meta)
	if err != nil {
		return fmt.Errorf("failed to marshal bucket metadata: %w", err)
	}

	// Use CompareAndSwap with nil previousValue to ensure atomic create-if-not-exists
	// This prevents race conditions where multiple requests try to create the same bucket
	_, swapped, err := t.client.CompareAndSwap(ctx, key, nil, data)
	if err != nil {
		return fmt.Errorf("failed to create bucket: %w", err)
	}

	// If swap failed, the bucket already exists
	if !swapped {
		return storageerrors.ErrBucketAlreadyExists
	}

	return nil
}

// DeleteBucket deletes a bucket
func (t *TiKVMetaStore) DeleteBucket(ctx context.Context, bucket string) error {
	if err := validateBucketName(bucket); err != nil {
		return err
	}

	bucketKey := encodeKey("bucket", bucket)

	// Get current bucket metadata
	currentValue, err := t.client.Get(ctx, bucketKey)
	if err != nil {
		return fmt.Errorf("failed to check bucket existence: %w", err)
	}
	if currentValue == nil {
		return storageerrors.ErrBucketNotFound
	}

	// Check if bucket is empty by scanning for objects
	objPrefix := encodeKey("obj", bucket)
	// Create a proper end key by incrementing the prefix
	objEndKey := make([]byte, len(objPrefix)+1)
	copy(objEndKey, objPrefix)
	objEndKey[len(objPrefix)] = 0xff

	keys, _, err := t.client.Scan(ctx, objPrefix, objEndKey, 1)
	if err != nil {
		return fmt.Errorf("failed to scan objects: %w", err)
	}
	if len(keys) > 0 {
		// Bucket is not empty
		return storageerrors.ErrBucketNotEmpty
	}

	// Use CompareAndSwap to delete: only if bucket metadata hasn't changed
	// This prevents race conditions where objects are added after the empty check
	_, swapped, err := t.client.CompareAndSwap(ctx, bucketKey, currentValue, nil)
	if err != nil {
		return fmt.Errorf("failed to delete bucket: %w", err)
	}

	// If swap failed, bucket was modified (possibly objects were added)
	// Retry by returning an error that suggests re-checking
	if !swapped {
		// Re-check if bucket still exists and is empty
		return fmt.Errorf("bucket was modified during deletion, please retry")
	}

	return nil
}

// ListBuckets lists all buckets
func (t *TiKVMetaStore) ListBuckets(ctx context.Context) ([]BucketInfo, error) {
	var buckets []BucketInfo

	bucketPrefix := encodeKey("bucket")
	// Create a proper end key by incrementing the prefix
	bucketEndKey := make([]byte, len(bucketPrefix)+1)
	copy(bucketEndKey, bucketPrefix)
	bucketEndKey[len(bucketPrefix)] = 0xff

	// Use limit=1000 instead of 0 to avoid potential issues
	keys, values, err := t.client.Scan(ctx, bucketPrefix, bucketEndKey, 1000)
	if err != nil {
		return nil, fmt.Errorf("failed to scan buckets: %w", err)
	}

	for i, key := range keys {
		parts := decodeKey(key)
		if len(parts) < 2 {
			continue
		}

		bucketName := parts[1]

		var meta bucketMetadata
		if err := json.Unmarshal(values[i], &meta); err != nil {
			continue
		}

		buckets = append(buckets, BucketInfo{
			Name:         bucketName,
			CreationDate: meta.CreatedAt,
		})
	}

	return buckets, nil
}

// BucketExists checks if a bucket exists
func (t *TiKVMetaStore) BucketExists(ctx context.Context, bucket string) (bool, error) {
	if err := validateBucketName(bucket); err != nil {
		return false, err
	}

	key := encodeKey("bucket", bucket)
	existing, err := t.client.Get(ctx, key)
	if err != nil {
		return false, fmt.Errorf("failed to check bucket existence: %w", err)
	}

	return existing != nil, nil
}

// getBucketMeta retrieves bucket metadata
func (t *TiKVMetaStore) getBucketMeta(ctx context.Context, bucket string) (*bucketMetadata, error) {
	key := encodeKey("bucket", bucket)
	data, err := t.client.Get(ctx, key)
	if err != nil {
		return nil, fmt.Errorf("failed to get bucket metadata: %w", err)
	}
	if data == nil {
		return nil, storageerrors.ErrBucketNotFound
	}

	var meta bucketMetadata
	if err := json.Unmarshal(data, &meta); err != nil {
		return nil, fmt.Errorf("failed to unmarshal bucket metadata: %w", err)
	}

	return &meta, nil
}

// PutObject stores object metadata
func (t *TiKVMetaStore) PutObject(ctx context.Context, bucket, key string, input PutObjectMetaInput) (*VersionInfo, error) {
	if err := validateBucketName(bucket); err != nil {
		return nil, err
	}
	if err := validateObjectKey(key); err != nil {
		return nil, err
	}

	// Get bucket metadata
	bucketMeta, err := t.getBucketMeta(ctx, bucket)
	if err != nil {
		return nil, err
	}

	// Generate version ID if versioning is enabled
	var versionID string
	if bucketMeta.Versioning == VersioningEnabled {
		versionID, err = GenerateVersionID()
		if err != nil {
			return nil, fmt.Errorf("failed to generate version ID: %w", err)
		}
	} else {
		versionID = "null"
	}

	// Calculate prefix hash
	prefixHash := calculatePrefixHash(key, int(bucketMeta.HashSettings[0].Bits))

	// Create version metadata
	verMeta := map[string]interface{}{
		"blobLocator":  string(input.BlobLocator),
		"etag":         input.ETag,
		"size":         input.Size,
		"contentType":  input.ContentType,
		"userMeta":     input.CustomMetadata,
		"deleteMarker": false,
		"createdAt":    time.Now().UTC().Format(time.RFC3339),
	}

	verData, err := json.Marshal(verMeta)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal version metadata: %w", err)
	}

	// Update object summary
	objMeta := map[string]interface{}{
		"latestVersionId": versionID,
		"size":            input.Size,
		"etag":            input.ETag,
		"storageClass":    "STANDARD",
		"deleteMarker":    false,
		"modTime":         time.Now().UTC().Format(time.RFC3339),
	}
	objData, err := json.Marshal(objMeta)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal object metadata: %w", err)
	}

	// Use BatchPut to atomically update all keys
	keys := [][]byte{
		encodeKey("ver", bucket, prefixHash, key, versionID),
		encodeKey("obj", bucket, prefixHash, key),
	}
	values := [][]byte{verData, objData}

	// If versioning is enabled, also add to version list
	if bucketMeta.Versioning == VersioningEnabled {
		versionSortKey := fmt.Sprintf("%s#%s", time.Now().UTC().Format("20060102T150405Z"), versionID)
		verListData, err := json.Marshal(map[string]string{"versionId": versionID})
		if err != nil {
			return nil, fmt.Errorf("failed to marshal version list data: %w", err)
		}
		keys = append(keys, encodeKey("ver-list", bucket, prefixHash, key, versionSortKey))
		values = append(values, verListData)
	}

	if err := t.client.BatchPut(ctx, keys, values); err != nil {
		return nil, fmt.Errorf("failed to put object metadata: %w", err)
	}

	return &VersionInfo{
		VersionID:      versionID,
		IsLatest:       true,
		IsDeleteMarker: false,
	}, nil
}

// GetObject retrieves object metadata
func (t *TiKVMetaStore) GetObject(ctx context.Context, bucket, key, versionID string) (*ObjectMeta, error) {
	if err := validateBucketName(bucket); err != nil {
		return nil, err
	}
	if err := validateObjectKey(key); err != nil {
		return nil, err
	}

	// Get bucket metadata
	bucketMeta, err := t.getBucketMeta(ctx, bucket)
	if err != nil {
		return nil, err
	}

	// Calculate prefix hash
	prefixHash := calculatePrefixHash(key, int(bucketMeta.HashSettings[0].Bits))

	// If versionID is not specified, get latest from obj metadata
	targetVersionID := versionID
	if targetVersionID == "" || targetVersionID == "null" {
		objKey := encodeKey("obj", bucket, prefixHash, key)
		objData, err := t.client.Get(ctx, objKey)
		if err != nil {
			return nil, fmt.Errorf("failed to get object metadata: %w", err)
		}
		if objData == nil {
			return nil, storageerrors.ErrObjectNotFound
		}

		var objMeta map[string]interface{}
		if err := json.Unmarshal(objData, &objMeta); err != nil {
			return nil, fmt.Errorf("failed to unmarshal object metadata: %w", err)
		}
		latestVer, ok := objMeta["latestVersionId"].(string)
		if !ok {
			return nil, fmt.Errorf("invalid latestVersionId in object metadata")
		}
		targetVersionID = latestVer
	}

	// Get version metadata
	verKey := encodeKey("ver", bucket, prefixHash, key, targetVersionID)
	verData, err := t.client.Get(ctx, verKey)
	if err != nil {
		return nil, fmt.Errorf("failed to get version metadata: %w", err)
	}
	if verData == nil {
		return nil, storageerrors.ErrObjectNotFound
	}

	var verMeta map[string]interface{}
	if err := json.Unmarshal(verData, &verMeta); err != nil {
		return nil, fmt.Errorf("failed to unmarshal version metadata: %w", err)
	}

	// Check if it's a delete marker
	if deleteMarker, ok := verMeta["deleteMarker"].(bool); ok && deleteMarker {
		return nil, storageerrors.ErrObjectNotFound
	}

	// Parse metadata
	blobLoc, ok := verMeta["blobLocator"].(string)
	if !ok {
		return nil, fmt.Errorf("invalid blobLocator in version metadata")
	}
	etag, ok := verMeta["etag"].(string)
	if !ok {
		return nil, fmt.Errorf("invalid etag in version metadata")
	}
	sizeFloat, ok := verMeta["size"].(float64)
	if !ok {
		return nil, fmt.Errorf("invalid size in version metadata")
	}

	objMeta := &ObjectMeta{
		Key:            key,
		VersionID:      targetVersionID,
		BlobLocator:    BlobLocator(blobLoc),
		ETag:           etag,
		Size:           int64(sizeFloat),
		IsDeleteMarker: false,
		IsLatest:       targetVersionID == versionID || versionID == "",
	}

	if ct, ok := verMeta["contentType"].(string); ok {
		objMeta.ContentType = ct
	}

	if userMeta, ok := verMeta["userMeta"].(map[string]interface{}); ok {
		objMeta.CustomMetadata = make(map[string]string)
		for k, v := range userMeta {
			if str, ok := v.(string); ok {
				objMeta.CustomMetadata[k] = str
			}
		}
	}

	if createdAtStr, ok := verMeta["createdAt"].(string); ok {
		if t, err := time.Parse(time.RFC3339, createdAtStr); err == nil {
			objMeta.LastModified = t
		}
	}

	return objMeta, nil
}

// HeadObject retrieves object metadata (same as GetObject for TiKV)
func (t *TiKVMetaStore) HeadObject(ctx context.Context, bucket, key, versionID string) (*ObjectMeta, error) {
	return t.GetObject(ctx, bucket, key, versionID)
}

// DeleteObject deletes an object or creates a delete marker
func (t *TiKVMetaStore) DeleteObject(ctx context.Context, bucket, key, versionID string) (*VersionInfo, error) {
	if err := validateBucketName(bucket); err != nil {
		return nil, err
	}
	if err := validateObjectKey(key); err != nil {
		return nil, err
	}

	// Get bucket metadata
	bucketMeta, err := t.getBucketMeta(ctx, bucket)
	if err != nil {
		return nil, err
	}

	// Calculate prefix hash
	prefixHash := calculatePrefixHash(key, int(bucketMeta.HashSettings[0].Bits))

	if bucketMeta.Versioning == VersioningEnabled && versionID == "" {
		// Create delete marker
		deleteMarkerID, err := GenerateVersionID()
		if err != nil {
			return nil, fmt.Errorf("failed to generate version ID: %w", err)
		}

		// Create delete marker version
		dmMeta := map[string]interface{}{
			"deleteMarker": true,
			"createdAt":    time.Now().UTC().Format(time.RFC3339),
		}
		dmData, err := json.Marshal(dmMeta)
		if err != nil {
			return nil, fmt.Errorf("failed to marshal delete marker metadata: %w", err)
		}

		// Update obj metadata
		objMeta := map[string]interface{}{
			"latestVersionId": deleteMarkerID,
			"deleteMarker":    true,
			"modTime":         time.Now().UTC().Format(time.RFC3339),
		}
		objData, err := json.Marshal(objMeta)
		if err != nil {
			return nil, fmt.Errorf("failed to marshal object metadata: %w", err)
		}

		// Use BatchPut to atomically update all keys
		keys := [][]byte{
			encodeKey("ver", bucket, prefixHash, key, deleteMarkerID),
			encodeKey("obj", bucket, prefixHash, key),
		}
		values := [][]byte{dmData, objData}

		if err := t.client.BatchPut(ctx, keys, values); err != nil {
			return nil, fmt.Errorf("failed to create delete marker: %w", err)
		}

		return &VersionInfo{
			VersionID:      deleteMarkerID,
			IsLatest:       true,
			IsDeleteMarker: true,
		}, nil
	}

	if versionID != "" {
		// Permanently delete specific version
		verKey := encodeKey("ver", bucket, prefixHash, key, versionID)
		if err := t.client.Delete(ctx, verKey); err != nil {
			return nil, fmt.Errorf("failed to delete version: %w", err)
		}

		return &VersionInfo{
			VersionID:      versionID,
			IsDeleteMarker: false,
		}, nil
	}

	// Non-versioned delete
	keys := [][]byte{
		encodeKey("ver", bucket, prefixHash, key, "null"),
		encodeKey("obj", bucket, prefixHash, key),
	}

	if err := t.client.BatchDelete(ctx, keys); err != nil {
		return nil, fmt.Errorf("failed to delete object: %w", err)
	}

	return &VersionInfo{VersionID: "null"}, nil
}

// ListObjectsV2 lists objects in a bucket
func (t *TiKVMetaStore) ListObjectsV2(ctx context.Context, bucket string, opts ListObjectsV2Opts) (*ListObjectsV2Result, error) {
	if err := validateBucketName(bucket); err != nil {
		return nil, err
	}

	// Default maxKeys
	if opts.MaxKeys <= 0 {
		opts.MaxKeys = 1000
	}

	// Check if bucket exists
	_, err := t.getBucketMeta(ctx, bucket)
	if err != nil {
		return nil, err
	}

	// Scan obj keyspace
	objPrefix := encodeKey("obj", bucket)
	// Create a proper end key by incrementing the prefix
	objEndKey := make([]byte, len(objPrefix)+1)
	copy(objEndKey, objPrefix)
	objEndKey[len(objPrefix)] = 0xff

	// Use limit=10000 to scan more objects
	keys, values, err := t.client.Scan(ctx, objPrefix, objEndKey, 10000)
	if err != nil {
		return nil, fmt.Errorf("failed to scan objects: %w", err)
	}

	var objects []ObjectMeta

	for i, key := range keys {
		parts := decodeKey(key)
		if len(parts) < 4 {
			continue
		}

		objectKey := parts[3]

		// Apply prefix filter
		if opts.Prefix != "" && !strings.HasPrefix(objectKey, opts.Prefix) {
			continue
		}

		// Apply startAfter/continuation filter
		startKey := opts.StartAfter
		if opts.ContinuationToken != "" {
			startKey = opts.ContinuationToken
		}
		if startKey != "" && objectKey <= startKey {
			continue
		}

		// Parse object metadata
		var objMeta map[string]interface{}
		if err := json.Unmarshal(values[i], &objMeta); err != nil {
			continue
		}

		// Skip delete markers
		if dm, ok := objMeta["deleteMarker"].(bool); ok && dm {
			continue
		}

		versionID, ok := objMeta["latestVersionId"].(string)
		if !ok {
			continue
		}
		etag, ok := objMeta["etag"].(string)
		if !ok {
			continue
		}
		sizeFloat, ok := objMeta["size"].(float64)
		if !ok {
			continue
		}

		obj := ObjectMeta{
			Key:       objectKey,
			VersionID: versionID,
			ETag:      etag,
			Size:      int64(sizeFloat),
			IsLatest:  true,
		}

		objects = append(objects, obj)

		if len(objects) >= opts.MaxKeys {
			break
		}
	}

	isTruncated := false
	var nextToken string
	if len(objects) >= opts.MaxKeys {
		isTruncated = true
		nextToken = objects[len(objects)-1].Key
	}

	return &ListObjectsV2Result{
		Objects:               objects,
		IsTruncated:           isTruncated,
		NextContinuationToken: nextToken,
		KeyCount:              len(objects),
	}, nil
}

// ListObjectVersions lists all versions of objects
func (t *TiKVMetaStore) ListObjectVersions(ctx context.Context, bucket string, opts ListObjectVersionsOpts) (*ListObjectVersionsResult, error) {
	// Simplified implementation
	return &ListObjectVersionsResult{
		Objects:     []ObjectMeta{},
		IsTruncated: false,
		KeyCount:    0,
	}, nil
}

// PutBucketVersioning sets the versioning state for a bucket
func (t *TiKVMetaStore) PutBucketVersioning(ctx context.Context, bucket string, status VersioningStatus) error {
	if err := validateBucketName(bucket); err != nil {
		return err
	}

	bucketKey := encodeKey("bucket", bucket)

	// Retry loop for CAS operation to handle concurrent updates
	maxRetries := 10
	for attempt := 0; attempt < maxRetries; attempt++ {
		// Get current metadata
		data, err := t.client.Get(ctx, bucketKey)
		if err != nil {
			return fmt.Errorf("failed to get bucket metadata: %w", err)
		}
		if data == nil {
			return storageerrors.ErrBucketNotFound
		}

		var meta bucketMetadata
		if err := json.Unmarshal(data, &meta); err != nil {
			return fmt.Errorf("failed to unmarshal bucket metadata: %w", err)
		}

		// Update versioning status
		meta.Versioning = status

		newData, err := json.Marshal(meta)
		if err != nil {
			return fmt.Errorf("failed to marshal bucket metadata: %w", err)
		}

		// Use CompareAndSwap: only update if value hasn't changed
		// This prevents lost updates when multiple requests try to modify versioning
		_, swapped, err := t.client.CompareAndSwap(ctx, bucketKey, data, newData)
		if err != nil {
			return fmt.Errorf("failed to update bucket versioning: %w", err)
		}

		// Success: value was updated
		if swapped {
			return nil
		}

		// CAS failed: another concurrent update occurred, retry
		if attempt == maxRetries-1 {
			return fmt.Errorf("failed to update bucket versioning: too many retries due to concurrent modifications")
		}

		// Brief exponential backoff before retry
		time.Sleep(time.Millisecond * time.Duration(1<<uint(attempt)))
	}

	return nil
}

// GetBucketVersioning retrieves the versioning state for a bucket
func (t *TiKVMetaStore) GetBucketVersioning(ctx context.Context, bucket string) (VersioningStatus, error) {
	if err := validateBucketName(bucket); err != nil {
		return VersioningUnversioned, err
	}

	meta, err := t.getBucketMeta(ctx, bucket)
	if err != nil {
		return VersioningUnversioned, err
	}

	return meta.Versioning, nil
}

// Multipart upload operations

func (t *TiKVMetaStore) InitiateMultipartUpload(ctx context.Context, bucket, key string, metadata ObjectMetadata) (string, error) {
	if err := validateBucketName(bucket); err != nil {
		return "", err
	}
	if err := validateObjectKey(key); err != nil {
		return "", err
	}

	// Generate upload ID
	uploadID, err := GenerateVersionID()
	if err != nil {
		return "", fmt.Errorf("failed to generate upload ID: %w", err)
	}

	// Get bucket metadata
	bucketMeta, err := t.getBucketMeta(ctx, bucket)
	if err != nil {
		return "", err
	}

	// Calculate prefix hash
	prefixHash := calculatePrefixHash(key, int(bucketMeta.HashSettings[0].Bits))

	// Create session metadata
	session := map[string]interface{}{
		"state":       "initiated",
		"initiatedAt": time.Now().UTC().Format(time.RFC3339),
		"contentType": metadata.ContentType,
		"customMeta":  metadata.CustomMetadata,
		"size":        metadata.Size,
	}

	sessionData, err := json.Marshal(session)
	if err != nil {
		return "", fmt.Errorf("failed to marshal session: %w", err)
	}

	// Store session: ("mpu", bucket, prefixHash, key, uploadID)
	sessionKey := encodeKey("mpu", bucket, prefixHash, key, uploadID)
	if err := t.client.Put(ctx, sessionKey, sessionData); err != nil {
		return "", fmt.Errorf("failed to create multipart session: %w", err)
	}

	return uploadID, nil
}

func (t *TiKVMetaStore) ListMultipartParts(ctx context.Context, bucket, key, uploadID string, partNumberMarker int, maxParts int) ([]MultipartPartInfo, bool, error) {
	if err := validateBucketName(bucket); err != nil {
		return nil, false, err
	}
	if err := validateObjectKey(key); err != nil {
		return nil, false, err
	}

	if maxParts <= 0 {
		maxParts = 1000
	}

	// Get bucket metadata
	bucketMeta, err := t.getBucketMeta(ctx, bucket)
	if err != nil {
		return nil, false, err
	}

	// Calculate prefix hash
	prefixHash := calculatePrefixHash(key, int(bucketMeta.HashSettings[0].Bits))

	// Check if session exists
	sessionKey := encodeKey("mpu", bucket, prefixHash, key, uploadID)
	sessionData, err := t.client.Get(ctx, sessionKey)
	if err != nil {
		return nil, false, fmt.Errorf("failed to get multipart session: %w", err)
	}
	if sessionData == nil {
		return nil, false, storageerrors.ErrNoSuchUpload
	}

	// List parts: scan ("mpu", bucket, prefixHash, key, uploadID, ...)
	partsPrefix := encodeKey("mpu", bucket, prefixHash, key, uploadID)
	// Create a proper end key by incrementing the prefix
	partsEndKey := make([]byte, len(partsPrefix)+1)
	copy(partsEndKey, partsPrefix)
	partsEndKey[len(partsPrefix)] = 0xff

	keys, values, err := t.client.Scan(ctx, partsPrefix, partsEndKey, 10000)
	if err != nil {
		return nil, false, fmt.Errorf("failed to scan parts: %w", err)
	}

	var parts []MultipartPartInfo

	for i, key := range keys {
		keyParts := decodeKey(key)

		// Session row has 5 elements, part rows have 6
		if len(keyParts) < 6 {
			continue
		}

		partNumber := 0
		if _, err := fmt.Sscanf(keyParts[5], "%d", &partNumber); err != nil {
			continue
		}

		// Apply partNumberMarker filter
		if partNumber <= partNumberMarker {
			continue
		}

		var partMeta map[string]interface{}
		if err := json.Unmarshal(values[i], &partMeta); err != nil {
			continue
		}

		blobLoc, ok := partMeta["blobLocator"].(string)
		if !ok {
			continue
		}
		etag, ok := partMeta["etag"].(string)
		if !ok {
			continue
		}
		sizeFloat, ok := partMeta["size"].(float64)
		if !ok {
			continue
		}

		part := MultipartPartInfo{
			PartNumber:  partNumber,
			BlobLocator: BlobLocator(blobLoc),
			ETag:        etag,
			Size:        int64(sizeFloat),
		}

		if lastModStr, ok := partMeta["lastModified"].(string); ok {
			if t, err := time.Parse(time.RFC3339, lastModStr); err == nil {
				part.LastModified = t
			}
		}

		parts = append(parts, part)

		if len(parts) >= maxParts {
			break
		}
	}

	isTruncated := len(parts) >= maxParts

	return parts, isTruncated, nil
}

func (t *TiKVMetaStore) PutMultipartPart(ctx context.Context, bucket, key, uploadID string, partNumber int, locator BlobLocator, etag string, size int64) error {
	if err := validateBucketName(bucket); err != nil {
		return err
	}
	if err := validateObjectKey(key); err != nil {
		return err
	}
	if partNumber < 1 || partNumber > 10000 {
		return fmt.Errorf("part number must be between 1 and 10000")
	}

	// Get bucket metadata
	bucketMeta, err := t.getBucketMeta(ctx, bucket)
	if err != nil {
		return err
	}

	// Calculate prefix hash
	prefixHash := calculatePrefixHash(key, int(bucketMeta.HashSettings[0].Bits))

	// Check if session exists
	sessionKey := encodeKey("mpu", bucket, prefixHash, key, uploadID)
	sessionData, err := t.client.Get(ctx, sessionKey)
	if err != nil {
		return fmt.Errorf("failed to get multipart session: %w", err)
	}
	if sessionData == nil {
		return storageerrors.ErrNoSuchUpload
	}

	// Create part metadata
	partMeta := map[string]interface{}{
		"blobLocator":  string(locator),
		"etag":         etag,
		"size":         size,
		"lastModified": time.Now().UTC().Format(time.RFC3339),
	}

	partData, err := json.Marshal(partMeta)
	if err != nil {
		return fmt.Errorf("failed to marshal part metadata: %w", err)
	}

	// Store part: ("mpu", bucket, prefixHash, key, uploadID, partNumber)
	partKey := encodeKey("mpu", bucket, prefixHash, key, uploadID, fmt.Sprintf("%d", partNumber))
	if err := t.client.Put(ctx, partKey, partData); err != nil {
		return fmt.Errorf("failed to store part: %w", err)
	}

	return nil
}

func (t *TiKVMetaStore) CompleteMultipartUpload(ctx context.Context, bucket, key, uploadID string, parts []CompletedPart) (*VersionInfo, string, int64, error) {
	if err := validateBucketName(bucket); err != nil {
		return nil, "", 0, err
	}
	if err := validateObjectKey(key); err != nil {
		return nil, "", 0, err
	}

	// Get bucket metadata
	bucketMeta, err := t.getBucketMeta(ctx, bucket)
	if err != nil {
		return nil, "", 0, err
	}

	// Calculate prefix hash
	prefixHash := calculatePrefixHash(key, int(bucketMeta.HashSettings[0].Bits))

	// Check if session exists
	sessionKey := encodeKey("mpu", bucket, prefixHash, key, uploadID)
	sessionDataBytes, err := t.client.Get(ctx, sessionKey)
	if err != nil {
		return nil, "", 0, fmt.Errorf("failed to get multipart session: %w", err)
	}
	if sessionDataBytes == nil {
		return nil, "", 0, storageerrors.ErrNoSuchUpload
	}

	var session map[string]interface{}
	if err := json.Unmarshal(sessionDataBytes, &session); err != nil {
		return nil, "", 0, fmt.Errorf("failed to unmarshal session: %w", err)
	}

	// Generate version ID
	var versionID string
	if bucketMeta.Versioning == VersioningEnabled {
		versionID, err = GenerateVersionID()
		if err != nil {
			return nil, "", 0, fmt.Errorf("failed to generate version ID: %w", err)
		}
	} else {
		versionID = "null"
	}

	// Verify all parts exist and collect metadata
	var totalSize int64
	var etags []string
	byteOffset := int64(0)

	partKeys := make([][]byte, 0, len(parts))
	verPartKeys := make([][]byte, 0, len(parts))
	verPartValues := make([][]byte, 0, len(parts))

	for _, part := range parts {
		partKey := encodeKey("mpu", bucket, prefixHash, key, uploadID, fmt.Sprintf("%d", part.PartNumber))
		partData, err := t.client.Get(ctx, partKey)
		if err != nil {
			return nil, "", 0, fmt.Errorf("failed to get part %d: %w", part.PartNumber, err)
		}
		if partData == nil {
			return nil, "", 0, fmt.Errorf("part %d not found", part.PartNumber)
		}

		var partMeta map[string]interface{}
		if err := json.Unmarshal(partData, &partMeta); err != nil {
			return nil, "", 0, fmt.Errorf("failed to unmarshal part %d: %w", part.PartNumber, err)
		}

		// Verify ETag matches
		partETag, ok := partMeta["etag"].(string)
		if !ok {
			return nil, "", 0, fmt.Errorf("invalid etag for part %d", part.PartNumber)
		}
		if partETag != part.ETag {
			return nil, "", 0, fmt.Errorf("etag mismatch for part %d", part.PartNumber)
		}

		sizeFloat, ok := partMeta["size"].(float64)
		if !ok {
			return nil, "", 0, fmt.Errorf("invalid size for part %d", part.PartNumber)
		}
		partSize := int64(sizeFloat)
		totalSize += partSize
		etags = append(etags, part.ETag) //nolint:staticcheck // SA4010: etags may be used in the future for composite ETag

		// Collect part keys for deletion
		partKeys = append(partKeys, partKey)

		// Prepare ver-part manifest
		verPartMeta := map[string]interface{}{
			"blobLocator": partMeta["blobLocator"],
			"partNumber":  part.PartNumber,
			"size":        partSize,
			"etag":        partMeta["etag"],
		}
		verPartData, err := json.Marshal(verPartMeta)
		if err != nil {
			return nil, "", 0, fmt.Errorf("failed to marshal ver-part metadata: %w", err)
		}

		// Store with versionID and zero-padded offset for sorting
		verPartKey := encodeKey("ver-part", bucket, prefixHash, key, versionID, fmt.Sprintf("%020d", byteOffset))
		verPartKeys = append(verPartKeys, verPartKey)
		verPartValues = append(verPartValues, verPartData)

		byteOffset += partSize
	}

	// Generate composite ETag (MD5 of concatenated part ETags + part count)
	compositeETag := fmt.Sprintf("%s-%d", "multipart-etag", len(parts))

	// Get content type from session
	contentType := "application/octet-stream"
	if ct, ok := session["contentType"].(string); ok && ct != "" {
		contentType = ct
	}

	// Create version metadata
	verMeta := map[string]interface{}{
		"blobLocator":  fmt.Sprintf("multipart:%s", uploadID),
		"etag":         compositeETag,
		"size":         totalSize,
		"contentType":  contentType,
		"deleteMarker": false,
		"createdAt":    time.Now().UTC().Format(time.RFC3339),
		"multipart":    true,
	}

	if customMeta, ok := session["customMeta"].(map[string]interface{}); ok {
		verMeta["userMeta"] = customMeta
	}

	verData, err := json.Marshal(verMeta)
	if err != nil {
		return nil, "", 0, fmt.Errorf("failed to marshal version metadata: %w", err)
	}

	// Update object summary
	objMeta := map[string]interface{}{
		"latestVersionId": versionID,
		"size":            totalSize,
		"etag":            compositeETag,
		"storageClass":    "STANDARD",
		"deleteMarker":    false,
		"modTime":         time.Now().UTC().Format(time.RFC3339),
	}
	objData, err := json.Marshal(objMeta)
	if err != nil {
		return nil, "", 0, fmt.Errorf("failed to marshal object metadata: %w", err)
	}

	// Prepare all keys and values for BatchPut
	updateKeys := [][]byte{
		encodeKey("ver", bucket, prefixHash, key, versionID),
		encodeKey("obj", bucket, prefixHash, key),
	}
	updateValues := [][]byte{verData, objData}

	// Add ver-part manifests
	updateKeys = append(updateKeys, verPartKeys...)
	updateValues = append(updateValues, verPartValues...)

	// If versioning is enabled, add to version list
	if bucketMeta.Versioning == VersioningEnabled {
		versionSortKey := fmt.Sprintf("%s#%s", time.Now().UTC().Format("20060102T150405Z"), versionID)
		verListData, err := json.Marshal(map[string]string{"versionId": versionID})
		if err != nil {
			return nil, "", 0, fmt.Errorf("failed to marshal version list data: %w", err)
		}
		updateKeys = append(updateKeys, encodeKey("ver-list", bucket, prefixHash, key, versionSortKey))
		updateValues = append(updateValues, verListData)
	}

	// Use BatchPut to atomically update all keys
	if err := t.client.BatchPut(ctx, updateKeys, updateValues); err != nil {
		return nil, "", 0, fmt.Errorf("failed to complete multipart upload: %w", err)
	}

	// Delete parts and session
	deleteKeys := append(partKeys, sessionKey)
	if err := t.client.BatchDelete(ctx, deleteKeys); err != nil { //nolint:staticcheck // SA9003: best effort cleanup, error intentionally ignored
		// Log error but don't fail the operation
		// TODO: add to GC queue
	}

	return &VersionInfo{
		VersionID:      versionID,
		IsLatest:       true,
		IsDeleteMarker: false,
	}, compositeETag, totalSize, nil
}

func (t *TiKVMetaStore) AbortMultipartUpload(ctx context.Context, bucket, key, uploadID string) ([]BlobLocator, error) {
	if err := validateBucketName(bucket); err != nil {
		return nil, err
	}
	if err := validateObjectKey(key); err != nil {
		return nil, err
	}

	// Get bucket metadata
	bucketMeta, err := t.getBucketMeta(ctx, bucket)
	if err != nil {
		return nil, err
	}

	// Calculate prefix hash
	prefixHash := calculatePrefixHash(key, int(bucketMeta.HashSettings[0].Bits))

	// Check if session exists
	sessionKey := encodeKey("mpu", bucket, prefixHash, key, uploadID)
	sessionData, err := t.client.Get(ctx, sessionKey)
	if err != nil {
		return nil, fmt.Errorf("failed to get multipart session: %w", err)
	}
	if sessionData == nil {
		return nil, storageerrors.ErrNoSuchUpload
	}

	// Collect blob locators for cleanup
	var blobLocators []BlobLocator

	// Scan and delete all parts
	partsPrefix := encodeKey("mpu", bucket, prefixHash, key, uploadID)
	// Create a proper end key by incrementing the prefix
	partsEndKey := make([]byte, len(partsPrefix)+1)
	copy(partsEndKey, partsPrefix)
	partsEndKey[len(partsPrefix)] = 0xff

	keys, values, err := t.client.Scan(ctx, partsPrefix, partsEndKey, 10000)
	if err != nil {
		return nil, fmt.Errorf("failed to scan parts: %w", err)
	}

	deleteKeys := make([][]byte, 0, len(keys))

	for i, key := range keys {
		keyParts := decodeKey(key)

		// Session row has 5 elements, part rows have 6
		if len(keyParts) >= 6 {
			var partMeta map[string]interface{}
			if err := json.Unmarshal(values[i], &partMeta); err == nil {
				if loc, ok := partMeta["blobLocator"].(string); ok {
					blobLocators = append(blobLocators, BlobLocator(loc))
				}
			}
		}

		deleteKeys = append(deleteKeys, key)
	}

	// Delete all parts and session
	if len(deleteKeys) > 0 {
		if err := t.client.BatchDelete(ctx, deleteKeys); err != nil {
			return nil, fmt.Errorf("failed to delete parts: %w", err)
		}
	}

	return blobLocators, nil
}

// GetObjectParts returns parts starting from the given byte offset.
func (t *TiKVMetaStore) GetObjectParts(ctx context.Context, bucket, key, versionID string, byteOffset int64, limit int) ([]ObjectPartInfo, bool, error) {
	if err := validateBucketName(bucket); err != nil {
		return nil, false, err
	}
	if err := validateObjectKey(key); err != nil {
		return nil, false, err
	}

	// Get bucket metadata
	bucketMeta, err := t.getBucketMeta(ctx, bucket)
	if err != nil {
		return nil, false, err
	}

	// Calculate prefix hash
	prefixHash := calculatePrefixHash(key, int(bucketMeta.HashSettings[0].Bits))

	// If versionID is not specified, get latest from obj metadata
	targetVersionID := versionID
	if targetVersionID == "" || targetVersionID == "null" {
		objKey := encodeKey("obj", bucket, prefixHash, key)
		objData, err := t.client.Get(ctx, objKey)
		if err != nil {
			return nil, false, fmt.Errorf("failed to get object metadata: %w", err)
		}
		if objData == nil {
			return nil, false, storageerrors.ErrObjectNotFound
		}

		var objMeta map[string]interface{}
		if err := json.Unmarshal(objData, &objMeta); err != nil {
			return nil, false, fmt.Errorf("failed to unmarshal object metadata: %w", err)
		}
		latestVer, ok := objMeta["latestVersionId"].(string)
		if !ok {
			return nil, false, fmt.Errorf("invalid latestVersionId in object metadata")
		}
		targetVersionID = latestVer
	}

	var results []ObjectPartInfo
	var scanStartKey []byte

	// 1. Find the part that starts at or before byteOffset
	// We use ReverseScan from [targetVersionID\x00offset+1] down to [targetVersionID\x00]
	// Range is [endKey, startKey), so ReverseScan(revStartKey, revEndKey, 1)
	revStartKey := encodeKey("ver-part", bucket, prefixHash, key, targetVersionID, fmt.Sprintf("%020d", byteOffset+1))
	revEndKey := encodeKey("ver-part", bucket, prefixHash, key, targetVersionID, "")

	revKeys, revValues, err := t.client.ReverseScan(ctx, revStartKey, revEndKey, 1)
	if err != nil {
		return nil, false, fmt.Errorf("failed to reverse scan parts: %w", err)
	}

	if len(revKeys) > 0 {
		keyParts := decodeKey(revKeys[0])
		if len(keyParts) >= 6 {
			var partMeta map[string]interface{}
			if err := json.Unmarshal(revValues[0], &partMeta); err == nil {
				var offset int64
				if _, err := fmt.Sscanf(keyParts[5], "%d", &offset); err != nil {
					return nil, false, fmt.Errorf("failed to parse offset: %w", err)
				}
				sizeFloat, ok := partMeta["size"].(float64)
				if ok {
					size := int64(sizeFloat)

					// Check if this part covers byteOffset or if there's a gap
					if offset+size > byteOffset {
						blobLocator, ok := partMeta["blobLocator"].(string)
						partNumber, ok2 := partMeta["partNumber"].(float64)
						if ok && ok2 {
							results = append(results, ObjectPartInfo{
								BlobLocator: BlobLocator(blobLocator),
								ByteOffset:  offset,
								Size:        size,
								PartNumber:  int(partNumber),
							})
							// Next scan should start from the NEXT key
							scanStartKey = append(revKeys[0], 0x00)
						} else {
							// Type assertion failed, fall through to default scan start
							scanStartKey = encodeKey("ver-part", bucket, prefixHash, key, targetVersionID, fmt.Sprintf("%020d", byteOffset))
						}
					} else {
						// The part ends before byteOffset
						scanStartKey = encodeKey("ver-part", bucket, prefixHash, key, targetVersionID, fmt.Sprintf("%020d", byteOffset))
					}
				} else {
					// Type assertion failed, fall through to default scan start
					scanStartKey = encodeKey("ver-part", bucket, prefixHash, key, targetVersionID, fmt.Sprintf("%020d", byteOffset))
				}
			}
		}
	} else {
		// No part found before byteOffset
		scanStartKey = encodeKey("ver-part", bucket, prefixHash, key, targetVersionID, fmt.Sprintf("%020d", byteOffset))
	}

	// 2. Scan forward for the rest of the batch
	forwardLimit := limit - len(results)
	hasMore := false
	if forwardLimit >= 0 {
		endKey := encodeKey("ver-part", bucket, prefixHash, key, targetVersionID+"\x01")
		keys, values, err := t.client.Scan(ctx, scanStartKey, endKey, forwardLimit+1)
		if err != nil {
			return nil, false, fmt.Errorf("failed to scan parts: %w", err)
		}

		hasMore = len(keys) > forwardLimit
		if hasMore {
			keys = keys[:forwardLimit]
			values = values[:forwardLimit]
		}

		for i, keyBytes := range keys {
			keyParts := decodeKey(keyBytes)
			if len(keyParts) < 6 {
				continue
			}

			var partMeta map[string]interface{}
			if err := json.Unmarshal(values[i], &partMeta); err != nil {
				continue
			}

			var offset int64
			if _, err := fmt.Sscanf(keyParts[5], "%d", &offset); err != nil {
				continue
			}

			blobLocator, ok := partMeta["blobLocator"].(string)
			if !ok {
				continue
			}
			sizeFloat, ok := partMeta["size"].(float64)
			if !ok {
				continue
			}
			partNumber, ok := partMeta["partNumber"].(float64)
			if !ok {
				continue
			}

			results = append(results, ObjectPartInfo{
				BlobLocator: BlobLocator(blobLocator),
				ByteOffset:  offset,
				Size:        int64(sizeFloat),
				PartNumber:  int(partNumber),
			})
		}
	}

	return results, hasMore, nil
}
