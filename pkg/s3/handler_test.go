package s3

import (
	"bytes"
	"encoding/xml"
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
	_, err := handler.storage.HeadObject("test-bucket", "test.txt")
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
