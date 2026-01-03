//go:build integration
// +build integration

package integration

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	s3types "github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/minio/minio-go/v7"
	miniocreds "github.com/minio/minio-go/v7/pkg/credentials"

	"github.com/kamijin-fanta/massive-storage/pkg/config"
	s3handler "github.com/kamijin-fanta/massive-storage/pkg/s3"
	"github.com/kamijin-fanta/massive-storage/pkg/storage"
)

// StorageMode represents the backend storage mode for testing
type StorageMode string

const (
	StorageModeLocalFS     StorageMode = "localfs"
	StorageModeDistributed StorageMode = "distributed"
)

// testServerConfig holds test server configuration
type testServerConfig struct {
	mode             StorageMode
	endpoint         string
	server           *http.Server
	dataDir          string
	cleanup          func()
	tikvPDAddrs      string
	seaweedMasterURL string
}

// setupTestServerWithMode starts a test server with the specified storage mode
func setupTestServerWithMode(t *testing.T, mode StorageMode) *testServerConfig {
	var backend *storage.StorageBackend
	var tmpDir string
	var cleanup func()

	switch mode {
	case StorageModeLocalFS:
		// Create temporary directory for LocalFS
		var err error
		tmpDir, err = os.MkdirTemp("", "s3-integration-test-*")
		if err != nil {
			t.Fatalf("Failed to create temp dir: %v", err)
		}

		// Create LocalFS backend
		cfg := &config.Config{
			StorageMode: config.StorageModeLocal,
			DataDir:     tmpDir,
		}
		backend, err = storage.NewStorageBackend(cfg)
		if err != nil {
			os.RemoveAll(tmpDir)
			t.Fatalf("Failed to create LocalFS backend: %v", err)
		}

		cleanup = func() {
			os.RemoveAll(tmpDir)
		}

	case StorageModeDistributed:
		// Use environment variables for TiKV and SeaweedFS connection
		tikvPDAddrs := os.Getenv("TIKV_PD_ADDRS")
		if tikvPDAddrs == "" {
			tikvPDAddrs = "127.0.0.1:2379"
		}

		seaweedMasterURL := os.Getenv("SEAWEEDFS_MASTER_URL")
		if seaweedMasterURL == "" {
			seaweedMasterURL = "http://localhost:9333"
		}

		// Create Distributed backend
		cfg := &config.Config{
			StorageMode: config.StorageModeDistributed,
			TiKV: config.TiKVConfig{
				PDAddrs: tikvPDAddrs,
			},
			SeaweedFS: config.SeaweedFSConfig{
				MasterURL: seaweedMasterURL,
			},
		}

		var err error
		backend, err = storage.NewStorageBackend(cfg)
		if err != nil {
			t.Skipf("Skipping distributed test: %v (ensure TiKV and SeaweedFS are running)", err)
			return nil
		}

		cleanup = func() {
			// No filesystem cleanup needed for distributed mode
			// TiKV and SeaweedFS data cleanup would be handled externally
		}

	default:
		t.Fatalf("Unknown storage mode: %s", mode)
	}

	// Create storage adapter
	adapter := storage.NewStorageAdapter(backend)

	// Create S3 handler
	handler := s3handler.NewHandler(adapter)

	// Find available port
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		cleanup()
		t.Fatalf("Failed to find available port: %v", err)
	}
	port := listener.Addr().(*net.TCPAddr).Port
	listener.Close()

	// Start HTTP server
	endpoint := fmt.Sprintf("127.0.0.1:%d", port)
	server := &http.Server{
		Addr:    endpoint,
		Handler: handler,
	}

	go func() {
		if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			t.Logf("Server error: %v", err)
		}
	}()

	// Wait for server to start
	time.Sleep(100 * time.Millisecond)

	return &testServerConfig{
		mode:     mode,
		endpoint: endpoint,
		server:   server,
		dataDir:  tmpDir,
		cleanup: func() {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			server.Shutdown(ctx)
			cleanup()
		},
	}
}

// TestStorageBackends runs integration tests against both LocalFS and Distributed backends
func TestStorageBackends(t *testing.T) {
	modes := []StorageMode{
		StorageModeLocalFS,
		StorageModeDistributed,
	}

	for _, mode := range modes {
		t.Run(string(mode), func(t *testing.T) {
			ts := setupTestServerWithMode(t, mode)
			if ts == nil {
				return // Test was skipped
			}
			defer ts.cleanup()

			runBasicOperationsTests(t, ts)
		})
	}
}

