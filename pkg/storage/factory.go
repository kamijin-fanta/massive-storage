package storage

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/kamijin-fanta/massive-storage/pkg/config"
	"github.com/kamijin-fanta/massive-storage/pkg/storage/blob"
	"github.com/kamijin-fanta/massive-storage/pkg/storage/meta"
)

// StorageBackend wraps MetaStore and BlobStore
type StorageBackend struct {
	Meta meta.MetaStore
	Blob blob.BlobStore
}

// NewStorageBackend creates a new storage backend based on configuration
func NewStorageBackend(cfg *config.Config) (*StorageBackend, error) {
	switch cfg.StorageMode {
	case config.StorageModeLocal:
		return newLocalStorage(cfg)
	case config.StorageModeDistributed:
		return newDistributedStorage(cfg)
	default:
		return nil, fmt.Errorf("unknown storage mode: %s", cfg.StorageMode)
	}
}

// newLocalStorage creates LocalFS-based storage backend
func newLocalStorage(cfg *config.Config) (*StorageBackend, error) {
	// Create LocalFS BlobStore first
	blobStore, err := blob.NewLocalFSBlobStore(cfg.DataDir + "/blobs")
	if err != nil {
		return nil, fmt.Errorf("failed to create LocalFS blob store: %w", err)
	}

	// Create LocalFS MetaStore with BlobStore reference
	metaStore, err := meta.NewLocalFSMetaStore(cfg.DataDir+"/meta", blobStore)
	if err != nil {
		return nil, fmt.Errorf("failed to create LocalFS meta store: %w", err)
	}

	return &StorageBackend{
		Meta: metaStore,
		Blob: blobStore,
	}, nil
}

// newDistributedStorage is implemented in factory_fdb.go (with fdb build tag)
// or factory_nofdb.go (without fdb build tag)

// Type conversion helpers between storage and meta types

func toMetaObjectMetadata(m ObjectMetadata) meta.ObjectMetadata {
	var checksums *meta.Checksums
	if m.Checksums != nil {
		checksums = &meta.Checksums{
			MD5:       m.Checksums.MD5,
			CRC64NVME: m.Checksums.CRC64NVME,
		}
	}
	return meta.ObjectMetadata{
		ETag:           m.ETag,
		ContentType:    m.ContentType,
		Size:           m.Size,
		LastModified:   m.LastModified,
		CustomMetadata: m.CustomMetadata,
		Checksums:      checksums,
		VersionID:      m.VersionID,
	}
}

func fromMetaBucketInfo(buckets []meta.BucketInfo) []BucketInfo {
	result := make([]BucketInfo, len(buckets))
	for i, b := range buckets {
		result[i] = BucketInfo{
			Name:         b.Name,
			CreationDate: b.CreationDate,
		}
	}
	return result
}

func fromMetaVersionInfo(v *meta.VersionInfo) *VersionInfo {
	if v == nil {
		return nil
	}
	return &VersionInfo{
		VersionID:      v.VersionID,
		IsLatest:       v.IsLatest,
		IsDeleteMarker: v.IsDeleteMarker,
		Key:            v.Key,
		LastModified:   v.LastModified,
	}
}

func toMetaCompletedParts(parts []CompletedPart) []meta.CompletedPart {
	result := make([]meta.CompletedPart, len(parts))
	for i, p := range parts {
		result[i] = meta.CompletedPart{
			PartNumber: p.PartNumber,
			ETag:       p.ETag,
		}
	}
	return result
}

func toMetaVersioningStatus(status VersioningStatus) meta.VersioningStatus {
	return meta.VersioningStatus(status)
}

func fromMetaVersioningStatus(status meta.VersioningStatus) VersioningStatus {
	return VersioningStatus(status)
}

func fromMetaChecksums(c *meta.Checksums) *Checksums {
	if c == nil {
		return nil
	}
	return &Checksums{
		MD5:       c.MD5,
		CRC64NVME: c.CRC64NVME,
	}
}

func toMetaChecksums(c *Checksums) *meta.Checksums {
	if c == nil {
		return nil
	}
	return &meta.Checksums{
		MD5:       c.MD5,
		CRC64NVME: c.CRC64NVME,
	}
}

func fromMetaVersionInfoList(versions []meta.VersionInfo) []VersionInfo {
	result := make([]VersionInfo, len(versions))
	for i, v := range versions {
		result[i] = VersionInfo{
			VersionID:      v.VersionID,
			IsLatest:       v.IsLatest,
			IsDeleteMarker: v.IsDeleteMarker,
			Key:            v.Key,
			LastModified:   v.LastModified,
		}
	}
	return result
}

