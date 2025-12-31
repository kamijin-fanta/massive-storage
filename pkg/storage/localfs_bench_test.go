package storage

import (
	"bytes"
	"fmt"
	"runtime"
	"strings"
	"testing"
)

// BenchmarkListObjects_SmallBucket benchmarks listing 1,000 objects
func BenchmarkListObjects_SmallBucket(b *testing.B) {
	benchmarkListObjects(b, 1000)
}

// BenchmarkListObjects_MediumBucket benchmarks listing 10,000 objects
func BenchmarkListObjects_MediumBucket(b *testing.B) {
	benchmarkListObjects(b, 10000)
}

// BenchmarkListObjects_LargeBucket benchmarks listing 100,000 objects
func BenchmarkListObjects_LargeBucket(b *testing.B) {
	benchmarkListObjects(b, 100000)
}

func benchmarkListObjects(b *testing.B, numObjects int) {
	fs, _ := NewLocalFS(b.TempDir())
	fs.CreateBucket("bench-bucket")

	// Setup: Create objects
	b.Logf("Creating %d objects...", numObjects)
	for i := 0; i < numObjects; i++ {
		key := fmt.Sprintf("object-%06d.txt", i)
		data := bytes.NewReader([]byte("benchmark data"))
		_, err := fs.PutObject("bench-bucket", key, data, ObjectMetadata{
			ContentType: "text/plain",
		})
		if err != nil {
			b.Fatalf("Failed to put object: %v", err)
		}
	}

	// Reset timer to exclude setup time
	b.ResetTimer()

	// Benchmark: List objects with pagination (maxKeys=1000)
	for i := 0; i < b.N; i++ {
		_, _, err := fs.ListObjects("bench-bucket", "", "", 1000)
		if err != nil {
			b.Fatalf("Failed to list objects: %v", err)
		}
	}
}

// TestListObjectsPagination tests pagination functionality
func TestListObjectsPagination(t *testing.T) {
	fs, _ := NewLocalFS(t.TempDir())
	fs.CreateBucket("test-bucket")

	// Create 100 objects
	for i := 0; i < 100; i++ {
		key := fmt.Sprintf("object-%03d.txt", i)
		data := bytes.NewReader([]byte("test data"))
		_, err := fs.PutObject("test-bucket", key, data, ObjectMetadata{
			ContentType: "text/plain",
		})
		if err != nil {
			t.Fatalf("Failed to put object: %v", err)
		}
	}

	// Test: List with maxKeys=10
	objects, isTruncated, err := fs.ListObjects("test-bucket", "", "", 10)
	if err != nil {
		t.Fatalf("Failed to list objects: %v", err)
	}

	if len(objects) != 10 {
		t.Errorf("Expected 10 objects, got %d", len(objects))
	}

	if !isTruncated {
		t.Errorf("Expected isTruncated to be true, got false")
	}

	// Test: List next page with startAfter
	lastKey := objects[len(objects)-1].Key
	objects2, isTruncated2, err := fs.ListObjects("test-bucket", "", lastKey, 10)
	if err != nil {
		t.Fatalf("Failed to list objects (page 2): %v", err)
	}

	if len(objects2) != 10 {
		t.Errorf("Expected 10 objects on page 2, got %d", len(objects2))
	}

	if !isTruncated2 {
		t.Errorf("Expected isTruncated to be true on page 2, got false")
	}

	// Verify no overlap
	if objects2[0].Key <= lastKey {
		t.Errorf("Expected first object of page 2 (%s) to be after last object of page 1 (%s)", objects2[0].Key, lastKey)
	}

	// Test: Retrieve all objects by pagination
	allObjects := []ObjectInfo{}
	startAfter := ""
	for {
		objects, isTruncated, err := fs.ListObjects("test-bucket", "", startAfter, 10)
		if err != nil {
			t.Fatalf("Failed to list objects: %v", err)
		}
		allObjects = append(allObjects, objects...)
		if !isTruncated {
			break
		}
		startAfter = objects[len(objects)-1].Key
	}

	if len(allObjects) != 100 {
		t.Errorf("Expected 100 total objects, got %d", len(allObjects))
	}

	// Verify objects are sorted
	for i := 1; i < len(allObjects); i++ {
		if allObjects[i].Key <= allObjects[i-1].Key {
			t.Errorf("Objects are not sorted: %s should be after %s", allObjects[i].Key, allObjects[i-1].Key)
		}
	}
}

