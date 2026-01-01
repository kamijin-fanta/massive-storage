package meta

import (
	"crypto/rand"
	"encoding/base64"
	"time"
)

// BucketInfo holds information about a bucket
type BucketInfo struct {
	Name         string
	CreationDate time.Time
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

// GenerateVersionID generates a unique, unpredictable version ID
func GenerateVersionID() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.URLEncoding.EncodeToString(b), nil
}

// VersionInfo represents version metadata
type VersionInfo struct {
	VersionID      string
	IsLatest       bool
	IsDeleteMarker bool
	Key            string
	LastModified   time.Time
}

// Checksums holds multiple checksum values for an object
type Checksums struct {
	MD5       string `json:"md5,omitempty"`
	CRC64NVME string `json:"crc64nvme,omitempty"`
}

// ObjectMetadata holds metadata for an object
type ObjectMetadata struct {
	ETag           string
	ContentType    string
	Size           int64
	LastModified   time.Time
	CustomMetadata map[string]string
	Checksums      *Checksums
	VersionID      string
}

// CompletedPart represents a part in CompleteMultipartUpload request
type CompletedPart struct {
	PartNumber int
	ETag       string
}
