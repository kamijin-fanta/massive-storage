package storage

import (
	"io"
	"time"
)

// ChecksumAlgorithm represents supported checksum algorithms
type ChecksumAlgorithm string

const (
	ChecksumAlgorithmMD5        ChecksumAlgorithm = "MD5"
	ChecksumAlgorithmCRC64NVME  ChecksumAlgorithm = "CRC64NVME"
)

// Checksums holds multiple checksum values for an object
type Checksums struct {
	// MD5 is the MD5 hash (hex encoded)
	MD5 string `json:"md5,omitempty"`
	// CRC64NVME is the CRC64 hash using NVMe polynomial (base64 encoded)
	CRC64NVME string `json:"crc64nvme,omitempty"`
}

// ObjectMetadata holds metadata for an object
type ObjectMetadata struct {
	// ETag is the MD5 hash of the object (hex encoded)
	// Note: For backward compatibility, this is still used as the primary identifier
	ETag string `json:"etag"`
	// ContentType is the MIME type of the object
	ContentType string `json:"content_type"`
	// Size is the size of the object in bytes
	Size int64 `json:"size"`
	// LastModified is the last modification time
	LastModified time.Time `json:"last_modified"`
	// CustomMetadata holds user-defined metadata (x-amz-meta-* headers)
	CustomMetadata map[string]string `json:"custom_metadata,omitempty"`
	// Checksums holds additional checksum values beyond ETag/MD5
	Checksums *Checksums `json:"checksums,omitempty"`
	// VersionID is the version identifier (empty for unversioned objects)
	VersionID string `json:"version_id,omitempty"`
}

// BucketInfo holds information about a bucket
type BucketInfo struct {
	// Name is the bucket name
	Name string
	// CreationDate is when the bucket was created
	CreationDate time.Time
}

// ObjectInfo combines object metadata with the object key
type ObjectInfo struct {
	// Key is the object key
	Key string
	// Metadata is the object metadata
	Metadata ObjectMetadata
	// VersionID is the version identifier (empty for unversioned objects)
	VersionID string
	// IsLatest indicates if this is the latest version (computed at runtime, not persisted)
	IsLatest bool
}

// MultipartUploadSession holds information about a multipart upload session
type MultipartUploadSession struct {
	UploadID      string         `json:"upload_id"`
	Bucket        string         `json:"bucket"`
	Key           string         `json:"key"`
	InitiatedTime time.Time      `json:"initiated_time"`
	Metadata      ObjectMetadata `json:"metadata"`
}

// PartInfo holds information about an uploaded part
type PartInfo struct {
	PartNumber   int        `json:"part_number"`
	ETag         string     `json:"etag"`
	Size         int64      `json:"size"`
	LastModified time.Time  `json:"last_modified"`
	Checksums    *Checksums `json:"checksums,omitempty"`
}

// CompletedPart represents a part in CompleteMultipartUpload request
type CompletedPart struct {
	PartNumber int    `json:"part_number"`
	ETag       string `json:"etag"`
}

// RangeInfo represents a byte range for partial content
type RangeInfo struct {
	Start int64 // 開始位置（0-based）
	End   int64 // 終了位置（inclusive）
}

// CopyObjectOptions represents options for copying an object
type CopyObjectOptions struct {
	// MetadataDirective specifies whether to copy or replace metadata
	// Valid values: "COPY" (default) or "REPLACE"
	MetadataDirective string
	// Metadata holds new custom metadata when MetadataDirective is "REPLACE"
	Metadata map[string]string
	// ContentType specifies new content type when MetadataDirective is "REPLACE"
	ContentType string
}

// VersioningStatus represents the versioning state of a bucket
type VersioningStatus string

const (
	// VersioningUnversioned is the default state (no versioning)
	VersioningUnversioned VersioningStatus = ""
	// VersioningEnabled means versioning is active
	VersioningEnabled VersioningStatus = "Enabled"
	// VersioningSuspended means versioning is paused
	VersioningSuspended VersioningStatus = "Suspended"
)

// VersionInfo represents version metadata
type VersionInfo struct {
	// VersionID is the version identifier
	VersionID string
	// IsLatest indicates if this is the latest version (computed at runtime)
	IsLatest bool
	// IsDeleteMarker indicates if this version is a delete marker
	IsDeleteMarker bool
	// Key is the object key (needed for delete markers in API responses)
	Key string
	// LastModified is the last modification time (needed for delete markers in API responses)
	LastModified time.Time
}

// VersionMetadata represents metadata for a versioned object (persisted to .meta file)
type VersionMetadata struct {
	ContentType string            `json:"content_type"`
	ETag        string            `json:"etag"`
	Metadata    map[string]string `json:"metadata,omitempty"`
	VersionID   string            `json:"version_id"`
	Size        int64             `json:"size"`
}

// DeleteMarkerMetadata represents metadata for a delete marker (persisted to .meta file)
type DeleteMarkerMetadata struct {
	IsDeleteMarker bool   `json:"is_delete_marker"`
	VersionID      string `json:"version_id"`
}

// Storage defines the interface for object storage operations
type Storage interface {
	// Bucket operations
	CreateBucket(bucket string) error
	DeleteBucket(bucket string) error
	ListBuckets() ([]BucketInfo, error)
	BucketExists(bucket string) (bool, error)

	// Object operations (versioning-aware)
	PutObject(bucket, key string, data io.Reader, metadata ObjectMetadata) (*ObjectInfo, error)
	GetObject(bucket, key string, versionID string) (io.ReadCloser, *ObjectMetadata, error)
	GetObjectRange(bucket, key string, versionID string, rangeInfo *RangeInfo) (io.ReadCloser, *ObjectMetadata, error)
	HeadObject(bucket, key string, versionID string) (*ObjectMetadata, error)
	DeleteObject(bucket, key string, versionID string) (*VersionInfo, error)
	// ListObjects lists objects with pagination support
	// Returns: objects, isTruncated, error
	// If startAfter is empty, starts from the beginning
	// If maxKeys is 0, uses a default limit
	ListObjects(bucket, prefix, startAfter string, maxKeys int) ([]ObjectInfo, bool, error)
	CopyObject(srcBucket, srcKey, destBucket, destKey string, opts *CopyObjectOptions) (*ObjectMetadata, error)

	// Multipart upload operations (versioning-aware)
	InitiateMultipartUpload(bucket, key string, metadata ObjectMetadata) (uploadID string, err error)
	UploadPart(bucket, key, uploadID string, partNumber int, data io.Reader) (*PartInfo, error)
	CompleteMultipartUpload(bucket, key, uploadID string, parts []CompletedPart) (*ObjectInfo, error)
	AbortMultipartUpload(bucket, key, uploadID string) error
	ListParts(bucket, key, uploadID string, partNumberMarker int, maxParts int) ([]PartInfo, bool, error)

	// Versioning operations
	PutBucketVersioning(bucket string, status VersioningStatus) error
	GetBucketVersioning(bucket string) (VersioningStatus, error)
	ListObjectVersions(bucket, prefix, keyMarker, versionIDMarker string, maxKeys int) ([]ObjectInfo, []VersionInfo, bool, error)
}
