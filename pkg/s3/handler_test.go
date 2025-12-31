package s3

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/kamijin-fanta/massive-storage/pkg/storage"
)

func setupTestHandler(t *testing.T) (*Handler, string, func()) {
	// Create a temporary directory for testing
	tmpDir, err := os.MkdirTemp("", "s3-handler-test-*")
	if err != nil {
		t.Fatalf("Failed to create temp dir: %v", err)
	}

	store, err := storage.NewLocalFS(tmpDir)
	if err != nil {
		os.RemoveAll(tmpDir)
		t.Fatalf("Failed to create storage: %v", err)
	}

	handler := NewHandler(store)

	cleanup := func() {
		os.RemoveAll(tmpDir)
	}

	return handler, tmpDir, cleanup
}

func TestListBuckets(t *testing.T) {
	handler, _, cleanup := setupTestHandler(t)
	defer cleanup()

	// Create some test buckets
	handler.storage.CreateBucket("bucket1")
	handler.storage.CreateBucket("bucket2")

	// Test ListBuckets
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	w := httptest.NewRecorder()

	handler.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("Expected status 200, got %d", w.Code)
	}

	var result ListAllMyBucketsResult
	if err := xml.Unmarshal(w.Body.Bytes(), &result); err != nil {
		t.Fatalf("Failed to parse XML response: %v", err)
	}

	if len(result.Buckets.Bucket) != 2 {
		t.Errorf("Expected 2 buckets, got %d", len(result.Buckets.Bucket))
	}
}

func TestCreateBucket(t *testing.T) {
	handler, _, cleanup := setupTestHandler(t)
	defer cleanup()

	req := httptest.NewRequest(http.MethodPut, "/test-bucket", nil)
	w := httptest.NewRecorder()

	handler.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("Expected status 200, got %d", w.Code)
	}

	// Verify bucket exists
	exists, _ := handler.storage.BucketExists("test-bucket")
	if !exists {
		t.Error("Bucket was not created")
	}
}

func TestHeadBucket(t *testing.T) {
	handler, _, cleanup := setupTestHandler(t)
	defer cleanup()

	// Create bucket
	handler.storage.CreateBucket("test-bucket")

	// Test HEAD on existing bucket
	req := httptest.NewRequest(http.MethodHead, "/test-bucket", nil)
	w := httptest.NewRecorder()

	handler.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("Expected status 200, got %d", w.Code)
	}

	// Test HEAD on non-existing bucket
	req = httptest.NewRequest(http.MethodHead, "/nonexistent", nil)
	w = httptest.NewRecorder()

	handler.ServeHTTP(w, req)

	if w.Code != http.StatusNotFound {
		t.Errorf("Expected status 404, got %d", w.Code)
	}
}

func TestDeleteBucket(t *testing.T) {
	handler, _, cleanup := setupTestHandler(t)
	defer cleanup()

	// Create bucket
	handler.storage.CreateBucket("test-bucket")

	// Delete bucket
	req := httptest.NewRequest(http.MethodDelete, "/test-bucket", nil)
	w := httptest.NewRecorder()

	handler.ServeHTTP(w, req)

	if w.Code != http.StatusNoContent {
		t.Errorf("Expected status 204, got %d", w.Code)
	}

	// Verify bucket is deleted
	exists, _ := handler.storage.BucketExists("test-bucket")
	if exists {
		t.Error("Bucket was not deleted")
	}
}

func TestPutObject(t *testing.T) {
	handler, _, cleanup := setupTestHandler(t)
	defer cleanup()

	// Create bucket first
	handler.storage.CreateBucket("test-bucket")

	// Put object
	body := strings.NewReader("test content")
	req := httptest.NewRequest(http.MethodPut, "/test-bucket/test.txt", body)
	req.Header.Set("Content-Type", "text/plain")
	req.Header.Set("X-Amz-Meta-Custom", "value")

	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("Expected status 200, got %d", w.Code)
	}

	// Verify ETag header is present
	if w.Header().Get("ETag") == "" {
		t.Error("Expected ETag header")
	}
}

func TestGetObject(t *testing.T) {
	handler, _, cleanup := setupTestHandler(t)
	defer cleanup()

	// Create bucket and put object
	handler.storage.CreateBucket("test-bucket")
	testContent := "test content"
	handler.storage.PutObject("test-bucket", "test.txt", strings.NewReader(testContent), storage.ObjectMetadata{
		ContentType: "text/plain",
	})

	// Get object
	req := httptest.NewRequest(http.MethodGet, "/test-bucket/test.txt", nil)
	w := httptest.NewRecorder()

	handler.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("Expected status 200, got %d", w.Code)
	}

	body, _ := io.ReadAll(w.Body)
	if string(body) != testContent {
		t.Errorf("Expected content %q, got %q", testContent, string(body))
	}

	if w.Header().Get("Content-Type") != "text/plain" {
		t.Errorf("Expected Content-Type text/plain, got %s", w.Header().Get("Content-Type"))
	}

	if w.Header().Get("ETag") == "" {
		t.Error("Expected ETag header")
	}
}

func TestHeadObject(t *testing.T) {
	handler, _, cleanup := setupTestHandler(t)
	defer cleanup()

	// Create bucket and put object
	handler.storage.CreateBucket("test-bucket")
	handler.storage.PutObject("test-bucket", "test.txt", strings.NewReader("test"), storage.ObjectMetadata{
		ContentType: "text/plain",
	})

	// Head object
	req := httptest.NewRequest(http.MethodHead, "/test-bucket/test.txt", nil)
	w := httptest.NewRecorder()

	handler.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("Expected status 200, got %d", w.Code)
	}

	if w.Header().Get("Content-Type") != "text/plain" {
		t.Errorf("Expected Content-Type text/plain, got %s", w.Header().Get("Content-Type"))
	}

	if w.Header().Get("Content-Length") != "4" {
		t.Errorf("Expected Content-Length 4, got %s", w.Header().Get("Content-Length"))
	}

	if w.Header().Get("ETag") == "" {
		t.Error("Expected ETag header")
	}
}

func TestDeleteObject(t *testing.T) {
	handler, _, cleanup := setupTestHandler(t)
	defer cleanup()

	// Create bucket and put object
	handler.storage.CreateBucket("test-bucket")
	handler.storage.PutObject("test-bucket", "test.txt", strings.NewReader("test"), storage.ObjectMetadata{})

	// Delete object
	req := httptest.NewRequest(http.MethodDelete, "/test-bucket/test.txt", nil)
	w := httptest.NewRecorder()

	handler.ServeHTTP(w, req)

	if w.Code != http.StatusNoContent {
		t.Errorf("Expected status 204, got %d", w.Code)
	}

	// Verify object is deleted
	_, err := handler.storage.HeadObject("test-bucket", "test.txt", "")
	if err == nil {
		t.Error("Object was not deleted")
	}
}

func TestListObjectsV2(t *testing.T) {
	handler, _, cleanup := setupTestHandler(t)
	defer cleanup()

	// Create bucket and put some objects
	handler.storage.CreateBucket("test-bucket")
	handler.storage.PutObject("test-bucket", "file1.txt", strings.NewReader("test1"), storage.ObjectMetadata{})
	handler.storage.PutObject("test-bucket", "file2.txt", strings.NewReader("test2"), storage.ObjectMetadata{})
	handler.storage.PutObject("test-bucket", "dir/file3.txt", strings.NewReader("test3"), storage.ObjectMetadata{})

	// List objects
	req := httptest.NewRequest(http.MethodGet, "/test-bucket?list-type=2", nil)
	w := httptest.NewRecorder()

	handler.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("Expected status 200, got %d", w.Code)
	}

	var result ListBucketResult
	if err := xml.Unmarshal(w.Body.Bytes(), &result); err != nil {
		t.Fatalf("Failed to parse XML response: %v", err)
	}

	if result.KeyCount != 3 {
		t.Errorf("Expected 3 objects, got %d", result.KeyCount)
	}

	if result.Name != "test-bucket" {
		t.Errorf("Expected bucket name test-bucket, got %s", result.Name)
	}
}

