package s3

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/kamijin-fanta/massive-storage/pkg/checksum"
	"github.com/kamijin-fanta/massive-storage/pkg/chunked"
	"github.com/kamijin-fanta/massive-storage/pkg/storage"
)

// Handler implements S3-compatible HTTP API handlers
type Handler struct {
	storage       storage.Storage
	verifier      *SignatureVerifier
	enableAuth    bool
	maxObjectSize int64
}

// NewHandler creates a new S3 API handler
func NewHandler(store storage.Storage) *Handler {
	return &Handler{
		storage:       store,
		enableAuth:    false,
		maxObjectSize: 5 * 1024 * 1024 * 1024, // 5GB default
	}
}

// NewHandlerWithAuth creates a new S3 API handler with authentication enabled
func NewHandlerWithAuth(store storage.Storage, accessKey, secretKey string) *Handler {
	return &Handler{
		storage:       store,
		verifier:      NewSignatureVerifier(accessKey, secretKey),
		enableAuth:    true,
		maxObjectSize: 5 * 1024 * 1024 * 1024, // 5GB default
	}
}

// NewHandlerWithConfig creates a new S3 API handler with full configuration
func NewHandlerWithConfig(store storage.Storage, accessKey, secretKey string, enableAuth bool, maxObjectSize int64) *Handler {
	handler := &Handler{
		storage:       store,
		enableAuth:    enableAuth,
		maxObjectSize: maxObjectSize,
	}
	if enableAuth {
		handler.verifier = NewSignatureVerifier(accessKey, secretKey)
	}
	return handler
}

// ServeHTTP routes incoming requests to the appropriate handler
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// Verify signature if authentication is enabled
	if h.enableAuth {
		if err := h.verifySignature(r); err != nil {
			h.handleAuthError(w, r, err)
			return
		}
	}

	// Parse path: /{bucket}/{key...}
	path := strings.TrimPrefix(r.URL.Path, "/")
	parts := strings.SplitN(path, "/", 2)

	// Root path - ListBuckets
	if path == "" {
		if r.Method == http.MethodGet {
			h.handleListBuckets(w, r)
			return
		}
		WriteErrorResponse(w, ErrCodeInvalidArgument, "/")
		return
	}

	bucket := parts[0]
	var key string
	if len(parts) > 1 {
		key = parts[1]
	}

	// Bucket-level operations
	if key == "" {
		h.handleBucketOperation(w, r, bucket)
		return
	}

	// Object-level operations
	h.handleObjectOperation(w, r, bucket, key)
}

// handleListBuckets handles GET / (ListBuckets)
func (h *Handler) handleListBuckets(w http.ResponseWriter, r *http.Request) {
	buckets, err := h.storage.ListBuckets()
	if err != nil {
		WriteErrorResponse(w, ErrCodeInternalError, "/")
		return
	}

	result := ListAllMyBucketsResult{
		Xmlns: "http://s3.amazonaws.com/doc/2006-03-01/",
		Owner: Owner{
			ID:          "massive-storage",
			DisplayName: "massive-storage",
		},
		Buckets: Buckets{
			Bucket: make([]Bucket, len(buckets)),
		},
	}

	for i, b := range buckets {
		result.Buckets.Bucket[i] = Bucket{
			Name:         b.Name,
			CreationDate: b.CreationDate,
		}
	}

	w.Header().Set("Content-Type", "application/xml")
	w.WriteHeader(http.StatusOK)
	xml.NewEncoder(w).Encode(result)
}

// handleBucketOperation handles bucket-level operations
func (h *Handler) handleBucketOperation(w http.ResponseWriter, r *http.Request, bucket string) {
	query := r.URL.Query()

	// Check for versioning operation
	if _, hasVersioning := query["versioning"]; hasVersioning {
		if r.Method == http.MethodPut {
			h.handlePutBucketVersioning(w, r, bucket)
			return
		} else if r.Method == http.MethodGet {
			h.handleGetBucketVersioning(w, r, bucket)
			return
		}
		WriteErrorResponse(w, ErrCodeInvalidArgument, "/"+bucket)
		return
	}

	// Check for DeleteObjects operation
	if _, hasDelete := query["delete"]; hasDelete {
		if r.Method == http.MethodPost {
			h.handleDeleteObjects(w, r, bucket)
			return
		}
		WriteErrorResponse(w, ErrCodeInvalidArgument, "/"+bucket)
		return
	}

	// Check for GetBucketLocation operation
	if _, hasLocation := query["location"]; hasLocation {
		if r.Method == http.MethodGet {
			h.handleGetBucketLocation(w, r, bucket)
			return
		}
		WriteErrorResponse(w, ErrCodeInvalidArgument, "/"+bucket)
		return
	}

	// Check for unsupported query parameters
	unsupportedParams := []string{
		"acl", "cors", "website", "logging", "policy",
		"lifecycle", "replication", "tagging", "requestPayment",
		"analytics", "metrics", "inventory", "encryption", "accelerate",
		"notification", "object-lock", "intelligent-tiering", "ownership-controls",
	}

	for _, param := range unsupportedParams {
		if _, exists := query[param]; exists {
			WriteErrorResponse(w, ErrCodeNotImplemented, "/"+bucket)
			return
		}
	}

	switch r.Method {
	case http.MethodHead:
		// HeadBucket
		h.handleHeadBucket(w, r, bucket)
	case http.MethodGet:
		// Check for ListObjectVersions
		if _, hasVersions := query["versions"]; hasVersions {
			h.handleListObjectVersions(w, r, bucket)
			return
		}
		// Validate list-type parameter for ListObjectsV2
		listType := query.Get("list-type")
		if listType == "2" {
			h.handleListObjectsV2(w, r, bucket)
		} else if listType == "" || listType == "1" {
			// ListObjects v1 is not implemented
			WriteErrorResponse(w, ErrCodeNotImplemented, "/"+bucket)
		} else {
			WriteErrorResponse(w, ErrCodeInvalidArgument, "/"+bucket)
		}
	case http.MethodPut:
		// CreateBucket
		h.handleCreateBucket(w, r, bucket)
	case http.MethodDelete:
		// DeleteBucket
		h.handleDeleteBucket(w, r, bucket)
	default:
		WriteErrorResponse(w, ErrCodeInvalidArgument, "/"+bucket)
	}
}

// handleHeadBucket handles HEAD /{bucket}
func (h *Handler) handleHeadBucket(w http.ResponseWriter, r *http.Request, bucket string) {
	exists, err := h.storage.BucketExists(bucket)
	if err != nil {
		WriteErrorResponse(w, ErrCodeInternalError, "/"+bucket)
		return
	}

	if !exists {
		WriteErrorResponse(w, ErrCodeNoSuchBucket, "/"+bucket)
		return
	}

	w.WriteHeader(http.StatusOK)
}

