package errors

import "errors"

var (
	// ErrBucketNotFound is returned when a bucket does not exist
	ErrBucketNotFound = errors.New("bucket not found")

	// ErrBucketAlreadyExists is returned when trying to create a bucket that already exists
	ErrBucketAlreadyExists = errors.New("bucket already exists")

	// ErrBucketNotEmpty is returned when trying to delete a non-empty bucket
	ErrBucketNotEmpty = errors.New("bucket not empty")

	// ErrObjectNotFound is returned when an object does not exist
	ErrObjectNotFound = errors.New("object not found")

	// ErrInvalidBucketName is returned when the bucket name is invalid
	ErrInvalidBucketName = errors.New("invalid bucket name")

	// ErrInvalidObjectKey is returned when the object key is invalid
	ErrInvalidObjectKey = errors.New("invalid object key")
)
