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

WORKDIR /app

# Copy the binary from builder
COPY --from=builder /build/massive-storage /app/massive-storage

# Create data directory
RUN mkdir -p /data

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

# Run the application
ENTRYPOINT ["/app/massive-storage"]
CMD ["serve"]
