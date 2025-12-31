package storage

import (
	"bytes"
	"io"
	"strings"
	"testing"

	storageerrors "github.com/kamijin-fanta/massive-storage/pkg/errors"
)

// TestPutGetBucketVersioning tests bucket versioning configuration
func TestPutGetBucketVersioning(t *testing.T) {
	fs, _ := NewLocalFS(t.TempDir())
	fs.CreateBucket("test-bucket")

	// Test default state (unversioned)
	status, err := fs.GetBucketVersioning("test-bucket")
	if err != nil {
		t.Fatalf("Failed to get versioning status: %v", err)
	}
	if status != VersioningUnversioned {
		t.Errorf("Expected VersioningUnversioned, got %s", status)
	}

	// Enable versioning
	err = fs.PutBucketVersioning("test-bucket", VersioningEnabled)
	if err != nil {
		t.Fatalf("Failed to enable versioning: %v", err)
	}

	// Verify enabled
	status, err = fs.GetBucketVersioning("test-bucket")
	if err != nil {
		t.Fatalf("Failed to get versioning status: %v", err)
	}
	if status != VersioningEnabled {
		t.Errorf("Expected VersioningEnabled, got %s", status)
	}

	// Suspend versioning
	err = fs.PutBucketVersioning("test-bucket", VersioningSuspended)
	if err != nil {
		t.Fatalf("Failed to suspend versioning: %v", err)
	}

	// Verify suspended
	status, err = fs.GetBucketVersioning("test-bucket")
	if err != nil {
		t.Fatalf("Failed to get versioning status: %v", err)
	}
	if status != VersioningSuspended {
		t.Errorf("Expected VersioningSuspended, got %s", status)
	}
}

// TestPutObjectWithVersioning tests creating multiple versions of an object
func TestPutObjectWithVersioning(t *testing.T) {
	fs, _ := NewLocalFS(t.TempDir())
	fs.CreateBucket("test-bucket")

	// Enable versioning
	fs.PutBucketVersioning("test-bucket", VersioningEnabled)

	// Upload first version
	data1 := []byte("Version 1")
	objInfo1, err := fs.PutObject("test-bucket", "test.txt", bytes.NewReader(data1), ObjectMetadata{
		ContentType: "text/plain",
	})
	if err != nil {
		t.Fatalf("Failed to put first version: %v", err)
	}
	if objInfo1.VersionID == "" || objInfo1.VersionID == "null" {
		t.Error("Expected non-null version ID for first version")
	}

	// Upload second version (same key)
	data2 := []byte("Version 2 - different content")
	objInfo2, err := fs.PutObject("test-bucket", "test.txt", bytes.NewReader(data2), ObjectMetadata{
		ContentType: "text/plain",
	})
	if err != nil {
		t.Fatalf("Failed to put second version: %v", err)
	}
	if objInfo2.VersionID == "" || objInfo2.VersionID == "null" {
		t.Error("Expected non-null version ID for second version")
	}
	if objInfo1.VersionID == objInfo2.VersionID {
		t.Error("Version IDs should be different")
	}

	// Get latest version (should be version 2)
	reader, _, err := fs.GetObject("test-bucket", "test.txt", "")
	if err != nil {
		t.Fatalf("Failed to get latest version: %v", err)
	}
	defer reader.Close()

	retrieved, _ := io.ReadAll(reader)
	if !bytes.Equal(retrieved, data2) {
		t.Errorf("Expected latest version data %s, got %s", data2, retrieved)
	}

	// Get specific version (version 1)
	reader1, _, err := fs.GetObject("test-bucket", "test.txt", objInfo1.VersionID)
	if err != nil {
		t.Fatalf("Failed to get version 1: %v", err)
	}
	defer reader1.Close()

	retrieved1, _ := io.ReadAll(reader1)
	if !bytes.Equal(retrieved1, data1) {
		t.Errorf("Expected version 1 data %s, got %s", data1, retrieved1)
	}

	// Get specific version (version 2)
	reader2, _, err := fs.GetObject("test-bucket", "test.txt", objInfo2.VersionID)
	if err != nil {
		t.Fatalf("Failed to get version 2: %v", err)
	}
	defer reader2.Close()

	retrieved2, _ := io.ReadAll(reader2)
	if !bytes.Equal(retrieved2, data2) {
		t.Errorf("Expected version 2 data %s, got %s", data2, retrieved2)
	}
}

