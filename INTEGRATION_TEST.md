# Integration Testing Guide

This guide explains how to run integration tests for the massive-storage project with both LocalFS and Distributed (FoundationDB + SeaweedFS) backends.

## Overview

The integration tests are designed to verify that the S3-compatible API works correctly with different storage backends:

1. **LocalFS Mode**: Uses local filesystem for both metadata and blob storage
2. **Distributed Mode**: Uses FoundationDB for metadata and SeaweedFS for blob storage

## Prerequisites

### For LocalFS Tests (Always Available)

- Go 1.21 or later
- No external dependencies required

### For Distributed Tests (Optional)

- Docker and Docker Compose
- FoundationDB client libraries (if running tests outside Docker)
- At least 4GB of available RAM for Docker containers

## Running Tests

### Quick Start: LocalFS Tests Only

The simplest way to run integration tests is with LocalFS backend only:

```bash
make test-integration-local
```

This runs all integration tests using the local filesystem backend.

### Full Integration Tests (LocalFS + Distributed)

To run tests against both backends:

```bash
make test-integration
```

This will:
1. Run LocalFS integration tests
2. Start FoundationDB and SeaweedFS using Docker Compose
3. Run Distributed integration tests
4. Stop and clean up Docker containers

### Manual Distributed Testing

If you want more control over the test infrastructure:

#### Step 1: Start Test Infrastructure

```bash
make up-test-stack
```

This starts:
- FoundationDB on port 4500
- SeaweedFS Master on port 9333
- SeaweedFS Volume on port 8080

#### Step 2: Setup FoundationDB Cluster File

For tests running on the host (outside Docker), you need to extract the FDB cluster file:

```bash
# Create directory for FDB config
sudo mkdir -p /etc/foundationdb

# Copy cluster file from container
docker cp massive-storage-fdb:/etc/foundationdb/fdb.cluster /tmp/fdb.cluster

# Update the cluster file to use localhost instead of container hostname
sed 's/foundationdb:4500/127.0.0.1:4500/' /tmp/fdb.cluster | sudo tee /etc/foundationdb/fdb.cluster

# Verify the cluster file
cat /etc/foundationdb/fdb.cluster
```

The cluster file should look like:
```
docker:docker@127.0.0.1:4500
```

#### Step 3: Run Distributed Tests

```bash
make test-integration-distributed
```

Or run specific tests:

```bash
# Test basic operations
FDB_CLUSTER_FILE=/etc/foundationdb/fdb.cluster \
SEAWEEDFS_MASTER_URL=http://localhost:9333 \
go test -v -tags=integration ./pkg/integration -run TestStorageBackends/distributed

# Test multipart upload
FDB_CLUSTER_FILE=/etc/foundationdb/fdb.cluster \
SEAWEEDFS_MASTER_URL=http://localhost:9333 \
go test -v -tags=integration ./pkg/integration -run TestMultipartUpload/distributed
```

#### Step 4: Stop Test Infrastructure

```bash
make down-test-stack
```

## Test Structure

### Test Files

- `pkg/integration/integration_test.go`: Original MinIO SDK integration tests (LocalFS)
- `pkg/integration/distributed_test.go`: Parameterized tests for both LocalFS and Distributed backends

### Test Scenarios

Both backends are tested with the following scenarios:

1. **Basic Operations**
   - CreateBucket
   - BucketExists
   - ListBuckets
   - PutObject
   - GetObject
   - HeadObject
   - ListObjectsV2 (with and without prefix)
   - DeleteObject
   - DeleteBucket

2. **Multipart Upload**
   - InitiateMultipartUpload
   - UploadPart (3 parts × 5MB each)
   - CompleteMultipartUpload
   - Object verification after completion

## Troubleshooting

### FoundationDB Connection Issues

If you see errors like "Could not connect to cluster":

1. Verify FDB is running:
   ```bash
   docker-compose -f docker-compose.test.yml ps
   ```

2. Check the cluster file:
   ```bash
   cat /etc/foundationdb/fdb.cluster
   ```

3. Test FDB connection from the container:
   ```bash
   docker exec massive-storage-fdb fdbcli --exec "status"
   ```

4. Ensure the cluster file on host matches the container configuration

### SeaweedFS Connection Issues

If you see errors connecting to SeaweedFS:

1. Verify SeaweedFS is running:
   ```bash
   curl http://localhost:9333/cluster/status
   ```

2. Check volume server:
   ```bash
   curl http://localhost:8080/status
   ```

3. Verify the master URL is correct:
   ```bash
   echo $SEAWEEDFS_MASTER_URL
   ```

### Tests Skipped

If distributed tests are skipped with a message like "Skipping distributed test", it means:

1. FoundationDB or SeaweedFS is not accessible
2. Environment variables are not set correctly
3. The cluster file is missing or invalid

Run with verbose output to see the exact error:

```bash
go test -v -tags=integration ./pkg/integration -run TestStorageBackends/distributed
```

## CI/CD Integration

For CI/CD pipelines, you can use Docker-in-Docker or run tests in separate stages:

### GitHub Actions Example

```yaml
jobs:
  test-localfs:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v3
      - uses: actions/setup-go@v4
        with:
          go-version: '1.21'
      - run: make test-integration-local

  test-distributed:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v3
      - uses: actions/setup-go@v4
        with:
          go-version: '1.21'
      - run: make up-test-stack
      - run: sleep 10  # Wait for services
      - run: |
          docker cp massive-storage-fdb:/etc/foundationdb/fdb.cluster /tmp/fdb.cluster
          sed 's/foundationdb:4500/127.0.0.1:4500/' /tmp/fdb.cluster > /tmp/fdb.cluster.fixed
          sudo mkdir -p /etc/foundationdb
          sudo cp /tmp/fdb.cluster.fixed /etc/foundationdb/fdb.cluster
      - run: make test-integration-distributed
      - run: make down-test-stack
        if: always()
```

## Development Tips

### Running Individual Test Cases

You can run specific test cases using the `-run` flag:

```bash
# Run only CreateBucket test
go test -v -tags=integration ./pkg/integration -run TestStorageBackends/localfs/CreateBucket

# Run only multipart upload tests
go test -v -tags=integration ./pkg/integration -run TestMultipartUpload
```

### Debugging Failed Tests

1. Keep the test infrastructure running:
   ```bash
   make up-test-stack
   # Don't run down-test-stack
   ```

2. Inspect the state manually:
   ```bash
   # Check FDB status
   docker exec massive-storage-fdb fdbcli --exec "status"

   # Check SeaweedFS volumes
   curl http://localhost:9333/dir/status
   ```

3. Run tests with extra logging:
   ```bash
   go test -v -tags=integration ./pkg/integration -run TestStorageBackends/distributed -test.v
   ```

## Performance Considerations

The distributed tests may take longer than LocalFS tests due to:

- Docker container startup time (~10 seconds)
- Network latency between containers
- FoundationDB initialization
- SeaweedFS volume allocation

Typical execution times:
- LocalFS tests: 1-2 seconds
- Distributed tests: 10-15 seconds (including infrastructure startup)

## Next Steps

After verifying integration tests pass:

1. Review test coverage with `go test -cover`
2. Add more test scenarios for edge cases
3. Implement versioning tests
4. Add performance benchmarks
5. Test garbage collection and cleanup operations

For more details on the architecture, see [issues/018-cloud-scale-architecture.md](issues/018-cloud-scale-architecture.md).