func TestListObjectsV2WithPrefix(t *testing.T) {
	handler, _, cleanup := setupTestHandler(t)
	defer cleanup()

	// Create bucket and put some objects
	handler.storage.CreateBucket("test-bucket")
	handler.storage.PutObject("test-bucket", "prefix/file1.txt", strings.NewReader("test1"), storage.ObjectMetadata{})
	handler.storage.PutObject("test-bucket", "prefix/file2.txt", strings.NewReader("test2"), storage.ObjectMetadata{})
	handler.storage.PutObject("test-bucket", "other/file3.txt", strings.NewReader("test3"), storage.ObjectMetadata{})

	// List objects with prefix
	req := httptest.NewRequest(http.MethodGet, "/test-bucket?list-type=2&prefix=prefix/", nil)
	w := httptest.NewRecorder()

	handler.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("Expected status 200, got %d", w.Code)
	}

	var result ListBucketResult
	if err := xml.Unmarshal(w.Body.Bytes(), &result); err != nil {
		t.Fatalf("Failed to parse XML response: %v", err)
	}

	if result.KeyCount != 2 {
		t.Errorf("Expected 2 objects, got %d", result.KeyCount)
	}

	if result.Prefix != "prefix/" {
		t.Errorf("Expected prefix 'prefix/', got %s", result.Prefix)
	}
}

func TestListObjectsV2WithDelimiter(t *testing.T) {
	handler, _, cleanup := setupTestHandler(t)
	defer cleanup()

	// Create bucket and put some objects
	handler.storage.CreateBucket("test-bucket")
	handler.storage.PutObject("test-bucket", "file1.txt", strings.NewReader("test1"), storage.ObjectMetadata{})
	handler.storage.PutObject("test-bucket", "dir1/file2.txt", strings.NewReader("test2"), storage.ObjectMetadata{})
	handler.storage.PutObject("test-bucket", "dir2/file3.txt", strings.NewReader("test3"), storage.ObjectMetadata{})

	// List objects with delimiter
	req := httptest.NewRequest(http.MethodGet, "/test-bucket?list-type=2&delimiter=/", nil)
	w := httptest.NewRecorder()

	handler.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("Expected status 200, got %d", w.Code)
	}

	var result ListBucketResult
	if err := xml.Unmarshal(w.Body.Bytes(), &result); err != nil {
		t.Fatalf("Failed to parse XML response: %v", err)
	}

	// Should have 1 file (file1.txt) and 2 common prefixes (dir1/, dir2/)
	if result.KeyCount != 1 {
		t.Errorf("Expected 1 object, got %d", result.KeyCount)
	}

	if len(result.CommonPrefixes) != 2 {
		t.Errorf("Expected 2 common prefixes, got %d", len(result.CommonPrefixes))
	}
}

func TestErrorResponses(t *testing.T) {
	handler, _, cleanup := setupTestHandler(t)
	defer cleanup()

	// Test HeadBucket - NoSuchBucket
	t.Run("HeadBucket - NoSuchBucket", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodHead, "/nonexistent", nil)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)

		if w.Code != http.StatusNotFound {
			t.Errorf("Expected status 404, got %d", w.Code)
		}
	})

	// Test GetObject - NoSuchBucket
	t.Run("GetObject - NoSuchBucket", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/nonexistent/key", nil)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)

		if w.Code != http.StatusNotFound {
			t.Errorf("Expected status 404, got %d", w.Code)
		}

		var errResp ErrorResponse
		if err := xml.Unmarshal(w.Body.Bytes(), &errResp); err != nil {
			t.Fatalf("Failed to parse error response: %v", err)
		}

		if errResp.Code != "NoSuchBucket" {
			t.Errorf("Expected error code NoSuchBucket, got %s", errResp.Code)
		}
	})

	// Create test bucket for remaining tests
	handler.storage.CreateBucket("test-bucket")

	// Test CreateBucket - BucketAlreadyExists
	t.Run("CreateBucket - BucketAlreadyExists", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPut, "/test-bucket", nil)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)

		if w.Code != http.StatusConflict {
			t.Errorf("Expected status 409, got %d", w.Code)
		}

		var errResp ErrorResponse
		if err := xml.Unmarshal(w.Body.Bytes(), &errResp); err != nil {
			t.Fatalf("Failed to parse error response: %v", err)
		}

		if errResp.Code != "BucketAlreadyExists" {
			t.Errorf("Expected error code BucketAlreadyExists, got %s", errResp.Code)
		}
	})

	// Test GetObject - NoSuchKey
	t.Run("GetObject - NoSuchKey", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/test-bucket/nonexistent", nil)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)

		if w.Code != http.StatusNotFound {
			t.Errorf("Expected status 404, got %d", w.Code)
		}

		var errResp ErrorResponse
		if err := xml.Unmarshal(w.Body.Bytes(), &errResp); err != nil {
			t.Fatalf("Failed to parse error response: %v", err)
		}

		if errResp.Code != "NoSuchKey" {
			t.Errorf("Expected error code NoSuchKey, got %s", errResp.Code)
		}
	})
}

func TestBucketNotEmptyError(t *testing.T) {
	handler, _, cleanup := setupTestHandler(t)
	defer cleanup()

	// Create bucket and add object
	handler.storage.CreateBucket("test-bucket")
	handler.storage.PutObject("test-bucket", "test.txt", bytes.NewReader([]byte("test")), storage.ObjectMetadata{})

	// Try to delete non-empty bucket
	req := httptest.NewRequest(http.MethodDelete, "/test-bucket", nil)
	w := httptest.NewRecorder()

	handler.ServeHTTP(w, req)

	if w.Code != http.StatusConflict {
		t.Errorf("Expected status 409, got %d", w.Code)
	}

	var errResp ErrorResponse
	if err := xml.Unmarshal(w.Body.Bytes(), &errResp); err != nil {
		t.Fatalf("Failed to parse error response: %v", err)
	}

	if errResp.Code != "BucketNotEmpty" {
		t.Errorf("Expected error code BucketNotEmpty, got %s", errResp.Code)
	}
}

// Multipart Upload Handler Tests

func TestInitiateMultipartUploadHandler(t *testing.T) {
	handler, _, cleanup := setupTestHandler(t)
	defer cleanup()

	handler.storage.CreateBucket("test-bucket")

	req := httptest.NewRequest(http.MethodPost, "/test-bucket/test-key?uploads", nil)
	req.Header.Set("Content-Type", "application/octet-stream")
	req.Header.Set("x-amz-meta-custom", "value")
	w := httptest.NewRecorder()

	handler.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("Expected status 200, got %d: %s", w.Code, w.Body.String())
	}

	var result InitiateMultipartUploadResult
	if err := xml.Unmarshal(w.Body.Bytes(), &result); err != nil {
		t.Fatalf("Failed to parse response: %v", err)
	}

	if result.Bucket != "test-bucket" {
		t.Errorf("Expected bucket test-bucket, got %s", result.Bucket)
	}

	if result.Key != "test-key" {
		t.Errorf("Expected key test-key, got %s", result.Key)
	}

	if result.UploadID == "" {
		t.Error("Upload ID should not be empty")
	}
}

func TestUploadPartHandler(t *testing.T) {
	handler, _, cleanup := setupTestHandler(t)
	defer cleanup()

	handler.storage.CreateBucket("test-bucket")

	// Initiate upload first
	metadata := storage.ObjectMetadata{ContentType: "application/octet-stream"}
	uploadID, _ := handler.storage.InitiateMultipartUpload("test-bucket", "test-key", metadata)

	// Upload part
	partData := []byte("This is test part data for upload")
	req := httptest.NewRequest(http.MethodPut, "/test-bucket/test-key?uploadId="+uploadID+"&partNumber=1", bytes.NewReader(partData))
	req.Header.Set("Content-Length", string(rune(len(partData))))
	w := httptest.NewRecorder()

	handler.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("Expected status 200, got %d: %s", w.Code, w.Body.String())
	}

	etag := w.Header().Get("ETag")
	if etag == "" {
		t.Error("ETag header should be present")
	}

	checksum := w.Header().Get("x-amz-checksum-crc64nvme")
	if checksum == "" {
		t.Error("Checksum header should be present")
	}
}