// runBasicOperationsTests runs a suite of basic S3 operations tests
func runBasicOperationsTests(t *testing.T, ts *testServerConfig) {
	// Create MinIO client
	client, err := minio.New(ts.endpoint, &minio.Options{
		Creds:  miniocreds.NewStaticV4("test-access-key", "test-secret-key", ""),
		Secure: false,
	})
	if err != nil {
		t.Fatalf("Failed to create MinIO client: %v", err)
	}

	ctx := context.Background()
	bucketName := fmt.Sprintf("test-bucket-%s", strings.ToLower(string(ts.mode)))

	// Clean up any existing bucket from previous test runs
	exists, existsErr := client.BucketExists(ctx, bucketName)
	if existsErr == nil && exists {
		t.Logf("Cleaning up existing bucket: %s", bucketName)
		// Remove all objects (including versions and delete markers)
		objectsCh := client.ListObjects(ctx, bucketName, minio.ListObjectsOptions{
			Recursive:    true,
			WithVersions: true,
		})
		objCount := 0
		for obj := range objectsCh {
			if obj.Err != nil {
				t.Logf("Error listing object: %v", obj.Err)
				continue
			}
			t.Logf("Removing object: %s (version: %s)", obj.Key, obj.VersionID)
			objCount++
			removeErr := client.RemoveObject(ctx, bucketName, obj.Key, minio.RemoveObjectOptions{
				VersionID: obj.VersionID,
			})
			if removeErr != nil {
				t.Logf("Error removing object %s: %v", obj.Key, removeErr)
			}
		}
		t.Logf("Removed %d objects", objCount)

		// Abort all incomplete multipart uploads
		uploadsCh := client.ListIncompleteUploads(ctx, bucketName, "", true)
		uploadCount := 0
		for upload := range uploadsCh {
			if upload.Err != nil {
				continue
			}
			t.Logf("Aborting upload: %s", upload.Key)
			uploadCount++
			client.RemoveIncompleteUpload(ctx, bucketName, upload.Key)
		}
		t.Logf("Aborted %d uploads", uploadCount)

		// Remove bucket
		removeErr := client.RemoveBucket(ctx, bucketName)
		if removeErr != nil {
			t.Logf("Warning: Failed to remove bucket during cleanup: %v", removeErr)
			// If cleanup fails, force continue by ignoring bucket exists error
		}
	}

	t.Run("CreateBucket", func(t *testing.T) {
		err := client.MakeBucket(ctx, bucketName, minio.MakeBucketOptions{})
		if err != nil {
			// If bucket already exists from failed cleanup, try to continue
			if strings.Contains(err.Error(), "already exists") {
				t.Logf("Bucket already exists, continuing with existing bucket")
			} else {
				t.Fatalf("MakeBucket failed: %v", err)
			}
		}
	})

	t.Run("BucketExists", func(t *testing.T) {
		exists, err := client.BucketExists(ctx, bucketName)
		if err != nil {
			t.Fatalf("BucketExists failed: %v", err)
		}
		if !exists {
			t.Error("Bucket should exist")
		}
	})

	t.Run("ListBuckets", func(t *testing.T) {
		buckets, err := client.ListBuckets(ctx)
		if err != nil {
			t.Fatalf("ListBuckets failed: %v", err)
		}
		if len(buckets) < 1 {
			t.Errorf("Expected at least 1 bucket, got %d", len(buckets))
		}
	})

	// Test: PutObject
	objectKey := "test-object.txt"
	objectContent := "Hello from integration test!"
	t.Run("PutObject", func(t *testing.T) {
		_, err := client.PutObject(ctx, bucketName, objectKey,
			strings.NewReader(objectContent),
			int64(len(objectContent)),
			minio.PutObjectOptions{ContentType: "text/plain"},
		)
		if err != nil {
			t.Fatalf("PutObject failed: %v", err)
		}
	})

	// Test: GetObject
	t.Run("GetObject", func(t *testing.T) {
		obj, err := client.GetObject(ctx, bucketName, objectKey, minio.GetObjectOptions{})
		if err != nil {
			t.Fatalf("GetObject failed: %v", err)
		}
		defer obj.Close()

		data, err := io.ReadAll(obj)
		if err != nil {
			t.Fatalf("Failed to read object: %v", err)
		}

		if !strings.Contains(string(data), objectContent) {
			t.Errorf("Expected content to contain %q, got %q", objectContent, string(data))
		}
	})

	// Test: HeadObject
	t.Run("HeadObject", func(t *testing.T) {
		info, err := client.StatObject(ctx, bucketName, objectKey, minio.StatObjectOptions{})
		if err != nil {
			t.Fatalf("StatObject failed: %v", err)
		}
		if info.Size == 0 {
			t.Error("Expected non-zero size")
		}
		if info.ContentType != "text/plain" {
			t.Errorf("Expected content-type text/plain, got %s", info.ContentType)
		}
	})

	// Test: Multiple objects and ListObjectsV2
	t.Run("MultipleObjectsAndList", func(t *testing.T) {
		objects := map[string]string{
			"dir1/file1.txt": "content1",
			"dir1/file2.txt": "content2",
			"dir2/file3.txt": "content3",
			"file4.txt":      "content4",
		}

		for key, content := range objects {
			_, err := client.PutObject(ctx, bucketName, key,
				strings.NewReader(content),
				int64(len(content)),
				minio.PutObjectOptions{},
			)
			if err != nil {
				t.Fatalf("PutObject failed for %s: %v", key, err)
			}
		}

		// List all objects
		objectsCh := client.ListObjects(ctx, bucketName, minio.ListObjectsOptions{})
		count := 0
		for obj := range objectsCh {
			if obj.Err != nil {
				t.Fatalf("ListObjects error: %v", obj.Err)
			}
			count++
		}
		if count < 4 {
			t.Errorf("Expected at least 4 objects, got %d", count)
		}

		// List with prefix
		objectsCh = client.ListObjects(ctx, bucketName, minio.ListObjectsOptions{
			Prefix: "dir1/",
		})
		count = 0
		for obj := range objectsCh {
			if obj.Err != nil {
				t.Fatalf("ListObjects error: %v", obj.Err)
			}
			count++
		}
		if count != 2 {
			t.Errorf("Expected 2 objects with prefix 'dir1/', got %d", count)
		}
	})

	// Test: DeleteObject
	t.Run("DeleteObject", func(t *testing.T) {
		err := client.RemoveObject(ctx, bucketName, objectKey, minio.RemoveObjectOptions{})
		if err != nil {
			t.Fatalf("RemoveObject failed: %v", err)
		}

		// Verify object is deleted
		_, err = client.StatObject(ctx, bucketName, objectKey, minio.StatObjectOptions{})
		if err == nil {
			t.Error("Object should have been deleted")
		}
	})

	// Cleanup: Delete all objects
	t.Run("Cleanup", func(t *testing.T) {
		objectsCh := client.ListObjects(ctx, bucketName, minio.ListObjectsOptions{})
		for obj := range objectsCh {
			if obj.Err != nil {
				continue
			}
			client.RemoveObject(ctx, bucketName, obj.Key, minio.RemoveObjectOptions{})
		}

		// Delete bucket
		err := client.RemoveBucket(ctx, bucketName)
		if err != nil {
			t.Logf("Warning: RemoveBucket failed: %v", err)
		}
	})
}

