package storage

import (
	"bytes"
	"io"
	"os"
	"testing"

	storageerrors "github.com/kamijin-fanta/massive-storage/pkg/errors"
)

func TestNewLocalFS(t *testing.T) {
	tempDir := t.TempDir()

	fs, err := NewLocalFS(tempDir)
	if err != nil {
		t.Fatalf("Failed to create LocalFS: %v", err)
	}

	if fs.rootDir != tempDir {
		t.Errorf("Expected rootDir %s, got %s", tempDir, fs.rootDir)
	}

	// Check that directory was created
	if _, err := os.Stat(tempDir); os.IsNotExist(err) {
		t.Errorf("Root directory was not created")
	}
}

func TestCreateBucket(t *testing.T) {
	fs, _ := NewLocalFS(t.TempDir())

	// Create bucket
	err := fs.CreateBucket("test-bucket")
	if err != nil {
		t.Fatalf("Failed to create bucket: %v", err)
	}

	// Verify bucket exists
	exists, err := fs.BucketExists("test-bucket")
	if err != nil {
		t.Fatalf("Failed to check bucket existence: %v", err)
	}
	if !exists {
		t.Error("Bucket should exist")
	}

	// Try to create same bucket again
	err = fs.CreateBucket("test-bucket")
	if err != storageerrors.ErrBucketAlreadyExists {
		t.Errorf("Expected ErrBucketAlreadyExists, got %v", err)
	}
}

func TestDeleteBucket(t *testing.T) {
	fs, _ := NewLocalFS(t.TempDir())

	// Create and delete bucket
	fs.CreateBucket("test-bucket")
	err := fs.DeleteBucket("test-bucket")
	if err != nil {
		t.Fatalf("Failed to delete bucket: %v", err)
	}

	// Verify bucket doesn't exist
	exists, _ := fs.BucketExists("test-bucket")
	if exists {
		t.Error("Bucket should not exist")
	}

	// Try to delete non-existent bucket
	err = fs.DeleteBucket("non-existent")
	if err != storageerrors.ErrBucketNotFound {
		t.Errorf("Expected ErrBucketNotFound, got %v", err)
	}
}

func TestDeleteNonEmptyBucket(t *testing.T) {
	fs, _ := NewLocalFS(t.TempDir())

	// Create bucket and put object
	fs.CreateBucket("test-bucket")
	data := bytes.NewReader([]byte("test data"))
	fs.PutObject("test-bucket", "test-key", data, ObjectMetadata{
		ContentType: "text/plain",
	})

	// Try to delete non-empty bucket
	err := fs.DeleteBucket("test-bucket")
	if err != storageerrors.ErrBucketNotEmpty {
		t.Errorf("Expected ErrBucketNotEmpty, got %v", err)
	}
}

func TestListBuckets(t *testing.T) {
	fs, _ := NewLocalFS(t.TempDir())

	// Create multiple buckets
	fs.CreateBucket("bucket-1")
	fs.CreateBucket("bucket-2")
	fs.CreateBucket("bucket-3")

	buckets, err := fs.ListBuckets()
	if err != nil {
		t.Fatalf("Failed to list buckets: %v", err)
	}

	if len(buckets) != 3 {
		t.Errorf("Expected 3 buckets, got %d", len(buckets))
	}

	// Check bucket names
	names := make(map[string]bool)
	for _, b := range buckets {
		names[b.Name] = true
	}

	expected := []string{"bucket-1", "bucket-2", "bucket-3"}
	for _, name := range expected {
		if !names[name] {
			t.Errorf("Expected bucket %s not found", name)
		}
	}
}

func TestPutObject(t *testing.T) {
	fs, _ := NewLocalFS(t.TempDir())
	fs.CreateBucket("test-bucket")

	testData := []byte("Hello, World!")
	data := bytes.NewReader(testData)

	err := fs.PutObject("test-bucket", "test-key", data, ObjectMetadata{
		ContentType: "text/plain",
	})
	if err != nil {
		t.Fatalf("Failed to put object: %v", err)
	}

	// Verify object exists
	metadata, err := fs.HeadObject("test-bucket", "test-key")
	if err != nil {
		t.Fatalf("Failed to head object: %v", err)
	}

	if metadata.Size != int64(len(testData)) {
		t.Errorf("Expected size %d, got %d", len(testData), metadata.Size)
	}

	if metadata.ContentType != "text/plain" {
		t.Errorf("Expected content type text/plain, got %s", metadata.ContentType)
	}

	// Verify ETag (MD5)
	expectedETag := "65a8e27d8879283831b664bd8b7f0ad4" // MD5 of "Hello, World!"
	if metadata.ETag != expectedETag {
		t.Errorf("Expected ETag %s, got %s", expectedETag, metadata.ETag)
	}
}

func TestGetObject(t *testing.T) {
	fs, _ := NewLocalFS(t.TempDir())
	fs.CreateBucket("test-bucket")

	testData := []byte("Hello, World!")
	data := bytes.NewReader(testData)
	fs.PutObject("test-bucket", "test-key", data, ObjectMetadata{
		ContentType: "text/plain",
	})

	// Get object
	reader, metadata, err := fs.GetObject("test-bucket", "test-key")
	if err != nil {
		t.Fatalf("Failed to get object: %v", err)
	}
	defer reader.Close()

	// Read data
	retrieved, err := io.ReadAll(reader)
	if err != nil {
		t.Fatalf("Failed to read object data: %v", err)
	}

	if !bytes.Equal(retrieved, testData) {
		t.Errorf("Expected data %s, got %s", testData, retrieved)
	}

	if metadata.ContentType != "text/plain" {
		t.Errorf("Expected content type text/plain, got %s", metadata.ContentType)
	}
}

