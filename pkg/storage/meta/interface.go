package meta

import (
	"context"
	"time"

	"github.com/kamijin-fanta/massive-storage/pkg/storage/types"
)

// BlobLocator is an alias for types.BlobLocator for backward compatibility
type BlobLocator = types.BlobLocator

// PutObjectMetaInput holds metadata for storing an object
type PutObjectMetaInput struct {
	BlobLocator    BlobLocator
	ETag           string
	Size           int64
	ContentType    string
	CustomMetadata map[string]string
	Checksums      *Checksums
}

// ObjectMeta represents object metadata stored in the meta store
type ObjectMeta struct {
	Key            string
	VersionID      string
	BlobLocator    BlobLocator
	ETag           string
	Size           int64
	ContentType    string
	CustomMetadata map[string]string
	Checksums      *Checksums
	LastModified   time.Time
	IsDeleteMarker bool
	IsLatest       bool
}

// ListObjectsV2Opts represents options for ListObjectsV2
type ListObjectsV2Opts struct {
	Prefix            string
	Delimiter         string
	StartAfter        string
	ContinuationToken string
	MaxKeys           int
}

// ListObjectsV2Result represents the result of ListObjectsV2
type ListObjectsV2Result struct {
	Objects               []ObjectMeta
	CommonPrefixes        []string
	IsTruncated           bool
	NextContinuationToken string
	KeyCount              int
}

// ListObjectVersionsOpts represents options for ListObjectVersions
type ListObjectVersionsOpts struct {
	Prefix          string
	Delimiter       string
	KeyMarker       string
	VersionIDMarker string
	MaxKeys         int
}

// ListObjectVersionsResult represents the result of ListObjectVersions
type ListObjectVersionsResult struct {
	Objects             []ObjectMeta
	DeleteMarkers       []VersionInfo
	CommonPrefixes      []string
	IsTruncated         bool
	NextKeyMarker       string
	NextVersionIDMarker string
	KeyCount            int
}

// MultipartSessionInfo represents a multipart upload session
type MultipartSessionInfo struct {
	UploadID      string
	Bucket        string
	Key           string
	InitiatedTime time.Time
	Metadata      ObjectMetadata
}

// MultipartPartInfo represents information about an uploaded part
type MultipartPartInfo struct {
	PartNumber   int
	BlobLocator  BlobLocator
	ETag         string
	Size         int64
	LastModified time.Time
}

// ObjectPartInfo represents a part manifest for completed multipart objects.
// Used for reading multipart objects by streaming parts.
type ObjectPartInfo struct {
	BlobLocator BlobLocator
	ByteOffset  int64 // Byte offset from the start of the object
	Size        int64
	PartNumber  int
}

// MetaStore defines the interface for metadata storage operations
type MetaStore interface {
	// Bucket operations
	CreateBucket(ctx context.Context, bucket string) error
	DeleteBucket(ctx context.Context, bucket string) error
	ListBuckets(ctx context.Context) ([]BucketInfo, error)
	BucketExists(ctx context.Context, bucket string) (bool, error)

	// Object metadata operations
	PutObject(ctx context.Context, bucket, key string, input PutObjectMetaInput) (*VersionInfo, error)
	GetObject(ctx context.Context, bucket, key, versionID string) (*ObjectMeta, error)
	HeadObject(ctx context.Context, bucket, key, versionID string) (*ObjectMeta, error)
	DeleteObject(ctx context.Context, bucket, key, versionID string) (*VersionInfo, error)
	ListObjectsV2(ctx context.Context, bucket string, opts ListObjectsV2Opts) (*ListObjectsV2Result, error)
	ListObjectVersions(ctx context.Context, bucket string, opts ListObjectVersionsOpts) (*ListObjectVersionsResult, error)

	// Versioning operations
	PutBucketVersioning(ctx context.Context, bucket string, status VersioningStatus) error
	GetBucketVersioning(ctx context.Context, bucket string) (VersioningStatus, error)

	// Multipart upload operations
	InitiateMultipartUpload(ctx context.Context, bucket, key string, metadata ObjectMetadata) (string, error)
	ListMultipartParts(ctx context.Context, bucket, key, uploadID string, partNumberMarker int, maxParts int) ([]MultipartPartInfo, bool, error)
	PutMultipartPart(ctx context.Context, bucket, key, uploadID string, partNumber int, locator BlobLocator, etag string, size int64) error
	CompleteMultipartUpload(ctx context.Context, bucket, key, uploadID string, parts []CompletedPart) (*VersionInfo, string /*composite etag*/, int64 /*total size*/, error)
	AbortMultipartUpload(ctx context.Context, bucket, key, uploadID string) ([]BlobLocator, error)

	// GetObjectParts returns parts starting from the given byte offset.
	// limit: max number of parts to return
	// Returns:
	//   - parts: matching parts (up to limit)
	//   - hasMore: true if more parts exist after these
	GetObjectParts(ctx context.Context, bucket, key, versionID string, byteOffset int64, limit int) (parts []ObjectPartInfo, hasMore bool, err error)
}
