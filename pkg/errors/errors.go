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

	// ErrInvalidArgument is returned when an argument is invalid
	ErrInvalidArgument = errors.New("invalid argument")

	// ErrNoSuchUpload is returned when a multipart upload does not exist
	ErrNoSuchUpload = errors.New("no such upload")

	// ErrInvalidPart is returned when a part is invalid or does not exist
	ErrInvalidPart = errors.New("invalid part")

	// ErrInvalidPartOrder is returned when parts are not in ascending order
	ErrInvalidPartOrder = errors.New("invalid part order")

	// ErrEntityTooSmall is returned when a part is too small
	ErrEntityTooSmall = errors.New("entity too small")

	// ErrInvalidRequest is returned when the request is invalid
	ErrInvalidRequest = errors.New("invalid request")

	// ErrInvalidRange is returned when a range request is invalid or not satisfiable
	ErrInvalidRange = errors.New("invalid range")
)