func TestUploadPartHandlerWithChecksum(t *testing.T) {
	handler, _, cleanup := setupTestHandler(t)
	defer cleanup()

	handler.storage.CreateBucket("test-bucket")

	metadata := storage.ObjectMetadata{ContentType: "application/octet-stream"}
	uploadID, _ := handler.storage.InitiateMultipartUpload("test-bucket", "test-key", metadata)

	// Calculate expected checksum
	partData := []byte("Test data with checksum verification")

	// First upload to get the correct checksum
	req1 := httptest.NewRequest(http.MethodPut, "/test-bucket/test-key?uploadId="+uploadID+"&partNumber=1", bytes.NewReader(partData))
	w1 := httptest.NewRecorder()
	handler.ServeHTTP(w1, req1)
	expectedChecksum := w1.Header().Get("x-amz-checksum-crc64nvme")

	// Now upload part 2 with the checksum
	req := httptest.NewRequest(http.MethodPut, "/test-bucket/test-key?uploadId="+uploadID+"&partNumber=2", bytes.NewReader(partData))
	req.Header.Set("x-amz-checksum-crc64nvme", expectedChecksum)
	w := httptest.NewRecorder()

	handler.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("Expected status 200 with valid checksum, got %d: %s", w.Code, w.Body.String())
	}
}

func TestUploadPartHandlerChecksumMismatch(t *testing.T) {
	handler, _, cleanup := setupTestHandler(t)
	defer cleanup()

	handler.storage.CreateBucket("test-bucket")

	metadata := storage.ObjectMetadata{ContentType: "application/octet-stream"}
	uploadID, _ := handler.storage.InitiateMultipartUpload("test-bucket", "test-key", metadata)

	// Upload with wrong checksum
	partData := []byte("Test data")
	req := httptest.NewRequest(http.MethodPut, "/test-bucket/test-key?uploadId="+uploadID+"&partNumber=1", bytes.NewReader(partData))
	req.Header.Set("x-amz-checksum-crc64nvme", "invalid-checksum-value")
	w := httptest.NewRecorder()

	handler.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Errorf("Expected status 400 for checksum mismatch, got %d", w.Code)
	}

	var errResp ErrorResponse
	xml.Unmarshal(w.Body.Bytes(), &errResp)
	if errResp.Code != "InvalidDigest" {
		t.Errorf("Expected InvalidDigest error, got %s", errResp.Code)
	}
}

func TestCompleteMultipartUploadHandler(t *testing.T) {
	handler, _, cleanup := setupTestHandler(t)
	defer cleanup()

	handler.storage.CreateBucket("test-bucket")

	// Initiate upload
	metadata := storage.ObjectMetadata{ContentType: "text/plain"}
	uploadID, _ := handler.storage.InitiateMultipartUpload("test-bucket", "test-key", metadata)

	// Upload parts (>= 5MB each except last)
	part1Data := bytes.Repeat([]byte("a"), 5*1024*1024)
	part2Data := []byte("b")

	partInfo1, _ := handler.storage.UploadPart("test-bucket", "test-key", uploadID, 1, bytes.NewReader(part1Data))
	partInfo2, _ := handler.storage.UploadPart("test-bucket", "test-key", uploadID, 2, bytes.NewReader(part2Data))

	// Complete the upload
	completeReq := CompleteMultipartUpload{
		Parts: []CompletedPartInput{
			{PartNumber: 1, ETag: partInfo1.ETag},
			{PartNumber: 2, ETag: partInfo2.ETag},
		},
	}

	body, _ := xml.Marshal(completeReq)
	req := httptest.NewRequest(http.MethodPost, "/test-bucket/test-key?uploadId="+uploadID, bytes.NewReader(body))
	w := httptest.NewRecorder()

	handler.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("Expected status 200, got %d: %s", w.Code, w.Body.String())
	}

	var result CompleteMultipartUploadResult
	if err := xml.Unmarshal(w.Body.Bytes(), &result); err != nil {
		t.Fatalf("Failed to parse response: %v", err)
	}

	if result.Bucket != "test-bucket" {
		t.Errorf("Expected bucket test-bucket, got %s", result.Bucket)
	}

	if result.Key != "test-key" {
		t.Errorf("Expected key test-key, got %s", result.Key)
	}

	// ETag should be quoted multipart format
	if !strings.Contains(result.ETag, "-2") {
		t.Errorf("Expected multipart ETag with -2, got %s", result.ETag)
	}

	// Verify object can be retrieved
	getReq := httptest.NewRequest(http.MethodGet, "/test-bucket/test-key", nil)
	getW := httptest.NewRecorder()
	handler.ServeHTTP(getW, getReq)

	if getW.Code != http.StatusOK {
		t.Error("Should be able to retrieve completed multipart object")
	}
}

func TestAbortMultipartUploadHandler(t *testing.T) {
	handler, _, cleanup := setupTestHandler(t)
	defer cleanup()

	handler.storage.CreateBucket("test-bucket")

	// Initiate upload
	metadata := storage.ObjectMetadata{ContentType: "text/plain"}
	uploadID, _ := handler.storage.InitiateMultipartUpload("test-bucket", "test-key", metadata)

	// Upload a part
	partData := []byte("test data")
	handler.storage.UploadPart("test-bucket", "test-key", uploadID, 1, bytes.NewReader(partData))

	// Abort the upload
	req := httptest.NewRequest(http.MethodDelete, "/test-bucket/test-key?uploadId="+uploadID, nil)
	w := httptest.NewRecorder()

	handler.ServeHTTP(w, req)

	if w.Code != http.StatusNoContent {
		t.Errorf("Expected status 204, got %d: %s", w.Code, w.Body.String())
	}

	// Verify upload is gone (try to upload part to it)
	req2 := httptest.NewRequest(http.MethodPut, "/test-bucket/test-key?uploadId="+uploadID+"&partNumber=2", bytes.NewReader(partData))
	w2 := httptest.NewRecorder()
	handler.ServeHTTP(w2, req2)

	if w2.Code != http.StatusNotFound {
		t.Error("Upload should no longer exist after abort")
	}
}

func TestMultipartUploadInvalidPartNumber(t *testing.T) {
	handler, _, cleanup := setupTestHandler(t)
	defer cleanup()

	handler.storage.CreateBucket("test-bucket")

	metadata := storage.ObjectMetadata{ContentType: "text/plain"}
	uploadID, _ := handler.storage.InitiateMultipartUpload("test-bucket", "test-key", metadata)

	// Try invalid part number
	partData := []byte("test")
	req := httptest.NewRequest(http.MethodPut, "/test-bucket/test-key?uploadId="+uploadID+"&partNumber=0", bytes.NewReader(partData))
	w := httptest.NewRecorder()

	handler.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Errorf("Expected status 400 for invalid part number, got %d", w.Code)
	}
}

func TestMultipartUploadNoSuchUpload(t *testing.T) {
	handler, _, cleanup := setupTestHandler(t)
	defer cleanup()

	handler.storage.CreateBucket("test-bucket")

	// Try to upload part to non-existent upload
	partData := []byte("test")
	req := httptest.NewRequest(http.MethodPut, "/test-bucket/test-key?uploadId=nonexistent&partNumber=1", bytes.NewReader(partData))
	w := httptest.NewRecorder()

	handler.ServeHTTP(w, req)

	if w.Code != http.StatusNotFound {
		t.Errorf("Expected status 404 for non-existent upload, got %d", w.Code)
	}

	var errResp ErrorResponse
	xml.Unmarshal(w.Body.Bytes(), &errResp)
	if errResp.Code != "NoSuchUpload" {
		t.Errorf("Expected NoSuchUpload error, got %s", errResp.Code)
	}
}

