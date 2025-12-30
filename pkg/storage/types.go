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
}

// Storage defines the interface for object storage operations
type Storage interface {
	// Bucket operations
	CreateBucket(bucket string) error
	DeleteBucket(bucket string) error
	ListBuckets() ([]BucketInfo, error)
	BucketExists(bucket string) (bool, error)

	// Object operations
	PutObject(bucket, key string, data io.Reader, metadata ObjectMetadata) error
	GetObject(bucket, key string) (io.ReadCloser, *ObjectMetadata, error)
	HeadObject(bucket, key string) (*ObjectMetadata, error)
	DeleteObject(bucket, key string) error
	ListObjects(bucket, prefix string) ([]ObjectInfo, error)
}