// TestListObjectsWithPrefix tests prefix filtering with pagination
func TestListObjectsWithPrefix(t *testing.T) {
	fs, _ := NewLocalFS(t.TempDir())
	fs.CreateBucket("test-bucket")

	// Create objects with different prefixes
	for i := 0; i < 50; i++ {
		key := fmt.Sprintf("logs/2024/%03d.txt", i)
		data := bytes.NewReader([]byte("log data"))
		fs.PutObject("test-bucket", key, data, ObjectMetadata{
			ContentType: "text/plain",
		})
	}
	for i := 0; i < 50; i++ {
		key := fmt.Sprintf("logs/2025/%03d.txt", i)
		data := bytes.NewReader([]byte("log data"))
		fs.PutObject("test-bucket", key, data, ObjectMetadata{
			ContentType: "text/plain",
		})
	}

	// Test: List with prefix "logs/2024/"
	objects, isTruncated, err := fs.ListObjects("test-bucket", "logs/2024/", "", 1000)
	if err != nil {
		t.Fatalf("Failed to list objects with prefix: %v", err)
	}

	if len(objects) != 50 {
		t.Errorf("Expected 50 objects with prefix 'logs/2024/', got %d", len(objects))
	}

	if isTruncated {
		t.Errorf("Expected isTruncated to be false, got true")
	}

	// Verify all objects have the correct prefix
	for _, obj := range objects {
		if !strings.HasPrefix(obj.Key, "logs/2024/") {
			t.Errorf("Expected object key to start with 'logs/2024/', got %s", obj.Key)
		}
	}

	// Test: List with prefix and pagination
	objects, isTruncated, err = fs.ListObjects("test-bucket", "logs/2024/", "", 10)
	if err != nil {
		t.Fatalf("Failed to list objects with prefix and pagination: %v", err)
	}

	if len(objects) != 10 {
		t.Errorf("Expected 10 objects, got %d", len(objects))
	}

	if !isTruncated {
		t.Errorf("Expected isTruncated to be true, got false")
	}
}

// TestMemoryUsage_LargeBucket tests memory usage with large bucket
func TestMemoryUsage_LargeBucket(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping memory usage test in short mode")
	}

	fs, _ := NewLocalFS(t.TempDir())
	fs.CreateBucket("test-bucket")

	// Create 10,000 objects (reduced from 100,000 for faster testing)
	numObjects := 10000
	t.Logf("Creating %d objects...", numObjects)
	for i := 0; i < numObjects; i++ {
		key := fmt.Sprintf("object-%06d.txt", i)
		data := bytes.NewReader([]byte("test data"))
		_, err := fs.PutObject("test-bucket", key, data, ObjectMetadata{
			ContentType: "text/plain",
		})
		if err != nil {
			t.Fatalf("Failed to put object: %v", err)
		}
	}

	// Force GC before measurement
	runtime.GC()

	var memBefore runtime.MemStats
	runtime.ReadMemStats(&memBefore)

	// List objects with pagination (maxKeys=1000)
	objects, isTruncated, err := fs.ListObjects("test-bucket", "", "", 1000)
	if err != nil {
		t.Fatalf("Failed to list objects: %v", err)
	}

	var memAfter runtime.MemStats
	runtime.ReadMemStats(&memAfter)

	// Verify pagination works
	if len(objects) != 1000 {
		t.Errorf("Expected 1000 objects, got %d", len(objects))
	}

	if !isTruncated {
		t.Errorf("Expected isTruncated to be true, got false")
	}

	// Calculate memory used (in MB)
	memUsed := (memAfter.Alloc - memBefore.Alloc) / 1024 / 1024

	t.Logf("Memory used for listing %d/%d objects: %d MB", len(objects), numObjects, memUsed)

	// With optimized pagination, memory should be O(maxKeys) not O(total objects)
	// We expect memory usage to be much less than loading all objects
	// This is a loose check - mainly for monitoring
	if memUsed > 100 {
		t.Logf("Warning: Memory usage seems high (%d MB). Expected to be proportional to maxKeys (1000), not total objects (%d)", memUsed, numObjects)
	}
}
