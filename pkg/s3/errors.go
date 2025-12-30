package s3

import (
	"encoding/xml"
	"net/http"

	"github.com/kamijin-fanta/massive-storage/pkg/errors"
)

// S3ErrorCode represents S3 error codes
type S3ErrorCode struct {
	Code       string
	Message    string
	HTTPStatus int
}

var (
	// ErrCodeNoSuchBucket - bucket does not exist
	ErrCodeNoSuchBucket = S3ErrorCode{
		Code:       "NoSuchBucket",
		Message:    "The specified bucket does not exist",
		HTTPStatus: http.StatusNotFound,
	}

	// ErrCodeBucketAlreadyExists - bucket already exists
	ErrCodeBucketAlreadyExists = S3ErrorCode{
		Code:       "BucketAlreadyExists",
		Message:    "The requested bucket name already exists",
		HTTPStatus: http.StatusConflict,
	}

	// ErrCodeBucketNotEmpty - bucket is not empty
	ErrCodeBucketNotEmpty = S3ErrorCode{
		Code:       "BucketNotEmpty",
		Message:    "The bucket you tried to delete is not empty",
		HTTPStatus: http.StatusConflict,
	}

	// ErrCodeNoSuchKey - object does not exist
	ErrCodeNoSuchKey = S3ErrorCode{
		Code:       "NoSuchKey",
		Message:    "The specified key does not exist",
		HTTPStatus: http.StatusNotFound,
	}

	// ErrCodeInvalidBucketName - invalid bucket name
	ErrCodeInvalidBucketName = S3ErrorCode{
		Code:       "InvalidBucketName",
		Message:    "The specified bucket is not valid",
		HTTPStatus: http.StatusBadRequest,
	}

	// ErrCodeInvalidArgument - invalid argument
	ErrCodeInvalidArgument = S3ErrorCode{
		Code:       "InvalidArgument",
		Message:    "Invalid Argument",
		HTTPStatus: http.StatusBadRequest,
	}

	// ErrCodeInternalError - internal server error
	ErrCodeInternalError = S3ErrorCode{
		Code:       "InternalError",
		Message:    "We encountered an internal error. Please try again.",
		HTTPStatus: http.StatusInternalServerError,
	}
)

// WriteErrorResponse writes an S3-compatible error response
func WriteErrorResponse(w http.ResponseWriter, errCode S3ErrorCode, resource string) {
	w.Header().Set("Content-Type", "application/xml")
	w.WriteHeader(errCode.HTTPStatus)

	errorResp := ErrorResponse{
		Code:     errCode.Code,
		Message:  errCode.Message,
		Resource: resource,
	}

	xml.NewEncoder(w).Encode(errorResp)
}

// ConvertStorageError converts storage layer errors to S3 error codes
func ConvertStorageError(err error) S3ErrorCode {
	switch err {
	case errors.ErrBucketNotFound:
		return ErrCodeNoSuchBucket
	case errors.ErrBucketAlreadyExists:
		return ErrCodeBucketAlreadyExists
	case errors.ErrBucketNotEmpty:
		return ErrCodeBucketNotEmpty
	case errors.ErrObjectNotFound:
		return ErrCodeNoSuchKey
	case errors.ErrInvalidBucketName:
		return ErrCodeInvalidBucketName
	case errors.ErrInvalidObjectKey:
		return ErrCodeInvalidArgument
	default:
		return ErrCodeInternalError
	}
}