func TestCompleteMultipartUploadInvalidParts(t *testing.T) {
	handler, _, cleanup := setupTestHandler(t)
	defer cleanup()

	handler.storage.CreateBucket("test-bucket")

	metadata := storage.ObjectMetadata{ContentType: "text/plain"}
	uploadID, _ := handler.storage.InitiateMultipartUpload("test-bucket", "test-key", metadata)

	// Upload one part
	partData := bytes.Repeat([]byte("x"), 5*1024*1024)
	partInfo, _ := handler.storage.UploadPart("test-bucket", "test-key", uploadID, 1, bytes.NewReader(partData))

	// Try to complete with wrong ETag
	completeReq := CompleteMultipartUpload{
		Parts: []CompletedPartInput{
			{PartNumber: 1, ETag: "wrong-etag"},
		},
	}

	body, _ := xml.Marshal(completeReq)
	req := httptest.NewRequest(http.MethodPost, "/test-bucket/test-key?uploadId="+uploadID, bytes.NewReader(body))
	w := httptest.NewRecorder()

	handler.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Errorf("Expected status 400 for invalid ETag, got %d", w.Code)
	}

	var errResp ErrorResponse
	xml.Unmarshal(w.Body.Bytes(), &errResp)
	if errResp.Code != "InvalidPart" {
		t.Errorf("Expected InvalidPart error, got %s", errResp.Code)
	}

	// Also test with correct ETag but quoted
	completeReq2 := CompleteMultipartUpload{
		Parts: []CompletedPartInput{
			{PartNumber: 1, ETag: `"` + partInfo.ETag + `"`},
		},
	}

	body2, _ := xml.Marshal(completeReq2)
	req2 := httptest.NewRequest(http.MethodPost, "/test-bucket/test-key?uploadId="+uploadID, bytes.NewReader(body2))
	w2 := httptest.NewRecorder()

	handler.ServeHTTP(w2, req2)

	if w2.Code != http.StatusOK {
		t.Errorf("Expected status 200 with quoted ETag, got %d", w2.Code)
	}
}

// AWS Chunked Encoding Tests

func TestPutObjectWithAwsChunked(t *testing.T) {
	handler, _, cleanup := setupTestHandler(t)
	defer cleanup()

	handler.storage.CreateBucket("test-bucket")

	// Create aws-chunked encoded request
	// Format: <size-hex>;chunk-signature=<sig>\r\n<data>\r\n ... 0;chunk-signature=<sig>\r\n\r\n
	chunkedBody := "5;chunk-signature=abc\r\n" +
		"Hello\r\n" +
		"6;chunk-signature=def\r\n" +
		" World\r\n" +
		"0;chunk-signature=final\r\n" +
		"\r\n"

	req := httptest.NewRequest(http.MethodPut, "/test-bucket/test-key", strings.NewReader(chunkedBody))
	req.Header.Set("Content-Encoding", "aws-chunked")
	req.Header.Set("x-amz-content-sha256", "STREAMING-AWS4-HMAC-SHA256-PAYLOAD")
	req.Header.Set("x-amz-decoded-content-length", "11")
	w := httptest.NewRecorder()

	handler.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("Expected status 200, got %d: %s", w.Code, w.Body.String())
	}

	// Verify object was created correctly
	getReq := httptest.NewRequest(http.MethodGet, "/test-bucket/test-key", nil)
	getW := httptest.NewRecorder()
	handler.ServeHTTP(getW, getReq)

	if getW.Code != http.StatusOK {
		t.Error("Object should exist after aws-chunked upload")
	}

	if getW.Body.String() != "Hello World" {
		t.Errorf("Expected 'Hello World', got %q", getW.Body.String())
	}
}

func TestPutObjectWithAwsChunkedAndTrailers(t *testing.T) {
	handler, _, cleanup := setupTestHandler(t)
	defer cleanup()

	handler.storage.CreateBucket("test-bucket")

	// Create aws-chunked request with trailer checksum
	chunkedBody := "5;chunk-signature=abc\r\n" +
		"Hello\r\n" +
		"0;chunk-signature=final\r\n" +
		"x-amz-checksum-crc64nvme:AAAAAAAAAAA=\r\n" +
		"\r\n"

	req := httptest.NewRequest(http.MethodPut, "/test-bucket/test-key-trailers", strings.NewReader(chunkedBody))
	req.Header.Set("Content-Encoding", "aws-chunked")
	req.Header.Set("x-amz-content-sha256", "STREAMING-AWS4-HMAC-SHA256-PAYLOAD-TRAILER")
	req.Header.Set("x-amz-decoded-content-length", "5")
	req.Header.Set("x-amz-trailer", "x-amz-checksum-crc64nvme")
	w := httptest.NewRecorder()

	handler.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("Expected status 200, got %d: %s", w.Code, w.Body.String())
	}
}

func TestPutObjectAwsChunkedInvalidHeader(t *testing.T) {
	handler, _, cleanup := setupTestHandler(t)
	defer cleanup()

	handler.storage.CreateBucket("test-bucket")

	// aws-chunked without proper x-amz-content-sha256 header
	chunkedBody := "5;chunk-signature=abc\r\n" +
		"Hello\r\n" +
		"0;chunk-signature=final\r\n" +
		"\r\n"

	req := httptest.NewRequest(http.MethodPut, "/test-bucket/test-key", strings.NewReader(chunkedBody))
	req.Header.Set("Content-Encoding", "aws-chunked")
	req.Header.Set("x-amz-content-sha256", "UNSIGNED-PAYLOAD") // Wrong value
	w := httptest.NewRecorder()

	handler.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Errorf("Expected status 400 for invalid header, got %d", w.Code)
	}

	var errResp ErrorResponse
	xml.Unmarshal(w.Body.Bytes(), &errResp)
	if errResp.Code != "InvalidRequest" {
		t.Errorf("Expected InvalidRequest error, got %s", errResp.Code)
	}
}

func TestUploadPartWithAwsChunked(t *testing.T) {
	handler, _, cleanup := setupTestHandler(t)
	defer cleanup()

	handler.storage.CreateBucket("test-bucket")

	// Initiate multipart upload
	metadata := storage.ObjectMetadata{ContentType: "text/plain"}
	uploadID, _ := handler.storage.InitiateMultipartUpload("test-bucket", "test-key", metadata)

	// Upload part with aws-chunked encoding
	// Create a part that's >= 5MB
	partData := bytes.Repeat([]byte("x"), 5*1024*1024)

	// Create chunked encoding: 500000 hex = 5242880 bytes
	var chunkedBody bytes.Buffer
	chunkedBody.WriteString("500000;chunk-signature=abc\r\n")
	chunkedBody.Write(partData)
	chunkedBody.WriteString("\r\n0;chunk-signature=final\r\n\r\n")

	req := httptest.NewRequest(http.MethodPut,
		"/test-bucket/test-key?uploadId="+uploadID+"&partNumber=1",
		&chunkedBody)
	req.Header.Set("Content-Encoding", "aws-chunked")
	req.Header.Set("x-amz-content-sha256", "STREAMING-AWS4-HMAC-SHA256-PAYLOAD")
	req.Header.Set("x-amz-decoded-content-length", "5242880")
	w := httptest.NewRecorder()

	handler.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("Expected status 200, got %d: %s", w.Code, w.Body.String())
	}

	// Verify ETag header is present
	if w.Header().Get("ETag") == "" {
		t.Error("ETag header should be present")
	}
}

func TestPutObjectAwsChunkedLargeData(t *testing.T) {
	handler, _, cleanup := setupTestHandler(t)
	defer cleanup()

	handler.storage.CreateBucket("test-bucket")

	// Create a 64KB chunk
	chunkSize := 65536
	chunkData := bytes.Repeat([]byte("a"), chunkSize)

	var chunkedBody bytes.Buffer
	chunkedBody.WriteString("10000;chunk-signature=abc\r\n") // 65536 in hex
	chunkedBody.Write(chunkData)
	chunkedBody.WriteString("\r\n0;chunk-signature=final\r\n\r\n")

	req := httptest.NewRequest(http.MethodPut, "/test-bucket/large-key", &chunkedBody)
	req.Header.Set("Content-Encoding", "aws-chunked")
	req.Header.Set("x-amz-content-sha256", "STREAMING-AWS4-HMAC-SHA256-PAYLOAD")
	req.Header.Set("x-amz-decoded-content-length", "65536")
	w := httptest.NewRecorder()

	handler.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("Expected status 200 for large chunk, got %d: %s", w.Code, w.Body.String())
	}

	// Verify data
	getReq := httptest.NewRequest(http.MethodGet, "/test-bucket/large-key", nil)
	getW := httptest.NewRecorder()
	handler.ServeHTTP(getW, getReq)

	if getW.Body.Len() != chunkSize {
		t.Errorf("Expected %d bytes, got %d", chunkSize, getW.Body.Len())
	}
}

