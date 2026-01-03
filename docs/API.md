# API Reference

This document describes the S3-compatible API supported by Massive Storage.

## Table of Contents

- [Overview](#overview)
- [Authentication](#authentication)
- [Endpoint Format](#endpoint-format)
- [Bucket Operations](#bucket-operations)
- [Object Operations](#object-operations)
- [Multipart Upload Operations](#multipart-upload-operations)
- [Versioning Operations](#versioning-operations)
- [Error Responses](#error-responses)
- [Compatibility Notes](#compatibility-notes)

## Overview

Massive Storage implements a subset of the Amazon S3 API, focusing on core object storage operations. The API is compatible with standard S3 clients including:

- AWS CLI
- AWS SDK (all languages)
- MinIO SDK
- s3cmd
- rclone
- Cyberduck
- Any S3-compatible client

## Authentication

### AWS Signature Version 4

Massive Storage uses AWS Signature Version 4 for request authentication when authentication is enabled.

**Authentication Header**:
```
Authorization: AWS4-HMAC-SHA256 Credential={access-key}/{date}/{region}/s3/aws4_request, SignedHeaders={signed-headers}, Signature={signature}
```

**Query String Parameters** (Pre-signed URLs):
```
?X-Amz-Algorithm=AWS4-HMAC-SHA256
&X-Amz-Credential={access-key}/{date}/us-east-1/s3/aws4_request
&X-Amz-Date={timestamp}
&X-Amz-Expires={expiration}
&X-Amz-SignedHeaders={signed-headers}
&X-Amz-Signature={signature}
```

**Notes**:
- Region is ignored (any region value is accepted)
- Service is always `s3`
- When authentication is disabled (`ENABLE_AUTH=false`), signatures are not verified

### Anonymous Access

When authentication is disabled, all requests are allowed without signatures. This is suitable for development but **NOT recommended for production**.

## Endpoint Format

### Path-Style Requests (Supported)

```
http://endpoint:port/bucket-name/object-key
```

**Examples**:
```
GET http://localhost:8080/my-bucket/
GET http://localhost:8080/my-bucket/path/to/object.txt
PUT http://localhost:8080/my-bucket/new-object.jpg
```

### Virtual-Hosted-Style Requests (Not Supported)

```
http://bucket-name.endpoint:port/object-key
```

**Note**: Virtual-hosted-style requests are currently not supported. Use path-style requests instead.

## Bucket Operations

### List Buckets

List all buckets.

**Request**:
```http
GET / HTTP/1.1
Host: endpoint:port
```

**Response** (200 OK):
```xml
<?xml version="1.0" encoding="UTF-8"?>
<ListAllMyBucketsResult xmlns="http://s3.amazonaws.com/doc/2006-03-01/">
  <Owner>
    <ID>owner-id</ID>
    <DisplayName>owner-name</DisplayName>
  </Owner>
  <Buckets>
    <Bucket>
      <Name>bucket1</Name>
      <CreationDate>2024-01-01T00:00:00.000Z</CreationDate>
    </Bucket>
    <Bucket>
      <Name>bucket2</Name>
      <CreationDate>2024-01-02T00:00:00.000Z</CreationDate>
    </Bucket>
  </Buckets>
</ListAllMyBucketsResult>
```

**AWS CLI Example**:
```bash
aws --endpoint-url http://localhost:8080 s3 ls
```

### Create Bucket (PUT Bucket)

Create a new bucket.

**Request**:
```http
PUT /bucket-name HTTP/1.1
Host: endpoint:port
```

**Response** (200 OK):
```http
HTTP/1.1 200 OK
Location: /bucket-name
```

**AWS CLI Example**:
```bash
aws --endpoint-url http://localhost:8080 s3 mb s3://my-bucket
```

**Bucket Naming Rules**:
- 3-63 characters
- Lowercase letters, numbers, hyphens, dots
- Must start and end with letter or number
- Cannot be formatted as IP address

### Head Bucket

Check if a bucket exists and you have access to it.

**Request**:
```http
HEAD /bucket-name HTTP/1.1
Host: endpoint:port
```

**Response**:
- 200 OK: Bucket exists
- 404 Not Found: Bucket does not exist

**AWS CLI Example**:
```bash
aws --endpoint-url http://localhost:8080 s3api head-bucket --bucket my-bucket
```

### Delete Bucket

Delete an empty bucket.

**Request**:
```http
DELETE /bucket-name HTTP/1.1
Host: endpoint:port
```

**Response**:
- 204 No Content: Bucket deleted successfully
- 409 Conflict: Bucket is not empty

**AWS CLI Example**:
```bash
aws --endpoint-url http://localhost:8080 s3 rb s3://my-bucket
```

### Get Bucket Location

Get the location of a bucket.

**Request**:
```http
GET /bucket-name?location HTTP/1.1
Host: endpoint:port
```

**Response** (200 OK):
```xml
<?xml version="1.0" encoding="UTF-8"?>
<LocationConstraint xmlns="http://s3.amazonaws.com/doc/2006-03-01/">us-east-1</LocationConstraint>
```

**Note**: Always returns `us-east-1` as the region is not used.

### Put Bucket Versioning

Enable or suspend versioning for a bucket.

**Request**:
```http
PUT /bucket-name?versioning HTTP/1.1
Host: endpoint:port
Content-Type: application/xml

<?xml version="1.0" encoding="UTF-8"?>
<VersioningConfiguration>
  <Status>Enabled</Status>
</VersioningConfiguration>
```

**Status Values**:
- `Enabled`: Enable versioning
- `Suspended`: Suspend versioning

**Response** (200 OK)

**AWS CLI Example**:
```bash
aws --endpoint-url http://localhost:8080 s3api put-bucket-versioning \
  --bucket my-bucket \
  --versioning-configuration Status=Enabled
```

### Get Bucket Versioning

Get the versioning state of a bucket.

**Request**:
```http
GET /bucket-name?versioning HTTP/1.1
Host: endpoint:port
```

**Response** (200 OK):
```xml
<?xml version="1.0" encoding="UTF-8"?>
<VersioningConfiguration>
  <Status>Enabled</Status>
</VersioningConfiguration>
```

**AWS CLI Example**:
```bash
aws --endpoint-url http://localhost:8080 s3api get-bucket-versioning \
  --bucket my-bucket
```

## Object Operations

### List Objects V2

List objects in a bucket.

**Request**:
```http
GET /bucket-name?list-type=2 HTTP/1.1
Host: endpoint:port
```

**Query Parameters**:
- `list-type=2`: Required (uses ListObjectsV2 API)
- `prefix`: Filter results by prefix
- `delimiter`: Group keys by delimiter
- `max-keys`: Maximum number of keys to return (default: 1000)
- `continuation-token`: Token for pagination

**Response** (200 OK):
```xml
<?xml version="1.0" encoding="UTF-8"?>
<ListBucketResult xmlns="http://s3.amazonaws.com/doc/2006-03-01/">
  <Name>bucket-name</Name>
  <Prefix></Prefix>
  <KeyCount>2</KeyCount>
  <MaxKeys>1000</MaxKeys>
  <IsTruncated>false</IsTruncated>
  <Contents>
    <Key>file1.txt</Key>
    <LastModified>2024-01-01T00:00:00.000Z</LastModified>
    <ETag>"d41d8cd98f00b204e9800998ecf8427e"</ETag>
    <Size>1024</Size>
    <StorageClass>STANDARD</StorageClass>
  </Contents>
  <Contents>
    <Key>file2.txt</Key>
    <LastModified>2024-01-02T00:00:00.000Z</LastModified>
    <ETag>"9b8769b74ca8c53a6b5b7cdfb6f5e4c1"</ETag>
    <Size>2048</Size>
    <StorageClass>STANDARD</StorageClass>
  </Contents>
</ListBucketResult>
```

**AWS CLI Example**:
```bash
aws --endpoint-url http://localhost:8080 s3 ls s3://my-bucket/
aws --endpoint-url http://localhost:8080 s3 ls s3://my-bucket/prefix/
```

### List Object Versions

List all versions of objects in a bucket (requires versioning to be enabled).

**Request**:
```http
GET /bucket-name?versions HTTP/1.1
Host: endpoint:port
```

**Query Parameters**:
- `prefix`: Filter by prefix
- `delimiter`: Group keys
- `max-keys`: Maximum results
- `key-marker`: Start after this key
- `version-id-marker`: Start after this version

**Response** (200 OK):
```xml
<?xml version="1.0" encoding="UTF-8"?>
<ListVersionsResult xmlns="http://s3.amazonaws.com/doc/2006-03-01/">
  <Name>bucket-name</Name>
  <Prefix></Prefix>
  <KeyMarker></KeyMarker>
  <VersionIdMarker></VersionIdMarker>
  <MaxKeys>1000</MaxKeys>
  <IsTruncated>false</IsTruncated>
  <Version>
    <Key>object.txt</Key>
    <VersionId>v2</VersionId>
    <IsLatest>true</IsLatest>
    <LastModified>2024-01-02T00:00:00.000Z</LastModified>
    <ETag>"abc123"</ETag>
    <Size>200</Size>
    <StorageClass>STANDARD</StorageClass>
  </Version>
  <Version>
    <Key>object.txt</Key>
    <VersionId>v1</VersionId>
    <IsLatest>false</IsLatest>
    <LastModified>2024-01-01T00:00:00.000Z</LastModified>
    <ETag>"def456"</ETag>
    <Size>100</Size>
    <StorageClass>STANDARD</StorageClass>
  </Version>
</ListVersionsResult>
```

**AWS CLI Example**:
```bash
aws --endpoint-url http://localhost:8080 s3api list-object-versions \
  --bucket my-bucket
```

### Put Object

Upload an object.

**Request**:
```http
PUT /bucket-name/object-key HTTP/1.1
Host: endpoint:port
Content-Length: {size}
Content-Type: {mime-type}

{object-data}
```

**Optional Headers**:
- `Content-Type`: MIME type of the object
- `Content-MD5`: Base64-encoded MD5 hash for integrity check
- `x-amz-content-sha256`: SHA256 hash (required for signature v4)
- `x-amz-meta-*`: User-defined metadata
- `x-amz-storage-class`: Storage class (accepted but ignored)

**Response** (200 OK):
```http
HTTP/1.1 200 OK
ETag: "d41d8cd98f00b204e9800998ecf8427e"
x-amz-version-id: v1
```

**AWS CLI Example**:
```bash
aws --endpoint-url http://localhost:8080 s3 cp file.txt s3://my-bucket/
aws --endpoint-url http://localhost:8080 s3 cp file.txt s3://my-bucket/path/to/object.txt
```

### Get Object

Download an object.

**Request**:
```http
GET /bucket-name/object-key HTTP/1.1
Host: endpoint:port
```

**Optional Headers**:
- `Range`: Request partial content (e.g., `bytes=0-1023`)
- `If-Match`: Return if ETag matches
- `If-None-Match`: Return if ETag doesn't match
- `If-Modified-Since`: Return if modified since date
- `If-Unmodified-Since`: Return if not modified since date

**Query Parameters**:
- `versionId`: Retrieve specific version

**Response** (200 OK or 206 Partial Content):
```http
HTTP/1.1 200 OK
Content-Type: text/plain
Content-Length: 1024
ETag: "d41d8cd98f00b204e9800998ecf8427e"
Last-Modified: Mon, 01 Jan 2024 00:00:00 GMT
x-amz-version-id: v1

{object-data}
```

**Range Request Response** (206 Partial Content):
```http
HTTP/1.1 206 Partial Content
Content-Range: bytes 0-1023/2048
Content-Length: 1024
ETag: "d41d8cd98f00b204e9800998ecf8427e"

{partial-data}
```

**AWS CLI Example**:
```bash
aws --endpoint-url http://localhost:8080 s3 cp s3://my-bucket/object.txt downloaded.txt
aws --endpoint-url http://localhost:8080 s3api get-object \
  --bucket my-bucket \
  --key object.txt \
  --version-id v1 \
  output.txt
```

### Head Object

Retrieve object metadata without downloading the object.

**Request**:
```http
HEAD /bucket-name/object-key HTTP/1.1
Host: endpoint:port
```

**Query Parameters**:
- `versionId`: Get metadata for specific version

**Response** (200 OK):
```http
HTTP/1.1 200 OK
Content-Type: text/plain
Content-Length: 1024
ETag: "d41d8cd98f00b204e9800998ecf8427e"
Last-Modified: Mon, 01 Jan 2024 00:00:00 GMT
x-amz-version-id: v1
```

**AWS CLI Example**:
```bash
aws --endpoint-url http://localhost:8080 s3api head-object \
  --bucket my-bucket \
  --key object.txt
```

### Delete Object

Delete an object.

**Request**:
```http
DELETE /bucket-name/object-key HTTP/1.1
Host: endpoint:port
```

**Query Parameters**:
- `versionId`: Delete specific version (versioned buckets)

**Response** (204 No Content):
```http
HTTP/1.1 204 No Content
x-amz-version-id: v1
x-amz-delete-marker: true
```

**AWS CLI Example**:
```bash
aws --endpoint-url http://localhost:8080 s3 rm s3://my-bucket/object.txt
aws --endpoint-url http://localhost:8080 s3api delete-object \
  --bucket my-bucket \
  --key object.txt \
  --version-id v1
```

### Delete Objects (Multi-Object Delete)

Delete multiple objects in a single request.

**Request**:
```http
POST /bucket-name?delete HTTP/1.1
Host: endpoint:port
Content-MD5: {base64-md5}

<?xml version="1.0" encoding="UTF-8"?>
<Delete>
  <Quiet>false</Quiet>
  <Object>
    <Key>object1.txt</Key>
  </Object>
  <Object>
    <Key>object2.txt</Key>
    <VersionId>v1</VersionId>
  </Object>
</Delete>
```

**Response** (200 OK):
```xml
<?xml version="1.0" encoding="UTF-8"?>
<DeleteResult xmlns="http://s3.amazonaws.com/doc/2006-03-01/">
  <Deleted>
    <Key>object1.txt</Key>
  </Deleted>
  <Deleted>
    <Key>object2.txt</Key>
    <VersionId>v1</VersionId>
  </Deleted>
</DeleteResult>
```

**AWS CLI Example**:
```bash
aws --endpoint-url http://localhost:8080 s3 rm s3://my-bucket/ --recursive
```

### Copy Object

Copy an object from one location to another.

**Request**:
```http
PUT /dest-bucket/dest-key HTTP/1.1
Host: endpoint:port
x-amz-copy-source: /source-bucket/source-key
```

**Headers**:
- `x-amz-copy-source`: Source object (`/bucket/key` or `/bucket/key?versionId=xxx`)
- `x-amz-metadata-directive`: `COPY` (default) or `REPLACE`
- `x-amz-copy-source-if-match`: Copy if source ETag matches
- `x-amz-copy-source-if-none-match`: Copy if source ETag doesn't match

**Response** (200 OK):
```xml
<?xml version="1.0" encoding="UTF-8"?>
<CopyObjectResult>
  <ETag>"d41d8cd98f00b204e9800998ecf8427e"</ETag>
  <LastModified>2024-01-01T00:00:00.000Z</LastModified>
</CopyObjectResult>
```

**AWS CLI Example**:
```bash
aws --endpoint-url http://localhost:8080 s3 cp \
  s3://source-bucket/source.txt \
  s3://dest-bucket/dest.txt
```

## Multipart Upload Operations

For uploading large objects (> 5 GB or when you want parallel uploads).

### Initiate Multipart Upload

Start a multipart upload session.

**Request**:
```http
POST /bucket-name/object-key?uploads HTTP/1.1
Host: endpoint:port
```

**Response** (200 OK):
```xml
<?xml version="1.0" encoding="UTF-8"?>
<InitiateMultipartUploadResult>
  <Bucket>bucket-name</Bucket>
  <Key>object-key</Key>
  <UploadId>upload-id-12345</UploadId>
</InitiateMultipartUploadResult>
```

**AWS CLI Example**:
```bash
aws --endpoint-url http://localhost:8080 s3api create-multipart-upload \
  --bucket my-bucket \
  --key large-file.bin
```

### Upload Part

Upload a part of the object.

**Request**:
```http
PUT /bucket-name/object-key?partNumber={num}&uploadId={id} HTTP/1.1
Host: endpoint:port
Content-Length: {size}

{part-data}
```

**Query Parameters**:
- `partNumber`: Part number (1-10000)
- `uploadId`: Upload ID from initiate request

**Response** (200 OK):
```http
HTTP/1.1 200 OK
ETag: "part-etag-abc123"
```

**AWS CLI Example**:
```bash
aws --endpoint-url http://localhost:8080 s3api upload-part \
  --bucket my-bucket \
  --key large-file.bin \
  --part-number 1 \
  --upload-id upload-id-12345 \
  --body part1.bin
```

### Complete Multipart Upload

Finalize the multipart upload.

**Request**:
```http
POST /bucket-name/object-key?uploadId={id} HTTP/1.1
Host: endpoint:port

<?xml version="1.0" encoding="UTF-8"?>
<CompleteMultipartUpload>
  <Part>
    <PartNumber>1</PartNumber>
    <ETag>"part-etag-1"</ETag>
  </Part>
  <Part>
    <PartNumber>2</PartNumber>
    <ETag>"part-etag-2"</ETag>
  </Part>
</CompleteMultipartUpload>
```

**Response** (200 OK):
```xml
<?xml version="1.0" encoding="UTF-8"?>
<CompleteMultipartUploadResult>
  <Location>http://endpoint:port/bucket-name/object-key</Location>
  <Bucket>bucket-name</Bucket>
  <Key>object-key</Key>
  <ETag>"final-etag"</ETag>
</CompleteMultipartUploadResult>
```

**AWS CLI Example**:
```bash
aws --endpoint-url http://localhost:8080 s3api complete-multipart-upload \
  --bucket my-bucket \
  --key large-file.bin \
  --upload-id upload-id-12345 \
  --multipart-upload file://parts.json
```

### Abort Multipart Upload

Cancel a multipart upload and free resources.

**Request**:
```http
DELETE /bucket-name/object-key?uploadId={id} HTTP/1.1
Host: endpoint:port
```

**Response** (204 No Content)

**AWS CLI Example**:
```bash
aws --endpoint-url http://localhost:8080 s3api abort-multipart-upload \
  --bucket my-bucket \
  --key large-file.bin \
  --upload-id upload-id-12345
```

### List Parts

List uploaded parts for a multipart upload.

**Request**:
```http
GET /bucket-name/object-key?uploadId={id} HTTP/1.1
Host: endpoint:port
```

**Query Parameters**:
- `uploadId`: Upload ID
- `max-parts`: Maximum parts to return
- `part-number-marker`: Start after this part number

**Response** (200 OK):
```xml
<?xml version="1.0" encoding="UTF-8"?>
<ListPartsResult>
  <Bucket>bucket-name</Bucket>
  <Key>object-key</Key>
  <UploadId>upload-id-12345</UploadId>
  <PartNumberMarker>0</PartNumberMarker>
  <NextPartNumberMarker>2</NextPartNumberMarker>
  <MaxParts>1000</MaxParts>
  <IsTruncated>false</IsTruncated>
  <Part>
    <PartNumber>1</PartNumber>
    <LastModified>2024-01-01T00:00:00.000Z</LastModified>
    <ETag>"part-etag-1"</ETag>
    <Size>5242880</Size>
  </Part>
  <Part>
    <PartNumber>2</PartNumber>
    <LastModified>2024-01-01T00:00:01.000Z</LastModified>
    <ETag>"part-etag-2"</ETag>
    <Size>5242880</Size>
  </Part>
</ListPartsResult>
```

**AWS CLI Example**:
```bash
aws --endpoint-url http://localhost:8080 s3api list-parts \
  --bucket my-bucket \
  --key large-file.bin \
  --upload-id upload-id-12345
```

## Versioning Operations

Object versioning allows you to preserve, retrieve, and restore every version of every object.

### Enabling Versioning

See [Put Bucket Versioning](#put-bucket-versioning)

### Uploading Versioned Objects

When versioning is enabled, each PUT creates a new version:

```bash
# First upload - creates version v1
aws --endpoint-url http://localhost:8080 s3 cp file.txt s3://my-bucket/object.txt

# Second upload - creates version v2
aws --endpoint-url http://localhost:8080 s3 cp file-v2.txt s3://my-bucket/object.txt
```

### Retrieving Specific Versions

```bash
# Get latest version
aws --endpoint-url http://localhost:8080 s3api get-object \
  --bucket my-bucket \
  --key object.txt \
  output.txt

# Get specific version
aws --endpoint-url http://localhost:8080 s3api get-object \
  --bucket my-bucket \
  --key object.txt \
  --version-id v1 \
  output.txt
```

### Deleting Versions

```bash
# Delete latest version (creates delete marker)
aws --endpoint-url http://localhost:8080 s3api delete-object \
  --bucket my-bucket \
  --key object.txt

# Delete specific version (permanent)
aws --endpoint-url http://localhost:8080 s3api delete-object \
  --bucket my-bucket \
  --key object.txt \
  --version-id v1
```

## Error Responses

All errors return XML in the following format:

```xml
<?xml version="1.0" encoding="UTF-8"?>
<Error>
  <Code>NoSuchBucket</Code>
  <Message>The specified bucket does not exist</Message>
  <Resource>/bucket-name</Resource>
  <RequestId>request-id</RequestId>
</Error>
```

### Common Error Codes

| Status Code | Error Code | Description |
|-------------|------------|-------------|
| 400 | InvalidArgument | Invalid argument |
| 400 | InvalidRequest | Invalid request |
| 400 | MalformedXML | Malformed XML document |
| 403 | AccessDenied | Access denied |
| 403 | SignatureDoesNotMatch | Signature does not match |
| 404 | NoSuchBucket | Bucket does not exist |
| 404 | NoSuchKey | Object does not exist |
| 404 | NoSuchUpload | Multipart upload does not exist |
| 409 | BucketAlreadyExists | Bucket already exists |
| 409 | BucketNotEmpty | Bucket is not empty |
| 411 | MissingContentLength | Content-Length header required |
| 416 | InvalidRange | Requested range not satisfiable |
| 500 | InternalError | Internal server error |

## Compatibility Notes

### Supported Features

- ✅ Path-style requests
- ✅ AWS Signature V4 authentication
- ✅ Bucket operations (create, delete, list)
- ✅ Object operations (put, get, delete, head)
- ✅ Multipart uploads
- ✅ Object versioning
- ✅ Range requests
- ✅ Copy object
- ✅ Multi-object delete
- ✅ User metadata (x-amz-meta-*)

### Not Supported (Yet)

- ❌ Virtual-hosted-style requests
- ❌ Bucket policies and ACLs
- ❌ Object ACLs
- ❌ Object tagging
- ❌ Lifecycle policies
- ❌ Bucket notifications
- ❌ CORS configuration
- ❌ Server-side encryption
- ❌ Object locking
- ❌ Replication
- ❌ S3 Select
- ❌ Batch operations
- ❌ Presigned URLs (signature validation works, but not tested)

### Differences from AWS S3

1. **Region**: Region parameter is ignored; always uses `us-east-1`
2. **Storage Classes**: Storage class headers are accepted but ignored (everything is `STANDARD`)
3. **Bucket Location**: Always returns `us-east-1`
4. **Metadata**: Custom metadata is stored but not fully preserved in all operations
5. **Limits**: Default max object size is 5 GB (configurable)

## Usage Examples

### Using AWS CLI

```bash
# Configure credentials
export AWS_ACCESS_KEY_ID=your-access-key
export AWS_SECRET_ACCESS_KEY=your-secret-key
export AWS_ENDPOINT_URL=http://localhost:8080

# Or use --endpoint-url flag
alias s3local="aws --endpoint-url http://localhost:8080 s3"
alias s3api="aws --endpoint-url http://localhost:8080 s3api"

# List buckets
s3local ls

# Create bucket
s3local mb s3://my-bucket

# Upload file
s3local cp file.txt s3://my-bucket/

# Download file
s3local cp s3://my-bucket/file.txt downloaded.txt

# Delete file
s3local rm s3://my-bucket/file.txt

# Sync directory
s3local sync ./local-dir s3://my-bucket/remote-dir
```

### Using Python boto3

```python
import boto3

s3 = boto3.client(
    's3',
    endpoint_url='http://localhost:8080',
    aws_access_key_id='your-access-key',
    aws_secret_access_key='your-secret-key',
    region_name='us-east-1'
)

# Create bucket
s3.create_bucket(Bucket='my-bucket')

# Upload file
s3.put_object(
    Bucket='my-bucket',
    Key='object.txt',
    Body=b'Hello, World!'
)

# Download file
response = s3.get_object(Bucket='my-bucket', Key='object.txt')
data = response['Body'].read()

# List objects
response = s3.list_objects_v2(Bucket='my-bucket')
for obj in response['Contents']:
    print(obj['Key'])
```

### Using MinIO SDK (Go)

```go
package main

import (
    "context"
    "log"

    "github.com/minio/minio-go/v7"
    "github.com/minio/minio-go/v7/pkg/credentials"
)

func main() {
    client, err := minio.New("localhost:8080", &minio.Options{
        Creds:  credentials.NewStaticV4("access-key", "secret-key", ""),
        Secure: false,
    })
    if err != nil {
        log.Fatal(err)
    }

    // Create bucket
    err = client.MakeBucket(context.Background(), "my-bucket", minio.MakeBucketOptions{})
    if err != nil {
        log.Fatal(err)
    }

    // Upload file
    _, err = client.FPutObject(context.Background(), "my-bucket", "object.txt",
        "/path/to/file.txt", minio.PutObjectOptions{})
    if err != nil {
        log.Fatal(err)
    }
}
```

## References

- [AWS S3 API Reference](https://docs.aws.amazon.com/AmazonS3/latest/API/)
- [AWS Signature Version 4](https://docs.aws.amazon.com/general/latest/gr/signature-version-4.html)
- [S3 Compatible API](https://min.io/docs/minio/linux/developers/go/API.html)
