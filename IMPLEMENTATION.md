# Cloud-Scale Architecture Implementation

This document describes the implementation of the cloud-scale architecture based on [issues/018-cloud-scale-architecture.md](issues/018-cloud-scale-architecture.md).

## Overview

The implementation provides a pluggable storage architecture that supports two modes:

1. **Local Mode**: Uses local filesystem for both metadata and blob storage (default)
2. **Distributed Mode**: Uses FoundationDB for metadata and SeaweedFS for blob storage

## Architecture

### Components

```
┌─────────────────────┐
│   S3 API Handler    │
└──────────┬──────────┘
           │
           ▼
┌─────────────────────┐
│  Storage Adapter    │
└──────────┬──────────┘
           │
      ┌────┴────┐
      ▼         ▼
┌──────────┐ ┌──────────┐
│MetaStore │ │BlobStore │
└────┬─────┘ └────┬─────┘
     │            │
  ┌──┴──┐      ┌──┴──┐
  ▼     ▼      ▼     ▼
┌───┐ ┌───┐  ┌───┐ ┌────┐
│FDB│ │FS │  │FS │ │SWFS│
└───┘ └───┘  └───┘ └────┘
```

### Key Interfaces

#### MetaStore Interface
Located in `pkg/storage/meta/interface.go`:
- Manages bucket metadata
- Stores object metadata (versioning, ETag, size, etc.)
- Handles multipart upload sessions
- Implements versioning and listing operations

#### BlobStore Interface
Located in `pkg/storage/blob/interface.go`:
- Stores and retrieves blob data
- Supports range requests
- Provides HEAD operations for metadata

### Implementations

#### 1. LocalFS MetaStore (`pkg/storage/meta/localfs.go`)
- Stores metadata as JSON files in local filesystem
- Directory structure:
  ```
  <datadir>/meta/
  ├── <bucket>/
  │   ├── .bucket.json
  │   ├── .versioning
  │   ├── objects/
  │   │   └── <key>.metadata.json
  │   ├── versions/
  │   │   └── <key>/<versionID>.json
  │   └── uploads/
  │       └── <uploadID>/session.json
  ```

#### 2. LocalFS BlobStore (`pkg/storage/blob/localfs.go`)
- Uses content-addressable storage (hash-based sharding)
- Directory structure:
  ```
  <datadir>/blobs/
  └── <first-2-chars-of-hash>/
      └── <full-hash>
  ```
- Automatic deduplication based on content hash

#### 3. FoundationDB MetaStore (`pkg/storage/meta/fdb.go`)
- Implements key design from the architecture document
- Key spaces:
  - `("bucket", bucket)`: Bucket metadata
  - `("obj", bucket, prefixHash, key)`: Object summary
  - `("ver", bucket, prefixHash, key, versionID)`: Version metadata
  - `("latest", bucket, prefixHash, key)`: Latest version pointer
  - `("mpu", bucket, prefixHash, key, uploadID, [partNumber])`: Multipart upload
  - `("gc", bucket, prefixHash, key, kind, id)`: GC queue

- Uses FNV-1a hash for key distribution (configurable bits)
- Supports versioning and multipart uploads

#### 4. SeaweedFS BlobStore (`pkg/storage/blob/seaweedfs.go`)
- Uses SeaweedFS File Server API
- Blob locator format: `<fid>@<volumeURL>`
- Operations:
  - Assign FID from master server
  - Upload to volume server
  - Retrieve using FID and volume URL
  - Support for range requests

## Configuration

### Environment Variables

```bash
# Storage mode
export STORAGE_MODE=local              # "local" or "distributed"

# Local mode settings
export DATA_DIR=./data

# Distributed mode settings
export FDB_CLUSTER_FILE=/etc/foundationdb/fdb.cluster
export FDB_API_VERSION=710
export SEAWEEDFS_MASTER_URL=http://localhost:9333
export SEAWEEDFS_FILER_URL=http://localhost:8888  # optional

# Common settings
export LISTEN_ADDR=:8080
export ACCESS_KEY=your-access-key
export SECRET_KEY=your-secret-key
export ENABLE_AUTH=true
export MAX_OBJECT_SIZE=5368709120  # 5GB
```

### Configuration File (config.json)

```json
{
  "dataDir": "./data",
  "listenAddr": ":8080",
  "accessKey": "your-access-key",
  "secretKey": "your-secret-key",
  "enableAuth": true,
  "maxObjectSize": 5368709120,
  "storageMode": "local",
  "foundationDB": {
    "clusterFile": "/etc/foundationdb/fdb.cluster",
    "apiVersion": 710
  },
  "seaweedFS": {
    "masterURL": "http://localhost:9333",
    "filerURL": "http://localhost:8888"
  }
}
```

## Building

### Local Mode (No external dependencies)

```bash
go build ./cmd/massive-storage
```

### Distributed Mode (Requires FoundationDB client library)

1. Install FoundationDB client library:
   ```bash
   # Ubuntu/Debian
   wget https://github.com/apple/foundationdb/releases/download/7.1.0/foundationdb-clients_7.1.0-1_amd64.deb
   sudo dpkg -i foundationdb-clients_7.1.0-1_amd64.deb

   # macOS
   brew install foundationdb
   ```