func TestPutObjectAwsChunkedMultipleChunks(t *testing.T) {
	handler, _, cleanup := setupTestHandler(t)
	defer cleanup()

	handler.storage.CreateBucket("test-bucket")

	// Multiple chunks
	chunkedBody := "3;chunk-signature=sig1\r\n" +
		"abc\r\n" +
		"3;chunk-signature=sig2\r\n" +
		"def\r\n" +
		"3;chunk-signature=sig3\r\n" +
		"ghi\r\n" +
		"0;chunk-signature=final\r\n" +
		"\r\n"

	req := httptest.NewRequest(http.MethodPut, "/test-bucket/multi-chunk", strings.NewReader(chunkedBody))
	req.Header.Set("Content-Encoding", "aws-chunked")
	req.Header.Set("x-amz-content-sha256", "STREAMING-AWS4-HMAC-SHA256-PAYLOAD")
	req.Header.Set("x-amz-decoded-content-length", "9")
	w := httptest.NewRecorder()

	handler.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("Expected status 200, got %d: %s", w.Code, w.Body.String())
	}

	// Verify combined data
	getReq := httptest.NewRequest(http.MethodGet, "/test-bucket/multi-chunk", nil)
	getW := httptest.NewRecorder()
	handler.ServeHTTP(getW, getReq)

	if getW.Body.String() != "abcdefghi" {
		t.Errorf("Expected 'abcdefghi', got %q", getW.Body.String())
	}
}

// TestPutObjectNonexistentBucket tests that PutObject returns NoSuchBucket error
func TestPutObjectNonexistentBucket(t *testing.T) {
	handler, _, cleanup := setupTestHandler(t)
	defer cleanup()

	// Do not create bucket

	body := strings.NewReader("test content")
	req := httptest.NewRequest(http.MethodPut, "/nonexistent-bucket/test.txt", body)
	req.Header.Set("Content-Type", "text/plain")

	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	if w.Code != http.StatusNotFound {
		t.Errorf("Expected status 404, got %d", w.Code)
	}

	var errorResp ErrorResponse
	err := xml.Unmarshal(w.Body.Bytes(), &errorResp)
	if err != nil {
		t.Fatalf("Failed to unmarshal error response: %v", err)
	}

	if errorResp.Code != "NoSuchBucket" {
		t.Errorf("Expected error code 'NoSuchBucket', got %q", errorResp.Code)
	}

	// Verify bucket was not automatically created
	exists, _ := handler.storage.BucketExists("nonexistent-bucket")
	if exists {
		t.Error("Bucket should not have been automatically created")
	}
}

// TestInitiateMultipartUploadNonexistentBucket tests multipart upload to nonexistent bucket
func TestInitiateMultipartUploadNonexistentBucket(t *testing.T) {
	handler, _, cleanup := setupTestHandler(t)
	defer cleanup()

	// Do not create bucket

	req := httptest.NewRequest(http.MethodPost, "/nonexistent-bucket/test.txt?uploads", nil)
	req.Header.Set("Content-Type", "text/plain")

	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	if w.Code != http.StatusNotFound {
		t.Errorf("Expected status 404, got %d", w.Code)
	}

	var errorResp ErrorResponse
	err := xml.Unmarshal(w.Body.Bytes(), &errorResp)
	if err != nil {
		t.Fatalf("Failed to unmarshal error response: %v", err)
	}

	if errorResp.Code != "NoSuchBucket" {
		t.Errorf("Expected error code 'NoSuchBucket', got %q", errorResp.Code)
	}

	// Verify bucket was not automatically created
	exists, _ := handler.storage.BucketExists("nonexistent-bucket")
	if exists {
		t.Error("Bucket should not have been automatically created")
	}
}

// TestUploadPartNonexistentBucket tests that UploadPart returns NoSuchBucket error
func TestUploadPartNonexistentBucket(t *testing.T) {
	handler, _, cleanup := setupTestHandler(t)
	defer cleanup()

	// Create bucket and initiate multipart upload
	handler.storage.CreateBucket("test-bucket")
	uploadID, _ := handler.storage.InitiateMultipartUpload("test-bucket", "test.txt", storage.ObjectMetadata{})

	// Abort multipart upload to clean up
	handler.storage.AbortMultipartUpload("test-bucket", "test.txt", uploadID)

	// Delete bucket
	handler.storage.DeleteBucket("test-bucket")

	// Try to upload part
	body := strings.NewReader("part content")
	req := httptest.NewRequest(http.MethodPut, "/test-bucket/test.txt?uploadId="+uploadID+"&partNumber=1", body)

	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	if w.Code != http.StatusNotFound {
		t.Errorf("Expected status 404, got %d", w.Code)
	}

	var errorResp ErrorResponse
	err := xml.Unmarshal(w.Body.Bytes(), &errorResp)
	if err != nil {
		t.Fatalf("Failed to unmarshal error response: %v", err)
	}

	if errorResp.Code != "NoSuchBucket" {
		t.Errorf("Expected error code 'NoSuchBucket', got %q", errorResp.Code)
	}
}

// DeleteObjects Tests

func TestDeleteObjects(t *testing.T) {
	handler, _, cleanup := setupTestHandler(t)
	defer cleanup()

	// Create bucket and objects
	handler.storage.CreateBucket("test-bucket")
	handler.storage.PutObject("test-bucket", "object1.txt", strings.NewReader("test1"), storage.ObjectMetadata{})
	handler.storage.PutObject("test-bucket", "object2.txt", strings.NewReader("test2"), storage.ObjectMetadata{})

	// Delete multiple objects
	requestBody := `<?xml version="1.0" encoding="UTF-8"?>
<Delete>
    <Quiet>false</Quiet>
    <Object><Key>object1.txt</Key></Object>
    <Object><Key>object2.txt</Key></Object>
</Delete>`

	req := httptest.NewRequest(http.MethodPost, "/test-bucket?delete", strings.NewReader(requestBody))
	w := httptest.NewRecorder()

	handler.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("Expected status 200, got %d: %s", w.Code, w.Body.String())
	}

	var result DeleteResult
	if err := xml.Unmarshal(w.Body.Bytes(), &result); err != nil {
		t.Fatalf("Failed to parse response: %v", err)
	}

	if len(result.Deleted) != 2 {
		t.Errorf("Expected 2 deleted objects, got %d", len(result.Deleted))
	}

	if len(result.Error) != 0 {
		t.Errorf("Expected 0 errors, got %d", len(result.Error))
	}

	// Verify objects are deleted
	_, err := handler.storage.HeadObject("test-bucket", "object1.txt", "")
	if err == nil {
		t.Error("object1.txt should have been deleted")
	}

	_, err = handler.storage.HeadObject("test-bucket", "object2.txt", "")
	if err == nil {
		t.Error("object2.txt should have been deleted")
	}
}

func TestDeleteObjectsQuietMode(t *testing.T) {
	handler, _, cleanup := setupTestHandler(t)
	defer cleanup()

	// Create bucket and one object
	handler.storage.CreateBucket("test-bucket")
	handler.storage.PutObject("test-bucket", "object1.txt", strings.NewReader("test"), storage.ObjectMetadata{})

	// Delete with quiet mode - one exists, one doesn't
	requestBody := `<?xml version="1.0" encoding="UTF-8"?>
<Delete>
    <Quiet>true</Quiet>
    <Object><Key>object1.txt</Key></Object>
    <Object><Key>nonexistent.txt</Key></Object>
</Delete>`

	req := httptest.NewRequest(http.MethodPost, "/test-bucket?delete", strings.NewReader(requestBody))
	w := httptest.NewRecorder()

	handler.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("Expected status 200, got %d: %s", w.Code, w.Body.String())
	}

	var result DeleteResult
	if err := xml.Unmarshal(w.Body.Bytes(), &result); err != nil {
		t.Fatalf("Failed to parse response: %v", err)
	}

	// In quiet mode, successful deletions are not returned
	if len(result.Deleted) != 0 {
		t.Errorf("Expected 0 deleted in quiet mode, got %d", len(result.Deleted))
	}

	// NoSuchKey is treated as success, so no errors expected
	if len(result.Error) != 0 {
		t.Errorf("Expected 0 errors, got %d", len(result.Error))
	}
}