// TestDeleteObjectCreateDeleteMarker tests creating delete markers
func TestDeleteObjectCreateDeleteMarker(t *testing.T) {
	fs, _ := NewLocalFS(t.TempDir())
	fs.CreateBucket("test-bucket")

	// Enable versioning
	fs.PutBucketVersioning("test-bucket", VersioningEnabled)

	// Upload object
	data := []byte("test data")
	objInfo, _ := fs.PutObject("test-bucket", "test.txt", bytes.NewReader(data), ObjectMetadata{
		ContentType: "text/plain",
	})

	// Delete object without version ID (should create delete marker)
	deleteInfo, err := fs.DeleteObject("test-bucket", "test.txt", "")
	if err != nil {
		t.Fatalf("Failed to delete object: %v", err)
	}
	if !deleteInfo.IsDeleteMarker {
		t.Error("Expected delete marker to be created")
	}
	if deleteInfo.VersionID == "" || deleteInfo.VersionID == "null" {
		t.Error("Expected non-null version ID for delete marker")
	}

	// Try to get latest version (should fail because delete marker is latest)
	_, _, err = fs.GetObject("test-bucket", "test.txt", "")
	if err != storageerrors.ErrObjectNotFound {
		t.Errorf("Expected ErrObjectNotFound, got %v", err)
	}

	// Get specific version (should still work)
	reader, _, err := fs.GetObject("test-bucket", "test.txt", objInfo.VersionID)
	if err != nil {
		t.Fatalf("Failed to get specific version: %v", err)
	}
	defer reader.Close()

	retrieved, _ := io.ReadAll(reader)
	if !bytes.Equal(retrieved, data) {
		t.Errorf("Expected data %s, got %s", data, retrieved)
	}
}

// TestDeleteObjectSpecificVersion tests permanently deleting a specific version
func TestDeleteObjectSpecificVersion(t *testing.T) {
	fs, _ := NewLocalFS(t.TempDir())
	fs.CreateBucket("test-bucket")

	// Enable versioning
	fs.PutBucketVersioning("test-bucket", VersioningEnabled)

	// Upload two versions
	objInfo1, _ := fs.PutObject("test-bucket", "test.txt", strings.NewReader("V1"), ObjectMetadata{})
	objInfo2, _ := fs.PutObject("test-bucket", "test.txt", strings.NewReader("V2"), ObjectMetadata{})

	// Permanently delete version 1
	deleteInfo, err := fs.DeleteObject("test-bucket", "test.txt", objInfo1.VersionID)
	if err != nil {
		t.Fatalf("Failed to delete specific version: %v", err)
	}
	if deleteInfo.IsDeleteMarker {
		t.Error("Expected permanent deletion, not delete marker")
	}

	// Verify version 1 is gone
	_, _, err = fs.GetObject("test-bucket", "test.txt", objInfo1.VersionID)
	if err != storageerrors.ErrObjectNotFound {
		t.Errorf("Expected ErrObjectNotFound for deleted version, got %v", err)
	}

	// Verify version 2 still exists
	reader, _, err := fs.GetObject("test-bucket", "test.txt", objInfo2.VersionID)
	if err != nil {
		t.Fatalf("Failed to get version 2: %v", err)
	}
	defer reader.Close()

	data, _ := io.ReadAll(reader)
	if string(data) != "V2" {
		t.Errorf("Expected V2, got %s", string(data))
	}
}