2. Build:
   ```bash
   go build ./cmd/massive-storage
   ```

## Running

### Local Mode

```bash
# Start server with local filesystem storage
./massive-storage server \
  --storage-mode=local \
  --data-dir=./data \
  --listen=:8080
```

### Distributed Mode

1. Start FoundationDB cluster (see [FoundationDB documentation](https://apple.github.io/foundationdb/))

2. Start SeaweedFS:
   ```bash
   # Start master server
   weed master

   # Start volume server
   weed volume -dir=/tmp/seaweedfs -max=5
   ```

3. Start massive-storage:
   ```bash
   ./massive-storage server \
     --storage-mode=distributed \
     --listen=:8080
   ```

## Key Design Details (FoundationDB)

### Prefix Hash Calculation

- Uses FNV-1a hash algorithm
- Configurable bit width (default: 8 bits = 256 shards)
- Format: lowercase hex (e.g., "p0", "p1", ..., "pff")

### Bucket Metadata

```json
{
  "versioning": "Enabled",
  "hashSettings": [
    {
      "gen": 1,
      "bits": 8,
      "active": true,
      "since": "2024-02-01T12:00:00Z"
    }
  ],
  "createdAt": "2024-02-01T12:00:00Z"
}
```

### Version Metadata

```json
{
  "blobLocator": "fid123@volumeserver:8080",
  "etag": "abc123",
  "size": 4194304,
  "contentType": "image/jpeg",
  "userMeta": {
    "x-amz-meta-color": "blue"
  },
  "deleteMarker": false,
  "createdAt": "2024-02-01T12:00:00Z"
}
```

## Testing

### Unit Tests

```bash
# Test local implementations
go test ./pkg/storage/blob/
go test ./pkg/storage/meta/

# Test storage adapter
go test ./pkg/storage/
```

### Integration Tests

The project includes comprehensive integration tests that run against both LocalFS and Distributed backends.

#### Quick Start

```bash
# Run all tests (unit + integration with LocalFS)
make test

# Run only LocalFS integration tests
make test-integration-local

# Run full integration tests (LocalFS + Distributed)
make test-integration
```

#### Test Infrastructure

For distributed integration tests, Docker Compose is used to set up:
- FoundationDB 7.1.27
- SeaweedFS Master
- SeaweedFS Volume Server

```bash
# Start test infrastructure
make up-test-stack

# Run distributed tests manually
make test-integration-distributed

# Stop test infrastructure
make down-test-stack
```

#### Test Coverage

Both backends are tested with identical test scenarios:

1. **Basic Operations** (`TestStorageBackends`)
   - Bucket lifecycle (create, list, exists, delete)
   - Object operations (put, get, head, delete)
   - ListObjectsV2 with prefix filtering
   - Error handling (bucket not empty, object not found)

2. **Multipart Upload** (`TestMultipartUpload`)
   - Initiate multipart upload
   - Upload multiple parts (3 parts × 5MB each)
   - Complete multipart upload
   - Verify combined object integrity

#### Test Files

- `pkg/integration/integration_test.go`: Original MinIO SDK tests (LocalFS only)
- `pkg/integration/distributed_test.go`: Parameterized tests for both backends

For detailed instructions, see [INTEGRATION_TEST.md](INTEGRATION_TEST.md).

## Limitations and Future Work

### Current Implementation

- ✅ FoundationDB MetaStore: Complete implementation including multipart upload with ver-part manifest
- ✅ SeaweedFS BlobStore: Complete implementation
- ✅ LocalFS adapters: Full implementation with versioning support
- ✅ Integration tests: Comprehensive tests for both LocalFS and Distributed modes

### Future Enhancements

1. **GC implementation** for blob cleanup based on the `gc` keyspace
2. **Hash settings migration** for dynamic resharding when scaling
3. **CommonPrefixes optimization** using dedicated index for faster delimiter queries
4. **Caching layer** for frequently accessed metadata
5. **Metrics and monitoring** for distributed mode (Prometheus/Grafana)
6. **Backup and restore** utilities for FoundationDB data
7. **Migration tool** for moving data from LocalFS to Distributed mode
8. **Range GET optimization** for multipart objects using ver-part manifest streaming
9. **Lifecycle policies** for automatic object expiration and storage class transitions

## Performance Considerations

### FoundationDB

- Transaction size limit: 10MB
- Uses streaming for large list operations
- Snapshot reads for non-conflicting operations
- Key distribution via prefix hashing

### SeaweedFS

- Parallel uploads for multipart
- Direct volume server access (no Filer for blob storage)
- Automatic replication (configured in SeaweedFS)

### Local Mode

- Content-addressable storage for deduplication
- Efficient for small to medium scale deployments
- No external dependencies

## Migration Path

To migrate from local to distributed mode:

1. Export metadata and blobs from local storage
2. Set up FoundationDB and SeaweedFS
3. Import metadata to FoundationDB
4. Upload blobs to SeaweedFS
5. Update configuration to distributed mode
6. Restart service

A migration tool will be provided in a future release.

## References

- [Design Document](issues/018-cloud-scale-architecture.md)
- [FoundationDB Documentation](https://apple.github.io/foundationdb/)
- [SeaweedFS Documentation](https://github.com/seaweedfs/seaweedfs)