// StorageAdapter adapts MetaStore + BlobStore to the legacy Storage interface
type StorageAdapter struct {
	meta meta.MetaStore
	blob blob.BlobStore
}

// NewStorageAdapter creates a new storage adapter
func NewStorageAdapter(backend *StorageBackend) *StorageAdapter {
	return &StorageAdapter{
		meta: backend.Meta,
		blob: backend.Blob,
	}
}

// Implement Storage interface methods by delegating to MetaStore and BlobStore

// CreateBucket creates a new bucket
func (a *StorageAdapter) CreateBucket(bucket string) error {
	return a.meta.CreateBucket(context.Background(), bucket)
}

// DeleteBucket deletes a bucket
func (a *StorageAdapter) DeleteBucket(bucket string) error {
	return a.meta.DeleteBucket(context.Background(), bucket)
}

// ListBuckets lists all buckets
func (a *StorageAdapter) ListBuckets() ([]BucketInfo, error) {
	buckets, err := a.meta.ListBuckets(context.Background())
	if err != nil {
		return nil, err
	}
	return fromMetaBucketInfo(buckets), nil
}

// BucketExists checks if a bucket exists
func (a *StorageAdapter) BucketExists(bucket string) (bool, error) {
	return a.meta.BucketExists(context.Background(), bucket)
}

// PutObject stores an object
func (a *StorageAdapter) PutObject(bucket, key string, data io.Reader, metadata ObjectMetadata) (*ObjectInfo, error) {
	ctx := context.Background()

	// Upload blob
	blobLocator, etag, err := a.blob.Put(ctx, data, metadata.Size, metadata.ContentType)
	if err != nil {
		return nil, fmt.Errorf("failed to store blob: %w", err)
	}

	// Store metadata
	input := meta.PutObjectMetaInput{
		BlobLocator:    blobLocator,
		ETag:           etag,
		Size:           metadata.Size,
		ContentType:    metadata.ContentType,
		CustomMetadata: metadata.CustomMetadata,
		Checksums:      toMetaChecksums(metadata.Checksums),
	}

	versionInfo, err := a.meta.PutObject(ctx, bucket, key, input)
	if err != nil {
		// Try to clean up the blob on metadata failure
		if delErr := a.blob.Delete(ctx, blobLocator); delErr != nil { //nolint:staticcheck // SA9003: best effort cleanup, error intentionally ignored
			// Best effort cleanup - ignore delete errors
		}
		return nil, fmt.Errorf("failed to store metadata: %w", err)
	}

	return &ObjectInfo{
		Key: key,
		Metadata: ObjectMetadata{
			ETag:           etag,
			ContentType:    metadata.ContentType,
			Size:           metadata.Size,
			CustomMetadata: metadata.CustomMetadata,
			Checksums:      metadata.Checksums,
			VersionID:      versionInfo.VersionID,
		},
		VersionID: versionInfo.VersionID,
		IsLatest:  versionInfo.IsLatest,
	}, nil
}

// GetObject retrieves an object
func (a *StorageAdapter) GetObject(bucket, key string, versionID string) (io.ReadCloser, *ObjectMetadata, error) {
	ctx := context.Background()

	// Get metadata
	objMeta, err := a.meta.GetObject(ctx, bucket, key, versionID)
	if err != nil {
		return nil, nil, err
	}

	// Get blob
	var reader io.ReadCloser
	if strings.HasPrefix(string(objMeta.BlobLocator), "multipart:") {
		// Multipart object
		reader = newMultipartBlobReader(ctx, a.meta, a.blob, bucket, key, objMeta.VersionID, 0, objMeta.Size-1)
	} else {
		// Normal object
		var err error
		reader, err = a.blob.Get(ctx, objMeta.BlobLocator)
		if err != nil {
			return nil, nil, fmt.Errorf("failed to retrieve blob: %w", err)
		}
	}

	metadata := &ObjectMetadata{
		ETag:           objMeta.ETag,
		ContentType:    objMeta.ContentType,
		Size:           objMeta.Size,
		LastModified:   objMeta.LastModified,
		CustomMetadata: objMeta.CustomMetadata,
		Checksums:      fromMetaChecksums(objMeta.Checksums),
		VersionID:      objMeta.VersionID,
	}

	return reader, metadata, nil
}

