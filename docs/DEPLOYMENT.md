# Deployment Guide

This guide covers various deployment scenarios for Massive Storage, from local development to production cloud-scale deployments.

## Table of Contents

- [Prerequisites](#prerequisites)
- [Local Development](#local-development)
- [Docker Deployment](#docker-deployment)
- [Production Deployment](#production-deployment)
- [Kubernetes Deployment](#kubernetes-deployment)
- [Configuration Management](#configuration-management)
- [Monitoring and Logging](#monitoring-and-logging)
- [Backup and Recovery](#backup-and-recovery)
- [Security Considerations](#security-considerations)

## Prerequisites

### System Requirements

**Minimum (Local Mode)**:
- 1 CPU core
- 512 MB RAM
- 10 GB disk space

**Recommended (Distributed Mode)**:
- Multiple nodes with 4+ CPU cores each
- 8+ GB RAM per node
- SSD storage for TiKV nodes
- High-bandwidth network between nodes

### Software Requirements

- **Binary Deployment**: None (statically compiled)
- **Docker Deployment**: Docker 20.10+ and Docker Compose 2.0+
- **Kubernetes Deployment**: Kubernetes 1.20+
- **Source Build**: Go 1.23.0+

## Local Development

### Quick Start with Binary

```bash
# Build from source
git clone https://github.com/kamijin-fanta/massive-storage.git
cd massive-storage
make build

# Run in local mode
./massive-storage server \
  --storage-mode=local \
  --data-dir=./data \
  --listen=:8080 \
  --enable-auth=false

# Or use make for development
make run-dev
```

### Environment Variables

```bash
export STORAGE_MODE=local
export DATA_DIR=./data
export LISTEN_ADDR=:8080
export ENABLE_AUTH=false

./massive-storage server
```

## Docker Deployment

### Local Mode (Single Container)

This is perfect for development, testing, or small-scale deployments.

```bash
# Pull or build the image
docker build -t massive-storage:latest .

# Run in local mode
docker run -d \
  --name massive-storage \
  -p 8080:8080 \
  -e STORAGE_MODE=local \
  -e ENABLE_AUTH=false \
  -v massive-storage-data:/data \
  massive-storage:latest
```

### Using Docker Compose - Local Mode

```bash
# Start local mode
docker-compose --profile local up -d

# View logs
docker-compose --profile local logs -f

# Stop
docker-compose --profile local down
```

**Features**:
- Single container deployment
- Persistent data in Docker volume
- Ready for testing with AWS CLI or SDK
- No external dependencies

### Using Docker Compose - Distributed Mode

This deploys the full stack including TiKV and SeaweedFS.

```bash
# Start distributed mode
docker-compose --profile distributed up -d

# Wait for services to be healthy (may take 1-2 minutes)
docker-compose --profile distributed ps

# View logs
docker-compose --profile distributed logs -f massive-storage

# Stop all services
docker-compose --profile distributed down
```

**Components**:
- Massive Storage server
- TiKV cluster (1 PD + 3 TiKV nodes)
- SeaweedFS cluster (1 master + 1 volume server)

**Configuration**:
Create a `.env` file for custom settings:

```bash
# .env file
ACCESS_KEY=my-access-key
SECRET_KEY=my-secret-key
ENABLE_AUTH=true
MAX_OBJECT_SIZE=10737418240
```

Then start with:
```bash
docker-compose --profile distributed up -d
```

### Multi-Architecture Docker Builds

Build images for multiple platforms:

```bash
# Enable Docker buildx
docker buildx create --use

# Build for multiple architectures
docker buildx build \
  --platform linux/amd64,linux/arm64 \
  -t your-registry/massive-storage:latest \
  --push \
  .
```

## Production Deployment

### Distributed Mode - Manual Setup

#### Step 1: Deploy TiKV Cluster

**Deploy PD (Placement Driver)**:
```bash
# Node 1: PD
pd-server \
  --name=pd1 \
  --data-dir=/var/lib/pd \
  --client-urls=http://0.0.0.0:2379 \
  --peer-urls=http://0.0.0.0:2380 \
  --advertise-client-urls=http://pd1.example.com:2379 \
  --advertise-peer-urls=http://pd1.example.com:2380 \
  --initial-cluster=pd1=http://pd1.example.com:2380
```

**Deploy TiKV Nodes**:
```bash
# Node 2: TiKV 1
tikv-server \
  --addr=0.0.0.0:20160 \
  --advertise-addr=tikv1.example.com:20160 \
  --data-dir=/var/lib/tikv \
  --pd=pd1.example.com:2379

# Node 3: TiKV 2
tikv-server \
  --addr=0.0.0.0:20160 \
  --advertise-addr=tikv2.example.com:20160 \
  --data-dir=/var/lib/tikv \
  --pd=pd1.example.com:2379

# Node 4: TiKV 3
tikv-server \
  --addr=0.0.0.0:20160 \
  --advertise-addr=tikv3.example.com:20160 \
  --data-dir=/var/lib/tikv \
  --pd=pd1.example.com:2379
```

#### Step 2: Deploy SeaweedFS Cluster

**Deploy Master Server**:
```bash
# Node 5: SeaweedFS Master
weed master \
  -ip=seaweed-master.example.com \
  -port=9333 \
  -mdir=/var/lib/seaweedfs/master
```

**Deploy Volume Servers**:
```bash
# Node 6: Volume Server 1
weed volume \
  -mserver=seaweed-master.example.com:9333 \
  -ip=volume1.example.com \
  -port=8080 \
  -dir=/var/lib/seaweedfs/volume \
  -max=1000

# Node 7: Volume Server 2
weed volume \
  -mserver=seaweed-master.example.com:9333 \
  -ip=volume2.example.com \
  -port=8080 \
  -dir=/var/lib/seaweedfs/volume \
  -max=1000
```

#### Step 3: Deploy Massive Storage Servers

Deploy multiple instances behind a load balancer:

```bash
# Server 1
./massive-storage server \
  --storage-mode=distributed \
  --tikv-pd-addrs=pd1.example.com:2379 \
  --seaweedfs-master-url=http://seaweed-master.example.com:9333 \
  --listen=:8080 \
  --access-key=$ACCESS_KEY \
  --secret-key=$SECRET_KEY \
  --enable-auth=true

# Server 2 (same configuration)
./massive-storage server \
  --storage-mode=distributed \
  --tikv-pd-addrs=pd1.example.com:2379 \
  --seaweedfs-master-url=http://seaweed-master.example.com:9333 \
  --listen=:8080 \
  --access-key=$ACCESS_KEY \
  --secret-key=$SECRET_KEY \
  --enable-auth=true
```

#### Step 4: Configure Load Balancer

Example nginx configuration:

```nginx
upstream massive_storage {
    least_conn;
    server storage1.example.com:8080;
    server storage2.example.com:8080;
    server storage3.example.com:8080;
}

server {
    listen 80;
    server_name s3.example.com;

    # Redirect to HTTPS
    return 301 https://$server_name$request_uri;
}

server {
    listen 443 ssl http2;
    server_name s3.example.com;

    ssl_certificate /etc/ssl/certs/s3.example.com.crt;
    ssl_certificate_key /etc/ssl/private/s3.example.com.key;

    # Increase timeouts for large uploads
    client_max_body_size 10G;
    proxy_read_timeout 300;
    proxy_connect_timeout 300;
    proxy_send_timeout 300;

    location / {
        proxy_pass http://massive_storage;
        proxy_set_header Host $host;
        proxy_set_header X-Real-IP $remote_addr;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;
    }
}
```

### Systemd Service

Create `/etc/systemd/system/massive-storage.service`:

```ini
[Unit]
Description=Massive Storage S3-compatible Object Storage
After=network.target

[Service]
Type=simple
User=massive-storage
Group=massive-storage
EnvironmentFile=/etc/massive-storage/config.env
ExecStart=/usr/local/bin/massive-storage server
Restart=on-failure
RestartSec=10
StandardOutput=journal
StandardError=journal

# Security hardening
NoNewPrivileges=true
PrivateTmp=true
ProtectSystem=strict
ProtectHome=true
ReadWritePaths=/var/lib/massive-storage

[Install]
WantedBy=multi-user.target
```

Configuration file `/etc/massive-storage/config.env`:

```bash
STORAGE_MODE=distributed
TIKV_PD_ADDRS=pd1.example.com:2379
SEAWEEDFS_MASTER_URL=http://seaweed-master.example.com:9333
LISTEN_ADDR=:8080
ACCESS_KEY=your-access-key
SECRET_KEY=your-secret-key
ENABLE_AUTH=true
MAX_OBJECT_SIZE=10737418240
```

Enable and start:

```bash
sudo systemctl enable massive-storage
sudo systemctl start massive-storage
sudo systemctl status massive-storage
```

## Kubernetes Deployment

### Prerequisites

- Kubernetes cluster 1.20+
- kubectl configured
- Helm 3+ (optional, for easier deployment)

### Deploy TiKV Operator

```bash
# Add TiDB operator repo
helm repo add pingcap https://charts.pingcap.org/
helm repo update

# Install TiDB operator
kubectl create namespace tidb-operator
helm install tidb-operator pingcap/tidb-operator \
  --namespace tidb-operator \
  --version v1.5.0

# Wait for operator to be ready
kubectl wait --for=condition=available deployment/tidb-controller-manager \
  -n tidb-operator --timeout=300s
```

### Deploy TiKV Cluster

Create `tikv-cluster.yaml`:

```yaml
apiVersion: pingcap.com/v1alpha1
kind: TidbCluster
metadata:
  name: massive-storage-tikv
  namespace: massive-storage
spec:
  version: v7.5.0
  timezone: UTC
  pvReclaimPolicy: Retain
  schedulerName: default-scheduler

  pd:
    replicas: 3
    requests:
      storage: "10Gi"
    config: {}

  tikv:
    replicas: 3
    requests:
      storage: "100Gi"
    config:
      storage:
        reserve-space: "10GiB"
```

Apply:

```bash
kubectl create namespace massive-storage
kubectl apply -f tikv-cluster.yaml
```

### Deploy Massive Storage

Create `massive-storage-deployment.yaml`:

```yaml
apiVersion: v1
kind: Secret
metadata:
  name: massive-storage-credentials
  namespace: massive-storage
type: Opaque
stringData:
  access-key: "your-access-key"
  secret-key: "your-secret-key"
---
apiVersion: apps/v1
kind: Deployment
metadata:
  name: massive-storage
  namespace: massive-storage
spec:
  replicas: 3
  selector:
    matchLabels:
      app: massive-storage
  template:
    metadata:
      labels:
        app: massive-storage
    spec:
      containers:
      - name: massive-storage
        image: massive-storage:latest
        ports:
        - containerPort: 8080
          name: http
        env:
        - name: STORAGE_MODE
          value: "distributed"
        - name: TIKV_PD_ADDRS
          value: "massive-storage-tikv-pd:2379"
        - name: SEAWEEDFS_MASTER_URL
          value: "http://seaweedfs-master:9333"
        - name: LISTEN_ADDR
          value: ":8080"
        - name: ENABLE_AUTH
          value: "true"
        - name: ACCESS_KEY
          valueFrom:
            secretKeyRef:
              name: massive-storage-credentials
              key: access-key
        - name: SECRET_KEY
          valueFrom:
            secretKeyRef:
              name: massive-storage-credentials
              key: secret-key
        livenessProbe:
          httpGet:
            path: /
            port: 8080
          initialDelaySeconds: 10
          periodSeconds: 30
        readinessProbe:
          httpGet:
            path: /
            port: 8080
          initialDelaySeconds: 5
          periodSeconds: 10
        resources:
          requests:
            memory: "512Mi"
            cpu: "500m"
          limits:
            memory: "2Gi"
            cpu: "2000m"
---
apiVersion: v1
kind: Service
metadata:
  name: massive-storage
  namespace: massive-storage
spec:
  type: LoadBalancer
  selector:
    app: massive-storage
  ports:
  - port: 80
    targetPort: 8080
    protocol: TCP
    name: http
```

Apply:

```bash
kubectl apply -f massive-storage-deployment.yaml
```

### Expose Service

```bash
# Get load balancer IP
kubectl get svc massive-storage -n massive-storage

# Or use Ingress
kubectl apply -f - <<EOF
apiVersion: networking.k8s.io/v1
kind: Ingress
metadata:
  name: massive-storage
  namespace: massive-storage
  annotations:
    kubernetes.io/ingress.class: nginx
    cert-manager.io/cluster-issuer: letsencrypt-prod
spec:
  tls:
  - hosts:
    - s3.example.com
    secretName: massive-storage-tls
  rules:
  - host: s3.example.com
    http:
      paths:
      - path: /
        pathType: Prefix
        backend:
          service:
            name: massive-storage
            port:
              number: 80
EOF
```

## Configuration Management

### Using Configuration File

Create `config.json`:

```json
{
  "storageMode": "distributed",
  "dataDir": "/data",
  "listenAddr": ":8080",
  "accessKey": "your-access-key",
  "secretKey": "your-secret-key",
  "enableAuth": true,
  "maxObjectSize": 5368709120,
  "tikv": {
    "pdAddrs": ["pd1:2379", "pd2:2379", "pd3:2379"]
  },
  "seaweedfs": {
    "masterURL": "http://seaweed-master:9333"
  }
}
```

Run with config file:

```bash
./massive-storage server --config=config.json
```

## Monitoring and Logging

### Logging

Logs are written to stdout/stderr in JSON format. Collect with:

- **Docker**: `docker logs massive-storage`
- **Systemd**: `journalctl -u massive-storage -f`
- **Kubernetes**: `kubectl logs -f deployment/massive-storage -n massive-storage`

### Metrics (Future)

Prometheus metrics will be exposed on `/metrics` endpoint.

## Backup and Recovery

### Local Mode Backup

```bash
# Backup data directory
tar -czf backup-$(date +%Y%m%d).tar.gz /path/to/data

# Restore
tar -xzf backup-20240101.tar.gz -C /path/to/restore
```

### Distributed Mode Backup

**TiKV Backup** (use BR - Backup & Restore tool):
```bash
br backup full \
  --pd "pd1.example.com:2379" \
  --storage "s3://backup-bucket/tikv-backup" \
  --s3.region "us-west-2"
```

**SeaweedFS Backup**:
- Backup volume data directories
- Or use SeaweedFS replication features

## Security Considerations

### Production Checklist

- [ ] Enable authentication (`ENABLE_AUTH=true`)
- [ ] Use strong access and secret keys
- [ ] Deploy behind HTTPS/TLS (use reverse proxy)
- [ ] Restrict network access to TiKV and SeaweedFS
- [ ] Use firewall rules to limit access
- [ ] Regular security updates
- [ ] Monitor for suspicious activity
- [ ] Implement backup strategy
- [ ] Use secrets management (Vault, K8s Secrets, etc.)
- [ ] Enable audit logging

### Network Security

```
┌─────────────┐
│   Internet  │
└──────┬──────┘
       │ HTTPS
       │
┌──────▼──────────┐
│  Load Balancer  │
│   (nginx/ALB)   │
└──────┬──────────┘
       │ HTTP
       │
┌──────▼──────────────┐
│ Massive Storage     │  ← Public subnet
└──────┬──────────────┘
       │
       │ Internal network
       │
┌──────▼──────┬────────────┐
│   TiKV      │ SeaweedFS  │  ← Private subnet
└─────────────┴────────────┘
```

## Troubleshooting

### Common Issues

**Service not starting**:
```bash
# Check logs
journalctl -u massive-storage -n 100

# Verify connectivity to TiKV
curl http://pd1.example.com:2379/health

# Verify connectivity to SeaweedFS
curl http://seaweed-master.example.com:9333/dir/status
```

**Performance issues**:
- Check TiKV cluster health
- Monitor disk I/O
- Check network latency
- Review resource allocation

**Data inconsistency**:
- Check TiKV region status
- Verify SeaweedFS replication
- Review application logs

## References

- [Configuration Guide](CONFIGURATION.md)
- [Architecture Documentation](ARCHITECTURE.md)
- [TiKV Deployment](https://tikv.org/docs/latest/deploy/install/install/)
- [SeaweedFS Deployment](https://github.com/seaweedfs/seaweedfs/wiki/Getting-Started)