func TestDeleteObjectsNonexistent(t *testing.T) {
	handler, _, cleanup := setupTestHandler(t)
	defer cleanup()

	// Create bucket but no objects
	handler.storage.CreateBucket("test-bucket")

	// Delete non-existent object - should be treated as success
	requestBody := `<?xml version="1.0" encoding="UTF-8"?>
<Delete>
    <Object><Key>nonexistent.txt</Key></Object>
</Delete>`

	req := httptest.NewRequest(http.MethodPost, "/test-bucket?delete", strings.NewReader(requestBody))
	w := httptest.NewRecorder()

	handler.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("Expected status 200, got %d: %s", w.Code, w.Body.String())
	}

	var result DeleteResult
	if err := xml.Unmarshal(w.Body.Bytes(), &result); err != nil {
		t.Fatalf("Failed to parse response: %v", err)
	}

	// NoSuchKey is treated as success
	if len(result.Deleted) != 1 {
		t.Errorf("Expected 1 deleted (NoSuchKey is success), got %d", len(result.Deleted))
	}

	if len(result.Error) != 0 {
		t.Errorf("Expected 0 errors, got %d", len(result.Error))
	}
}

func TestDeleteObjectsNoSuchBucket(t *testing.T) {
	handler, _, cleanup := setupTestHandler(t)
	defer cleanup()

	// Don't create bucket

	requestBody := `<?xml version="1.0" encoding="UTF-8"?>
<Delete>
    <Object><Key>object.txt</Key></Object>
</Delete>`

	req := httptest.NewRequest(http.MethodPost, "/nonexistent-bucket?delete", strings.NewReader(requestBody))
	w := httptest.NewRecorder()

	handler.ServeHTTP(w, req)

	if w.Code != http.StatusNotFound {
		t.Errorf("Expected status 404, got %d", w.Code)
	}

	var errResp ErrorResponse
	if err := xml.Unmarshal(w.Body.Bytes(), &errResp); err != nil {
		t.Fatalf("Failed to parse error response: %v", err)
	}

	if errResp.Code != "NoSuchBucket" {
		t.Errorf("Expected error code NoSuchBucket, got %s", errResp.Code)
	}
}

func TestDeleteObjectsEmptyList(t *testing.T) {
	handler, _, cleanup := setupTestHandler(t)
	defer cleanup()

	handler.storage.CreateBucket("test-bucket")

	// Empty object list
	requestBody := `<?xml version="1.0" encoding="UTF-8"?>
<Delete></Delete>`

	req := httptest.NewRequest(http.MethodPost, "/test-bucket?delete", strings.NewReader(requestBody))
	w := httptest.NewRecorder()

	handler.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Errorf("Expected status 400, got %d", w.Code)
	}

	var errResp ErrorResponse
	if err := xml.Unmarshal(w.Body.Bytes(), &errResp); err != nil {
		t.Fatalf("Failed to parse error response: %v", err)
	}

	if errResp.Code != "InvalidArgument" {
		t.Errorf("Expected error code InvalidArgument, got %s", errResp.Code)
	}
}

func TestDeleteObjectsMalformedXML(t *testing.T) {
	handler, _, cleanup := setupTestHandler(t)
	defer cleanup()

	handler.storage.CreateBucket("test-bucket")

	// Malformed XML
	requestBody := `<Delete><Object><Key>test</Key></Delete>`

	req := httptest.NewRequest(http.MethodPost, "/test-bucket?delete", strings.NewReader(requestBody))
	w := httptest.NewRecorder()

	handler.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Errorf("Expected status 400, got %d", w.Code)
	}

	var errResp ErrorResponse
	if err := xml.Unmarshal(w.Body.Bytes(), &errResp); err != nil {
		t.Fatalf("Failed to parse error response: %v", err)
	}

	if errResp.Code != "MalformedXML" {
		t.Errorf("Expected error code MalformedXML, got %s", errResp.Code)
	}
}

func TestDeleteObjectsTooMany(t *testing.T) {
	handler, _, cleanup := setupTestHandler(t)
	defer cleanup()

	handler.storage.CreateBucket("test-bucket")

	// Create request with > 1000 objects
	var requestBody bytes.Buffer
	requestBody.WriteString(`<?xml version="1.0" encoding="UTF-8"?><Delete>`)
	for i := 0; i < 1001; i++ {
		requestBody.WriteString("<Object><Key>object")
		requestBody.WriteString(fmt.Sprintf("%d", i))
		requestBody.WriteString(".txt</Key></Object>")
	}
	requestBody.WriteString("</Delete>")

	req := httptest.NewRequest(http.MethodPost, "/test-bucket?delete", &requestBody)
	w := httptest.NewRecorder()

	handler.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Errorf("Expected status 400 for >1000 objects, got %d", w.Code)
	}

	var errResp ErrorResponse
	if err := xml.Unmarshal(w.Body.Bytes(), &errResp); err != nil {
		t.Fatalf("Failed to parse error response: %v", err)
	}

	if errResp.Code != "InvalidArgument" {
		t.Errorf("Expected error code InvalidArgument, got %s", errResp.Code)
	}
}

func TestDeleteObjectsWithNamespace(t *testing.T) {
	handler, _, cleanup := setupTestHandler(t)
	defer cleanup()

	// Create bucket and objects
	handler.storage.CreateBucket("test-bucket")
	handler.storage.PutObject("test-bucket", "object1.txt", strings.NewReader("test1"), storage.ObjectMetadata{})

	// Delete with xmlns attribute (AWS SDK sends this)
	requestBody := `<?xml version="1.0" encoding="UTF-8"?>
<Delete xmlns="http://s3.amazonaws.com/doc/2006-03-01/">
    <Object><Key>object1.txt</Key></Object>
</Delete>`

	req := httptest.NewRequest(http.MethodPost, "/test-bucket?delete", strings.NewReader(requestBody))
	w := httptest.NewRecorder()

	handler.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("Expected status 200, got %d: %s", w.Code, w.Body.String())
	}

	var result DeleteResult
	if err := xml.Unmarshal(w.Body.Bytes(), &result); err != nil {
		t.Fatalf("Failed to parse response: %v", err)
	}

	if len(result.Deleted) != 1 {
		t.Errorf("Expected 1 deleted object, got %d", len(result.Deleted))
	}
}

func TestDeleteObjectsMixedSuccessAndErrors(t *testing.T) {
	handler, _, cleanup := setupTestHandler(t)
	defer cleanup()

	// Create bucket and one object
	handler.storage.CreateBucket("test-bucket")
	handler.storage.PutObject("test-bucket", "exists.txt", strings.NewReader("test"), storage.ObjectMetadata{})

	// Mix of existing and non-existing objects
	requestBody := `<?xml version="1.0" encoding="UTF-8"?>
<Delete>
    <Object><Key>exists.txt</Key></Object>
    <Object><Key>not-exists.txt</Key></Object>
</Delete>`

	req := httptest.NewRequest(http.MethodPost, "/test-bucket?delete", strings.NewReader(requestBody))
	w := httptest.NewRecorder()

	handler.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("Expected status 200, got %d: %s", w.Code, w.Body.String())
	}

	var result DeleteResult
	if err := xml.Unmarshal(w.Body.Bytes(), &result); err != nil {
		t.Fatalf("Failed to parse response: %v", err)
	}

	// Both should be treated as successfully deleted (NoSuchKey is success)
	if len(result.Deleted) != 2 {
		t.Errorf("Expected 2 deleted objects, got %d", len(result.Deleted))
	}

	if len(result.Error) != 0 {
		t.Errorf("Expected 0 errors, got %d", len(result.Error))
	}
}

