//go:build integration
// +build integration

package integration

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	s3types "github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/minio/minio-go/v7"
	miniocreds "github.com/minio/minio-go/v7/pkg/credentials"
)

// TestConcurrentCreateBucket tests that only one goroutine succeeds when multiple
// goroutines try to create the same bucket concurrently
func TestConcurrentCreateBucket(t *testing.T) {
	ts := setupTestServerWithMode(t, StorageModeDistributed)
	if ts == nil {
		t.Skip("Skipping distributed concurrent test")
		return
	}
	defer ts.cleanup()

	const numGoroutines = 20
	bucketName := fmt.Sprintf("concurrent-create-test-%d", time.Now().UnixNano())

	var wg sync.WaitGroup
	var successCount atomic.Int32
	var alreadyExistsCount atomic.Int32
	var otherErrorCount atomic.Int32

	// Launch concurrent goroutines trying to create the same bucket
	for i := 0; i < numGoroutines; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()

			client, err := minio.New(ts.endpoint, &minio.Options{
				Creds:  miniocreds.NewStaticV4("test-access-key", "test-secret-key", ""),
				Secure: false,
			})
			if err != nil {
				t.Errorf("Failed to create client: %v", err)
				return
			}

			err = client.MakeBucket(context.Background(), bucketName, minio.MakeBucketOptions{})
			if err == nil {
				successCount.Add(1)
				t.Logf("Goroutine %d: Successfully created bucket", id)
			} else if strings.Contains(err.Error(), "BucketAlreadyOwnedByYou") ||
				strings.Contains(err.Error(), "BucketAlreadyExists") ||
				strings.Contains(err.Error(), "already exists") {
				alreadyExistsCount.Add(1)
				t.Logf("Goroutine %d: Bucket already exists (expected)", id)
			} else {
				otherErrorCount.Add(1)
				t.Logf("Goroutine %d: Unexpected error: %v", id, err)
			}
		}(i)
	}

	wg.Wait()

	// Verify results: exactly one goroutine should succeed
	if successCount.Load() != 1 {
		t.Errorf("Expected exactly 1 success, got %d", successCount.Load())
	}
	if alreadyExistsCount.Load() != numGoroutines-1 {
		t.Errorf("Expected %d 'already exists' errors, got %d",
			numGoroutines-1, alreadyExistsCount.Load())
	}
	if otherErrorCount.Load() != 0 {
		t.Errorf("Expected 0 other errors, got %d", otherErrorCount.Load())
	}

	t.Logf("Success: %d, AlreadyExists: %d, OtherErrors: %d",
		successCount.Load(), alreadyExistsCount.Load(), otherErrorCount.Load())

	// Cleanup
	client, _ := minio.New(ts.endpoint, &minio.Options{
		Creds:  miniocreds.NewStaticV4("test-access-key", "test-secret-key", ""),
		Secure: false,
	})
	client.RemoveBucket(context.Background(), bucketName)
}

// TestConcurrentPutBucketVersioning tests that concurrent versioning updates
// are handled correctly with CAS retries
func TestConcurrentPutBucketVersioning(t *testing.T) {
	ts := setupTestServerWithMode(t, StorageModeDistributed)
	if ts == nil {
		t.Skip("Skipping distributed concurrent test")
		return
	}
	defer ts.cleanup()

	bucketName := fmt.Sprintf("concurrent-versioning-%d", time.Now().UnixNano())

	// Create AWS SDK v2 client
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

	// Create bucket first
	_, err := client.CreateBucket(ctx, &s3.CreateBucketInput{
		Bucket: aws.String(bucketName),
	})
	if err != nil {
		t.Fatalf("CreateBucket failed: %v", err)
	}
	defer client.DeleteBucket(ctx, &s3.DeleteBucketInput{Bucket: aws.String(bucketName)})

	const numGoroutines = 10
	var wg sync.WaitGroup
	var successCount atomic.Int32

	// Launch concurrent goroutines trying to enable versioning
	for i := 0; i < numGoroutines; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()

			// Alternate between Enabled and Suspended
			var status string
			if id%2 == 0 {
				status = "Enabled"
			} else {
				status = "Suspended"
			}

			_, err := client.PutBucketVersioning(ctx, &s3.PutBucketVersioningInput{
				Bucket: aws.String(bucketName),
				VersioningConfiguration: &s3types.VersioningConfiguration{
					Status: s3types.BucketVersioningStatus(status),
				},
			})
			if err == nil {
				successCount.Add(1)
				t.Logf("Goroutine %d: Successfully set versioning to %s", id, status)
			} else {
				t.Logf("Goroutine %d: Failed to set versioning: %v", id, err)
			}
		}(i)
	}

	wg.Wait()

	// All operations should succeed due to CAS retry logic
	if successCount.Load() != numGoroutines {
		t.Errorf("Expected %d successful versioning updates, got %d",
			numGoroutines, successCount.Load())
	}

	// Verify final state is consistent
	resp, err := client.GetBucketVersioning(ctx, &s3.GetBucketVersioningInput{
		Bucket: aws.String(bucketName),
	})
	if err != nil {
		t.Errorf("GetBucketVersioning failed: %v", err)
	} else {
		t.Logf("Final versioning status: %v", resp.Status)
		// Status should be either Enabled or Suspended (not corrupted)
		if resp.Status != s3types.BucketVersioningStatusEnabled &&
			resp.Status != s3types.BucketVersioningStatusSuspended {
			t.Errorf("Unexpected final versioning status: %v", resp.Status)
		}
	}
}