// TestMultipartUpload tests multipart upload functionality on both backends
func TestMultipartUpload(t *testing.T) {
	modes := []StorageMode{
		StorageModeLocalFS,
		StorageModeDistributed,
	}

	for _, mode := range modes {
		t.Run(string(mode), func(t *testing.T) {
			ts := setupTestServerWithMode(t, mode)
			if ts == nil {
				return
			}
			defer ts.cleanup()

			runMultipartUploadTest(t, ts)
		})
	}
}

// runMultipartUploadTest runs multipart upload test
func runMultipartUploadTest(t *testing.T, ts *testServerConfig) {
	// Create AWS SDK v2 client for multipart upload
	cfg := aws.Config{
		Region:      "us-east-1",
		Credentials: credentials.NewStaticCredentialsProvider("test-access-key", "test-secret-key", ""),
		EndpointResolverWithOptions: aws.EndpointResolverWithOptionsFunc(
			func(service, region string, options ...interface{}) (aws.Endpoint, error) {
				return aws.Endpoint{
					URL:               fmt.Sprintf("http://%s", ts.endpoint),
					HostnameImmutable: true,
					Source:            aws.EndpointSourceCustom,
				}, nil
			},
		),
	}

	client := s3.NewFromConfig(cfg, func(o *s3.Options) {
		o.UsePathStyle = true
	})

	ctx := context.Background()
	bucketName := fmt.Sprintf("multipart-bucket-%s", strings.ToLower(string(ts.mode)))
	objectKey := "large-object.bin"

	// Clean up any existing bucket from previous test runs
	_, headErr := client.HeadBucket(ctx, &s3.HeadBucketInput{Bucket: aws.String(bucketName)})
	if headErr == nil {
		t.Logf("Cleaning up existing bucket: %s", bucketName)
		// Bucket exists, clean it up
		// List and delete all object versions
		listVersionsResp, _ := client.ListObjectVersions(ctx, &s3.ListObjectVersionsInput{
			Bucket: aws.String(bucketName),
		})
		if listVersionsResp != nil {
			for _, ver := range listVersionsResp.Versions {
				client.DeleteObject(ctx, &s3.DeleteObjectInput{
					Bucket:    aws.String(bucketName),
					Key:       ver.Key,
					VersionId: ver.VersionId,
				})
			}
			for _, marker := range listVersionsResp.DeleteMarkers {
				client.DeleteObject(ctx, &s3.DeleteObjectInput{
					Bucket:    aws.String(bucketName),
					Key:       marker.Key,
					VersionId: marker.VersionId,
				})
			}
		}
		// Abort all incomplete multipart uploads
		uploadsResp, _ := client.ListMultipartUploads(ctx, &s3.ListMultipartUploadsInput{
			Bucket: aws.String(bucketName),
		})
		if uploadsResp != nil {
			for _, upload := range uploadsResp.Uploads {
				client.AbortMultipartUpload(ctx, &s3.AbortMultipartUploadInput{
					Bucket:   aws.String(bucketName),
					Key:      upload.Key,
					UploadId: upload.UploadId,
				})
			}
		}
		// Delete bucket
		_, deleteErr := client.DeleteBucket(ctx, &s3.DeleteBucketInput{Bucket: aws.String(bucketName)})
		if deleteErr != nil {
			t.Logf("Warning: Failed to delete bucket during cleanup: %v", deleteErr)
		}
	}

	// Create bucket
	t.Run("CreateBucket", func(t *testing.T) {
		_, err := client.CreateBucket(ctx, &s3.CreateBucketInput{
			Bucket: aws.String(bucketName),
		})
		if err != nil {
			// If bucket already exists from failed cleanup, try to continue
			if strings.Contains(err.Error(), "BucketAlreadyExists") || strings.Contains(err.Error(), "already exists") {
				t.Logf("Bucket already exists, continuing with existing bucket")
			} else {
				t.Fatalf("CreateBucket failed: %v", err)
			}
		}
	})

	// Initiate multipart upload
	var uploadID string
	t.Run("InitiateMultipartUpload", func(t *testing.T) {
		resp, err := client.CreateMultipartUpload(ctx, &s3.CreateMultipartUploadInput{
			Bucket: aws.String(bucketName),
			Key:    aws.String(objectKey),
		})
		if err != nil {
			t.Fatalf("CreateMultipartUpload failed: %v", err)
		}
		uploadID = *resp.UploadId
		t.Logf("Upload ID: %s", uploadID)
	})

	// Upload parts
	partSize := 5 * 1024 * 1024 // 5MB per part
	numParts := 3
	var completedParts []s3types.CompletedPart

	for partNum := 1; partNum <= numParts; partNum++ {
		partNum := partNum
		t.Run(fmt.Sprintf("UploadPart_%d", partNum), func(t *testing.T) {
			// Create part data
			partData := make([]byte, partSize)
			for i := range partData {
				partData[i] = byte(partNum)
			}

			resp, err := client.UploadPart(ctx, &s3.UploadPartInput{
				Bucket:     aws.String(bucketName),
				Key:        aws.String(objectKey),
				UploadId:   aws.String(uploadID),
				PartNumber: aws.Int32(int32(partNum)),
				Body:       strings.NewReader(string(partData)),
			})
			if err != nil {
				t.Fatalf("UploadPart %d failed: %v", partNum, err)
			}

			completedParts = append(completedParts, s3types.CompletedPart{
				PartNumber: aws.Int32(int32(partNum)),
				ETag:       resp.ETag,
			})
		})
	}

	// Complete multipart upload
	t.Run("CompleteMultipartUpload", func(t *testing.T) {
		_, err := client.CompleteMultipartUpload(ctx, &s3.CompleteMultipartUploadInput{
			Bucket:   aws.String(bucketName),
			Key:      aws.String(objectKey),
			UploadId: aws.String(uploadID),
			MultipartUpload: &s3types.CompletedMultipartUpload{
				Parts: completedParts,
			},
		})
		if err != nil {
			t.Fatalf("CompleteMultipartUpload failed: %v", err)
		}
	})

	// Verify uploaded object
	t.Run("VerifyObjectMetadata", func(t *testing.T) {
		resp, err := client.HeadObject(ctx, &s3.HeadObjectInput{
			Bucket: aws.String(bucketName),
			Key:    aws.String(objectKey),
		})
		if err != nil {
			t.Fatalf("HeadObject failed: %v", err)
		}

		expectedSize := int64(partSize * numParts)
		if *resp.ContentLength != expectedSize {
			t.Errorf("Expected size %d, got %d", expectedSize, *resp.ContentLength)
		}
	})

	t.Run("VerifyObjectContent", func(t *testing.T) {
		resp, err := client.GetObject(ctx, &s3.GetObjectInput{
			Bucket: aws.String(bucketName),
			Key:    aws.String(objectKey),
		})
		if err != nil {
			t.Fatalf("GetObject failed: %v", err)
		}
		defer resp.Body.Close()

		data, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatalf("Failed to read body: %v", err)
		}

		expectedSize := int64(partSize * numParts)
		if int64(len(data)) != expectedSize {
			t.Errorf("Expected size %d, got %d", expectedSize, len(data))
		}

		// Verify each part's content
		for partNum := 1; partNum <= numParts; partNum++ {
			offset := (partNum - 1) * partSize
			for i := 0; i < partSize; i++ {
				if data[offset+i] != byte(partNum) {
					t.Errorf("Data mismatch at %d: expected %d, got %d", offset+i, partNum, data[offset+i])
					break
				}
			}
		}
	})

	t.Run("VerifyObjectRangeContent", func(t *testing.T) {
		// Part 2 middle to Part 3 middle
		rangeStart := int64(partSize + 1024)
		rangeEnd := int64(partSize*2 + 1024)

		resp, err := client.GetObject(ctx, &s3.GetObjectInput{
			Bucket: aws.String(bucketName),
			Key:    aws.String(objectKey),
			Range:  aws.String(fmt.Sprintf("bytes=%d-%d", rangeStart, rangeEnd)),
		})
		if err != nil {
			t.Fatalf("GetObject range failed: %v", err)
		}
		defer resp.Body.Close()

		data, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatalf("Failed to read body: %v", err)
		}

		expectedLen := rangeEnd - rangeStart + 1
		if int64(len(data)) != expectedLen {
			t.Errorf("Expected size %d, got %d", expectedLen, len(data))
		}

		// Verify data content
		// Part 2 portion
		for i := int64(0); i < int64(partSize)-1024; i++ {
			if data[i] != 2 {
				t.Errorf("Data mismatch in Part 2 portion at %d: expected 2, got %d", i, data[i])
				break
			}
		}
		// Part 3 portion
		offset := int64(partSize) - 1024
		for i := int64(0); i <= 1024; i++ {
			if data[offset+i] != 3 {
				t.Errorf("Data mismatch in Part 3 portion at %d: expected 3, got %d", offset+i, data[offset+i])
				break
			}
		}
	})

	// Cleanup
	t.Run("Cleanup", func(t *testing.T) {
		_, err := client.DeleteObject(ctx, &s3.DeleteObjectInput{
			Bucket: aws.String(bucketName),
			Key:    aws.String(objectKey),
		})
		if err != nil {
			t.Logf("Warning: DeleteObject failed: %v", err)
		}

		_, err = client.DeleteBucket(ctx, &s3.DeleteBucketInput{
			Bucket: aws.String(bucketName),
		})
		if err != nil {
			t.Logf("Warning: DeleteBucket failed: %v", err)
		}
	})
}