// TestListObjectsV2QueryParameterValidation tests list-type parameter validation
func TestListObjectsV2QueryParameterValidation(t *testing.T) {
	handler, _, cleanup := setupTestHandler(t)
	defer cleanup()

	// Create test bucket
	bucket := "test-bucket"
	req := httptest.NewRequest(http.MethodPut, "/"+bucket, nil)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	tests := []struct {
		name           string
		queryParams    string
		expectedStatus int
		expectedError  string
	}{
		{
			name:           "valid list-type=2",
			queryParams:    "list-type=2",
			expectedStatus: http.StatusOK,
		},
		{
			name:           "missing list-type parameter",
			queryParams:    "",
			expectedStatus: http.StatusNotImplemented,
			expectedError:  "NotImplemented",
		},
		{
			name:           "list-type=1",
			queryParams:    "list-type=1",
			expectedStatus: http.StatusNotImplemented,
			expectedError:  "NotImplemented",
		},
		{
			name:           "invalid list-type value",
			queryParams:    "list-type=3",
			expectedStatus: http.StatusBadRequest,
			expectedError:  "InvalidArgument",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			url := "/" + bucket
			if tt.queryParams != "" {
				url += "?" + tt.queryParams
			}

			req := httptest.NewRequest(http.MethodGet, url, nil)
			w := httptest.NewRecorder()

			handler.ServeHTTP(w, req)

			if w.Code != tt.expectedStatus {
				t.Errorf("Expected status %d, got %d: %s", tt.expectedStatus, w.Code, w.Body.String())
			}

			if tt.expectedError != "" {
				var errorResp ErrorResponse
				if err := xml.Unmarshal(w.Body.Bytes(), &errorResp); err != nil {
					t.Fatalf("Failed to parse error response: %v", err)
				}
				if errorResp.Code != tt.expectedError {
					t.Errorf("Expected error code %s, got %s", tt.expectedError, errorResp.Code)
				}
			}
		})
	}
}

// TestUnsupportedBucketQueryParameters tests unsupported bucket operation query parameters
func TestUnsupportedBucketQueryParameters(t *testing.T) {
	handler, _, cleanup := setupTestHandler(t)
	defer cleanup()

	// Create test bucket
	bucket := "test-bucket"
	req := httptest.NewRequest(http.MethodPut, "/"+bucket, nil)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	unsupportedParams := []string{
		"acl", "cors", "website", "logging", "policy",
		"location", "lifecycle", "replication", "tagging", "requestPayment",
		"analytics", "metrics", "inventory", "encryption", "accelerate",
		"notification", "object-lock", "intelligent-tiering", "ownership-controls",
	}

	for _, param := range unsupportedParams {
		t.Run("bucket_"+param, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/"+bucket+"?"+param, nil)
			w := httptest.NewRecorder()

			handler.ServeHTTP(w, req)

			if w.Code != http.StatusNotImplemented {
				t.Errorf("Expected status %d for ?%s, got %d: %s", http.StatusNotImplemented, param, w.Code, w.Body.String())
			}

			var errorResp ErrorResponse
			if err := xml.Unmarshal(w.Body.Bytes(), &errorResp); err != nil {
				t.Fatalf("Failed to parse error response: %v", err)
			}
			if errorResp.Code != "NotImplemented" {
				t.Errorf("Expected error code NotImplemented, got %s", errorResp.Code)
			}
		})
	}
}

// TestUnsupportedObjectQueryParameters tests unsupported object operation query parameters
func TestUnsupportedObjectQueryParameters(t *testing.T) {
	handler, _, cleanup := setupTestHandler(t)
	defer cleanup()

	// Create test bucket
	bucket := "test-bucket"
	req := httptest.NewRequest(http.MethodPut, "/"+bucket, nil)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	// Create test object
	key := "test-key"
	req = httptest.NewRequest(http.MethodPut, "/"+bucket+"/"+key, strings.NewReader("test content"))
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	unsupportedParams := []string{
		"acl", "tagging", "torrent", "restore", "select", "select-type",
		"retention", "legal-hold", "attributes",
	}

	for _, param := range unsupportedParams {
		t.Run("object_"+param, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/"+bucket+"/"+key+"?"+param, nil)
			w := httptest.NewRecorder()

			handler.ServeHTTP(w, req)

			if w.Code != http.StatusNotImplemented {
				t.Errorf("Expected status %d for ?%s, got %d: %s", http.StatusNotImplemented, param, w.Code, w.Body.String())
			}

			var errorResp ErrorResponse
			if err := xml.Unmarshal(w.Body.Bytes(), &errorResp); err != nil {
				t.Fatalf("Failed to parse error response: %v", err)
			}
			if errorResp.Code != "NotImplemented" {
				t.Errorf("Expected error code NotImplemented, got %s", errorResp.Code)
			}
		})
	}
}

// TestMultipartUploadParameterValidation tests multipart upload parameter validation
func TestMultipartUploadParameterValidation(t *testing.T) {
	handler, _, cleanup := setupTestHandler(t)
	defer cleanup()

	// Create test bucket
	bucket := "test-bucket"
	req := httptest.NewRequest(http.MethodPut, "/"+bucket, nil)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	key := "test-key"

	// Start a multipart upload
	req = httptest.NewRequest(http.MethodPost, "/"+bucket+"/"+key+"?uploads", nil)
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("Failed to initiate multipart upload: %d", w.Code)
	}

	var initResult InitiateMultipartUploadResult
	if err := xml.Unmarshal(w.Body.Bytes(), &initResult); err != nil {
		t.Fatalf("Failed to parse initiate response: %v", err)
	}
	uploadID := initResult.UploadID

	// Upload a part for testing
	partContent := strings.NewReader("test part content")
	req = httptest.NewRequest(http.MethodPut, "/"+bucket+"/"+key+"?uploadId="+uploadID+"&partNumber=1", partContent)
	req.ContentLength = int64(partContent.Len())
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	tests := []struct {
		name           string
		method         string
		url            string
		body           string
		expectedStatus int
		expectedError  string
	}{
		{
			name:           "empty uploadId for UploadPart",
			method:         http.MethodPut,
			url:            "/" + bucket + "/" + key + "?uploadId=&partNumber=1",
			expectedStatus: http.StatusBadRequest,
			expectedError:  "InvalidArgument",
		},
		{
			name:           "empty partNumber for UploadPart",
			method:         http.MethodPut,
			url:            "/" + bucket + "/" + key + "?uploadId=" + uploadID + "&partNumber=",
			expectedStatus: http.StatusBadRequest,
			expectedError:  "InvalidArgument",
		},
		{
			name:           "empty uploadId for CompleteMultipartUpload",
			method:         http.MethodPost,
			url:            "/" + bucket + "/" + key + "?uploadId=",
			body:           `<CompleteMultipartUpload></CompleteMultipartUpload>`,
			expectedStatus: http.StatusBadRequest,
			expectedError:  "InvalidArgument",
		},
		{
			name:           "empty uploadId for AbortMultipartUpload",
			method:         http.MethodDelete,
			url:            "/" + bucket + "/" + key + "?uploadId=",
			expectedStatus: http.StatusBadRequest,
			expectedError:  "InvalidArgument",
		},
		{
			name:           "uploads parameter with value",
			method:         http.MethodPost,
			url:            "/" + bucket + "/" + key + "?uploads=invalid",
			expectedStatus: http.StatusBadRequest,
			expectedError:  "InvalidArgument",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var reqBody io.Reader
			if tt.body != "" {
				reqBody = strings.NewReader(tt.body)
			} else if tt.method == http.MethodPut {
				reqBody = strings.NewReader("test content")
			}

			req := httptest.NewRequest(tt.method, tt.url, reqBody)
			w := httptest.NewRecorder()

			handler.ServeHTTP(w, req)

			if w.Code != tt.expectedStatus {
				t.Errorf("Expected status %d, got %d: %s", tt.expectedStatus, w.Code, w.Body.String())
			}

			if tt.expectedError != "" {
				var errorResp ErrorResponse
				if err := xml.Unmarshal(w.Body.Bytes(), &errorResp); err != nil {
					t.Fatalf("Failed to parse error response: %v", err)
				}
				if errorResp.Code != tt.expectedError {
					t.Errorf("Expected error code %s, got %s", tt.expectedError, errorResp.Code)
				}
			}
		})
	}

	// Clean up - abort the multipart upload
	handler.storage.AbortMultipartUpload(bucket, key, uploadID)
}