func TestGetNonExistentObject(t *testing.T) {
	fs, _ := NewLocalFS(t.TempDir())
	fs.CreateBucket("test-bucket")

	_, _, err := fs.GetObject("test-bucket", "non-existent")
	if err != storageerrors.ErrObjectNotFound {
		t.Errorf("Expected ErrObjectNotFound, got %v", err)
	}
}

func TestDeleteObject(t *testing.T) {
	fs, _ := NewLocalFS(t.TempDir())
	fs.CreateBucket("test-bucket")

	testData := []byte("test data")
	data := bytes.NewReader(testData)
	fs.PutObject("test-bucket", "test-key", data, ObjectMetadata{
		ContentType: "text/plain",
	})

	// Delete object
	err := fs.DeleteObject("test-bucket", "test-key")
	if err != nil {
		t.Fatalf("Failed to delete object: %v", err)
	}

	// Verify object doesn't exist
	_, err = fs.HeadObject("test-bucket", "test-key")
	if err != storageerrors.ErrObjectNotFound {
		t.Errorf("Expected ErrObjectNotFound, got %v", err)
	}
}

func TestListObjects(t *testing.T) {
	fs, _ := NewLocalFS(t.TempDir())
	fs.CreateBucket("test-bucket")

	// Put multiple objects
	objects := []string{"file1.txt", "file2.txt", "dir/file3.txt"}
	for _, key := range objects {
		data := bytes.NewReader([]byte("data"))
		fs.PutObject("test-bucket", key, data, ObjectMetadata{
			ContentType: "text/plain",
		})
	}

	// List all objects
	list, err := fs.ListObjects("test-bucket", "")
	if err != nil {
		t.Fatalf("Failed to list objects: %v", err)
	}

	if len(list) != 3 {
		t.Errorf("Expected 3 objects, got %d", len(list))
	}

	// List with prefix
	list, err = fs.ListObjects("test-bucket", "dir/")
	if err != nil {
		t.Fatalf("Failed to list objects with prefix: %v", err)
	}

	if len(list) != 1 {
		t.Errorf("Expected 1 object, got %d", len(list))
	}
	if list[0].Key != "dir/file3.txt" {
		t.Errorf("Expected key dir/file3.txt, got %s", list[0].Key)
	}
}

func TestMetadataPersistence(t *testing.T) {
	tempDir := t.TempDir()

	// Create first instance and put object
	fs1, _ := NewLocalFS(tempDir)
	fs1.CreateBucket("test-bucket")

	testData := []byte("persistent data")
	data := bytes.NewReader(testData)
	fs1.PutObject("test-bucket", "test-key", data, ObjectMetadata{
		ContentType:    "application/octet-stream",
		CustomMetadata: map[string]string{"user-key": "user-value"},
	})

	// Create second instance (simulating restart)
	fs2, _ := NewLocalFS(tempDir)

	// Verify metadata persists
	metadata, err := fs2.HeadObject("test-bucket", "test-key")
	if err != nil {
		t.Fatalf("Failed to head object after restart: %v", err)
	}

	if metadata.ContentType != "application/octet-stream" {
		t.Errorf("Expected content type application/octet-stream, got %s", metadata.ContentType)
	}

	if metadata.Size != int64(len(testData)) {
		t.Errorf("Expected size %d, got %d", len(testData), metadata.Size)
	}

	if metadata.CustomMetadata["user-key"] != "user-value" {
		t.Errorf("Custom metadata not persisted correctly")
	}
}

func TestPutObjectToNonExistentBucket(t *testing.T) {
	fs, _ := NewLocalFS(t.TempDir())

	data := bytes.NewReader([]byte("data"))
	err := fs.PutObject("non-existent", "test-key", data, ObjectMetadata{})
	if err != storageerrors.ErrBucketNotFound {
		t.Errorf("Expected ErrBucketNotFound, got %v", err)
	}
}

func TestValidation(t *testing.T) {
	fs, _ := NewLocalFS(t.TempDir())

	// Test invalid bucket names
	invalidBuckets := []string{"", "bucket/with/slash", ".starts-with-dot"}
	for _, bucket := range invalidBuckets {
		err := fs.CreateBucket(bucket)
		if err != storageerrors.ErrInvalidBucketName {
			t.Errorf("Expected ErrInvalidBucketName for %s, got %v", bucket, err)
		}
	}

	// Test invalid object keys
	fs.CreateBucket("test-bucket")
	data := bytes.NewReader([]byte("data"))
	err := fs.PutObject("test-bucket", "", data, ObjectMetadata{})
	if err != storageerrors.ErrInvalidObjectKey {
		t.Errorf("Expected ErrInvalidObjectKey, got %v", err)
	}
}

func TestObjectWithSubdirectories(t *testing.T) {
	fs, _ := NewLocalFS(t.TempDir())
	fs.CreateBucket("test-bucket")

	// Put object with subdirectory path
	testData := []byte("nested data")
	data := bytes.NewReader(testData)
	err := fs.PutObject("test-bucket", "a/b/c/file.txt", data, ObjectMetadata{
		ContentType: "text/plain",
	})
	if err != nil {
		t.Fatalf("Failed to put nested object: %v", err)
	}

	// Verify object can be retrieved
	reader, metadata, err := fs.GetObject("test-bucket", "a/b/c/file.txt")
	if err != nil {
		t.Fatalf("Failed to get nested object: %v", err)
	}
	defer reader.Close()

	retrieved, _ := io.ReadAll(reader)
	if !bytes.Equal(retrieved, testData) {
		t.Errorf("Data mismatch for nested object")
	}

	if metadata.ContentType != "text/plain" {
		t.Errorf("Metadata mismatch for nested object")
	}
}