// GetObjectRange retrieves a partial object content
func (a *StorageAdapter) GetObjectRange(bucket, key string, versionID string, rangeInfo *RangeInfo) (io.ReadCloser, *ObjectMetadata, error) {
	ctx := context.Background()

	// Get metadata
	objMeta, err := a.meta.GetObject(ctx, bucket, key, versionID)
	if err != nil {
		return nil, nil, err
	}

	// Get blob range
	var reader io.ReadCloser
	if strings.HasPrefix(string(objMeta.BlobLocator), "multipart:") {
		// Multipart object
		start := int64(0)
		end := objMeta.Size - 1
		if rangeInfo != nil {
			start = rangeInfo.Start
			end = rangeInfo.End
		}
		reader = newMultipartBlobReader(ctx, a.meta, a.blob, bucket, key, objMeta.VersionID, start, end)
	} else {
		// Normal object
		var blobRange *blob.RangeInfo
		if rangeInfo != nil {
			blobRange = &blob.RangeInfo{
				Start: rangeInfo.Start,
				End:   rangeInfo.End,
			}
		}

		var err error
		reader, err = a.blob.GetRange(ctx, objMeta.BlobLocator, blobRange)
		if err != nil {
			return nil, nil, fmt.Errorf("failed to retrieve blob range: %w", err)
		}
	}

	metadata := &ObjectMetadata{
		ETag:           objMeta.ETag,
		ContentType:    objMeta.ContentType,
		Size:           objMeta.Size,
		LastModified:   objMeta.LastModified,
		CustomMetadata: objMeta.CustomMetadata,
		Checksums:      fromMetaChecksums(objMeta.Checksums),
		VersionID:      objMeta.VersionID,
	}

	return reader, metadata, nil
}

// HeadObject retrieves object metadata without the data
func (a *StorageAdapter) HeadObject(bucket, key string, versionID string) (*ObjectMetadata, error) {
	ctx := context.Background()

	objMeta, err := a.meta.HeadObject(ctx, bucket, key, versionID)
	if err != nil {
		return nil, err
	}

	return &ObjectMetadata{
		ETag:           objMeta.ETag,
		ContentType:    objMeta.ContentType,
		Size:           objMeta.Size,
		LastModified:   objMeta.LastModified,
		CustomMetadata: objMeta.CustomMetadata,
		Checksums:      fromMetaChecksums(objMeta.Checksums),
		VersionID:      objMeta.VersionID,
	}, nil
}

// DeleteObject deletes an object
func (a *StorageAdapter) DeleteObject(bucket, key string, versionID string) (*VersionInfo, error) {
	ctx := context.Background()

	// Delete metadata (may create delete marker)
	versionInfo, err := a.meta.DeleteObject(ctx, bucket, key, versionID)
	if err != nil {
		return nil, err
	}

	// Note: We don't immediately delete the blob to support versioning
	// Blob cleanup should be handled by a separate GC process

	return fromMetaVersionInfo(versionInfo), nil
}

// ListObjects lists objects in a bucket
func (a *StorageAdapter) ListObjects(bucket, prefix, startAfter string, maxKeys int) ([]ObjectInfo, bool, error) {
	ctx := context.Background()

	opts := meta.ListObjectsV2Opts{
		Prefix:     prefix,
		StartAfter: startAfter,
		MaxKeys:    maxKeys,
	}

	result, err := a.meta.ListObjectsV2(ctx, bucket, opts)
	if err != nil {
		return nil, false, err
	}

	var objects []ObjectInfo
	for _, obj := range result.Objects {
		objects = append(objects, ObjectInfo{
			Key: obj.Key,
			Metadata: ObjectMetadata{
				ETag:         obj.ETag,
				ContentType:  obj.ContentType,
				Size:         obj.Size,
				LastModified: obj.LastModified,
				VersionID:    obj.VersionID,
			},
			VersionID: obj.VersionID,
			IsLatest:  obj.IsLatest,
		})
	}

	return objects, result.IsTruncated, nil
}

// CopyObject copies an object
func (a *StorageAdapter) CopyObject(srcBucket, srcKey, destBucket, destKey string, opts *CopyObjectOptions) (*ObjectMetadata, error) {
	// Implementation: Get source object, then put to destination
	// This is simplified and may not be optimal for large objects
	return nil, fmt.Errorf("CopyObject not yet implemented for adapter")
}

// InitiateMultipartUpload starts a new multipart upload session
func (a *StorageAdapter) InitiateMultipartUpload(bucket, key string, metadata ObjectMetadata) (uploadID string, err error) {
	return a.meta.InitiateMultipartUpload(context.Background(), bucket, key, toMetaObjectMetadata(metadata))
}