// handleGetBucketLocation handles GET /{bucket}?location
func (h *Handler) handleGetBucketLocation(w http.ResponseWriter, r *http.Request, bucket string) {
	exists, err := h.storage.BucketExists(bucket)
	if err != nil {
		WriteErrorResponse(w, ErrCodeInternalError, "/"+bucket)
		return
	}

	if !exists {
		WriteErrorResponse(w, ErrCodeNoSuchBucket, "/"+bucket)
		return
	}

	// Return default region (us-east-1)
	type LocationConstraint struct {
		XMLName  xml.Name `xml:"LocationConstraint"`
		Location string   `xml:",chardata"`
		Xmlns    string   `xml:"xmlns,attr"`
	}

	result := LocationConstraint{
		Location: "us-east-1",
		Xmlns:    "http://s3.amazonaws.com/doc/2006-03-01/",
	}

	w.Header().Set("Content-Type", "application/xml")
	w.WriteHeader(http.StatusOK)
	xml.NewEncoder(w).Encode(result)
}

// handleCreateBucket handles PUT /{bucket}
func (h *Handler) handleCreateBucket(w http.ResponseWriter, r *http.Request, bucket string) {
	err := h.storage.CreateBucket(bucket)
	if err != nil {
		errCode := ConvertStorageError(err)
		WriteErrorResponse(w, errCode, "/"+bucket)
		return
	}

	w.WriteHeader(http.StatusOK)
}

