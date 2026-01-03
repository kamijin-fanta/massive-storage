# Architecture

This document describes the architectural design of Massive Storage, an S3-compatible object storage service with a pluggable backend architecture.

## Table of Contents

- [Overview](#overview)
- [Design Principles](#design-principles)
- [System Architecture](#system-architecture)
- [Component Design](#component-design)
- [Storage Backends](#storage-backends)
- [Data Flow](#data-flow)
- [Scalability](#scalability)
- [Security](#security)

## Overview

Massive Storage is designed as a cloud-scale object storage service that provides S3-compatible APIs while supporting multiple backend storage systems. The architecture follows a layered design with clear separation of concerns between the API layer, storage abstraction layer, and backend implementations.

## Design Principles

1. **Pluggable Architecture**: Support multiple metadata and blob storage backends
2. **S3 Compatibility**: Full compatibility with AWS S3 API for seamless integration
3. **Horizontal Scalability**: Scale out by adding more storage nodes
4. **High Availability**: Distributed backends with built-in replication
5. **Performance**: Efficient storage and retrieval of objects from bytes to terabytes
6. **Separation of Concerns**: Metadata and blob storage are independent

## System Architecture

```
┌─────────────────────────────────────────────────────────────┐
│                        Client Layer                          │
│  (AWS SDK, MinIO SDK, s3cmd, curl, browser, etc.)          │
└────────────────────────┬────────────────────────────────────┘
                         │
                         │ HTTP/HTTPS
                         │
┌────────────────────────▼────────────────────────────────────┐
│                      S3 API Layer                            │
│                                                               │
│  ┌─────────────┐  ┌──────────────┐  ┌─────────────────┐   │
│  │   Bucket    │  │    Object    │  │   Multipart     │   │
│  │  Operations │  │  Operations  │  │     Upload      │   │
│  └─────────────┘  └──────────────┘  └─────────────────┘   │
│                                                               │
│  ┌───────────────────────────────────────────────────────┐  │
│  │        AWS Signature V4 Authentication                 │  │
│  └───────────────────────────────────────────────────────┘  │
└────────────────────────┬────────────────────────────────────┘
                         │
                         │
┌────────────────────────▼────────────────────────────────────┐
│                  Storage Adapter Layer                       │
│                                                               │
│  ┌───────────────────────────────────────────────────────┐  │
│  │           Unified Storage Interface                    │  │
│  │  (abstraction over different backend combinations)    │  │
│  └───────────────────────────────────────────────────────┘  │
└────────┬───────────────────────────────┬────────────────────┘
         │                               │
         │                               │
┌────────▼────────┐            ┌─────────▼─────────┐
│   MetaStore     │            │    BlobStore      │
│   Interface     │            │    Interface      │
└────────┬────────┘            └─────────┬─────────┘
         │                               │
    ┌────┴────┐                    ┌─────┴─────┐
    ▼         ▼                    ▼           ▼
┌────────┐ ┌──────┐           ┌──────┐   ┌──────────┐
│ TiKV   │ │Local │           │Local │   │SeaweedFS │
│MetaDB  │ │ FS   │           │ FS   │   │ Cluster  │
└────────┘ └──────┘           └──────┘   └──────────┘
```

## Component Design

### 1. S3 API Layer (`pkg/s3/`)

**Responsibilities**:
- Handle HTTP requests and responses
- Parse S3 API requests (path-style and virtual-hosted-style)
- Implement AWS Signature V4 authentication
- Convert S3 operations to storage adapter calls
- Generate XML responses according to S3 specification

**Key Components**:
- `Handler`: Main HTTP handler that routes requests
- `Auth`: AWS Signature V4 authentication and authorization
- `Bucket Operations`: CreateBucket, DeleteBucket, ListBuckets, etc.
- `Object Operations`: PutObject, GetObject, DeleteObject, etc.
- `Multipart Upload`: CreateMultipartUpload, UploadPart, CompleteMultipartUpload

### 2. Storage Adapter Layer (`pkg/storage/`)

**Responsibilities**:
- Provide unified interface for different backend combinations
- Coordinate between metadata and blob stores
- Handle object versioning logic
- Implement multipart upload workflow
- Ensure consistency between metadata and blob operations

**Key Components**:
- `Storage`: Main interface for storage operations
- `StorageAdapter`: Implementation that coordinates MetaStore and BlobStore
- `Backend`: Configuration and initialization of storage backends

### 3. Metadata Store (`pkg/storage/meta/`)

**Responsibilities**:
- Store bucket metadata (name, creation time, versioning status)
- Store object metadata (key, version, size, ETag, content-type, etc.)
- Support versioning (maintain multiple versions of objects)
- Handle multipart upload state
- Provide transactional operations for consistency

**Implementations**:

#### LocalFS MetaStore
- Uses JSON files in the local filesystem
- Suitable for development and single-node deployments
- Simple file-based locking for concurrency

#### TiKV MetaStore
- Uses TiKV distributed transactional KV store
- Provides ACID transactions across distributed nodes
- Automatic sharding and rebalancing
- High availability with Raft replication
- Suitable for production cloud-scale deployments

**Data Model**:
```
Buckets:
  Key: /buckets/{bucket-name}
  Value: BucketMetadata JSON

Objects:
  Key: /buckets/{bucket}/objects/{key}/versions/{version-id}
  Value: ObjectMetadata JSON

Multipart Uploads:
  Key: /buckets/{bucket}/uploads/{upload-id}
  Value: MultipartUploadMetadata JSON
```

### 4. Blob Store (`pkg/storage/blob/`)

**Responsibilities**:
- Store and retrieve actual object data
- Support range requests for partial reads
- Handle large objects efficiently
- Provide data durability and availability

**Implementations**:

#### LocalFS BlobStore
- Stores blobs as files in the local filesystem
- Content-addressable storage using hash-based paths
- Suitable for development and single-node deployments

#### SeaweedFS BlobStore
- Uses SeaweedFS distributed blob storage
- Automatic replication and load balancing
- Efficient storage with deduplication
- Suitable for production cloud-scale deployments

**Data Organization**:
```
Content-Addressable Storage:
  Path: /blobs/{hash-prefix}/{hash}

  Example: /blobs/ab/abcdef123456...
```

## Storage Backends

### Local Mode

```
┌──────────────────────┐
│  Storage Adapter     │
└───────┬──────────────┘
        │
   ┌────┴─────┐
   ▼          ▼
┌──────┐  ┌──────┐
│ FS   │  │ FS   │
│Meta  │  │Blob  │
└──────┘  └──────┘
```

**Characteristics**:
- Single machine deployment
- No external dependencies
- File-based storage
- Simple and fast for development
- Limited scalability

**Use Cases**:
- Development and testing
- Small-scale deployments
- Edge computing scenarios
- Backup and archival

### Distributed Mode

```
┌──────────────────────┐
│  Storage Adapter     │
└───────┬──────────────┘
        │
   ┌────┴─────┐
   ▼          ▼
┌──────┐  ┌──────────┐
│TiKV  │  │SeaweedFS │
│Meta  │  │  Blob    │
└──┬───┘  └────┬─────┘
   │           │
   │           │
┌──▼───────────▼──────┐
│  Distributed        │
│  Infrastructure     │
│                     │
│  - TiKV Cluster     │
│  - SeaweedFS Nodes  │
└─────────────────────┘
```

**Characteristics**:
- Distributed across multiple nodes
- Horizontal scalability
- High availability with replication
- ACID transactions for metadata
- Suitable for cloud-scale deployments

**Use Cases**:
- Production deployments
- Cloud-scale object storage
- Multi-region deployments
- High-availability requirements

## Data Flow

### Put Object Flow

```
1. Client → S3 API: PUT /bucket/key
2. S3 API → Auth: Verify signature
3. S3 API → Storage Adapter: PutObject(bucket, key, data)
4. Storage Adapter → BlobStore: Store blob data → blob-id
5. Storage Adapter → MetaStore: Store metadata with blob-id
6. Storage Adapter → S3 API: Success
7. S3 API → Client: 200 OK with ETag
```

### Get Object Flow

```
1. Client → S3 API: GET /bucket/key
2. S3 API → Auth: Verify signature
3. S3 API → Storage Adapter: GetObject(bucket, key)
4. Storage Adapter → MetaStore: Get object metadata → blob-id
5. Storage Adapter → BlobStore: Retrieve blob data by blob-id
6. Storage Adapter → S3 API: Return metadata + data
7. S3 API → Client: 200 OK with object data
```

### Multipart Upload Flow

```
1. Client → S3 API: POST /bucket/key?uploads
2. S3 API → Storage Adapter: CreateMultipartUpload(bucket, key)
3. Storage Adapter → MetaStore: Create upload session → upload-id
4. Storage Adapter → S3 API: Return upload-id

5. Client → S3 API: PUT /bucket/key?uploadId=X&partNumber=1
6. S3 API → Storage Adapter: UploadPart(upload-id, part-num, data)
7. Storage Adapter → BlobStore: Store part data → part-blob-id
8. Storage Adapter → MetaStore: Record part metadata
9. Repeat steps 5-8 for all parts

10. Client → S3 API: POST /bucket/key?uploadId=X (with part list)
11. S3 API → Storage Adapter: CompleteMultipartUpload(upload-id, parts)
12. Storage Adapter → BlobStore: Combine parts → final-blob-id
13. Storage Adapter → MetaStore: Create final object metadata
14. Storage Adapter → MetaStore: Cleanup upload session
15. Storage Adapter → S3 API: Success
16. S3 API → Client: 200 OK with ETag
```

## Scalability

### Horizontal Scaling

#### Metadata Scaling (TiKV)
- TiKV automatically shards data across regions
- Each region is replicated using Raft protocol
- PD (Placement Driver) handles region balancing
- Add TiKV nodes to increase capacity
- No manual sharding required

#### Blob Storage Scaling (SeaweedFS)
- Add more volume servers to increase capacity
- Master server coordinates volume assignments
- Automatic replication across volume servers
- Load balancing through master server

#### API Server Scaling
- Stateless S3 API servers
- Deploy multiple instances behind a load balancer
- Each instance can handle requests independently

### Vertical Scaling

- Increase resources (CPU, memory, disk) per node
- Suitable for local mode deployments
- Limited by single machine capacity

## Security

### Authentication

- AWS Signature V4 implementation
- Access key and secret key based authentication
- Optional anonymous access for development
- Request signing validation

### Authorization

- Bucket-level access control
- Future: IAM-style policies

### Data Security

- HTTPS support (configured at reverse proxy level)
- Secure credential storage
- Content integrity verification using ETags

### Network Security

- Isolated backend networks
- TiKV and SeaweedFS can run in private networks
- Only S3 API endpoints exposed to clients

## Performance Considerations

### Caching

- ETag-based caching for objects
- Metadata caching in storage adapter (future optimization)

### Optimization Techniques

1. **Content-Addressable Storage**: Deduplication through hash-based storage
2. **Range Requests**: Support partial object retrieval
3. **Multipart Upload**: Parallel upload of large objects
4. **Connection Pooling**: Reuse connections to TiKV and SeaweedFS

### Monitoring

- Future: Prometheus metrics export
- Future: Request tracing and logging
- Future: Performance analytics

## Future Enhancements

1. **Replication**: Cross-region replication
2. **Lifecycle Management**: Automatic object expiration and transition
3. **Storage Classes**: Support for different storage tiers
4. **Encryption**: Server-side and client-side encryption
5. **CDN Integration**: Edge caching and acceleration
6. **Analytics**: Query object metadata and access patterns

## References

- [TiKV Architecture](https://tikv.org/deep-dive/introduction/)
- [SeaweedFS Architecture](https://github.com/seaweedfs/seaweedfs/wiki/Architecture)
- [AWS S3 Documentation](https://docs.aws.amazon.com/s3/)
