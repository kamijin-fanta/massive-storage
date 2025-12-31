package storage

import (
	"bytes"
	"io"
	"os"
	"strings"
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

	_, err := fs.PutObject("test-bucket", "test-key", data, ObjectMetadata{
		ContentType: "text/plain",
	})
	if err != nil {
		t.Fatalf("Failed to put object: %v", err)
	}

	// Verify object exists
	metadata, err := fs.HeadObject("test-bucket", "test-key", "")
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
	reader, metadata, err := fs.GetObject("test-bucket", "test-key", "")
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

	_, _, err := fs.GetObject("test-bucket", "non-existent", "")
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
	_, err := fs.DeleteObject("test-bucket", "test-key", "")
	if err != nil {
		t.Fatalf("Failed to delete object: %v", err)
	}

	// Verify object doesn't exist
	_, err = fs.HeadObject("test-bucket", "test-key", "")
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
	list, isTruncated, err := fs.ListObjects("test-bucket", "", "", 1000)
	if err != nil {
		t.Fatalf("Failed to list objects: %v", err)
	}

	if len(list) != 3 {
		t.Errorf("Expected 3 objects, got %d", len(list))
	}

	if isTruncated {
		t.Errorf("Expected isTruncated to be false, got true")
	}

	// List with prefix
	list, isTruncated, err = fs.ListObjects("test-bucket", "dir/", "", 1000)
	if err != nil {
		t.Fatalf("Failed to list objects with prefix: %v", err)
	}

	if len(list) != 1 {
		t.Errorf("Expected 1 object, got %d", len(list))
	}
	if list[0].Key != "dir/file3.txt" {
		t.Errorf("Expected key dir/file3.txt, got %s", list[0].Key)
	}

	if isTruncated {
		t.Errorf("Expected isTruncated to be false, got true")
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
	metadata, err := fs2.HeadObject("test-bucket", "test-key", "")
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
	_, err := fs.PutObject("non-existent", "test-key", data, ObjectMetadata{})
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
	_, err := fs.PutObject("test-bucket", "", data, ObjectMetadata{})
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
	_, err := fs.PutObject("test-bucket", "a/b/c/file.txt", data, ObjectMetadata{
		ContentType: "text/plain",
	})
	if err != nil {
		t.Fatalf("Failed to put nested object: %v", err)
	}

	// Verify object can be retrieved
	reader, metadata, err := fs.GetObject("test-bucket", "a/b/c/file.txt", "")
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

// Multipart Upload Tests

func TestInitiateMultipartUpload(t *testing.T) {
	fs, _ := NewLocalFS(t.TempDir())
	fs.CreateBucket("test-bucket")

	metadata := ObjectMetadata{
		ContentType: "application/octet-stream",
		CustomMetadata: map[string]string{
			"key1": "value1",
		},
	}

	uploadID, err := fs.InitiateMultipartUpload("test-bucket", "test-key", metadata)
	if err != nil {
		t.Fatalf("Failed to initiate multipart upload: %v", err)
	}

	if uploadID == "" {
		t.Error("Upload ID should not be empty")
	}

	// Verify session directory was created
	uploadPath := fs.getUploadPath("test-bucket", uploadID)
	if _, err := os.Stat(uploadPath); os.IsNotExist(err) {
		t.Error("Upload directory was not created")
	}

	// Verify session.json exists
	sessionPath := fs.getUploadSessionPath("test-bucket", uploadID)
	if _, err := os.Stat(sessionPath); os.IsNotExist(err) {
		t.Error("Session metadata was not created")
	}
}

func TestUploadPart(t *testing.T) {
	fs, _ := NewLocalFS(t.TempDir())
	fs.CreateBucket("test-bucket")

	metadata := ObjectMetadata{ContentType: "application/octet-stream"}
	uploadID, _ := fs.InitiateMultipartUpload("test-bucket", "test-key", metadata)

	// Upload a part
	partData := []byte("This is part 1 data")
	partInfo, err := fs.UploadPart("test-bucket", "test-key", uploadID, 1, bytes.NewReader(partData))
	if err != nil {
		t.Fatalf("Failed to upload part: %v", err)
	}

	if partInfo.PartNumber != 1 {
		t.Errorf("Expected part number 1, got %d", partInfo.PartNumber)
	}

	if partInfo.Size != int64(len(partData)) {
		t.Errorf("Expected size %d, got %d", len(partData), partInfo.Size)
	}

	if partInfo.ETag == "" {
		t.Error("ETag should not be empty")
	}

	if partInfo.Checksums == nil || partInfo.Checksums.CRC64NVME == "" {
		t.Error("Checksums should be calculated")
	}

	// Verify part file was created
	partPath := fs.getPartPath("test-bucket", uploadID, 1)
	if _, err := os.Stat(partPath); os.IsNotExist(err) {
		t.Error("Part file was not created")
	}
}

func TestUploadPartOverwrite(t *testing.T) {
	fs, _ := NewLocalFS(t.TempDir())
	fs.CreateBucket("test-bucket")

	metadata := ObjectMetadata{ContentType: "application/octet-stream"}
	uploadID, _ := fs.InitiateMultipartUpload("test-bucket", "test-key", metadata)

	// Upload part 1
	partData1 := []byte("First upload")
	partInfo1, _ := fs.UploadPart("test-bucket", "test-key", uploadID, 1, bytes.NewReader(partData1))

	// Upload part 1 again (overwrite)
	partData2 := []byte("Second upload - different data")
	partInfo2, err := fs.UploadPart("test-bucket", "test-key", uploadID, 1, bytes.NewReader(partData2))
	if err != nil {
		t.Fatalf("Failed to overwrite part: %v", err)
	}

	// ETags should be different
	if partInfo1.ETag == partInfo2.ETag {
		t.Error("ETags should differ after overwrite")
	}

	// Size should match the second upload
	if partInfo2.Size != int64(len(partData2)) {
		t.Errorf("Expected size %d, got %d", len(partData2), partInfo2.Size)
	}
}

func TestCompleteMultipartUpload(t *testing.T) {
	fs, _ := NewLocalFS(t.TempDir())
	fs.CreateBucket("test-bucket")

	metadata := ObjectMetadata{ContentType: "text/plain"}
	uploadID, _ := fs.InitiateMultipartUpload("test-bucket", "test-key", metadata)

	// Upload multiple parts (each >= 5MB for all except last)
	part1Data := bytes.Repeat([]byte("a"), 5*1024*1024) // 5MB
	part2Data := bytes.Repeat([]byte("b"), 5*1024*1024) // 5MB
	part3Data := []byte("c")                             // Small last part is OK

	partInfo1, _ := fs.UploadPart("test-bucket", "test-key", uploadID, 1, bytes.NewReader(part1Data))
	partInfo2, _ := fs.UploadPart("test-bucket", "test-key", uploadID, 2, bytes.NewReader(part2Data))
	partInfo3, _ := fs.UploadPart("test-bucket", "test-key", uploadID, 3, bytes.NewReader(part3Data))

	// Complete the upload
	parts := []CompletedPart{
		{PartNumber: 1, ETag: partInfo1.ETag},
		{PartNumber: 2, ETag: partInfo2.ETag},
		{PartNumber: 3, ETag: partInfo3.ETag},
	}

	resultMetadata, err := fs.CompleteMultipartUpload("test-bucket", "test-key", uploadID, parts)
	if err != nil {
		t.Fatalf("Failed to complete multipart upload: %v", err)
	}

	expectedSize := int64(len(part1Data) + len(part2Data) + len(part3Data))
	if resultMetadata.Metadata.Size != expectedSize {
		t.Errorf("Expected size %d, got %d", expectedSize, resultMetadata.Metadata.Size)
	}

	// ETag should be in multipart format (hash-partcount)
	if !bytes.Contains([]byte(resultMetadata.Metadata.ETag), []byte("-3")) {
		t.Errorf("Expected multipart ETag with -3 suffix, got %s", resultMetadata.Metadata.ETag)
	}

	// Verify object exists
	reader, _, err := fs.GetObject("test-bucket", "test-key", "")
	if err != nil {
		t.Fatalf("Failed to get completed object: %v", err)
	}
	defer reader.Close()

	// Verify combined content
	combinedData, _ := io.ReadAll(reader)
	if int64(len(combinedData)) != expectedSize {
		t.Errorf("Combined data size mismatch: expected %d, got %d", expectedSize, len(combinedData))
	}

	// Verify upload directory was cleaned up
	uploadPath := fs.getUploadPath("test-bucket", uploadID)
	if _, err := os.Stat(uploadPath); !os.IsNotExist(err) {
		t.Error("Upload directory should be removed after completion")
	}
}

func TestCompleteMultipartUploadSinglePart(t *testing.T) {
	fs, _ := NewLocalFS(t.TempDir())
	fs.CreateBucket("test-bucket")

	metadata := ObjectMetadata{ContentType: "text/plain"}
	uploadID, _ := fs.InitiateMultipartUpload("test-bucket", "test-key", metadata)

	// Upload single part (5MB minimum)
	partData := bytes.Repeat([]byte("x"), 5*1024*1024)
	partInfo, _ := fs.UploadPart("test-bucket", "test-key", uploadID, 1, bytes.NewReader(partData))

	parts := []CompletedPart{
		{PartNumber: 1, ETag: partInfo.ETag},
	}

	resultMetadata, err := fs.CompleteMultipartUpload("test-bucket", "test-key", uploadID, parts)
	if err != nil {
		t.Fatalf("Failed to complete single-part upload: %v", err)
	}

	// ETag should be in format hash-1
	if !bytes.Contains([]byte(resultMetadata.Metadata.ETag), []byte("-1")) {
		t.Errorf("Expected multipart ETag with -1 suffix, got %s", resultMetadata.Metadata.ETag)
	}
}

func TestAbortMultipartUpload(t *testing.T) {
	fs, _ := NewLocalFS(t.TempDir())
	fs.CreateBucket("test-bucket")

	metadata := ObjectMetadata{ContentType: "text/plain"}
	uploadID, _ := fs.InitiateMultipartUpload("test-bucket", "test-key", metadata)

	// Upload some parts
	partData := []byte("test data")
	fs.UploadPart("test-bucket", "test-key", uploadID, 1, bytes.NewReader(partData))

	// Abort the upload
	err := fs.AbortMultipartUpload("test-bucket", "test-key", uploadID)
	if err != nil {
		t.Fatalf("Failed to abort multipart upload: %v", err)
	}

	// Verify upload directory was removed
	uploadPath := fs.getUploadPath("test-bucket", uploadID)
	if _, err := os.Stat(uploadPath); !os.IsNotExist(err) {
		t.Error("Upload directory should be removed after abort")
	}
}

func TestAbortMultipartUploadNotFound(t *testing.T) {
	fs, _ := NewLocalFS(t.TempDir())
	fs.CreateBucket("test-bucket")

	// Try to abort non-existent upload
	err := fs.AbortMultipartUpload("test-bucket", "test-key", "nonexistent-upload-id")
	if err != storageerrors.ErrNoSuchUpload {
		t.Errorf("Expected ErrNoSuchUpload, got %v", err)
	}
}

func TestCompleteMultipartUploadMissingPart(t *testing.T) {
	fs, _ := NewLocalFS(t.TempDir())
	fs.CreateBucket("test-bucket")

	metadata := ObjectMetadata{ContentType: "text/plain"}
	uploadID, _ := fs.InitiateMultipartUpload("test-bucket", "test-key", metadata)

	// Upload only part 1
	partData := bytes.Repeat([]byte("x"), 5*1024*1024)
	partInfo1, _ := fs.UploadPart("test-bucket", "test-key", uploadID, 1, bytes.NewReader(partData))

	// Try to complete with non-existent part 2
	parts := []CompletedPart{
		{PartNumber: 1, ETag: partInfo1.ETag},
		{PartNumber: 2, ETag: "nonexistent-etag"},
	}

	_, err := fs.CompleteMultipartUpload("test-bucket", "test-key", uploadID, parts)
	if err != storageerrors.ErrInvalidPart {
		t.Errorf("Expected ErrInvalidPart, got %v", err)
	}
}

func TestCompleteMultipartUploadInvalidETag(t *testing.T) {
	fs, _ := NewLocalFS(t.TempDir())
	fs.CreateBucket("test-bucket")

	metadata := ObjectMetadata{ContentType: "text/plain"}
	uploadID, _ := fs.InitiateMultipartUpload("test-bucket", "test-key", metadata)

	// Upload part
	partData := bytes.Repeat([]byte("x"), 5*1024*1024)
	fs.UploadPart("test-bucket", "test-key", uploadID, 1, bytes.NewReader(partData))

	// Try to complete with wrong ETag
	parts := []CompletedPart{
		{PartNumber: 1, ETag: "wrong-etag"},
	}

	_, err := fs.CompleteMultipartUpload("test-bucket", "test-key", uploadID, parts)
	if err != storageerrors.ErrInvalidPart {
		t.Errorf("Expected ErrInvalidPart, got %v", err)
	}
}

func TestCompleteMultipartUploadInvalidOrder(t *testing.T) {
	fs, _ := NewLocalFS(t.TempDir())
	fs.CreateBucket("test-bucket")

	metadata := ObjectMetadata{ContentType: "text/plain"}
	uploadID, _ := fs.InitiateMultipartUpload("test-bucket", "test-key", metadata)

	// Upload parts
	partData := bytes.Repeat([]byte("x"), 5*1024*1024)
	partInfo1, _ := fs.UploadPart("test-bucket", "test-key", uploadID, 1, bytes.NewReader(partData))
	partInfo2, _ := fs.UploadPart("test-bucket", "test-key", uploadID, 2, bytes.NewReader(partData))

	// Try to complete with parts in wrong order
	parts := []CompletedPart{
		{PartNumber: 2, ETag: partInfo2.ETag},
		{PartNumber: 1, ETag: partInfo1.ETag}, // Out of order
	}

	_, err := fs.CompleteMultipartUpload("test-bucket", "test-key", uploadID, parts)
	if err != storageerrors.ErrInvalidPartOrder {
		t.Errorf("Expected ErrInvalidPartOrder, got %v", err)
	}
}

func TestUploadPartInvalidPartNumber(t *testing.T) {
	fs, _ := NewLocalFS(t.TempDir())
	fs.CreateBucket("test-bucket")

	metadata := ObjectMetadata{ContentType: "text/plain"}
	uploadID, _ := fs.InitiateMultipartUpload("test-bucket", "test-key", metadata)

	// Try part number 0
	_, err := fs.UploadPart("test-bucket", "test-key", uploadID, 0, bytes.NewReader([]byte("test")))
	if err != storageerrors.ErrInvalidArgument {
		t.Errorf("Expected ErrInvalidArgument for part 0, got %v", err)
	}

	// Try part number 10001
	_, err = fs.UploadPart("test-bucket", "test-key", uploadID, 10001, bytes.NewReader([]byte("test")))
	if err != storageerrors.ErrInvalidArgument {
		t.Errorf("Expected ErrInvalidArgument for part 10001, got %v", err)
	}
}

func TestUploadPartNoSuchUpload(t *testing.T) {
	fs, _ := NewLocalFS(t.TempDir())
	fs.CreateBucket("test-bucket")

	// Try to upload part to non-existent upload
	_, err := fs.UploadPart("test-bucket", "test-key", "nonexistent-upload-id", 1, bytes.NewReader([]byte("test")))
	if err != storageerrors.ErrNoSuchUpload {
		t.Errorf("Expected ErrNoSuchUpload, got %v", err)
	}
}

func TestCompleteMultipartUploadEntityTooSmall(t *testing.T) {
	fs, _ := NewLocalFS(t.TempDir())
	fs.CreateBucket("test-bucket")

	metadata := ObjectMetadata{ContentType: "text/plain"}
	uploadID, _ := fs.InitiateMultipartUpload("test-bucket", "test-key", metadata)

	// Upload parts where the first is too small (< 5MB)
	part1Data := []byte("small")                          // Too small
	part2Data := bytes.Repeat([]byte("x"), 5*1024*1024) // OK size

	partInfo1, _ := fs.UploadPart("test-bucket", "test-key", uploadID, 1, bytes.NewReader(part1Data))
	partInfo2, _ := fs.UploadPart("test-bucket", "test-key", uploadID, 2, bytes.NewReader(part2Data))

	parts := []CompletedPart{
		{PartNumber: 1, ETag: partInfo1.ETag},
		{PartNumber: 2, ETag: partInfo2.ETag},
	}

	_, err := fs.CompleteMultipartUpload("test-bucket", "test-key", uploadID, parts)
	if err != storageerrors.ErrEntityTooSmall {
		t.Errorf("Expected ErrEntityTooSmall, got %v", err)
	}
}

// TestPutObjectNonexistentBucket tests that PutObject returns error for nonexistent bucket
func TestPutObjectNonexistentBucket(t *testing.T) {
	fs, _ := NewLocalFS(t.TempDir())

	// Do not create bucket

	data := bytes.NewReader([]byte("test content"))
	metadata := ObjectMetadata{
		ContentType: "text/plain",
	}

	_, err := fs.PutObject("nonexistent-bucket", "test.txt", data, metadata)

	if err != storageerrors.ErrBucketNotFound {
		t.Errorf("Expected ErrBucketNotFound, got %v", err)
	}

	// Verify bucket was not automatically created
	exists, _ := fs.BucketExists("nonexistent-bucket")
	if exists {
		t.Error("Bucket should not have been automatically created")
	}
}

// TestInitiateMultipartUploadNonexistentBucket tests that InitiateMultipartUpload returns error for nonexistent bucket
func TestInitiateMultipartUploadNonexistentBucket(t *testing.T) {
	fs, _ := NewLocalFS(t.TempDir())

	// Do not create bucket

	metadata := ObjectMetadata{
		ContentType: "text/plain",
	}

	_, err := fs.InitiateMultipartUpload("nonexistent-bucket", "test.txt", metadata)

	if err != storageerrors.ErrBucketNotFound {
		t.Errorf("Expected ErrBucketNotFound, got %v", err)
	}

	// Verify bucket was not automatically created
	exists, _ := fs.BucketExists("nonexistent-bucket")
	if exists {
		t.Error("Bucket should not have been automatically created")
	}
}

// TestUploadPartNonexistentBucket tests that UploadPart returns error when bucket is deleted
func TestUploadPartNonexistentBucket(t *testing.T) {
	fs, _ := NewLocalFS(t.TempDir())

	// Create bucket and initiate multipart upload
	err := fs.CreateBucket("test-bucket")
	if err != nil {
		t.Fatalf("Failed to create bucket: %v", err)
	}

	metadata := ObjectMetadata{
		ContentType: "text/plain",
	}

	uploadID, err := fs.InitiateMultipartUpload("test-bucket", "test.txt", metadata)
	if err != nil {
		t.Fatalf("Failed to initiate multipart upload: %v", err)
	}

	// Abort multipart upload to clean up
	err = fs.AbortMultipartUpload("test-bucket", "test.txt", uploadID)
	if err != nil {
		t.Fatalf("Failed to abort multipart upload: %v", err)
	}

	// Delete bucket
	err = fs.DeleteBucket("test-bucket")
	if err != nil {
		t.Fatalf("Failed to delete bucket: %v", err)
	}

	// Try to upload part
	data := bytes.NewReader([]byte("part content"))
	_, err = fs.UploadPart("test-bucket", "test.txt", uploadID, 1, data)

	if err != storageerrors.ErrBucketNotFound {
		t.Errorf("Expected ErrBucketNotFound, got %v", err)
	}
}

func TestListParts(t *testing.T) {
	fs, _ := NewLocalFS(t.TempDir())

	// Create bucket
	err := fs.CreateBucket("test-bucket")
	if err != nil {
		t.Fatalf("Failed to create bucket: %v", err)
	}

	// Initiate multipart upload
	uploadID, err := fs.InitiateMultipartUpload("test-bucket", "test.txt", ObjectMetadata{
		ContentType: "text/plain",
	})
	if err != nil {
		t.Fatalf("Failed to initiate multipart upload: %v", err)
	}

	// Upload multiple parts
	for i := 1; i <= 5; i++ {
		data := bytes.NewReader([]byte("part " + string(rune('0'+i)) + " content"))
		_, err := fs.UploadPart("test-bucket", "test.txt", uploadID, i, data)
		if err != nil {
			t.Fatalf("Failed to upload part %d: %v", i, err)
		}
	}

	// Test 1: List all parts
	parts, isTruncated, err := fs.ListParts("test-bucket", "test.txt", uploadID, 0, 1000)
	if err != nil {
		t.Fatalf("Failed to list parts: %v", err)
	}
	if isTruncated {
		t.Error("Expected isTruncated to be false")
	}
	if len(parts) != 5 {
		t.Errorf("Expected 5 parts, got %d", len(parts))
	}

	// Verify parts are in order
	for i, part := range parts {
		if part.PartNumber != i+1 {
			t.Errorf("Expected part number %d, got %d", i+1, part.PartNumber)
		}
		if part.Size == 0 {
			t.Errorf("Part %d has zero size", part.PartNumber)
		}
		if part.ETag == "" {
			t.Errorf("Part %d has empty ETag", part.PartNumber)
		}
	}

	// Test 2: List with max-parts limit
	parts, isTruncated, err = fs.ListParts("test-bucket", "test.txt", uploadID, 0, 3)
	if err != nil {
		t.Fatalf("Failed to list parts with limit: %v", err)
	}
	if !isTruncated {
		t.Error("Expected isTruncated to be true")
	}
	if len(parts) != 3 {
		t.Errorf("Expected 3 parts, got %d", len(parts))
	}

	// Test 3: List with part-number-marker
	parts, isTruncated, err = fs.ListParts("test-bucket", "test.txt", uploadID, 2, 1000)
	if err != nil {
		t.Fatalf("Failed to list parts with marker: %v", err)
	}
	if isTruncated {
		t.Error("Expected isTruncated to be false")
	}
	if len(parts) != 3 {
		t.Errorf("Expected 3 parts (3, 4, 5), got %d", len(parts))
	}
	if len(parts) > 0 && parts[0].PartNumber != 3 {
		t.Errorf("Expected first part to be 3, got %d", parts[0].PartNumber)
	}

	// Test 4: List with both marker and limit
	parts, isTruncated, err = fs.ListParts("test-bucket", "test.txt", uploadID, 1, 2)
	if err != nil {
		t.Fatalf("Failed to list parts with marker and limit: %v", err)
	}
	if !isTruncated {
		t.Error("Expected isTruncated to be true")
	}
	if len(parts) != 2 {
		t.Errorf("Expected 2 parts, got %d", len(parts))
	}
	if len(parts) > 0 && parts[0].PartNumber != 2 {
		t.Errorf("Expected first part to be 2, got %d", parts[0].PartNumber)
	}

	// Test 5: Non-existent upload ID
	_, _, err = fs.ListParts("test-bucket", "test.txt", "invalid-upload-id", 0, 1000)
	if err != storageerrors.ErrNoSuchUpload {
		t.Errorf("Expected ErrNoSuchUpload, got %v", err)
	}

	// Test 6: Non-existent bucket
	_, _, err = fs.ListParts("non-existent-bucket", "test.txt", uploadID, 0, 1000)
	if err != storageerrors.ErrBucketNotFound {
		t.Errorf("Expected ErrBucketNotFound, got %v", err)
	}

	// Test 7: List parts before any parts are uploaded
	uploadID2, err := fs.InitiateMultipartUpload("test-bucket", "test2.txt", ObjectMetadata{
		ContentType: "text/plain",
	})
	if err != nil {
		t.Fatalf("Failed to initiate second multipart upload: %v", err)
	}

	parts, isTruncated, err = fs.ListParts("test-bucket", "test2.txt", uploadID2, 0, 1000)
	if err != nil {
		t.Fatalf("Failed to list parts for empty upload: %v", err)
	}
	if isTruncated {
		t.Error("Expected isTruncated to be false for empty upload")
	}
	if len(parts) != 0 {
		t.Errorf("Expected 0 parts for empty upload, got %d", len(parts))
	}

	// Clean up
	err = fs.AbortMultipartUpload("test-bucket", "test.txt", uploadID)
	if err != nil {
		t.Fatalf("Failed to abort first multipart upload: %v", err)
	}

	err = fs.AbortMultipartUpload("test-bucket", "test2.txt", uploadID2)
	if err != nil {
		t.Fatalf("Failed to abort second multipart upload: %v", err)
	}
}

func TestGetObjectRange(t *testing.T) {
	fs, _ := NewLocalFS(t.TempDir())
	fs.CreateBucket("test-bucket")

	// Create test object
	testData := []byte("0123456789abcdefghijklmnopqrstuvwxyz")
	data := bytes.NewReader(testData)
	_, err := fs.PutObject("test-bucket", "test-key", data, ObjectMetadata{
		ContentType: "text/plain",
	})
	if err != nil {
		t.Fatalf("Failed to put object: %v", err)
	}

	tests := []struct {
		name      string
		rangeInfo *RangeInfo
		wantData  string
		wantErr   error
	}{
		{
			name:      "nil range - full object",
			rangeInfo: nil,
			wantData:  string(testData),
			wantErr:   nil,
		},
		{
			name: "first 10 bytes",
			rangeInfo: &RangeInfo{
				Start: 0,
				End:   9,
			},
			wantData: "0123456789",
			wantErr:  nil,
		},
		{
			name: "middle 10 bytes",
			rangeInfo: &RangeInfo{
				Start: 10,
				End:   19,
			},
			wantData: "abcdefghij",
			wantErr:  nil,
		},
		{
			name: "last 10 bytes",
			rangeInfo: &RangeInfo{
				Start: int64(len(testData) - 10),
				End:   int64(len(testData) - 1),
			},
			wantData: "qrstuvwxyz",
			wantErr:  nil,
		},
		{
			name: "single byte",
			rangeInfo: &RangeInfo{
				Start: 5,
				End:   5,
			},
			wantData: "5",
			wantErr:  nil,
		},
		{
			name: "invalid range - start > end",
			rangeInfo: &RangeInfo{
				Start: 20,
				End:   10,
			},
			wantErr: storageerrors.ErrInvalidRange,
		},
		{
			name: "invalid range - negative start",
			rangeInfo: &RangeInfo{
				Start: -1,
				End:   10,
			},
			wantErr: storageerrors.ErrInvalidRange,
		},
		{
			name: "invalid range - end beyond file size",
			rangeInfo: &RangeInfo{
				Start: 0,
				End:   int64(len(testData)),
			},
			wantErr: storageerrors.ErrInvalidRange,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			reader, metadata, err := fs.GetObjectRange("test-bucket", "test-key", "", tt.rangeInfo)

			if tt.wantErr != nil {
				if err != tt.wantErr {
					t.Errorf("GetObjectRange() error = %v, want %v", err, tt.wantErr)
				}
				return
			}

			if err != nil {
				t.Fatalf("GetObjectRange() unexpected error: %v", err)
			}
			defer reader.Close()

			if metadata.Size != int64(len(testData)) {
				t.Errorf("metadata.Size = %v, want %v", metadata.Size, len(testData))
			}

			got, err := io.ReadAll(reader)
			if err != nil {
				t.Fatalf("Failed to read object: %v", err)
			}

			if string(got) != tt.wantData {
				t.Errorf("GetObjectRange() data = %q, want %q", string(got), tt.wantData)
			}
		})
	}
}

func TestGetObjectRangeNonExistent(t *testing.T) {
	fs, _ := NewLocalFS(t.TempDir())
	fs.CreateBucket("test-bucket")

	_, _, err := fs.GetObjectRange("test-bucket", "non-existent", "", &RangeInfo{Start: 0, End: 10})
	if err != storageerrors.ErrObjectNotFound {
		t.Errorf("Expected ErrObjectNotFound, got %v", err)
	}
}

func TestCopyObject(t *testing.T) {
	fs, _ := NewLocalFS(t.TempDir())

	// Setup: create buckets
	fs.CreateBucket("src-bucket")
	fs.CreateBucket("dest-bucket")

	// Setup: put source object
	srcData := "test data for copy"
	srcMetadata := ObjectMetadata{
		ContentType: "text/plain",
		CustomMetadata: map[string]string{
			"key1": "value1",
			"key2": "value2",
		},
	}
	_, err := fs.PutObject("src-bucket", "source.txt", strings.NewReader(srcData), srcMetadata)
	if err != nil {
		t.Fatalf("Failed to put source object: %v", err)
	}

	tests := []struct {
		name              string
		srcBucket         string
		srcKey            string
		destBucket        string
		destKey           string
		opts              *CopyObjectOptions
		wantErr           error
		checkMetadata     bool
		wantContentType   string
		wantCustomMeta    map[string]string
	}{
		{
			name:            "copy within same bucket",
			srcBucket:       "src-bucket",
			srcKey:          "source.txt",
			destBucket:      "src-bucket",
			destKey:         "copy1.txt",
			opts:            &CopyObjectOptions{MetadataDirective: "COPY"},
			wantErr:         nil,
			checkMetadata:   true,
			wantContentType: "text/plain",
			wantCustomMeta:  map[string]string{"key1": "value1", "key2": "value2"},
		},
		{
			name:            "copy across buckets",
			srcBucket:       "src-bucket",
			srcKey:          "source.txt",
			destBucket:      "dest-bucket",
			destKey:         "copy2.txt",
			opts:            &CopyObjectOptions{MetadataDirective: "COPY"},
			wantErr:         nil,
			checkMetadata:   true,
			wantContentType: "text/plain",
			wantCustomMeta:  map[string]string{"key1": "value1", "key2": "value2"},
		},
		{
			name:       "copy with metadata replace",
			srcBucket:  "src-bucket",
			srcKey:     "source.txt",
			destBucket: "dest-bucket",
			destKey:    "copy3.txt",
			opts: &CopyObjectOptions{
				MetadataDirective: "REPLACE",
				ContentType:       "application/json",
				Metadata: map[string]string{
					"newkey": "newvalue",
				},
			},
			wantErr:         nil,
			checkMetadata:   true,
			wantContentType: "application/json",
			wantCustomMeta:  map[string]string{"newkey": "newvalue"},
		},
		{
			name:       "copy non-existent source",
			srcBucket:  "src-bucket",
			srcKey:     "non-existent.txt",
			destBucket: "dest-bucket",
			destKey:    "copy4.txt",
			opts:       &CopyObjectOptions{MetadataDirective: "COPY"},
			wantErr:    storageerrors.ErrObjectNotFound,
		},
		{
			name:       "copy to non-existent bucket",
			srcBucket:  "src-bucket",
			srcKey:     "source.txt",
			destBucket: "non-existent-bucket",
			destKey:    "copy5.txt",
			opts:       &CopyObjectOptions{MetadataDirective: "COPY"},
			wantErr:    storageerrors.ErrBucketNotFound,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			metadata, err := fs.CopyObject(tt.srcBucket, tt.srcKey, tt.destBucket, tt.destKey, tt.opts)

			if err != tt.wantErr {
				t.Errorf("CopyObject() error = %v, wantErr %v", err, tt.wantErr)
				return
			}

			if err != nil {
				return // Expected error
			}

			// Verify destination object exists
			destMetadata, err := fs.HeadObject(tt.destBucket, tt.destKey, "")
			if err != nil {
				t.Errorf("HeadObject() failed for destination: %v", err)
				return
			}

			// Verify data was copied correctly
			reader, _, err := fs.GetObject(tt.destBucket, tt.destKey, "")
			if err != nil {
				t.Errorf("GetObject() failed: %v", err)
				return
			}
			defer reader.Close()

			data, err := io.ReadAll(reader)
			if err != nil {
				t.Errorf("ReadAll() failed: %v", err)
				return
			}

			if string(data) != srcData {
				t.Errorf("Copied data = %q, want %q", string(data), srcData)
			}

			// Verify metadata
			if tt.checkMetadata {
				if destMetadata.ContentType != tt.wantContentType {
					t.Errorf("ContentType = %q, want %q", destMetadata.ContentType, tt.wantContentType)
				}

				if len(destMetadata.CustomMetadata) != len(tt.wantCustomMeta) {
					t.Errorf("CustomMetadata length = %d, want %d", len(destMetadata.CustomMetadata), len(tt.wantCustomMeta))
				}

				for k, v := range tt.wantCustomMeta {
					if destMetadata.CustomMetadata[k] != v {
						t.Errorf("CustomMetadata[%q] = %q, want %q", k, destMetadata.CustomMetadata[k], v)
					}
				}
			}

			// Verify ETag matches (should be recalculated)
			if metadata.ETag != destMetadata.ETag {
				t.Errorf("Returned ETag = %q, stored ETag = %q", metadata.ETag, destMetadata.ETag)
			}

			// Verify size
			if metadata.Size != int64(len(srcData)) {
				t.Errorf("Size = %d, want %d", metadata.Size, len(srcData))
			}
		})
	}
}
