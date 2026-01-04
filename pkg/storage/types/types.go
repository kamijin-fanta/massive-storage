package types

// BlobLocator is a unique identifier for a blob in the blob store
type BlobLocator string

// RangeInfo specifies a byte range for partial reads
type RangeInfo struct {
	Start int64
	End   int64 // inclusive
}