// handleDeleteBucket handles DELETE /{bucket}
func (h *Handler) handleDeleteBucket(w http.ResponseWriter, r *http.Request, bucket string) {
	err := h.storage.DeleteBucket(bucket)
	if err != nil {
		errCode := ConvertStorageError(err)
		WriteErrorResponse(w, errCode, "/"+bucket)
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

// handleListObjectsV2 handles GET /{bucket}?list-type=2
func (h *Handler) handleListObjectsV2(w http.ResponseWriter, r *http.Request, bucket string) {
	// Check if bucket exists
	exists, err := h.storage.BucketExists(bucket)
	if err != nil {
		WriteErrorResponse(w, ErrCodeInternalError, "/"+bucket)
		return
	}
	if !exists {
		WriteErrorResponse(w, ErrCodeNoSuchBucket, "/"+bucket)
		return
	}

	// Parse query parameters
	query := r.URL.Query()
	prefix := query.Get("prefix")
	delimiter := query.Get("delimiter")
	maxKeys := 1000
	if mk := query.Get("max-keys"); mk != "" {
		if parsed, err := strconv.Atoi(mk); err == nil && parsed > 0 {
			maxKeys = parsed
			// S3 limits maxKeys to 1000
			if maxKeys > 1000 {
				maxKeys = 1000
			}
		}
	}
	startAfter := query.Get("start-after")
	continuationToken := query.Get("continuation-token")

	// Decode continuation-token if provided (Base64 encoded)
	// continuation-token takes precedence over start-after
	if continuationToken != "" {
		decoded, err := url.QueryUnescape(continuationToken)
		if err != nil {
			WriteErrorResponse(w, ErrCodeInvalidArgument, "/"+bucket)
			return
		}
		startAfter = decoded
	}

	// Call storage layer with optimized pagination
	objects, isTruncated, err := h.storage.ListObjects(bucket, prefix, startAfter, maxKeys)
	if err != nil {
		errCode := ConvertStorageError(err)
		WriteErrorResponse(w, errCode, "/"+bucket)
		return
	}

	// Handle delimiter (common prefixes)
	var contents []Contents
	commonPrefixMap := make(map[string]bool)

	for _, obj := range objects {
		relativeKey := obj.Key
		if prefix != "" {
			relativeKey = strings.TrimPrefix(obj.Key, prefix)
		}

		if delimiter != "" {
			idx := strings.Index(relativeKey, delimiter)
			if idx >= 0 {
				// This is a "directory" - add to common prefixes
				commonPrefix := prefix + relativeKey[:idx+len(delimiter)]
				commonPrefixMap[commonPrefix] = true
				continue
			}
		}

		contents = append(contents, Contents{
			Key:          obj.Key,
			LastModified: obj.Metadata.LastModified,
			ETag:         fmt.Sprintf(`"%s"`, obj.Metadata.ETag),
			Size:         obj.Metadata.Size,
			StorageClass: "STANDARD",
		})
	}

	// Convert common prefix map to slice
	var commonPrefixes []CommonPrefix
	for cp := range commonPrefixMap {
		commonPrefixes = append(commonPrefixes, CommonPrefix{Prefix: cp})
	}

	// Generate NextContinuationToken if truncated
	var nextContinuationToken string
	if isTruncated && len(objects) > 0 {
		lastKey := objects[len(objects)-1].Key
		nextContinuationToken = url.QueryEscape(lastKey)
	}

	result := ListBucketResult{
		Xmlns:                 "http://s3.amazonaws.com/doc/2006-03-01/",
		Name:                  bucket,
		Prefix:                prefix,
		MaxKeys:               maxKeys,
		IsTruncated:           isTruncated,
		Contents:              contents,
		KeyCount:              len(contents),
		ContinuationToken:     query.Get("continuation-token"), // Return original token
		NextContinuationToken: nextContinuationToken,
		StartAfter:            query.Get("start-after"), // Return original start-after
		Delimiter:             delimiter,
		CommonPrefixes:        commonPrefixes,
	}

	w.Header().Set("Content-Type", "application/xml")
	w.WriteHeader(http.StatusOK)
	xml.NewEncoder(w).Encode(result)
}

// handleObjectOperation handles object-level operations
func (h *Handler) handleObjectOperation(w http.ResponseWriter, r *http.Request, bucket, key string) {
	query := r.URL.Query()

	// Check for multipart upload operations
	if uploadsValues, hasUploads := query["uploads"]; hasUploads {
		// uploads parameter should have no value
		if len(uploadsValues) > 1 || (len(uploadsValues) == 1 && uploadsValues[0] != "") {
			WriteErrorResponse(w, ErrCodeInvalidArgument, "/"+bucket+"/"+key)
			return
		}

		// InitiateMultipartUpload
		if r.Method == http.MethodPost {
			h.handleInitiateMultipartUpload(w, r, bucket, key)
			return
		}
		WriteErrorResponse(w, ErrCodeInvalidArgument, "/"+bucket+"/"+key)
		return
	}

	// Check if uploadId parameter exists
	if _, hasUploadId := query["uploadId"]; hasUploadId {
		uploadID := query.Get("uploadId")
		partNumberStr := query.Get("partNumber")

		// Check if partNumber parameter exists
		if _, hasPartNumber := query["partNumber"]; hasPartNumber {
			// UploadPart
			if r.Method == http.MethodPut {
				h.handleUploadPart(w, r, bucket, key, uploadID, partNumberStr)
				return
			}
			WriteErrorResponse(w, ErrCodeInvalidArgument, "/"+bucket+"/"+key)
			return
		}

		// Operations without partNumber
		switch r.Method {
		case http.MethodGet:
			// ListParts operation
			h.handleListParts(w, r, bucket, key, uploadID)
			return
		case http.MethodPost:
			h.handleCompleteMultipartUpload(w, r, bucket, key, uploadID)
			return
		case http.MethodDelete:
			h.handleAbortMultipartUpload(w, r, bucket, key, uploadID)
			return
		default:
			WriteErrorResponse(w, ErrCodeInvalidArgument, "/"+bucket+"/"+key)
			return
		}
	}

	// Check for unsupported query parameters
	unsupportedParams := []string{
		"acl", "tagging", "torrent", "restore", "select", "select-type",
		"retention", "legal-hold", "attributes",
	}

	for _, param := range unsupportedParams {
		if _, exists := query[param]; exists {
			WriteErrorResponse(w, ErrCodeNotImplemented, "/"+bucket+"/"+key)
			return
		}
	}

	// Regular object operations
	switch r.Method {
	case http.MethodHead:
		// HeadObject
		h.handleHeadObject(w, r, bucket, key)
	case http.MethodGet:
		// GetObject
		h.handleGetObject(w, r, bucket, key)
	case http.MethodPut:
		// PutObject
		h.handlePutObject(w, r, bucket, key)
	case http.MethodDelete:
		// DeleteObject
		h.handleDeleteObject(w, r, bucket, key)
	default:
		WriteErrorResponse(w, ErrCodeInvalidArgument, "/"+bucket+"/"+key)
	}
}

// handleHeadObject handles HEAD /{bucket}/{key}
func (h *Handler) handleHeadObject(w http.ResponseWriter, r *http.Request, bucket, key string) {
	rangeHeader := r.Header.Get("Range")
	versionID := r.URL.Query().Get("versionId")

	metadata, err := h.storage.HeadObject(bucket, key, versionID)
	if err != nil {
		errCode := ConvertStorageError(err)
		WriteErrorResponse(w, errCode, "/"+bucket+"/"+key)
		return
	}

	w.Header().Set("Content-Type", metadata.ContentType)
	w.Header().Set("ETag", fmt.Sprintf(`"%s"`, metadata.ETag))
	w.Header().Set("Last-Modified", metadata.LastModified.UTC().Format(http.TimeFormat))
	w.Header().Set("Accept-Ranges", "bytes")

	// Add version ID if available
	if metadata.VersionID != "" && metadata.VersionID != "null" {
		w.Header().Set("x-amz-version-id", metadata.VersionID)
	}

	// Add checksum headers if available
	if metadata.Checksums != nil {
		if metadata.Checksums.CRC64NVME != "" {
			w.Header().Set("x-amz-checksum-crc64nvme", metadata.Checksums.CRC64NVME)
		}
	}

	// Add custom metadata headers
	for k, v := range metadata.CustomMetadata {
		w.Header().Set("x-amz-meta-"+k, v)
	}

	// Handle Range header
	if rangeHeader != "" {
		start, end, err := ParseRange(rangeHeader, metadata.Size)
		if err != nil {
			if err == ErrRangeNotSatisfiable {
				w.Header().Set("Content-Range", FormatContentRange(0, 0, metadata.Size))
				w.WriteHeader(http.StatusRequestedRangeNotSatisfiable)
				return
			}
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		contentLength := end - start + 1
		w.Header().Set("Content-Length", strconv.FormatInt(contentLength, 10))
		w.Header().Set("Content-Range", FormatContentRange(start, end, metadata.Size))
		w.WriteHeader(http.StatusPartialContent)
	} else {
		w.Header().Set("Content-Length", strconv.FormatInt(metadata.Size, 10))
		w.WriteHeader(http.StatusOK)
	}
}

// handleGetObject handles GET /{bucket}/{key}
func (h *Handler) handleGetObject(w http.ResponseWriter, r *http.Request, bucket, key string) {
	// Get Range and If-Range headers
	rangeHeader := r.Header.Get("Range")
	ifRange := r.Header.Get("If-Range")
	versionID := r.URL.Query().Get("versionId")

	// First get object metadata to check size
	metadata, err := h.storage.HeadObject(bucket, key, versionID)
	if err != nil {
		errCode := ConvertStorageError(err)
		WriteErrorResponse(w, errCode, "/"+bucket+"/"+key)
		return
	}

	var rangeInfo *storage.RangeInfo
	useRange := false

	// Process Range request
	if rangeHeader != "" {
		// If If-Range is specified, check condition
		if ifRange != "" {
			// Check ETag or Last-Modified
			ifRangeValid := false
			if strings.HasPrefix(ifRange, `"`) {
				// ETag comparison
				ifRangeValid = (ifRange == fmt.Sprintf(`"%s"`, metadata.ETag))
			} else {
				// Last-Modified comparison (simplified)
				// TODO: Implement strict time comparison
				ifRangeValid = true
			}

			if !ifRangeValid {
				// If-Range doesn't match, ignore Range and return full object
				rangeHeader = ""
			}
		}

		if rangeHeader != "" {
			start, end, err := ParseRange(rangeHeader, metadata.Size)
			if err != nil {
				if err == ErrRangeNotSatisfiable {
					w.Header().Set("Content-Range", FormatContentRange(0, 0, metadata.Size))
					WriteErrorResponse(w, ErrCodeInvalidRange, "/"+bucket+"/"+key)
					return
				}
				WriteErrorResponse(w, ErrCodeInvalidArgument, "/"+bucket+"/"+key)
				return
			}
			rangeInfo = &storage.RangeInfo{Start: start, End: end}
			useRange = true
		}
	}

	// Get object (with range if specified)
	reader, objMetadata, err := h.storage.GetObjectRange(bucket, key, versionID, rangeInfo)
	if err != nil {
		errCode := ConvertStorageError(err)
		WriteErrorResponse(w, errCode, "/"+bucket+"/"+key)
		return
	}
	defer reader.Close()

	// Set response headers
	w.Header().Set("Content-Type", objMetadata.ContentType)
	w.Header().Set("ETag", fmt.Sprintf(`"%s"`, objMetadata.ETag))
	w.Header().Set("Last-Modified", objMetadata.LastModified.UTC().Format(http.TimeFormat))
	w.Header().Set("Accept-Ranges", "bytes")

	// Add version ID if available
	if objMetadata.VersionID != "" && objMetadata.VersionID != "null" {
		w.Header().Set("x-amz-version-id", objMetadata.VersionID)
	}

	// Add checksum headers if available
	if objMetadata.Checksums != nil {
		if objMetadata.Checksums.CRC64NVME != "" {
			w.Header().Set("x-amz-checksum-crc64nvme", objMetadata.Checksums.CRC64NVME)
		}
	}

	// Add custom metadata headers
	for k, v := range objMetadata.CustomMetadata {
		w.Header().Set("x-amz-meta-"+k, v)
	}

	if useRange {
		// Partial Content response
		contentLength := rangeInfo.End - rangeInfo.Start + 1
		w.Header().Set("Content-Length", strconv.FormatInt(contentLength, 10))
		w.Header().Set("Content-Range", FormatContentRange(rangeInfo.Start, rangeInfo.End, objMetadata.Size))
		w.WriteHeader(http.StatusPartialContent)
	} else {
		// Full object response
		w.Header().Set("Content-Length", strconv.FormatInt(objMetadata.Size, 10))
		w.WriteHeader(http.StatusOK)
	}

	_, _ = io.Copy(w, reader) //nolint:errcheck // Error ignored - headers already sent, cannot report error to client
}

// handlePutObject handles PUT /{bucket}/{key}
func (h *Handler) handlePutObject(w http.ResponseWriter, r *http.Request, bucket, key string) {
	// Check for CopyObject operation (x-amz-copy-source header)
	if copySource := r.Header.Get("X-Amz-Copy-Source"); copySource != "" {
		h.handleCopyObject(w, r, bucket, key)
		return
	}

	// Handle aws-chunked encoding
	var bodyReader io.Reader = r.Body
	var trailers map[string]string
	decodedContentLength := r.ContentLength

	contentEncoding := r.Header.Get("Content-Encoding")
	if strings.Contains(contentEncoding, "aws-chunked") {
		// Validate x-amz-content-sha256 header for aws-chunked
		contentSHA256 := r.Header.Get("x-amz-content-sha256")
		if !strings.HasPrefix(contentSHA256, "STREAMING-AWS4-") {
			WriteErrorResponse(w, ErrCodeInvalidRequest, "/"+bucket+"/"+key)
			return
		}

		// Get decoded content length
		if decodedLen := r.Header.Get("x-amz-decoded-content-length"); decodedLen != "" {
			if parsed, err := strconv.ParseInt(decodedLen, 10, 64); err == nil {
				decodedContentLength = parsed
			}
		}

		// Create chunked reader
		chunkedReader := chunked.NewChunkedReader(r.Body)
		bodyReader = chunkedReader

		// Defer trailer extraction
		defer func() {
			trailers = chunkedReader.Trailers()
		}()
	}

	// Check Content-Length to prevent resource exhaustion
	contentLength := decodedContentLength
	if contentLength < 0 && !strings.Contains(contentEncoding, "aws-chunked") {
		WriteErrorResponse(w, ErrCodeMissingContentLength, "/"+bucket+"/"+key)
		return
	}

	if h.maxObjectSize > 0 && contentLength > 0 && contentLength > h.maxObjectSize {
		WriteErrorResponse(w, ErrCodeEntityTooLarge, "/"+bucket+"/"+key)
		return
	}

	contentType := r.Header.Get("Content-Type")
	if contentType == "" {
		contentType = "application/octet-stream"
	}

	// Check for client-provided checksums
	expectedCRC64NVME := r.Header.Get("x-amz-checksum-crc64nvme")

	// Parse custom metadata from x-amz-meta-* headers
	customMetadata := make(map[string]string)
	for k, v := range r.Header {
		if strings.HasPrefix(strings.ToLower(k), "x-amz-meta-") {
			metaKey := strings.TrimPrefix(strings.ToLower(k), "x-amz-meta-")
			if len(v) > 0 {
				customMetadata[metaKey] = v[0]
			}
		}
	}

	// If checksum validation is requested, read body into memory for validation
	// Note: bodyReader is already set from aws-chunked handling above if applicable
	if expectedCRC64NVME != "" && !strings.Contains(contentEncoding, "aws-chunked") {
		// Read body into buffer with size limit (defense in depth)
		limitedReader := io.LimitReader(r.Body, h.maxObjectSize)
		bodyBytes, err := io.ReadAll(limitedReader)
		if err != nil {
			WriteErrorResponse(w, ErrCodeInternalError, "/"+bucket+"/"+key)
			return
		}

		// Validate CRC64NVME
		actualCRC64, err := checksum.CalculateCRC64NVME(bytes.NewReader(bodyBytes))
		if err != nil {
			WriteErrorResponse(w, ErrCodeInternalError, "/"+bucket+"/"+key)
			return
		}

		if actualCRC64 != expectedCRC64NVME {
			WriteErrorResponse(w, ErrCodeInvalidDigest, "/"+bucket+"/"+key)
			return
		}

		// Use buffer as body reader
		bodyReader = bytes.NewReader(bodyBytes)
	}

	metadata := storage.ObjectMetadata{
		ContentType:    contentType,
		Size:           contentLength,
		CustomMetadata: customMetadata,
	}

	objInfo, err := h.storage.PutObject(bucket, key, bodyReader, metadata)
	if err != nil {
		errCode := ConvertStorageError(err)
		WriteErrorResponse(w, errCode, "/"+bucket+"/"+key)
		return
	}

	// Validate trailer checksums if present (from aws-chunked encoding)
	if len(trailers) > 0 {
		// Get the stored object metadata for checksum comparison
		objMeta, err := h.storage.HeadObject(bucket, key, objInfo.VersionID)
		if err == nil && objMeta.Checksums != nil {
			// Validate trailer checksums
			if trailerCRC64 := trailers["x-amz-checksum-crc64nvme"]; trailerCRC64 != "" {
				if objMeta.Checksums.CRC64NVME != trailerCRC64 {
					// Checksum mismatch - delete the object and return error
					_, _ = h.storage.DeleteObject(bucket, key, objInfo.VersionID) //nolint:errcheck // Best effort cleanup
					WriteErrorResponse(w, ErrCodeInvalidDigest, "/"+bucket+"/"+key)
					return
				}
			}
		}
	}

	// Return ETag, checksums and version ID from the created object
	w.Header().Set("ETag", fmt.Sprintf(`"%s"`, objInfo.Metadata.ETag))
	if objInfo.VersionID != "" {
		w.Header().Set("x-amz-version-id", objInfo.VersionID)
	}

	// Add checksum headers if available
	if objInfo.Metadata.Checksums != nil {
		if objInfo.Metadata.Checksums.CRC64NVME != "" {
			w.Header().Set("x-amz-checksum-crc64nvme", objInfo.Metadata.Checksums.CRC64NVME)
		}
	}

	w.WriteHeader(http.StatusOK)
}

// handleDeleteObject handles DELETE /{bucket}/{key}
func (h *Handler) handleDeleteObject(w http.ResponseWriter, r *http.Request, bucket, key string) {
	versionID := r.URL.Query().Get("versionId")

	versionInfo, err := h.storage.DeleteObject(bucket, key, versionID)
	if err != nil {
		// S3 returns 204 even if the object doesn't exist
		// But we'll follow the spec and return error for bucket not found
		errCode := ConvertStorageError(err)
		if errCode.Code != "NoSuchKey" {
			WriteErrorResponse(w, errCode, "/"+bucket+"/"+key)
			return
		}
	}

	// Return version information if available
	if versionInfo != nil && versionInfo.VersionID != "" {
		w.Header().Set("x-amz-version-id", versionInfo.VersionID)
		if versionInfo.IsDeleteMarker {
			w.Header().Set("x-amz-delete-marker", "true")
		}
	}

	w.WriteHeader(http.StatusNoContent)
}

// handleDeleteObjects handles POST /{bucket}?delete
func (h *Handler) handleDeleteObjects(w http.ResponseWriter, r *http.Request, bucket string) {
	// Check if bucket exists
	exists, err := h.storage.BucketExists(bucket)
	if err != nil {
		WriteErrorResponse(w, ErrCodeInternalError, "/"+bucket)
		return
	}
	if !exists {
		WriteErrorResponse(w, ErrCodeNoSuchBucket, "/"+bucket)
		return
	}

	// Parse XML request body
	var req DeleteRequest
	if err := xml.NewDecoder(r.Body).Decode(&req); err != nil {
		WriteErrorResponse(w, ErrCodeMalformedXML, "/"+bucket)
		return
	}

	// Validate request
	if len(req.Objects) == 0 {
		WriteErrorResponse(w, ErrCodeInvalidArgument, "/"+bucket)
		return
	}

	// AWS S3 limits to 1000 objects per request
	if len(req.Objects) > 1000 {
		WriteErrorResponse(w, ErrCodeInvalidArgument, "/"+bucket)
		return
	}

	// Process deletions
	var deleted []DeletedObject
	var errors []DeleteError

	for _, obj := range req.Objects {
		// Validate key
		if obj.Key == "" {
			errors = append(errors, DeleteError{
				Key:     obj.Key,
				Code:    "InvalidArgument",
				Message: "Object key cannot be empty",
			})
			continue
		}

		// Attempt to delete the object
		versionInfo, err := h.storage.DeleteObject(bucket, obj.Key, obj.VersionId)

		if err != nil {
			// Convert storage error to S3 error
			errCode := ConvertStorageError(err)

			// S3 spec: NoSuchKey is not an error in DeleteObjects
			// It's treated as a successful deletion
			if errCode.Code == "NoSuchKey" {
				deleted = append(deleted, DeletedObject{
					Key:       obj.Key,
					VersionId: obj.VersionId,
				})
			} else {
				errors = append(errors, DeleteError{
					Key:       obj.Key,
					VersionId: obj.VersionId,
					Code:      errCode.Code,
					Message:   errCode.Message,
				})
			}
		} else {
			// Successfully deleted
			resultVersionID := obj.VersionId
			if versionInfo != nil && versionInfo.VersionID != "" {
				resultVersionID = versionInfo.VersionID
			}
			deleted = append(deleted, DeletedObject{
				Key:       obj.Key,
				VersionId: resultVersionID,
			})
		}
	}

	// Prepare response based on Quiet mode
	result := DeleteResult{
		Xmlns: "http://s3.amazonaws.com/doc/2006-03-01/",
	}

	if req.Quiet {
		// Quiet mode: only return errors
		result.Error = errors
	} else {
		// Verbose mode: return both deleted and errors
		result.Deleted = deleted
		result.Error = errors
	}

	// Return response
	w.Header().Set("Content-Type", "application/xml")
	w.WriteHeader(http.StatusOK)
	xml.NewEncoder(w).Encode(result)
}

// verifySignature verifies the AWS Signature V4 of the request
func (h *Handler) verifySignature(r *http.Request) error {
	if h.verifier == nil {
		return fmt.Errorf("signature verifier not initialized")
	}
	return h.verifier.VerifyRequest(r)
}

// handleAuthError handles authentication errors and returns appropriate S3 error responses
func (h *Handler) handleAuthError(w http.ResponseWriter, r *http.Request, err error) {
	errMsg := err.Error()

	var errCode S3ErrorCode
	switch {
	case strings.Contains(errMsg, "missing authorization header"):
		errCode = ErrCodeMissingSecurityHeader
	case strings.Contains(errMsg, "request time too skewed"):
		errCode = ErrCodeRequestTimeTooSkewed
	case strings.Contains(errMsg, "invalid access key"),
		strings.Contains(errMsg, "signature does not match"):
		// Don't distinguish between invalid key and invalid signature
		// to prevent information leakage about valid access keys
		errCode = ErrCodeSignatureDoesNotMatch
	default:
		errCode = ErrCodeAccessDenied
	}

	WriteErrorResponse(w, errCode, r.URL.Path)
}

// handleInitiateMultipartUpload handles POST /{bucket}/{key}?uploads
func (h *Handler) handleInitiateMultipartUpload(w http.ResponseWriter, r *http.Request, bucket, key string) {
	contentType := r.Header.Get("Content-Type")
	if contentType == "" {
		contentType = "application/octet-stream"
	}

	// Parse custom metadata from headers
	customMetadata := make(map[string]string)
	for headerKey, values := range r.Header {
		if strings.HasPrefix(strings.ToLower(headerKey), "x-amz-meta-") {
			metaKey := headerKey[len("x-amz-meta-"):]
			if len(values) > 0 {
				customMetadata[metaKey] = values[0]
			}
		}
	}

	metadata := storage.ObjectMetadata{
		ContentType:    contentType,
		CustomMetadata: customMetadata,
	}

	uploadID, err := h.storage.InitiateMultipartUpload(bucket, key, metadata)
	if err != nil {
		errCode := ConvertStorageError(err)
		WriteErrorResponse(w, errCode, "/"+bucket+"/"+key)
		return
	}

	result := InitiateMultipartUploadResult{
		Bucket:   bucket,
		Key:      key,
		UploadID: uploadID,
	}

	w.Header().Set("Content-Type", "application/xml")
	w.WriteHeader(http.StatusOK)
	xml.NewEncoder(w).Encode(result)
}

// handleUploadPart handles PUT /{bucket}/{key}?uploadId=...&partNumber=...
func (h *Handler) handleUploadPart(w http.ResponseWriter, r *http.Request, bucket, key, uploadID, partNumberStr string) {
	// Validate parameters are not empty
	if uploadID == "" || partNumberStr == "" {
		WriteErrorResponse(w, ErrCodeInvalidArgument, "/"+bucket+"/"+key)
		return
	}

	// Parse part number
	partNumber, err := strconv.Atoi(partNumberStr)
	if err != nil || partNumber < 1 || partNumber > 10000 {
		WriteErrorResponse(w, ErrCodeInvalidArgument, "/"+bucket+"/"+key)
		return
	}

	// Handle aws-chunked encoding
	var reader io.Reader = r.Body
	var trailers map[string]string
	decodedContentLength := r.ContentLength

	contentEncoding := r.Header.Get("Content-Encoding")
	if strings.Contains(contentEncoding, "aws-chunked") {
		// Validate x-amz-content-sha256 header for aws-chunked
		contentSHA256 := r.Header.Get("x-amz-content-sha256")
		if !strings.HasPrefix(contentSHA256, "STREAMING-AWS4-") {
			WriteErrorResponse(w, ErrCodeInvalidRequest, "/"+bucket+"/"+key)
			return
		}

		// Get decoded content length
		if decodedLen := r.Header.Get("x-amz-decoded-content-length"); decodedLen != "" {
			if parsed, err := strconv.ParseInt(decodedLen, 10, 64); err == nil {
				decodedContentLength = parsed
			}
		}

		// Create chunked reader
		chunkedReader := chunked.NewChunkedReader(r.Body)
		reader = chunkedReader

		// Defer trailer extraction
		defer func() {
			trailers = chunkedReader.Trailers()
		}()
	}

	// Check Content-Length
	contentLength := decodedContentLength
	if contentLength < 0 && !strings.Contains(contentEncoding, "aws-chunked") {
		WriteErrorResponse(w, ErrCodeMissingContentLength, "/"+bucket+"/"+key)
		return
	}

	// Maximum part size is 5GB
	if contentLength > 0 && contentLength > 5*1024*1024*1024 {
		WriteErrorResponse(w, ErrCodeEntityTooLarge, "/"+bucket+"/"+key)
		return
	}

	// Get client-provided checksum if present
	clientChecksum := r.Header.Get("x-amz-checksum-crc64nvme")

	// Read and validate checksum if provided (only for non-chunked requests)
	if clientChecksum != "" && !strings.Contains(contentEncoding, "aws-chunked") {
		// We'll need to buffer the data to validate checksum
		buf := &bytes.Buffer{}
		checksumCalc := checksum.NewCalculator("CRC64NVME")
		multiWriter := io.MultiWriter(buf, checksumCalc)

		if _, err := io.Copy(multiWriter, r.Body); err != nil {
			WriteErrorResponse(w, ErrCodeInternalError, "/"+bucket+"/"+key)
			return
		}

		// Verify checksum
		calculatedChecksum := checksumCalc.CRC64NVMEBase64()
		if calculatedChecksum != clientChecksum {
			WriteErrorResponse(w, ErrCodeInvalidDigest, "/"+bucket+"/"+key)
			return
		}

		reader = buf
	}

	// Upload part
	partInfo, err := h.storage.UploadPart(bucket, key, uploadID, partNumber, reader)
	if err != nil {
		errCode := ConvertStorageError(err)
		WriteErrorResponse(w, errCode, "/"+bucket+"/"+key)
		return
	}

	// Validate trailer checksums if present (from aws-chunked encoding)
	if len(trailers) > 0 && partInfo.Checksums != nil {
		if trailerCRC64 := trailers["x-amz-checksum-crc64nvme"]; trailerCRC64 != "" {
			if partInfo.Checksums.CRC64NVME != trailerCRC64 {
				WriteErrorResponse(w, ErrCodeInvalidDigest, "/"+bucket+"/"+key)
				return
			}
		}
	}

	// Set response headers
	w.Header().Set("ETag", fmt.Sprintf(`"%s"`, partInfo.ETag))
	if partInfo.Checksums != nil && partInfo.Checksums.CRC64NVME != "" {
		w.Header().Set("x-amz-checksum-crc64nvme", partInfo.Checksums.CRC64NVME)
	}
	w.WriteHeader(http.StatusOK)
}

// handleCompleteMultipartUpload handles POST /{bucket}/{key}?uploadId=...
func (h *Handler) handleCompleteMultipartUpload(w http.ResponseWriter, r *http.Request, bucket, key, uploadID string) {
	// Validate uploadID is not empty
	if uploadID == "" {
		WriteErrorResponse(w, ErrCodeInvalidArgument, "/"+bucket+"/"+key)
		return
	}

	// Parse request body
	var req CompleteMultipartUpload
	if err := xml.NewDecoder(r.Body).Decode(&req); err != nil {
		WriteErrorResponse(w, ErrCodeInvalidArgument, "/"+bucket+"/"+key)
		return
	}

	// Convert to storage.CompletedPart
	parts := make([]storage.CompletedPart, len(req.Parts))
	for i, part := range req.Parts {
		// Remove quotes from ETag if present
		etag := strings.Trim(part.ETag, `"`)
		parts[i] = storage.CompletedPart{
			PartNumber: part.PartNumber,
			ETag:       etag,
		}
	}

	// Complete multipart upload
	objInfo, err := h.storage.CompleteMultipartUpload(bucket, key, uploadID, parts)
	if err != nil {
		errCode := ConvertStorageError(err)
		WriteErrorResponse(w, errCode, "/"+bucket+"/"+key)
		return
	}

	// Build location
	location := fmt.Sprintf("/%s/%s", bucket, key)

	result := CompleteMultipartUploadResult{
		Location: location,
		Bucket:   bucket,
		Key:      key,
		ETag:     fmt.Sprintf(`"%s"`, objInfo.Metadata.ETag),
	}

	// Add version ID header if available
	if objInfo.VersionID != "" {
		w.Header().Set("x-amz-version-id", objInfo.VersionID)
	}

	w.Header().Set("Content-Type", "application/xml")
	w.WriteHeader(http.StatusOK)
	xml.NewEncoder(w).Encode(result)
}

// handleAbortMultipartUpload handles DELETE /{bucket}/{key}?uploadId=...
func (h *Handler) handleAbortMultipartUpload(w http.ResponseWriter, r *http.Request, bucket, key, uploadID string) {
	// Validate uploadID is not empty
	if uploadID == "" {
		WriteErrorResponse(w, ErrCodeInvalidArgument, "/"+bucket+"/"+key)
		return
	}

	err := h.storage.AbortMultipartUpload(bucket, key, uploadID)
	if err != nil {
		errCode := ConvertStorageError(err)
		WriteErrorResponse(w, errCode, "/"+bucket+"/"+key)
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

// handleListParts handles GET /{bucket}/{key}?uploadId=xxx
func (h *Handler) handleListParts(w http.ResponseWriter, r *http.Request, bucket, key, uploadID string) {
	// Validate uploadID is not empty
	if uploadID == "" {
		WriteErrorResponse(w, ErrCodeInvalidArgument, "/"+bucket+"/"+key)
		return
	}

	query := r.URL.Query()

	// Parse max-parts parameter (default: 1000, max: 1000)
	maxParts := 1000
	if maxPartsStr := query.Get("max-parts"); maxPartsStr != "" {
		if parsed, err := strconv.Atoi(maxPartsStr); err == nil && parsed > 0 {
			maxParts = parsed
			if maxParts > 1000 {
				maxParts = 1000
			}
		}
	}

	// Parse part-number-marker parameter (default: 0)
	partNumberMarker := 0
	if markerStr := query.Get("part-number-marker"); markerStr != "" {
		if parsed, err := strconv.Atoi(markerStr); err == nil && parsed >= 0 {
			partNumberMarker = parsed
		}
	}

	// Get parts from storage
	parts, isTruncated, err := h.storage.ListParts(bucket, key, uploadID, partNumberMarker, maxParts)
	if err != nil {
		errCode := ConvertStorageError(err)
		WriteErrorResponse(w, errCode, "/"+bucket+"/"+key)
		return
	}

	// Build response
	result := ListPartsResult{
		Xmlns:            "http://s3.amazonaws.com/doc/2006-03-01/",
		Bucket:           bucket,
		Key:              key,
		UploadId:         uploadID,
		StorageClass:     "STANDARD",
		PartNumberMarker: partNumberMarker,
		MaxParts:         maxParts,
		IsTruncated:      isTruncated,
		Parts:            make([]Part, len(parts)),
	}

	// Set Initiator and Owner (simple implementation)
	result.Initiator = Owner{ID: "anonymous", DisplayName: "anonymous"}
	result.Owner = Owner{ID: "anonymous", DisplayName: "anonymous"}

	// Convert part info to XML parts
	for i, part := range parts {
		result.Parts[i] = Part{
			PartNumber:   part.PartNumber,
			LastModified: part.LastModified.UTC().Format(time.RFC3339),
			ETag:         "\"" + part.ETag + "\"",
			Size:         part.Size,
		}
	}

	// Set NextPartNumberMarker if truncated
	if isTruncated && len(parts) > 0 {
		result.NextPartNumberMarker = parts[len(parts)-1].PartNumber
	}

	// Return XML response
	w.Header().Set("Content-Type", "application/xml")
	w.WriteHeader(http.StatusOK)
	xml.NewEncoder(w).Encode(result)
}

// handleCopyObject handles PUT /{bucket}/{key} with x-amz-copy-source header
func (h *Handler) handleCopyObject(w http.ResponseWriter, r *http.Request, destBucket, destKey string) {
	// Get x-amz-copy-source header
	copySource := r.Header.Get("X-Amz-Copy-Source")
	if copySource == "" {
		WriteErrorResponse(w, ErrCodeInvalidArgument, "/"+destBucket+"/"+destKey)
		return
	}

	// URL decode
	copySource, err := url.QueryUnescape(copySource)
	if err != nil {
		WriteErrorResponse(w, ErrCodeInvalidArgument, "/"+destBucket+"/"+destKey)
		return
	}

	// Parse copy source (format: /bucket/key or bucket/key)
	copySource = strings.TrimPrefix(copySource, "/")
	parts := strings.SplitN(copySource, "/", 2)
	if len(parts) != 2 {
		WriteErrorResponse(w, ErrCodeInvalidArgument, "/"+destBucket+"/"+destKey)
		return
	}

	srcBucket, srcKey := parts[0], parts[1]

	// Get source version ID if specified
	srcVersionID := r.Header.Get("x-amz-copy-source-version-id")

	// Get source object metadata and check conditions
	srcMetadata, err := h.storage.HeadObject(srcBucket, srcKey, srcVersionID)
	if err != nil {
		errCode := ConvertStorageError(err)
		WriteErrorResponse(w, errCode, "/"+destBucket+"/"+destKey)
		return
	}

	// Check conditional copy headers
	if !checkCopyConditions(r, srcMetadata) {
		WriteErrorResponse(w, ErrCodePreconditionFailed, "/"+destBucket+"/"+destKey)
		return
	}

	// Get metadata directive
	metadataDirective := r.Header.Get("X-Amz-Metadata-Directive")
	if metadataDirective == "" {
		metadataDirective = "COPY" // Default
	}

	opts := &storage.CopyObjectOptions{
		MetadataDirective: metadataDirective,
	}

	// If REPLACE, get new metadata from headers
	if metadataDirective == "REPLACE" {
		opts.ContentType = r.Header.Get("Content-Type")
		if opts.ContentType == "" {
			opts.ContentType = "application/octet-stream"
		}
		opts.Metadata = make(map[string]string)

		// Extract x-amz-meta-* headers
		for key, values := range r.Header {
			if strings.HasPrefix(strings.ToLower(key), "x-amz-meta-") {
				metaKey := strings.TrimPrefix(strings.ToLower(key), "x-amz-meta-")
				if len(values) > 0 {
					opts.Metadata[metaKey] = values[0]
				}
			}
		}
	}

	// Copy object
	metadata, err := h.storage.CopyObject(srcBucket, srcKey, destBucket, destKey, opts)
	if err != nil {
		errCode := ConvertStorageError(err)
		WriteErrorResponse(w, errCode, "/"+destBucket+"/"+destKey)
		return
	}

	// Build response
	result := CopyObjectResult{
		Xmlns:        "http://s3.amazonaws.com/doc/2006-03-01/",
		LastModified: metadata.LastModified.UTC().Format(time.RFC3339),
		ETag:         "\"" + metadata.ETag + "\"",
	}

	// Return XML response
	w.Header().Set("Content-Type", "application/xml")
	w.WriteHeader(http.StatusOK)
	xml.NewEncoder(w).Encode(result)
}

// checkCopyConditions checks conditional copy headers
func checkCopyConditions(r *http.Request, srcMetadata *storage.ObjectMetadata) bool {
	// x-amz-copy-source-if-match
	if ifMatch := r.Header.Get("X-Amz-Copy-Source-If-Match"); ifMatch != "" {
		// Remove quotes if present
		ifMatch = strings.Trim(ifMatch, `"`)
		if ifMatch != srcMetadata.ETag {
			return false
		}
	}

	// x-amz-copy-source-if-none-match
	if ifNoneMatch := r.Header.Get("X-Amz-Copy-Source-If-None-Match"); ifNoneMatch != "" {
		// Remove quotes if present
		ifNoneMatch = strings.Trim(ifNoneMatch, `"`)
		if ifNoneMatch == srcMetadata.ETag {
			return false
		}
	}

	// x-amz-copy-source-if-modified-since
	if ifModifiedSince := r.Header.Get("X-Amz-Copy-Source-If-Modified-Since"); ifModifiedSince != "" {
		t, err := http.ParseTime(ifModifiedSince)
		if err == nil && !srcMetadata.LastModified.After(t) {
			return false
		}
	}

	// x-amz-copy-source-if-unmodified-since
	if ifUnmodifiedSince := r.Header.Get("X-Amz-Copy-Source-If-Unmodified-Since"); ifUnmodifiedSince != "" {
		t, err := http.ParseTime(ifUnmodifiedSince)
		if err == nil && srcMetadata.LastModified.After(t) {
			return false
		}
	}

	return true
}

// handlePutBucketVersioning handles PUT /{bucket}?versioning
func (h *Handler) handlePutBucketVersioning(w http.ResponseWriter, r *http.Request, bucket string) {
	// Parse request body
	var config VersioningConfiguration
	if err := xml.NewDecoder(r.Body).Decode(&config); err != nil {
		WriteErrorResponse(w, ErrCodeMalformedXML, "/"+bucket+"?versioning")
		return
	}

	// Validate status
	var status storage.VersioningStatus
	switch config.Status {
	case "Enabled":
		status = storage.VersioningEnabled
	case "Suspended":
		status = storage.VersioningSuspended
	case "":
		// Empty status is not allowed in PUT request
		WriteErrorResponse(w, ErrCodeInvalidArgument, "/"+bucket+"?versioning")
		return
	default:
		WriteErrorResponse(w, ErrCodeInvalidArgument, "/"+bucket+"?versioning")
		return
	}

	// Set versioning status
	err := h.storage.PutBucketVersioning(bucket, status)
	if err != nil {
		errCode := ConvertStorageError(err)
		WriteErrorResponse(w, errCode, "/"+bucket+"?versioning")
		return
	}

	w.WriteHeader(http.StatusOK)
}

// handleGetBucketVersioning handles GET /{bucket}?versioning
func (h *Handler) handleGetBucketVersioning(w http.ResponseWriter, r *http.Request, bucket string) {
	status, err := h.storage.GetBucketVersioning(bucket)
	if err != nil {
		errCode := ConvertStorageError(err)
		WriteErrorResponse(w, errCode, "/"+bucket+"?versioning")
		return
	}

	// Build response
	result := VersioningConfiguration{
		Xmlns: "http://s3.amazonaws.com/doc/2006-03-01/",
	}

	// Map storage status to S3 status
	switch status {
	case storage.VersioningEnabled:
		result.Status = "Enabled"
	case storage.VersioningSuspended:
		result.Status = "Suspended"
	case storage.VersioningUnversioned:
		// For unversioned buckets, return empty status (no Status element)
		result.Status = ""
	}

	w.Header().Set("Content-Type", "application/xml")
	w.WriteHeader(http.StatusOK)
	xml.NewEncoder(w).Encode(result)
}

// handleListObjectVersions handles GET /{bucket}?versions
func (h *Handler) handleListObjectVersions(w http.ResponseWriter, r *http.Request, bucket string) {
	query := r.URL.Query()

	// Parse query parameters
	prefix := query.Get("prefix")
	keyMarker := query.Get("key-marker")
	versionIDMarker := query.Get("version-id-marker")
	maxKeysStr := query.Get("max-keys")

	maxKeys := 1000 // Default max-keys
	if maxKeysStr != "" {
		parsed, err := strconv.Atoi(maxKeysStr)
		if err != nil || parsed < 0 {
			WriteErrorResponse(w, ErrCodeInvalidArgument, "/"+bucket+"?versions")
			return
		}
		if parsed > 0 {
			maxKeys = parsed
		}
	}

	// Call storage layer
	objects, deleteMarkers, isTruncated, err := h.storage.ListObjectVersions(bucket, prefix, keyMarker, versionIDMarker, maxKeys)
	if err != nil {
		errCode := ConvertStorageError(err)
		WriteErrorResponse(w, errCode, "/"+bucket+"?versions")
		return
	}

	// Build response
	result := ListVersionsResult{
		Xmlns:           "http://s3.amazonaws.com/doc/2006-03-01/",
		Name:            bucket,
		Prefix:          prefix,
		MaxKeys:         maxKeys,
		IsTruncated:     isTruncated,
		KeyMarker:       keyMarker,
		VersionIdMarker: versionIDMarker,
	}

	// Add version entries
	for _, obj := range objects {
		result.Versions = append(result.Versions, VersionEntry{
			Key:          obj.Key,
			VersionId:    obj.VersionID,
			IsLatest:     obj.IsLatest,
			LastModified: obj.Metadata.LastModified,
			ETag:         fmt.Sprintf(`"%s"`, obj.Metadata.ETag),
			Size:         obj.Metadata.Size,
			StorageClass: "STANDARD",
			Owner: Owner{
				ID:          "massive-storage",
				DisplayName: "massive-storage",
			},
		})
	}

	// Add delete marker entries
	for _, dm := range deleteMarkers {
		result.DeleteMarkers = append(result.DeleteMarkers, DeleteMarkerEntry{
			Key:          dm.Key,
			VersionId:    dm.VersionID,
			IsLatest:     dm.IsLatest,
			LastModified: dm.LastModified,
			Owner: Owner{
				ID:          "massive-storage",
				DisplayName: "massive-storage",
			},
		})
	}

	// Determine next markers if truncated
	if isTruncated && len(objects) > 0 {
		lastObj := objects[len(objects)-1]
		result.NextKeyMarker = lastObj.Key
		result.NextVersionIdMarker = lastObj.VersionID
	}

	w.Header().Set("Content-Type", "application/xml")
	w.WriteHeader(http.StatusOK)
	xml.NewEncoder(w).Encode(result)
}