func TestRangeRequestGetObject(t *testing.T) {
	handler, _, cleanup := setupTestHandler(t)
	defer cleanup()
	bucket := "test-bucket"
	key := "test-object"

	// Create bucket
	handler.storage.CreateBucket(bucket)

	// Upload test object (36 bytes)
	testData := []byte("0123456789abcdefghijklmnopqrstuvwxyz")
	handler.storage.PutObject(bucket, key, bytes.NewReader(testData), storage.ObjectMetadata{
		ContentType: "text/plain",
	})

	tests := []struct {
		name               string
		rangeHeader        string
		expectedStatus     int
		expectedData       string
		expectedLength     int
		expectedRange      string
		expectContentRange bool
	}{
		{
			name:               "no range - full object",
			rangeHeader:        "",
			expectedStatus:     http.StatusOK,
			expectedData:       string(testData),
			expectedLength:     len(testData),
			expectContentRange: false,
		},
		{
			name:               "first 10 bytes",
			rangeHeader:        "bytes=0-9",
			expectedStatus:     http.StatusPartialContent,
			expectedData:       "0123456789",
			expectedLength:     10,
			expectedRange:      "bytes 0-9/36",
			expectContentRange: true,
		},
		{
			name:               "middle 10 bytes",
			rangeHeader:        "bytes=10-19",
			expectedStatus:     http.StatusPartialContent,
			expectedData:       "abcdefghij",
			expectedLength:     10,
			expectedRange:      "bytes 10-19/36",
			expectContentRange: true,
		},
		{
			name:               "last 10 bytes (suffix)",
			rangeHeader:        "bytes=-10",
			expectedStatus:     http.StatusPartialContent,
			expectedData:       "qrstuvwxyz",
			expectedLength:     10,
			expectedRange:      "bytes 26-35/36",
			expectContentRange: true,
		},
		{
			name:               "from position to end",
			rangeHeader:        "bytes=30-",
			expectedStatus:     http.StatusPartialContent,
			expectedData:       "uvwxyz",
			expectedLength:     6,
			expectedRange:      "bytes 30-35/36",
			expectContentRange: true,
		},
		{
			name:               "invalid range - start beyond size",
			rangeHeader:        "bytes=100-200",
			expectedStatus:     http.StatusRequestedRangeNotSatisfiable,
			expectedData:       "",
			expectContentRange: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest("GET", "/"+bucket+"/"+key, nil)
			if tt.rangeHeader != "" {
				req.Header.Set("Range", tt.rangeHeader)
			}
			w := httptest.NewRecorder()

			handler.ServeHTTP(w, req)

			if w.Code != tt.expectedStatus {
				t.Errorf("Expected status %d, got %d: %s", tt.expectedStatus, w.Code, w.Body.String())
			}

			if tt.expectedStatus == http.StatusOK || tt.expectedStatus == http.StatusPartialContent {
				// Check Accept-Ranges header
				if got := w.Header().Get("Accept-Ranges"); got != "bytes" {
					t.Errorf("Expected Accept-Ranges: bytes, got %s", got)
				}

				// Check Content-Length
				if got := w.Header().Get("Content-Length"); got != "" {
					contentLength := w.Body.Len()
					if contentLength != tt.expectedLength {
						t.Errorf("Expected content length %d, got %d", tt.expectedLength, contentLength)
					}
				}

				// Check Content-Range header
				if tt.expectContentRange && tt.expectedStatus == http.StatusPartialContent {
					if got := w.Header().Get("Content-Range"); got != tt.expectedRange {
						t.Errorf("Expected Content-Range: %s, got %s", tt.expectedRange, got)
					}
				}

				// Check body data
				if tt.expectedData != "" && w.Body.String() != tt.expectedData {
					t.Errorf("Expected data %q, got %q", tt.expectedData, w.Body.String())
				}
			}
		})
	}
}

func TestRangeRequestHeadObject(t *testing.T) {
	handler, _, cleanup := setupTestHandler(t)
	defer cleanup()
	bucket := "test-bucket"
	key := "test-object"

	// Create bucket
	handler.storage.CreateBucket(bucket)

	// Upload test object (36 bytes)
	testData := []byte("0123456789abcdefghijklmnopqrstuvwxyz")
	handler.storage.PutObject(bucket, key, bytes.NewReader(testData), storage.ObjectMetadata{
		ContentType: "text/plain",
	})

	tests := []struct {
		name               string
		rangeHeader        string
		expectedStatus     int
		expectedLength     string
		expectedRange      string
		expectContentRange bool
	}{
		{
			name:               "no range - full object",
			rangeHeader:        "",
			expectedStatus:     http.StatusOK,
			expectedLength:     "36",
			expectContentRange: false,
		},
		{
			name:               "first 10 bytes",
			rangeHeader:        "bytes=0-9",
			expectedStatus:     http.StatusPartialContent,
			expectedLength:     "10",
			expectedRange:      "bytes 0-9/36",
			expectContentRange: true,
		},
		{
			name:               "last 10 bytes",
			rangeHeader:        "bytes=-10",
			expectedStatus:     http.StatusPartialContent,
			expectedLength:     "10",
			expectedRange:      "bytes 26-35/36",
			expectContentRange: true,
		},
		{
			name:               "invalid range - start beyond size",
			rangeHeader:        "bytes=100-200",
			expectedStatus:     http.StatusRequestedRangeNotSatisfiable,
			expectContentRange: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest("HEAD", "/"+bucket+"/"+key, nil)
			if tt.rangeHeader != "" {
				req.Header.Set("Range", tt.rangeHeader)
			}
			w := httptest.NewRecorder()

			handler.ServeHTTP(w, req)

			if w.Code != tt.expectedStatus {
				t.Errorf("Expected status %d, got %d", tt.expectedStatus, w.Code)
			}

			if tt.expectedStatus == http.StatusOK || tt.expectedStatus == http.StatusPartialContent {
				// Check Accept-Ranges header
				if got := w.Header().Get("Accept-Ranges"); got != "bytes" {
					t.Errorf("Expected Accept-Ranges: bytes, got %s", got)
				}

				// Check Content-Length
				if got := w.Header().Get("Content-Length"); got != tt.expectedLength {
					t.Errorf("Expected Content-Length: %s, got %s", tt.expectedLength, got)
				}

				// Check Content-Range header
				if tt.expectContentRange && tt.expectedStatus == http.StatusPartialContent {
					if got := w.Header().Get("Content-Range"); got != tt.expectedRange {
						t.Errorf("Expected Content-Range: %s, got %s", tt.expectedRange, got)
					}
				}

				// Verify body is empty for HEAD
				if w.Body.Len() != 0 {
					t.Error("Expected empty body for HEAD request")
				}
			}
		})
	}
}

func TestRangeRequestIfRange(t *testing.T) {
	handler, _, cleanup := setupTestHandler(t)
	defer cleanup()
	bucket := "test-bucket"
	key := "test-object"

	// Create bucket
	handler.storage.CreateBucket(bucket)

	// Upload test object
	testData := []byte("0123456789abcdefghijklmnopqrstuvwxyz")
	handler.storage.PutObject(bucket, key, bytes.NewReader(testData), storage.ObjectMetadata{
		ContentType: "text/plain",
	})

	// Get the ETag
	metadata, _ := handler.storage.HeadObject(bucket, key, "")
	etag := fmt.Sprintf(`"%s"`, metadata.ETag)

	tests := []struct {
		name           string
		rangeHeader    string
		ifRangeHeader  string
		expectedStatus int
		expectedData   string
	}{
		{
			name:           "If-Range matches ETag - return range",
			rangeHeader:    "bytes=0-9",
			ifRangeHeader:  etag,
			expectedStatus: http.StatusPartialContent,
			expectedData:   "0123456789",
		},
		{
			name:           "If-Range doesn't match ETag - return full object",
			rangeHeader:    "bytes=0-9",
			ifRangeHeader:  `"wrong-etag"`,
			expectedStatus: http.StatusOK,
			expectedData:   string(testData),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest("GET", "/"+bucket+"/"+key, nil)
			req.Header.Set("Range", tt.rangeHeader)
			req.Header.Set("If-Range", tt.ifRangeHeader)
			w := httptest.NewRecorder()

			handler.ServeHTTP(w, req)

			if w.Code != tt.expectedStatus {
				t.Errorf("Expected status %d, got %d", tt.expectedStatus, w.Code)
			}

			if w.Body.String() != tt.expectedData {
				t.Errorf("Expected data %q, got %q", tt.expectedData, w.Body.String())
			}
		})
	}
}
