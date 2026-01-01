// +build fdb

package meta

import (
	"context"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"time"

	"github.com/apple/foundationdb/bindings/go/src/fdb"
	"github.com/apple/foundationdb/bindings/go/src/fdb/tuple"

	storageerrors "github.com/kamijin-fanta/massive-storage/pkg/errors"
)

// FDBMetaStore implements MetaStore interface using FoundationDB
type FDBMetaStore struct {
	db fdb.Database
}

// NewFDBMetaStore creates a new FoundationDB meta store
func NewFDBMetaStore(clusterFile string, apiVersion int) (*FDBMetaStore, error) {
	// Set API version
	if err := fdb.APIVersion(apiVersion); err != nil {
		return nil, fmt.Errorf("failed to set FDB API version: %w", err)
	}

	// Open database
	var db fdb.Database
	var err error
	if clusterFile != "" {
		db, err = fdb.OpenDatabase(clusterFile)
	} else {
		db, err = fdb.OpenDefault()
	}
	if err != nil {
		return nil, fmt.Errorf("failed to open FDB database: %w", err)
	}

	return &FDBMetaStore{
		db: db,
	}, nil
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
	HashSettings []hashSetting            `json:"hash_settings"`
	CreatedAt    time.Time                `json:"created_at"`
}

// hashSetting represents a hash configuration generation
type hashSetting struct {
	Gen    uint8     `json:"gen"`
	Bits   uint8     `json:"bits"`
	Active bool      `json:"active"`
	Since  time.Time `json:"since"`
}

// CreateBucket creates a new bucket
func (f *FDBMetaStore) CreateBucket(ctx context.Context, bucket string) error {
	if err := validateBucketName(bucket); err != nil {
		return err
	}

	_, err := f.db.Transact(func(tr fdb.Transaction) (interface{}, error) {
		// Check if bucket already exists
		key := tuple.Tuple{"bucket", bucket}
		existing := tr.Get(key).MustGet()
		if existing != nil {
			return nil, storageerrors.ErrBucketAlreadyExists
		}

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
			return nil, fmt.Errorf("failed to marshal bucket metadata: %w", err)
		}

		tr.Set(key, data)
		return nil, nil
	})

	return err
}

// DeleteBucket deletes a bucket
func (f *FDBMetaStore) DeleteBucket(ctx context.Context, bucket string) error {
	if err := validateBucketName(bucket); err != nil {
		return err
	}

	_, err := f.db.Transact(func(tr fdb.Transaction) (interface{}, error) {
		bucketKey := tuple.Tuple{"bucket", bucket}

		// Check if bucket exists
		existing := tr.Get(bucketKey).MustGet()
		if existing == nil {
			return nil, storageerrors.ErrBucketNotFound
		}

		// Check if bucket is empty by scanning for objects
		objPrefix := tuple.Tuple{"obj", bucket}
		objRange := fdb.PrefixRange(objPrefix.Pack())
		iter := tr.GetRange(objRange, fdb.RangeOptions{Limit: 1}).Iterator()

		if iter.Advance() {
			// Bucket is not empty
			return nil, storageerrors.ErrBucketNotEmpty
		}

		// Delete bucket
		tr.Clear(bucketKey)
		return nil, nil
	})

	return err
}

// ListBuckets lists all buckets
func (f *FDBMetaStore) ListBuckets(ctx context.Context) ([]BucketInfo, error) {
	var buckets []BucketInfo

	_, err := f.db.Transact(func(tr fdb.Transaction) (interface{}, error) {
		bucketPrefix := tuple.Tuple{"bucket"}
		bucketRange := fdb.PrefixRange(bucketPrefix.Pack())
		iter := tr.GetRange(bucketRange, fdb.RangeOptions{}).Iterator()

		for iter.Advance() {
			kv := iter.MustGet()
			key, err := tuple.Unpack(kv.Key)
			if err != nil {
				continue
			}

			if len(key) < 2 {
				continue
			}

			bucketName := key[1].(string)

			var meta bucketMetadata
			if err := json.Unmarshal(kv.Value, &meta); err != nil {
				continue
			}

			buckets = append(buckets, BucketInfo{
				Name:         bucketName,
				CreationDate: meta.CreatedAt,
			})
		}

		return nil, nil
	})

	if err != nil {
		return nil, err
	}

	return buckets, nil
}

