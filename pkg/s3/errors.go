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

	// ErrCodeAccessDenied - access denied
	ErrCodeAccessDenied = S3ErrorCode{
		Code:       "AccessDenied",
		Message:    "Access Denied",
		HTTPStatus: http.StatusForbidden,
	}

	// ErrCodeSignatureDoesNotMatch - signature mismatch
	ErrCodeSignatureDoesNotMatch = S3ErrorCode{
		Code:       "SignatureDoesNotMatch",
		Message:    "The request signature we calculated does not match the signature you provided",
		HTTPStatus: http.StatusForbidden,
	}

	// ErrCodeInvalidAccessKeyId - invalid access key
	ErrCodeInvalidAccessKeyId = S3ErrorCode{
		Code:       "InvalidAccessKeyId",
		Message:    "The AWS Access Key Id you provided does not exist in our records",
		HTTPStatus: http.StatusForbidden,
	}

	// ErrCodeRequestTimeTooSkewed - request time too skewed
	ErrCodeRequestTimeTooSkewed = S3ErrorCode{
		Code:       "RequestTimeTooSkewed",
		Message:    "The difference between the request time and the current time is too large",
		HTTPStatus: http.StatusForbidden,
	}

	// ErrCodeMissingSecurityHeader - missing authorization header
	ErrCodeMissingSecurityHeader = S3ErrorCode{
		Code:       "MissingSecurityHeader",
		Message:    "Your request was missing a required header",
		HTTPStatus: http.StatusBadRequest,
	}

	// ErrCodeInvalidDigest - checksum mismatch
	ErrCodeInvalidDigest = S3ErrorCode{
		Code:       "InvalidDigest",
		Message:    "The Content-MD5 or checksum value you specified did not match what we received",
		HTTPStatus: http.StatusBadRequest,
	}

	// ErrCodeEntityTooLarge - object size exceeds maximum
	ErrCodeEntityTooLarge = S3ErrorCode{
		Code:       "EntityTooLarge",
		Message:    "Your proposed upload exceeds the maximum allowed object size",
		HTTPStatus: http.StatusBadRequest,
	}

	// ErrCodeMissingContentLength - Content-Length header is missing
	ErrCodeMissingContentLength = S3ErrorCode{
		Code:       "MissingContentLength",
		Message:    "You must provide the Content-Length HTTP header",
		HTTPStatus: http.StatusLengthRequired,
	}

	// ErrCodeNoSuchUpload - multipart upload does not exist
	ErrCodeNoSuchUpload = S3ErrorCode{
		Code:       "NoSuchUpload",
		Message:    "The specified multipart upload does not exist",
		HTTPStatus: http.StatusNotFound,
	}

	// ErrCodeInvalidPart - one or more parts are invalid
	ErrCodeInvalidPart = S3ErrorCode{
		Code:       "InvalidPart",
		Message:    "One or more of the specified parts could not be found",
		HTTPStatus: http.StatusBadRequest,
	}

	// ErrCodeInvalidPartOrder - parts are not in ascending order
	ErrCodeInvalidPartOrder = S3ErrorCode{
		Code:       "InvalidPartOrder",
		Message:    "The list of parts was not in ascending order",
		HTTPStatus: http.StatusBadRequest,
	}

	// ErrCodeEntityTooSmall - part is too small
	ErrCodeEntityTooSmall = S3ErrorCode{
		Code:       "EntityTooSmall",
		Message:    "Your proposed upload is smaller than the minimum allowed object size",
		HTTPStatus: http.StatusBadRequest,
	}

	// ErrCodeInvalidRequest - invalid request
	ErrCodeInvalidRequest = S3ErrorCode{
		Code:       "InvalidRequest",
		Message:    "The request is invalid",
		HTTPStatus: http.StatusBadRequest,
	}

	// ErrCodeMalformedXML - malformed XML in request body
	ErrCodeMalformedXML = S3ErrorCode{
		Code:       "MalformedXML",
		Message:    "The XML you provided was not well-formed or did not validate against our published schema",
		HTTPStatus: http.StatusBadRequest,
	}

	// ErrCodeNotImplemented - functionality not implemented
	ErrCodeNotImplemented = S3ErrorCode{
		Code:       "NotImplemented",
		Message:    "A header you provided implies functionality that is not implemented",
		HTTPStatus: http.StatusNotImplemented,
	}

	// ErrCodeInvalidRange - requested range is not satisfiable
	ErrCodeInvalidRange = S3ErrorCode{
		Code:       "InvalidRange",
		Message:    "The requested range is not satisfiable",
		HTTPStatus: http.StatusRequestedRangeNotSatisfiable,
	}

	// ErrCodePreconditionFailed - conditional request failed
	ErrCodePreconditionFailed = S3ErrorCode{
		Code:       "PreconditionFailed",
		Message:    "At least one of the preconditions you specified did not hold",
		HTTPStatus: http.StatusPreconditionFailed,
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
	case errors.ErrInvalidArgument:
		return ErrCodeInvalidArgument
	case errors.ErrNoSuchUpload:
		return ErrCodeNoSuchUpload
	case errors.ErrInvalidPart:
		return ErrCodeInvalidPart
	case errors.ErrInvalidPartOrder:
		return ErrCodeInvalidPartOrder
	case errors.ErrEntityTooSmall:
		return ErrCodeEntityTooSmall
	case errors.ErrInvalidRequest:
		return ErrCodeInvalidRequest
	case errors.ErrInvalidRange:
		return ErrCodeInvalidRange
	default:
		return ErrCodeInternalError
	}
}