// TestCompleteMultipartUploadVersioning tests multipart upload with versioning
func TestCompleteMultipartUploadVersioning(t *testing.T) {
	fs, _ := NewLocalFS(t.TempDir())
	fs.CreateBucket("test-bucket")

	// Enable versioning
	fs.PutBucketVersioning("test-bucket", VersioningEnabled)

	// Initiate multipart upload
	metadata := ObjectMetadata{ContentType: "text/plain"}
	uploadID, _ := fs.InitiateMultipartUpload("test-bucket", "test-key", metadata)

	// Upload parts
	part1Data := bytes.Repeat([]byte("a"), 5*1024*1024)
	part2Data := []byte("b")

	partInfo1, _ := fs.UploadPart("test-bucket", "test-key", uploadID, 1, bytes.NewReader(part1Data))
	partInfo2, _ := fs.UploadPart("test-bucket", "test-key", uploadID, 2, bytes.NewReader(part2Data))

	// Complete the upload
	parts := []CompletedPart{
		{PartNumber: 1, ETag: partInfo1.ETag},
		{PartNumber: 2, ETag: partInfo2.ETag},
	}

	objInfo, err := fs.CompleteMultipartUpload("test-bucket", "test-key", uploadID, parts)
	if err != nil {
		t.Fatalf("Failed to complete multipart upload: %v", err)
	}

	// Verify version ID was assigned
	if objInfo.VersionID == "" || objInfo.VersionID == "null" {
		t.Error("Expected non-null version ID for multipart upload")
	}

	// Verify object can be retrieved
	reader, _, err := fs.GetObject("test-bucket", "test-key", "")
	if err != nil {
		t.Fatalf("Failed to get completed object: %v", err)
	}
	defer reader.Close()

	// Verify size
	data, _ := io.ReadAll(reader)
	expectedSize := int64(len(part1Data) + len(part2Data))
	if int64(len(data)) != expectedSize {
		t.Errorf("Expected size %d, got %d", expectedSize, len(data))
	}
}

// TestListObjectVersions tests listing all versions
func TestListObjectVersions(t *testing.T) {
	fs, _ := NewLocalFS(t.TempDir())
	fs.CreateBucket("test-bucket")

	// Enable versioning
	fs.PutBucketVersioning("test-bucket", VersioningEnabled)

	// Upload multiple versions of multiple keys
	_, _ = fs.PutObject("test-bucket", "file1.txt", strings.NewReader("F1V1"), ObjectMetadata{})
	objInfo1v2, _ := fs.PutObject("test-bucket", "file1.txt", strings.NewReader("F1V2"), ObjectMetadata{})
	objInfo2v1, _ := fs.PutObject("test-bucket", "file2.txt", strings.NewReader("F2V1"), ObjectMetadata{})

	// Create delete marker for file1
	deleteInfo, _ := fs.DeleteObject("test-bucket", "file1.txt", "")

	// List all versions
	objects, deleteMarkers, isTruncated, err := fs.ListObjectVersions("test-bucket", "", "", "", 1000)
	if err != nil {
		t.Fatalf("Failed to list versions: %v", err)
	}

	if isTruncated {
		t.Error("Expected isTruncated to be false")
	}

	// Verify object versions
	if len(objects) != 3 {
		t.Errorf("Expected 3 object versions, got %d", len(objects))
	}

	// Verify delete markers
	if len(deleteMarkers) != 1 {
		t.Errorf("Expected 1 delete marker, got %d", len(deleteMarkers))
	}
	if deleteMarkers[0].VersionID != deleteInfo.VersionID {
		t.Error("Delete marker version ID mismatch")
	}

	// Verify IsLatest flags
	foundLatestFile1 := false
	foundLatestFile2 := false
	for _, obj := range objects {
		if obj.Key == "file1.txt" && obj.VersionID == objInfo1v2.VersionID {
			if obj.IsLatest {
				t.Error("file1.txt version 2 should not be latest (delete marker is latest)")
			}
		}
		if obj.Key == "file2.txt" && obj.VersionID == objInfo2v1.VersionID && obj.IsLatest {
			foundLatestFile2 = true
		}
	}

	// For file1, delete marker should be latest
	for _, dm := range deleteMarkers {
		if dm.IsLatest && dm.VersionID == deleteInfo.VersionID {
			foundLatestFile1 = true
		}
	}

	if !foundLatestFile1 {
		t.Errorf("Expected delete marker %s to be marked as latest for file1", deleteInfo.VersionID)
	}
	if !foundLatestFile2 {
		t.Error("Expected file2 version 1 to be marked as latest")
	}

	// Test prefix filtering
	objects2, _, _, err := fs.ListObjectVersions("test-bucket", "file1", "", "", 1000)
	if err != nil {
		t.Fatalf("Failed to list versions with prefix: %v", err)
	}
	for _, obj := range objects2 {
		if !strings.HasPrefix(obj.Key, "file1") {
			t.Errorf("Object %s does not match prefix 'file1'", obj.Key)
		}
	}
}