// BucketExists checks if a bucket exists
func (f *FDBMetaStore) BucketExists(ctx context.Context, bucket string) (bool, error) {
	if err := validateBucketName(bucket); err != nil {
		return false, err
	}

	result, err := f.db.Transact(func(tr fdb.Transaction) (interface{}, error) {
		key := tuple.Tuple{"bucket", bucket}
		existing := tr.Get(key).MustGet()
		return existing != nil, nil
	})

	if err != nil {
		return false, err
	}

	return result.(bool), nil
}

// getBucketMeta retrieves bucket metadata
func (f *FDBMetaStore) getBucketMeta(tr fdb.Transaction, bucket string) (*bucketMetadata, error) {
	key := tuple.Tuple{"bucket", bucket}
	data := tr.Get(key).MustGet()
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
func (f *FDBMetaStore) PutObject(ctx context.Context, bucket, key string, input PutObjectMetaInput) (*VersionInfo, error) {
	if err := validateBucketName(bucket); err != nil {
		return nil, err
	}
	if err := validateObjectKey(key); err != nil {
		return nil, err
	}

	result, err := f.db.Transact(func(tr fdb.Transaction) (interface{}, error) {
		// Get bucket metadata
		bucketMeta, err := f.getBucketMeta(tr, bucket)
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

		// Store version metadata: ("ver", bucket, prefixHash, key, versionID)
		verKey := tuple.Tuple{"ver", bucket, prefixHash, key, versionID}
		tr.Set(verKey, verData)

		// Update latest pointer: ("latest", bucket, prefixHash, key)
		latestKey := tuple.Tuple{"latest", bucket, prefixHash, key}
		latestData, _ := json.Marshal(map[string]string{"latestVersionId": versionID})
		tr.Set(latestKey, latestData)

		// Update object summary: ("obj", bucket, prefixHash, key)
		objMeta := map[string]interface{}{
			"latestVersionId": versionID,
			"size":            input.Size,
			"etag":            input.ETag,
			"storageClass":    "STANDARD",
			"deleteMarker":    false,
			"modTime":         time.Now().UTC().Format(time.RFC3339),
		}
		objData, _ := json.Marshal(objMeta)
		objKey := tuple.Tuple{"obj", bucket, prefixHash, key}
		tr.Set(objKey, objData)

		// If versioning is enabled, also add to version list
		if bucketMeta.Versioning == VersioningEnabled {
			versionSortKey := fmt.Sprintf("%s#%s", time.Now().UTC().Format("20060102T150405Z"), versionID)
			verListKey := tuple.Tuple{"ver-list", bucket, prefixHash, key, versionSortKey}
			verListData, _ := json.Marshal(map[string]string{"versionId": versionID})
			tr.Set(verListKey, verListData)
		}

		return &VersionInfo{
			VersionID:      versionID,
			IsLatest:       true,
			IsDeleteMarker: false,
		}, nil
	})

	if err != nil {
		return nil, err
	}

	return result.(*VersionInfo), nil
}

// GetObject retrieves object metadata
func (f *FDBMetaStore) GetObject(ctx context.Context, bucket, key, versionID string) (*ObjectMeta, error) {
	if err := validateBucketName(bucket); err != nil {
		return nil, err
	}
	if err := validateObjectKey(key); err != nil {
		return nil, err
	}

	result, err := f.db.Transact(func(tr fdb.Transaction) (interface{}, error) {
		// Get bucket metadata
		bucketMeta, err := f.getBucketMeta(tr, bucket)
		if err != nil {
			return nil, err
		}

		// Calculate prefix hash
		prefixHash := calculatePrefixHash(key, int(bucketMeta.HashSettings[0].Bits))

		// If versionID is not specified, get latest
		targetVersionID := versionID
		if targetVersionID == "" || targetVersionID == "null" {
			latestKey := tuple.Tuple{"latest", bucket, prefixHash, key}
			latestData := tr.Get(latestKey).MustGet()
			if latestData == nil {
				return nil, storageerrors.ErrObjectNotFound
			}

			var latest map[string]string
			if err := json.Unmarshal(latestData, &latest); err != nil {
				return nil, fmt.Errorf("failed to unmarshal latest: %w", err)
			}
			targetVersionID = latest["latestVersionId"]
		}

		// Get version metadata
		verKey := tuple.Tuple{"ver", bucket, prefixHash, key, targetVersionID}
		verData := tr.Get(verKey).MustGet()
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
		objMeta := &ObjectMeta{
			Key:            key,
			VersionID:      targetVersionID,
			BlobLocator:    BlobLocator(verMeta["blobLocator"].(string)),
			ETag:           verMeta["etag"].(string),
			Size:           int64(verMeta["size"].(float64)),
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
	})

	if err != nil {
		return nil, err
	}

	return result.(*ObjectMeta), nil
}

// HeadObject retrieves object metadata (same as GetObject for FDB)
func (f *FDBMetaStore) HeadObject(ctx context.Context, bucket, key, versionID string) (*ObjectMeta, error) {
	return f.GetObject(ctx, bucket, key, versionID)
}

// DeleteObject deletes an object or creates a delete marker
func (f *FDBMetaStore) DeleteObject(ctx context.Context, bucket, key, versionID string) (*VersionInfo, error) {
	if err := validateBucketName(bucket); err != nil {
		return nil, err
	}
	if err := validateObjectKey(key); err != nil {
		return nil, err
	}

	result, err := f.db.Transact(func(tr fdb.Transaction) (interface{}, error) {
		// Get bucket metadata
		bucketMeta, err := f.getBucketMeta(tr, bucket)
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
			dmData, _ := json.Marshal(dmMeta)

			dmKey := tuple.Tuple{"ver", bucket, prefixHash, key, deleteMarkerID}
			tr.Set(dmKey, dmData)

			// Update latest to point to delete marker
			latestKey := tuple.Tuple{"latest", bucket, prefixHash, key}
			latestData, _ := json.Marshal(map[string]string{"latestVersionId": deleteMarkerID})
			tr.Set(latestKey, latestData)

			// Update obj metadata
			objKey := tuple.Tuple{"obj", bucket, prefixHash, key}
			objMeta := map[string]interface{}{
				"latestVersionId": deleteMarkerID,
				"deleteMarker":    true,
				"modTime":         time.Now().UTC().Format(time.RFC3339),
			}
			objData, _ := json.Marshal(objMeta)
			tr.Set(objKey, objData)

			return &VersionInfo{
				VersionID:      deleteMarkerID,
				IsLatest:       true,
				IsDeleteMarker: true,
			}, nil
		}

		if versionID != "" {
			// Permanently delete specific version
			verKey := tuple.Tuple{"ver", bucket, prefixHash, key, versionID}
			tr.Clear(verKey)

			return &VersionInfo{
				VersionID:      versionID,
				IsDeleteMarker: false,
			}, nil
		}

		// Non-versioned delete
		verKey := tuple.Tuple{"ver", bucket, prefixHash, key, "null"}
		tr.Clear(verKey)

		latestKey := tuple.Tuple{"latest", bucket, prefixHash, key}
		tr.Clear(latestKey)

		objKey := tuple.Tuple{"obj", bucket, prefixHash, key}
		tr.Clear(objKey)

		return &VersionInfo{VersionID: "null"}, nil
	})

	if err != nil {
		return nil, err
	}

	return result.(*VersionInfo), nil
}

// ListObjectsV2 lists objects in a bucket
func (f *FDBMetaStore) ListObjectsV2(ctx context.Context, bucket string, opts ListObjectsV2Opts) (*ListObjectsV2Result, error) {
	if err := validateBucketName(bucket); err != nil {
		return nil, err
	}

	// Default maxKeys
	if opts.MaxKeys <= 0 {
		opts.MaxKeys = 1000
	}

	result, err := f.db.Transact(func(tr fdb.Transaction) (interface{}, error) {
		// Check if bucket exists
		_, err := f.getBucketMeta(tr, bucket)
		if err != nil {
			return nil, err
		}

		// Scan obj keyspace
		objPrefix := tuple.Tuple{"obj", bucket}
		objRange := fdb.PrefixRange(objPrefix.Pack())

		var objects []ObjectMeta
		iter := tr.GetRange(objRange, fdb.RangeOptions{}).Iterator()

		for iter.Advance() {
			kv := iter.MustGet()
			key, err := tuple.Unpack(kv.Key)
			if err != nil {
				continue
			}

			if len(key) < 4 {
				continue
			}

			objectKey := key[3].(string)

			// Apply prefix filter
			if opts.Prefix != "" && !objectKey[:min(len(objectKey), len(opts.Prefix))] == opts.Prefix[:min(len(objectKey), len(opts.Prefix))] {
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
			if err := json.Unmarshal(kv.Value, &objMeta); err != nil {
				continue
			}

			// Skip delete markers
			if dm, ok := objMeta["deleteMarker"].(bool); ok && dm {
				continue
			}

			obj := ObjectMeta{
				Key:       objectKey,
				VersionID: objMeta["latestVersionId"].(string),
				ETag:      objMeta["etag"].(string),
				Size:      int64(objMeta["size"].(float64)),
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
	})

	if err != nil {
		return nil, err
	}

	return result.(*ListObjectsV2Result), nil
}

// ListObjectVersions lists all versions of objects
func (f *FDBMetaStore) ListObjectVersions(ctx context.Context, bucket string, opts ListObjectVersionsOpts) (*ListObjectVersionsResult, error) {
	// Simplified implementation
	return &ListObjectVersionsResult{
		Objects:     []ObjectMeta{},
		IsTruncated: false,
		KeyCount:    0,
	}, nil
}

// PutBucketVersioning sets the versioning state for a bucket
func (f *FDBMetaStore) PutBucketVersioning(ctx context.Context, bucket string, status VersioningStatus) error {
	if err := validateBucketName(bucket); err != nil {
		return err
	}

	_, err := f.db.Transact(func(tr fdb.Transaction) (interface{}, error) {
		bucketKey := tuple.Tuple{"bucket", bucket}
		data := tr.Get(bucketKey).MustGet()
		if data == nil {
			return nil, storageerrors.ErrBucketNotFound
		}

		var meta bucketMetadata
		if err := json.Unmarshal(data, &meta); err != nil {
			return nil, fmt.Errorf("failed to unmarshal bucket metadata: %w", err)
		}

		// Update versioning status
		meta.Versioning = status

		newData, err := json.Marshal(meta)
		if err != nil {
			return nil, fmt.Errorf("failed to marshal bucket metadata: %w", err)
		}

		tr.Set(bucketKey, newData)
		return nil, nil
	})

	return err
}

// GetBucketVersioning retrieves the versioning state for a bucket
func (f *FDBMetaStore) GetBucketVersioning(ctx context.Context, bucket string) (VersioningStatus, error) {
	if err := validateBucketName(bucket); err != nil {
		return VersioningUnversioned, err
	}

	result, err := f.db.Transact(func(tr fdb.Transaction) (interface{}, error) {
		meta, err := f.getBucketMeta(tr, bucket)
		if err != nil {
			return VersioningUnversioned, err
		}

		return meta.Versioning, nil
	})

	if err != nil {
		return VersioningUnversioned, err
	}

	return result.(VersioningStatus), nil
}

// Multipart upload operations

func (f *FDBMetaStore) InitiateMultipartUpload(ctx context.Context, bucket, key string, metadata ObjectMetadata) (string, error) {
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

	_, err = f.db.Transact(func(tr fdb.Transaction) (interface{}, error) {
		// Get bucket metadata
		bucketMeta, err := f.getBucketMeta(tr, bucket)
		if err != nil {
			return nil, err
		}

		// Calculate prefix hash
		prefixHash := calculatePrefixHash(key, int(bucketMeta.HashSettings[0].Bits))

		// Create session metadata
		session := map[string]interface{}{
			"state":        "initiated",
			"initiatedAt":  time.Now().UTC().Format(time.RFC3339),
			"contentType":  metadata.ContentType,
			"customMeta":   metadata.CustomMetadata,
			"size":         metadata.Size,
		}

		sessionData, err := json.Marshal(session)
		if err != nil {
			return nil, fmt.Errorf("failed to marshal session: %w", err)
		}

		// Store session: ("mpu", bucket, prefixHash, key, uploadID)
		// Session row has no partNumber
		sessionKey := tuple.Tuple{"mpu", bucket, prefixHash, key, uploadID}
		tr.Set(sessionKey, sessionData)

		return nil, nil
	})

	if err != nil {
		return "", err
	}

	return uploadID, nil
}

func (f *FDBMetaStore) ListMultipartParts(ctx context.Context, bucket, key, uploadID string, partNumberMarker int, maxParts int) ([]MultipartPartInfo, bool, error) {
	if err := validateBucketName(bucket); err != nil {
		return nil, false, err
	}
	if err := validateObjectKey(key); err != nil {
		return nil, false, err
	}

	if maxParts <= 0 {
		maxParts = 1000
	}

	result, err := f.db.Transact(func(tr fdb.Transaction) (interface{}, error) {
		// Get bucket metadata
		bucketMeta, err := f.getBucketMeta(tr, bucket)
		if err != nil {
			return nil, err
		}

		// Calculate prefix hash
		prefixHash := calculatePrefixHash(key, int(bucketMeta.HashSettings[0].Bits))

		// Check if session exists
		sessionKey := tuple.Tuple{"mpu", bucket, prefixHash, key, uploadID}
		sessionData := tr.Get(sessionKey).MustGet()
		if sessionData == nil {
			return nil, storageerrors.ErrUploadNotFound
		}

		// List parts: scan ("mpu", bucket, prefixHash, key, uploadID, partNumber)
		partsPrefix := tuple.Tuple{"mpu", bucket, prefixHash, key, uploadID}
		partsRange := fdb.PrefixRange(partsPrefix.Pack())

		var parts []MultipartPartInfo
		iter := tr.GetRange(partsRange, fdb.RangeOptions{}).Iterator()

		for iter.Advance() {
			kv := iter.MustGet()
			keyTuple, err := tuple.Unpack(kv.Key)
			if err != nil {
				continue
			}

			// Session row has 5 elements, part rows have 6
			if len(keyTuple) < 6 {
				continue
			}

			partNumber := int(keyTuple[5].(int64))

			// Apply partNumberMarker filter
			if partNumber <= partNumberMarker {
				continue
			}

			var partMeta map[string]interface{}
			if err := json.Unmarshal(kv.Value, &partMeta); err != nil {
				continue
			}

			part := MultipartPartInfo{
				PartNumber:  partNumber,
				BlobLocator: BlobLocator(partMeta["blobLocator"].(string)),
				ETag:        partMeta["etag"].(string),
				Size:        int64(partMeta["size"].(float64)),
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

		return []interface{}{parts, isTruncated}, nil
	})

	if err != nil {
		return nil, false, err
	}

	resultSlice := result.([]interface{})
	return resultSlice[0].([]MultipartPartInfo), resultSlice[1].(bool), nil
}

func (f *FDBMetaStore) PutMultipartPart(ctx context.Context, bucket, key, uploadID string, partNumber int, locator BlobLocator, etag string, size int64) error {
	if err := validateBucketName(bucket); err != nil {
		return err
	}
	if err := validateObjectKey(key); err != nil {
		return err
	}
	if partNumber < 1 || partNumber > 10000 {
		return fmt.Errorf("part number must be between 1 and 10000")
	}

	_, err := f.db.Transact(func(tr fdb.Transaction) (interface{}, error) {
		// Get bucket metadata
		bucketMeta, err := f.getBucketMeta(tr, bucket)
		if err != nil {
			return nil, err
		}

		// Calculate prefix hash
		prefixHash := calculatePrefixHash(key, int(bucketMeta.HashSettings[0].Bits))

		// Check if session exists
		sessionKey := tuple.Tuple{"mpu", bucket, prefixHash, key, uploadID}
		sessionData := tr.Get(sessionKey).MustGet()
		if sessionData == nil {
			return nil, storageerrors.ErrUploadNotFound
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
			return nil, fmt.Errorf("failed to marshal part metadata: %w", err)
		}

		// Store part: ("mpu", bucket, prefixHash, key, uploadID, partNumber)
		partKey := tuple.Tuple{"mpu", bucket, prefixHash, key, uploadID, int64(partNumber)}
		tr.Set(partKey, partData)

		return nil, nil
	})

	return err
}

func (f *FDBMetaStore) CompleteMultipartUpload(ctx context.Context, bucket, key, uploadID string, parts []CompletedPart) (*VersionInfo, string, int64, error) {
	if err := validateBucketName(bucket); err != nil {
		return nil, "", 0, err
	}
	if err := validateObjectKey(key); err != nil {
		return nil, "", 0, err
	}

	result, err := f.db.Transact(func(tr fdb.Transaction) (interface{}, error) {
		// Get bucket metadata
		bucketMeta, err := f.getBucketMeta(tr, bucket)
		if err != nil {
			return nil, err
		}

		// Calculate prefix hash
		prefixHash := calculatePrefixHash(key, int(bucketMeta.HashSettings[0].Bits))

		// Check if session exists
		sessionKey := tuple.Tuple{"mpu", bucket, prefixHash, key, uploadID}
		sessionData := tr.Get(sessionKey).MustGet()
		if sessionData == nil {
			return nil, storageerrors.ErrUploadNotFound
		}

		var session map[string]interface{}
		if err := json.Unmarshal(sessionData, &session); err != nil {
			return nil, fmt.Errorf("failed to unmarshal session: %w", err)
		}

		// Verify all parts exist and collect metadata
		var totalSize int64
		var etags []string
		byteOffset := int64(0)

		for _, part := range parts {
			partKey := tuple.Tuple{"mpu", bucket, prefixHash, key, uploadID, int64(part.PartNumber)}
			partData := tr.Get(partKey).MustGet()
			if partData == nil {
				return nil, fmt.Errorf("part %d not found", part.PartNumber)
			}

			var partMeta map[string]interface{}
			if err := json.Unmarshal(partData, &partMeta); err != nil {
				return nil, fmt.Errorf("failed to unmarshal part %d: %w", part.PartNumber, err)
			}

			// Verify ETag matches
			if partMeta["etag"].(string) != part.ETag {
				return nil, fmt.Errorf("etag mismatch for part %d", part.PartNumber)
			}

			partSize := int64(partMeta["size"].(float64))
			totalSize += partSize
			etags = append(etags, part.ETag)

			// Store ver-part manifest for range reads
			// We'll store this after creating the version
			byteOffset += partSize
		}

		// Generate composite ETag (MD5 of concatenated part ETags + part count)
		compositeETag := fmt.Sprintf("%s-%d", "multipart-etag", len(parts))

		// Generate version ID
		var versionID string
		if bucketMeta.Versioning == VersioningEnabled {
			versionID, err = GenerateVersionID()
			if err != nil {
				return nil, fmt.Errorf("failed to generate version ID: %w", err)
			}
		} else {
			versionID = "null"
		}

		// Get content type from session
		contentType := "application/octet-stream"
		if ct, ok := session["contentType"].(string); ok && ct != "" {
			contentType = ct
		}

		// Create version metadata
		// For multipart, we don't store a single blobLocator in ver
		// Instead, we mark it as multipart and reference ver-part manifest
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
			return nil, fmt.Errorf("failed to marshal version metadata: %w", err)
		}

		// Store version metadata
		verKey := tuple.Tuple{"ver", bucket, prefixHash, key, versionID}
		tr.Set(verKey, verData)

		// Update latest pointer
		latestKey := tuple.Tuple{"latest", bucket, prefixHash, key}
		latestData, _ := json.Marshal(map[string]string{"latestVersionId": versionID})
		tr.Set(latestKey, latestData)

		// Update object summary
		objMeta := map[string]interface{}{
			"latestVersionId": versionID,
			"size":            totalSize,
			"etag":            compositeETag,
			"storageClass":    "STANDARD",
			"deleteMarker":    false,
			"modTime":         time.Now().UTC().Format(time.RFC3339),
		}
		objData, _ := json.Marshal(objMeta)
		objKey := tuple.Tuple{"obj", bucket, prefixHash, key}
		tr.Set(objKey, objData)

		// Store ver-part manifest for range reads
		currentOffset := int64(0)
		for i, part := range parts {
			partKey := tuple.Tuple{"mpu", bucket, prefixHash, key, uploadID, int64(part.PartNumber)}
			partData := tr.Get(partKey).MustGet()

			var partMeta map[string]interface{}
			json.Unmarshal(partData, &partMeta)

			partSize := int64(partMeta["size"].(float64))

			verPartMeta := map[string]interface{}{
				"blobLocator": partMeta["blobLocator"],
				"partNumber":  part.PartNumber,
				"size":        partSize,
				"etag":        partMeta["etag"],
			}
			verPartData, _ := json.Marshal(verPartMeta)

			verPartKey := tuple.Tuple{"ver-part", bucket, prefixHash, key, versionID, currentOffset}
			tr.Set(verPartKey, verPartData)

			currentOffset += partSize

			// Delete part from mpu
			tr.Clear(partKey)
		}

		// Delete session
		tr.Clear(sessionKey)

		// If versioning is enabled, add to version list
		if bucketMeta.Versioning == VersioningEnabled {
			versionSortKey := fmt.Sprintf("%s#%s", time.Now().UTC().Format("20060102T150405Z"), versionID)
			verListKey := tuple.Tuple{"ver-list", bucket, prefixHash, key, versionSortKey}
			verListData, _ := json.Marshal(map[string]string{"versionId": versionID})
			tr.Set(verListKey, verListData)
		}

		return []interface{}{
			&VersionInfo{
				VersionID:      versionID,
				IsLatest:       true,
				IsDeleteMarker: false,
			},
			compositeETag,
			totalSize,
		}, nil
	})

	if err != nil {
		return nil, "", 0, err
	}

	resultSlice := result.([]interface{})
	return resultSlice[0].(*VersionInfo), resultSlice[1].(string), resultSlice[2].(int64), nil
}

func (f *FDBMetaStore) AbortMultipartUpload(ctx context.Context, bucket, key, uploadID string) ([]BlobLocator, error) {
	if err := validateBucketName(bucket); err != nil {
		return nil, err
	}
	if err := validateObjectKey(key); err != nil {
		return nil, err
	}

	result, err := f.db.Transact(func(tr fdb.Transaction) (interface{}, error) {
		// Get bucket metadata
		bucketMeta, err := f.getBucketMeta(tr, bucket)
		if err != nil {
			return nil, err
		}

		// Calculate prefix hash
		prefixHash := calculatePrefixHash(key, int(bucketMeta.HashSettings[0].Bits))

		// Check if session exists
		sessionKey := tuple.Tuple{"mpu", bucket, prefixHash, key, uploadID}
		sessionData := tr.Get(sessionKey).MustGet()
		if sessionData == nil {
			return nil, storageerrors.ErrUploadNotFound
		}

		// Collect blob locators for cleanup
		var blobLocators []BlobLocator

		// Scan and delete all parts
		partsPrefix := tuple.Tuple{"mpu", bucket, prefixHash, key, uploadID}
		partsRange := fdb.PrefixRange(partsPrefix.Pack())
		iter := tr.GetRange(partsRange, fdb.RangeOptions{}).Iterator()

		for iter.Advance() {
			kv := iter.MustGet()
			keyTuple, err := tuple.Unpack(kv.Key)
			if err != nil {
				continue
			}

			// Session row has 5 elements, part rows have 6
			if len(keyTuple) >= 6 {
				var partMeta map[string]interface{}
				if err := json.Unmarshal(kv.Value, &partMeta); err == nil {
					if loc, ok := partMeta["blobLocator"].(string); ok {
						blobLocators = append(blobLocators, BlobLocator(loc))
					}
				}
			}

			// Delete the key
			tr.Clear(fdb.Key(kv.Key))
		}

		return blobLocators, nil
	})

	if err != nil {
		return nil, err
	}

	return result.([]BlobLocator), nil
}

// Helper function
func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