// UploadPart uploads a part for a multipart upload
func (a *StorageAdapter) UploadPart(bucket, key, uploadID string, partNumber int, data io.Reader) (*PartInfo, error) {
	ctx := context.Background()

	// Upload part blob
	blobLocator, etag, err := a.blob.Put(ctx, data, 0, "application/octet-stream")
	if err != nil {
		return nil, fmt.Errorf("failed to upload part blob: %w", err)
	}

	// Get blob size
	size, err := a.blob.Head(ctx, blobLocator)
	if err != nil {
		return nil, fmt.Errorf("failed to get part size: %w", err)
	}

	// Store part metadata
	err = a.meta.PutMultipartPart(ctx, bucket, key, uploadID, partNumber, blobLocator, etag, size)
	if err != nil {
		// Try to clean up the blob on metadata failure
		if delErr := a.blob.Delete(ctx, blobLocator); delErr != nil { //nolint:staticcheck // SA9003: best effort cleanup, error intentionally ignored
			// Best effort cleanup - ignore delete errors
		}
		return nil, fmt.Errorf("failed to store part metadata: %w", err)
	}

	return &PartInfo{
		PartNumber: partNumber,
		ETag:       etag,
		Size:       size,
	}, nil
}

// CompleteMultipartUpload completes a multipart upload
func (a *StorageAdapter) CompleteMultipartUpload(bucket, key, uploadID string, parts []CompletedPart) (*ObjectInfo, error) {
	ctx := context.Background()

	versionInfo, etag, totalSize, err := a.meta.CompleteMultipartUpload(ctx, bucket, key, uploadID, toMetaCompletedParts(parts))
	if err != nil {
		return nil, err
	}

	return &ObjectInfo{
		Key: key,
		Metadata: ObjectMetadata{
			ETag:      etag,
			Size:      totalSize,
			VersionID: versionInfo.VersionID,
		},
		VersionID: versionInfo.VersionID,
		IsLatest:  versionInfo.IsLatest,
	}, nil
}

// AbortMultipartUpload aborts a multipart upload
func (a *StorageAdapter) AbortMultipartUpload(bucket, key, uploadID string) error {
	ctx := context.Background()

	// Get blob locators to clean up
	blobLocators, err := a.meta.AbortMultipartUpload(ctx, bucket, key, uploadID)
	if err != nil {
		return err
	}

	// Clean up blobs
	for _, loc := range blobLocators {
		if err := a.blob.Delete(ctx, loc); err != nil { //nolint:staticcheck // SA9003: best effort cleanup, error intentionally ignored
			// Ignore errors, best effort cleanup
		}
	}

	return nil
}

// ListParts lists uploaded parts for a multipart upload
func (a *StorageAdapter) ListParts(bucket, key, uploadID string, partNumberMarker int, maxParts int) ([]PartInfo, bool, error) {
	parts, isTruncated, err := a.meta.ListMultipartParts(context.Background(), bucket, key, uploadID, partNumberMarker, maxParts)
	if err != nil {
		return nil, false, err
	}

	var result []PartInfo
	for _, p := range parts {
		result = append(result, PartInfo{
			PartNumber:   p.PartNumber,
			ETag:         p.ETag,
			Size:         p.Size,
			LastModified: p.LastModified,
		})
	}

	return result, isTruncated, nil
}

// PutBucketVersioning sets the versioning state for a bucket
func (a *StorageAdapter) PutBucketVersioning(bucket string, status VersioningStatus) error {
	return a.meta.PutBucketVersioning(context.Background(), bucket, toMetaVersioningStatus(status))
}

// GetBucketVersioning retrieves the versioning state for a bucket
func (a *StorageAdapter) GetBucketVersioning(bucket string) (VersioningStatus, error) {
	status, err := a.meta.GetBucketVersioning(context.Background(), bucket)
	if err != nil {
		return "", err
	}
	return fromMetaVersioningStatus(status), nil
}

// ListObjectVersions lists all versions of objects in a bucket
func (a *StorageAdapter) ListObjectVersions(bucket, prefix, keyMarker, versionIDMarker string, maxKeys int) ([]ObjectInfo, []VersionInfo, bool, error) {
	ctx := context.Background()

	opts := meta.ListObjectVersionsOpts{
		Prefix:          prefix,
		KeyMarker:       keyMarker,
		VersionIDMarker: versionIDMarker,
		MaxKeys:         maxKeys,
	}

	result, err := a.meta.ListObjectVersions(ctx, bucket, opts)
	if err != nil {
		return nil, nil, false, err
	}

	var objects []ObjectInfo
	for _, obj := range result.Objects {
		objects = append(objects, ObjectInfo{
			Key: obj.Key,
			Metadata: ObjectMetadata{
				ETag:         obj.ETag,
				ContentType:  obj.ContentType,
				Size:         obj.Size,
				LastModified: obj.LastModified,
				VersionID:    obj.VersionID,
			},
			VersionID: obj.VersionID,
			IsLatest:  obj.IsLatest,
		})
	}

	return objects, fromMetaVersionInfoList(result.DeleteMarkers), result.IsTruncated, nil
}
