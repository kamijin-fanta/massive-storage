# Massive Storage

> **⚠️ Warning / 警告**
>
> **English:**
> - This project is experimental and **NOT intended for production use**.
> - Breaking changes **WILL occur** between versions without notice.
>
> **日本語:**
> - このプロジェクトは実験的なものであり、**本番環境での使用を想定していません**。
> - バージョン間で**互換性が壊れる変更が発生します**。

A cloud-scale S3-compatible object storage service with pluggable backend architecture.

## Features

- ✅ **S3-Compatible API**: Works with standard S3 clients (AWS SDK, MinIO SDK, s3cmd, etc.)
- ✅ **Pluggable Architecture**: Switch between LocalFS and Distributed backends
- ✅ **Object Versioning**: Full support for S3 object versioning
- ✅ **Multipart Upload**: Efficient large object uploads
- ✅ **Range Requests**: Partial object retrieval
- ✅ **AWS Signature V4**: Secure authentication

## Storage Modes

### Local Mode (Default)

- Uses local filesystem for metadata and blob storage
- Perfect for development and small-scale deployments
- No external dependencies

### Distributed Mode

- **TiKV** for metadata (distributed KV store, horizontal scaling, ACID transactions)
- **SeaweedFS** for blob storage (distributed, high-performance)
- Designed for cloud-scale deployments

## Quick Start

### Installation

```bash
# Clone the repository
git clone https://github.com/kamijin-fanta/massive-storage
cd massive-storage

# Build
make build
```

### Run Locally

```bash
# Start server in local mode
make run-dev
```

The server will start on `http://localhost:8080`.

### Test with AWS CLI

```bash
# Configure AWS CLI (use any credentials for local dev mode)
aws configure set aws_access_key_id test
aws configure set aws_secret_access_key test

# Create a bucket
aws --endpoint-url http://localhost:8080 s3 mb s3://my-bucket

# Upload a file
aws --endpoint-url http://localhost:8080 s3 cp file.txt s3://my-bucket/

# List objects
aws --endpoint-url http://localhost:8080 s3 ls s3://my-bucket/

# Download a file
aws --endpoint-url http://localhost:8080 s3 cp s3://my-bucket/file.txt downloaded.txt
```

## Testing

### Run Unit Tests

```bash
make test-unit
```

### Run Integration Tests

```bash
# LocalFS integration tests (no external dependencies)
make test-integration-local

# Full integration tests (includes TiKV + SeaweedFS)
make test-integration
```

For more details, see [docs/INTEGRATION_TEST.md](docs/INTEGRATION_TEST.md).

## Configuration

### Environment Variables

```bash
# Storage mode
export STORAGE_MODE=local              # "local" or "distributed"

# Local mode
export DATA_DIR=./data

# Distributed mode (when STORAGE_MODE=distributed)
export TIKV_PD_ADDRS=127.0.0.1:2379
export SEAWEEDFS_MASTER_URL=http://localhost:9333

# Server settings
export LISTEN_ADDR=:8080
export ACCESS_KEY=your-access-key
export SECRET_KEY=your-secret-key
export ENABLE_AUTH=true
```

For detailed configuration options, see [docs/IMPLEMENTATION.md](docs/IMPLEMENTATION.md).

## Architecture

```
┌─────────────────────┐
│   S3 API Handler    │  ← AWS Signature V4
└──────────┬──────────┘
           │
           ▼
┌─────────────────────┐
│  Storage Adapter    │  ← Unified interface
└──────────┬──────────┘
           │
      ┌────┴────┐
      ▼         ▼
┌──────────┐ ┌──────────┐
│MetaStore │ │BlobStore │  ← Pluggable backends
└────┬─────┘ └────┬─────┘
     │            │
  ┌──┴──┐      ┌──┴──┐
  ▼     ▼      ▼     ▼
┌────┐ ┌───┐  ┌───┐ ┌────┐
│TiKV│ │FS │  │FS │ │SWFS│
└────┘ └───┘  └───┘ └────┘
```

For detailed architecture documentation, see:

- [Design Document](issues/018-cloud-scale-architecture.md)
- [Implementation Guide](docs/IMPLEMENTATION.md)

## Supported Operations

### Bucket Operations

- CreateBucket
- DeleteBucket
- ListBuckets
- HeadBucket
- PutBucketVersioning
- GetBucketVersioning

### Object Operations

- PutObject
- GetObject
- HeadObject
- DeleteObject
- CopyObject
- ListObjectsV2
- ListObjectVersions

### Multipart Upload

- CreateMultipartUpload
- UploadPart
- CompleteMultipartUpload
- AbortMultipartUpload
- ListParts

## Development

### Project Structure

```
.
├── cmd/massive-storage/     # Main application
├── pkg/
│   ├── s3/                  # S3 API handlers
│   ├── storage/             # Storage abstraction layer
│   │   ├── meta/            # Metadata stores (LocalFS, TiKV)
│   │   └── blob/            # Blob stores (LocalFS, SeaweedFS)
│   ├── integration/         # Integration tests
│   └── config/              # Configuration management
├── docs/                    # Documentation
├── issues/                  # Design documents
├── docker-compose.test.yml  # Test infrastructure
└── Makefile                 # Build and test automation
```

### Contributing

1. Fork the repository
2. Create a feature branch
3. Make your changes
4. Run tests: `make test-integration`
5. Submit a pull request

## Performance

### LocalFS Mode

- Suitable for: Development, testing, small deployments
- Throughput: Limited by local disk I/O
- Scalability: Vertical scaling only

### Distributed Mode

- Suitable for: Production, cloud-scale deployments
- Throughput: Horizontal scaling with SeaweedFS volume servers
- Scalability: Designed for billions of objects
- Metadata: TiKV with automatic region splitting and load balancing
- Blob storage: SeaweedFS with automatic replication

## References

- [TiKV](https://tikv.org/)
- [SeaweedFS](https://github.com/seaweedfs/seaweedfs)
- [AWS S3 API Reference](https://docs.aws.amazon.com/AmazonS3/latest/API/)