// TestListObjectVersionsPagination tests pagination with markers
func TestListObjectVersionsPagination(t *testing.T) {
	fs, _ := NewLocalFS(t.TempDir())
	fs.CreateBucket("test-bucket")

	fs.PutBucketVersioning("test-bucket", VersioningEnabled)

	// Create multiple versions
	for i := 0; i < 5; i++ {
		fs.PutObject("test-bucket", "file.txt", strings.NewReader("data"), ObjectMetadata{})
	}

	// List with maxKeys limit
	objects, _, isTruncated, err := fs.ListObjectVersions("test-bucket", "", "", "", 3)
	if err != nil {
		t.Fatalf("Failed to list with maxKeys: %v", err)
	}

	if !isTruncated {
		t.Error("Expected isTruncated to be true when limited by maxKeys")
	}

	if len(objects) != 3 {
		t.Errorf("Expected 3 objects (maxKeys), got %d", len(objects))
	}
}

// TestVersioningNonVersionedBucket tests that versioning disabled buckets still work
func TestVersioningNonVersionedBucket(t *testing.T) {
	fs, _ := NewLocalFS(t.TempDir())
	fs.CreateBucket("test-bucket")

	// Don't enable versioning

	// Upload object
	objInfo1, _ := fs.PutObject("test-bucket", "test.txt", strings.NewReader("V1"), ObjectMetadata{})
	if objInfo1.VersionID != "null" {
		t.Errorf("Expected version ID 'null' for non-versioned bucket, got %s", objInfo1.VersionID)
	}

	// Overwrite object (should replace, not create new version)
	objInfo2, _ := fs.PutObject("test-bucket", "test.txt", strings.NewReader("V2"), ObjectMetadata{})
	if objInfo2.VersionID != "null" {
		t.Errorf("Expected version ID 'null' for non-versioned bucket, got %s", objInfo2.VersionID)
	}

	// Get object (should be latest)
	reader, _, _ := fs.GetObject("test-bucket", "test.txt", "")
	defer reader.Close()
	data, _ := io.ReadAll(reader)
	if string(data) != "V2" {
		t.Errorf("Expected V2 (overwritten), got %s", string(data))
	}

	// Delete should be permanent (not create delete marker)
	deleteInfo, _ := fs.DeleteObject("test-bucket", "test.txt", "")
	if deleteInfo.IsDeleteMarker {
		t.Error("Expected permanent deletion for non-versioned bucket")
	}

	// Object should be gone
	_, _, err := fs.GetObject("test-bucket", "test.txt", "")
	if err != storageerrors.ErrObjectNotFound {
		t.Errorf("Expected ErrObjectNotFound, got %v", err)
	}
}