// TestConcurrentDeleteBucket tests that bucket deletion fails correctly when
// objects are being added concurrently
func TestConcurrentDeleteBucket(t *testing.T) {
	ts := setupTestServerWithMode(t, StorageModeDistributed)
	if ts == nil {
		t.Skip("Skipping distributed concurrent test")
		return
	}
	defer ts.cleanup()

	bucketName := fmt.Sprintf("concurrent-delete-%d", time.Now().UnixNano())

	client, err := minio.New(ts.endpoint, &minio.Options{
		Creds:  miniocreds.NewStaticV4("test-access-key", "test-secret-key", ""),
		Secure: false,
	})
	if err != nil {
		t.Fatalf("Failed to create client: %v", err)
	}

	ctx := context.Background()

	// Create bucket
	err = client.MakeBucket(ctx, bucketName, minio.MakeBucketOptions{})
	if err != nil {
		t.Fatalf("MakeBucket failed: %v", err)
	}

	var wg sync.WaitGroup
	var deletedSuccessfully atomic.Bool
	var objectsAdded atomic.Int32
	stopAdding := make(chan struct{})

	// Goroutine 1: Continuously try to add objects
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; ; i++ {
			select {
			case <-stopAdding:
				return
			default:
				objectKey := fmt.Sprintf("object-%d.txt", i)
				_, err := client.PutObject(ctx, bucketName, objectKey,
					strings.NewReader("test content"),
					int64(len("test content")),
					minio.PutObjectOptions{},
				)
				if err == nil {
					objectsAdded.Add(1)
					time.Sleep(10 * time.Millisecond)
				}
			}
		}
	}()

	// Give some time for objects to be added
	time.Sleep(50 * time.Millisecond)

	// Goroutine 2: Try to delete the bucket (should fail because it's not empty)
	wg.Add(1)
	go func() {
		defer wg.Done()
		defer close(stopAdding)

		err := client.RemoveBucket(ctx, bucketName)
		if err != nil {
			t.Logf("RemoveBucket correctly failed: %v", err)
			// Expected: bucket is not empty
		} else {
			deletedSuccessfully.Store(true)
			t.Logf("RemoveBucket succeeded (unexpected if objects were added)")
		}
	}()

	wg.Wait()

	// Verify: If objects were added, deletion should have failed
	if objectsAdded.Load() > 0 && deletedSuccessfully.Load() {
		t.Errorf("Bucket was deleted despite %d objects being added", objectsAdded.Load())
	}

	t.Logf("Objects added: %d, Bucket deleted: %v",
		objectsAdded.Load(), deletedSuccessfully.Load())

	// Cleanup: remove all objects and bucket
	objectsCh := client.ListObjects(ctx, bucketName, minio.ListObjectsOptions{})
	for obj := range objectsCh {
		if obj.Err == nil {
			client.RemoveObject(ctx, bucketName, obj.Key, minio.RemoveObjectOptions{})
		}
	}
	client.RemoveBucket(ctx, bucketName)
}

// TestConcurrentCreateAndDelete tests concurrent create and delete operations
func TestConcurrentCreateAndDelete(t *testing.T) {
	ts := setupTestServerWithMode(t, StorageModeDistributed)
	if ts == nil {
		t.Skip("Skipping distributed concurrent test")
		return
	}
	defer ts.cleanup()

	const numIterations = 5
	bucketName := fmt.Sprintf("concurrent-cd-%d", time.Now().UnixNano())

	client, err := minio.New(ts.endpoint, &minio.Options{
		Creds:  miniocreds.NewStaticV4("test-access-key", "test-secret-key", ""),
		Secure: false,
	})
	if err != nil {
		t.Fatalf("Failed to create client: %v", err)
	}

	ctx := context.Background()

	for i := 0; i < numIterations; i++ {
		var wg sync.WaitGroup
		var createCount atomic.Int32
		var deleteCount atomic.Int32

		// Try to create the bucket
		wg.Add(1)
		go func() {
			defer wg.Done()
			err := client.MakeBucket(ctx, bucketName, minio.MakeBucketOptions{})
			if err == nil {
				createCount.Add(1)
			}
		}()

		// Tiny delay to ensure create happens first (best effort)
		time.Sleep(5 * time.Millisecond)

		// Try to delete the bucket
		wg.Add(1)
		go func() {
			defer wg.Done()
			err := client.RemoveBucket(ctx, bucketName)
			if err == nil {
				deleteCount.Add(1)
			}
		}()

		wg.Wait()

		t.Logf("Iteration %d: Creates=%d, Deletes=%d",
			i+1, createCount.Load(), deleteCount.Load())

		// Cleanup: ensure bucket is deleted for next iteration
		client.RemoveBucket(ctx, bucketName)
		time.Sleep(10 * time.Millisecond)
	}
}
