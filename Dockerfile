# Build stage
FROM golang:1.24-alpine AS builder

WORKDIR /build

# Copy go mod files
COPY go.mod go.sum ./
RUN go mod download

# Copy source code
COPY . .

# Build the binary
RUN CGO_ENABLED=0 GOOS=linux go build \
    -ldflags="-w -s" \
    -o massive-storage \
    ./cmd/massive-storage

# Runtime stage
FROM alpine:latest

# Install ca-certificates for HTTPS requests
RUN apk --no-cache add ca-certificates tzdata

# Create non-root user
RUN addgroup -g 1000 storage && \
    adduser -D -u 1000 -G storage storage

WORKDIR /app

# Copy the binary from builder
COPY --from=builder /build/massive-storage /app/massive-storage

# Create data directory with proper permissions
RUN mkdir -p /data && \
    chown -R storage:storage /app /data

# Switch to non-root user
USER storage

# Expose S3 API port
EXPOSE 8080

# Environment variables with defaults
ENV STORAGE_MODE=local \
    DATA_DIR=/data \
    LISTEN_ADDR=:8080 \
    ENABLE_AUTH=true \
    MAX_OBJECT_SIZE=5368709120

# Volume for data persistence
VOLUME ["/data"]

# Health check
HEALTHCHECK --interval=30s --timeout=10s --start-period=5s --retries=3 \
    CMD wget --no-verbose --tries=1 --spider http://localhost:8080/ || exit 1

# Run the application
ENTRYPOINT ["/app/massive-storage"]
CMD ["serve"]
