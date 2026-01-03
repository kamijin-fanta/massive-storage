# Configuration Guide

This document describes all configuration options available in Massive Storage and how to set them.

## Table of Contents

- [Configuration Methods](#configuration-methods)
- [Configuration Priority](#configuration-priority)
- [General Settings](#general-settings)
- [Storage Mode](#storage-mode)
- [Authentication and Security](#authentication-and-security)
- [TiKV Configuration](#tikv-configuration)
- [SeaweedFS Configuration](#seaweedfs-configuration)
- [Performance Tuning](#performance-tuning)
- [Examples](#examples)

## Configuration Methods

Massive Storage supports three configuration methods:

1. **JSON Configuration File**: Structured configuration file
2. **Environment Variables**: Suitable for containers and cloud deployments
3. **Command-Line Flags**: For quick overrides and testing

## Configuration Priority

When multiple configuration methods are used, they are applied in the following order (highest to lowest priority):

1. **Command-line flags** (highest priority)
2. **Environment variables**
3. **JSON configuration file**
4. **Default values** (lowest priority)

Example: If you set `LISTEN_ADDR=:9000` as an environment variable and `--listen=:8080` as a flag, the server will listen on `:8080`.

## General Settings

### Listen Address

The address and port the server listens on.

**JSON Field**: `listenAddr`
**Environment Variable**: `LISTEN_ADDR`
**Command-Line Flag**: `--listen` or `-l`
**Default**: `:8080`
**Format**: `[host]:port`

**Examples**:
```bash
# Listen on all interfaces, port 8080 (default)
LISTEN_ADDR=:8080

# Listen on localhost only, port 8080
LISTEN_ADDR=localhost:8080

# Listen on specific IP
LISTEN_ADDR=192.168.1.100:8080

# Listen on port 80 (requires root/CAP_NET_BIND_SERVICE)
LISTEN_ADDR=:80
```

### Data Directory

Root directory for storing data in local mode.

**JSON Field**: `dataDir`
**Environment Variable**: `DATA_DIR`
**Command-Line Flag**: `--data-dir` or `-d`
**Default**: `./data`
**Format**: Filesystem path

**Examples**:
```bash
# Relative path
DATA_DIR=./data

# Absolute path
DATA_DIR=/var/lib/massive-storage

# Docker volume
DATA_DIR=/data
```

**Note**: In distributed mode, this setting is not used.

### Maximum Object Size

Maximum allowed object size in bytes.

**JSON Field**: `maxObjectSize`
**Environment Variable**: `MAX_OBJECT_SIZE`
**Command-Line Flag**: `--max-object-size`
**Default**: `5368709120` (5 GB)
**Format**: Integer (bytes)

**Examples**:
```bash
# 5 GB (default)
MAX_OBJECT_SIZE=5368709120

# 10 GB
MAX_OBJECT_SIZE=10737418240

# 100 MB (for testing)
MAX_OBJECT_SIZE=104857600

# No limit (not recommended)
MAX_OBJECT_SIZE=0
```

**Size Reference**:
- 100 MB = 104857600
- 1 GB = 1073741824
- 5 GB = 5368709120
- 10 GB = 10737418240
- 100 GB = 107374182400

## Storage Mode

Selects the storage backend implementation.

**JSON Field**: `storageMode`
**Environment Variable**: `STORAGE_MODE`
**Default**: `local`
**Options**: `local`, `distributed`

### Local Mode

Uses local filesystem for both metadata and blob storage.

```bash
STORAGE_MODE=local
DATA_DIR=/var/lib/massive-storage
```

**Characteristics**:
- No external dependencies
- Simple setup
- Suitable for development and small deployments
- Limited to single machine capacity

### Distributed Mode

Uses TiKV for metadata and SeaweedFS for blob storage.

```bash
STORAGE_MODE=distributed
TIKV_PD_ADDRS=pd1:2379,pd2:2379,pd3:2379
SEAWEEDFS_MASTER_URL=http://seaweed-master:9333
```

**Characteristics**:
- Horizontal scalability
- High availability
- Requires TiKV and SeaweedFS clusters
- Suitable for production and cloud-scale deployments

## Authentication and Security

### Access Key

AWS access key ID for authentication.

**JSON Field**: `accessKey`
**Environment Variable**: `ACCESS_KEY`
**Command-Line Flag**: `--access-key`
**Default**: None
**Format**: String (recommended: 20 characters, alphanumeric)

**Example**:
```bash
ACCESS_KEY=AKIAIOSFODNN7EXAMPLE
```

**Generating Access Keys**:
```bash
# Generate random access key
openssl rand -base64 15 | tr -d "=+/" | cut -c1-20

# Or use UUID
uuidgen | tr -d '-' | cut -c1-20 | tr '[:lower:]' '[:upper:]'
```

### Secret Key

AWS secret access key for authentication.

**JSON Field**: `secretKey`
**Environment Variable**: `SECRET_KEY`
**Command-Line Flag**: `--secret-key`
**Default**: None
**Format**: String (recommended: 40 characters, base64)

**Example**:
```bash
SECRET_KEY=wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY
```

**Generating Secret Keys**:
```bash
# Generate random secret key
openssl rand -base64 30 | tr -d "=" | cut -c1-40
```

### Enable Authentication

Toggle AWS Signature V4 authentication.

**JSON Field**: `enableAuth`
**Environment Variable**: `ENABLE_AUTH`
**Command-Line Flag**: `--enable-auth`
**Default**: Auto-detected (enabled if both keys are set, disabled otherwise)
**Format**: Boolean (`true` or `false`)

**Behavior**:
- `true`: Requires valid AWS Signature V4 signatures on all requests
- `false`: Allows anonymous access (suitable for development only)

**Examples**:
```bash
# Enable authentication (recommended for production)
ENABLE_AUTH=true
ACCESS_KEY=AKIAIOSFODNN7EXAMPLE
SECRET_KEY=wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY

# Disable authentication (development only)
ENABLE_AUTH=false

# Auto-detect (enabled if keys are set)
# (omit ENABLE_AUTH and set both keys)
ACCESS_KEY=AKIAIOSFODNN7EXAMPLE
SECRET_KEY=wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY
```

## TiKV Configuration

### PD Addresses

Comma-separated list of TiKV PD (Placement Driver) server addresses.

**JSON Field**: `tikv.pdAddrs`
**Environment Variable**: `TIKV_PD_ADDRS`
**Default**: `127.0.0.1:2379`
**Format**: `host:port[,host:port,...]`

**Examples**:
```bash
# Single PD server (development)
TIKV_PD_ADDRS=127.0.0.1:2379

# Multiple PD servers (production, recommended)
TIKV_PD_ADDRS=pd1.example.com:2379,pd2.example.com:2379,pd3.example.com:2379

# Docker Compose
TIKV_PD_ADDRS=pd:2379

# Kubernetes
TIKV_PD_ADDRS=massive-storage-tikv-pd:2379
```

**Note**: Only used when `STORAGE_MODE=distributed`

## SeaweedFS Configuration

### Master URL

URL of the SeaweedFS master server.

**JSON Field**: `seaweedfs.masterURL`
**Environment Variable**: `SEAWEEDFS_MASTER_URL`
**Default**: None
**Format**: `http://host:port`

**Examples**:
```bash
# Local development
SEAWEEDFS_MASTER_URL=http://localhost:9333

# Production
SEAWEEDFS_MASTER_URL=http://seaweed-master.example.com:9333

# Docker Compose
SEAWEEDFS_MASTER_URL=http://seaweedfs-master:9333

# Kubernetes
SEAWEEDFS_MASTER_URL=http://seaweedfs-master.massive-storage.svc.cluster.local:9333
```

**Note**: Only used when `STORAGE_MODE=distributed`

### Filer URL (Optional)

URL of the SeaweedFS filer server (if using filer mode).

**JSON Field**: `seaweedfs.filerURL`
**Environment Variable**: `SEAWEEDFS_FILER_URL`
**Default**: None
**Format**: `http://host:port`

**Note**: Currently not used. Reserved for future features.

## Performance Tuning

### Connection Pooling

TiKV and SeaweedFS clients use connection pooling automatically. The following environment variables can tune performance:

**GOMAXPROCS** (Go runtime):
```bash
# Set number of OS threads (default: number of CPUs)
GOMAXPROCS=8
```

**GOMEMLIMIT** (Go runtime memory limit):
```bash
# Limit Go heap size to 4GB
GOMEMLIMIT=4GiB
```

### Object Size Limits

Adjust `MAX_OBJECT_SIZE` based on your use case:

- **Small files (< 1 MB)**: Use default or lower limit
- **Large files (> 1 GB)**: Increase limit, use multipart upload
- **Very large files (> 10 GB)**: Must use multipart upload

### Timeouts

Currently, timeouts are not configurable. Default timeouts:
- HTTP request timeout: None (relies on client timeout)
- TiKV operation timeout: 30 seconds
- SeaweedFS operation timeout: 5 minutes

## Examples

### Example 1: Local Development

**Command-line**:
```bash
./massive-storage server \
  --storage-mode=local \
  --data-dir=./data \
  --listen=:8080 \
  --enable-auth=false
```

**Environment variables**:
```bash
export STORAGE_MODE=local
export DATA_DIR=./data
export LISTEN_ADDR=:8080
export ENABLE_AUTH=false

./massive-storage server
```

**JSON file** (`config.json`):
```json
{
  "storageMode": "local",
  "dataDir": "./data",
  "listenAddr": ":8080",
  "enableAuth": false,
  "maxObjectSize": 5368709120
}
```

Then run:
```bash
./massive-storage server --config=config.json
```

### Example 2: Production Distributed Mode

**Environment variables** (recommended):
```bash
export STORAGE_MODE=distributed
export LISTEN_ADDR=:8080

# Authentication
export ACCESS_KEY=AKIAIOSFODNN7EXAMPLE
export SECRET_KEY=wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY
export ENABLE_AUTH=true

# TiKV
export TIKV_PD_ADDRS=pd1.example.com:2379,pd2.example.com:2379,pd3.example.com:2379

# SeaweedFS
export SEAWEEDFS_MASTER_URL=http://seaweed-master.example.com:9333

# Performance
export MAX_OBJECT_SIZE=10737418240
export GOMAXPROCS=16

./massive-storage server
```

**JSON file** (`config.json`):
```json
{
  "storageMode": "distributed",
  "listenAddr": ":8080",
  "accessKey": "AKIAIOSFODNN7EXAMPLE",
  "secretKey": "wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY",
  "enableAuth": true,
  "maxObjectSize": 10737418240,
  "tikv": {
    "pdAddrs": "pd1.example.com:2379,pd2.example.com:2379,pd3.example.com:2379"
  },
  "seaweedfs": {
    "masterURL": "http://seaweed-master.example.com:9333"
  }
}
```

### Example 3: Docker Compose

**docker-compose.yml**:
```yaml
version: '3.8'

services:
  massive-storage:
    image: massive-storage:latest
    ports:
      - "8080:8080"
    environment:
      - STORAGE_MODE=distributed
      - TIKV_PD_ADDRS=pd:2379
      - SEAWEEDFS_MASTER_URL=http://seaweedfs-master:9333
      - ACCESS_KEY=${ACCESS_KEY}
      - SECRET_KEY=${SECRET_KEY}
      - ENABLE_AUTH=true
```

**.env file**:
```bash
ACCESS_KEY=AKIAIOSFODNN7EXAMPLE
SECRET_KEY=wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY
```

### Example 4: Kubernetes ConfigMap and Secret

**ConfigMap** (`configmap.yaml`):
```yaml
apiVersion: v1
kind: ConfigMap
metadata:
  name: massive-storage-config
  namespace: massive-storage
data:
  STORAGE_MODE: "distributed"
  LISTEN_ADDR: ":8080"
  TIKV_PD_ADDRS: "massive-storage-tikv-pd:2379"
  SEAWEEDFS_MASTER_URL: "http://seaweedfs-master:9333"
  ENABLE_AUTH: "true"
  MAX_OBJECT_SIZE: "10737418240"
```

**Secret** (`secret.yaml`):
```yaml
apiVersion: v1
kind: Secret
metadata:
  name: massive-storage-credentials
  namespace: massive-storage
type: Opaque
stringData:
  ACCESS_KEY: "AKIAIOSFODNN7EXAMPLE"
  SECRET_KEY: "wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY"
```

**Deployment** (excerpt):
```yaml
env:
  - name: ACCESS_KEY
    valueFrom:
      secretKeyRef:
        name: massive-storage-credentials
        key: ACCESS_KEY
  - name: SECRET_KEY
    valueFrom:
      secretKeyRef:
        name: massive-storage-credentials
        key: SECRET_KEY
envFrom:
  - configMapRef:
      name: massive-storage-config
```

## Configuration Validation

The server validates configuration on startup. Common validation errors:

**Error**: `authentication is enabled but ACCESS_KEY or SECRET_KEY is not set`
- **Solution**: Set both `ACCESS_KEY` and `SECRET_KEY`, or disable authentication with `ENABLE_AUTH=false`

**Error**: `max-object-size must be positive`
- **Solution**: Set `MAX_OBJECT_SIZE` to a positive value (e.g., `5368709120`)

**Error**: `config file not found`
- **Solution**: Create the config file or omit the `--config` flag to use environment variables

## Debugging Configuration

To see the current configuration, check the startup logs:

```
Starting massive-storage S3-compatible server
Storage mode: distributed
Listen address: :8080
Using distributed storage:
  - TiKV PD: pd1:2379,pd2:2379,pd3:2379
  - SeaweedFS Master: http://seaweed-master:9333
Authentication enabled (Access Key: AKIAIOSFODNN7EXAMPLE)
Max object size: 10737418240 bytes (10.00 GB)
```

## Best Practices

1. **Use environment variables in production**: Easier to manage with orchestration tools
2. **Store credentials in secrets**: Never commit credentials to version control
3. **Use JSON config for complex setups**: Easier to manage multiple related settings
4. **Enable authentication in production**: Always use `ENABLE_AUTH=true` with strong credentials
5. **Set reasonable object size limits**: Prevents abuse and resource exhaustion
6. **Use multiple PD servers**: For high availability in production
7. **Document your configuration**: Keep a record of configuration decisions

## Security Recommendations

1. **Generate strong, random credentials**:
   ```bash
   ACCESS_KEY=$(openssl rand -base64 15 | tr -d "=+/" | cut -c1-20)
   SECRET_KEY=$(openssl rand -base64 30 | tr -d "=" | cut -c1-40)
   ```

2. **Rotate credentials regularly**: Update access and secret keys periodically

3. **Use file permissions**: Protect config files with appropriate permissions:
   ```bash
   chmod 600 config.json
   chown massive-storage:massive-storage config.json
   ```

4. **Use TLS**: Deploy behind a reverse proxy with TLS/SSL:
   - nginx
   - HAProxy
   - AWS Application Load Balancer
   - Kubernetes Ingress with cert-manager

5. **Limit network access**: Use firewalls to restrict access to:
   - TiKV: Only from storage servers
   - SeaweedFS: Only from storage servers
   - Massive Storage: Only from reverse proxy/load balancer

## References

- [Deployment Guide](DEPLOYMENT.md)
- [Architecture Documentation](ARCHITECTURE.md)
- [Example Configuration](../config.example.json)
