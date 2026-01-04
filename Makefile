.PHONY: help build test test-unit test-integration test-integration-local test-integration-distributed test-integration-ci up-test-stack down-test-stack clean lint

help: ## Display this help message
	@echo "Available targets:"
	@grep -E '^[a-zA-Z_-]+:.*?## .*$$' $(MAKEFILE_LIST) | sort | awk 'BEGIN {FS = ":.*?## "}; {printf "  \033[36m%-30s\033[0m %s\n", $$1, $$2}'

build: ## Build the massive-storage binary
	go build -o massive-storage ./cmd/massive-storage

test: test-unit ## Run all tests (unit only by default)

test-unit: ## Run unit tests
	go test -v -race ./...

test-integration: ## Run all integration tests (LocalFS + Distributed)
	@echo "Running LocalFS integration tests..."
	go test -v -tags=integration ./pkg/integration -run TestStorageBackends/localfs
	go test -v -tags=integration ./pkg/integration -run TestMultipartUpload/localfs
	@echo ""
	@echo "Running Distributed integration tests (requires TiKV + SeaweedFS)..."
	@echo "Starting test infrastructure..."
	$(MAKE) up-test-stack
	@echo "Waiting for services to be ready..."
	@sleep 10
	@echo "Running distributed tests..."
	TIKV_PD_ADDRS=127.0.0.1:2379 \
	SEAWEEDFS_MASTER_URL=http://localhost:9333 \
	go test -v -tags integration ./pkg/integration -run TestStorageBackends/distributed
	TIKV_PD_ADDRS=127.0.0.1:2379 \
	SEAWEEDFS_MASTER_URL=http://localhost:9333 \
	go test -v -tags integration ./pkg/integration -run TestMultipartUpload/distributed
	@echo "Stopping test infrastructure..."
	$(MAKE) down-test-stack

test-integration-local: ## Run integration tests with LocalFS backend only
	go test -v -tags=integration ./pkg/integration -run TestStorageBackends/localfs
	go test -v -tags=integration ./pkg/integration -run TestMultipartUpload/localfs

test-integration-distributed: ## Run integration tests with Distributed backend (requires running TiKV + SeaweedFS)
	@echo "Note: This requires TiKV and SeaweedFS to be running."
	@echo "Use 'make up-test-stack' to start them with Docker Compose."
	TIKV_PD_ADDRS=127.0.0.1:2379 \
	SEAWEEDFS_MASTER_URL=http://localhost:9333 \
	go test -v -tags integration ./pkg/integration -run TestStorageBackends/distributed
	TIKV_PD_ADDRS=127.0.0.1:2379 \
	SEAWEEDFS_MASTER_URL=http://localhost:9333 \
	go test -v -tags integration ./pkg/integration -run TestMultipartUpload/distributed

test-integration-ci: ## Run all integration tests for CI (assumes infrastructure is already running)
	@echo "Running LocalFS integration tests..."
	go test -v -tags=integration ./pkg/integration -run TestStorageBackends/localfs
	go test -v -tags=integration ./pkg/integration -run TestMultipartUpload/localfs
	@echo ""
	@echo "Running Distributed integration tests (assumes TiKV + SeaweedFS are running)..."
	TIKV_PD_ADDRS=127.0.0.1:2379 \
	SEAWEEDFS_MASTER_URL=http://localhost:9333 \
	go test -v -tags integration ./pkg/integration -run TestStorageBackends/distributed
	TIKV_PD_ADDRS=127.0.0.1:2379 \
	SEAWEEDFS_MASTER_URL=http://localhost:9333 \
	go test -v -tags integration ./pkg/integration -run TestMultipartUpload/distributed

up-test-stack: ## Start TiKV and SeaweedFS with Docker Compose for integration testing
	docker compose -f docker-compose.test.yml up -d
	@echo "Waiting for services to start..."
	@sleep 5
	@echo "Checking service health..."
	@docker compose -f docker-compose.test.yml ps

down-test-stack: ## Stop and remove test infrastructure
	docker compose -f docker-compose.test.yml down -v

clean: ## Clean build artifacts and temporary files
	rm -f massive-storage
	rm -rf data/
	go clean -cache -testcache

run: build ## Build and run the server locally
	./massive-storage

run-dev: ## Run the server in development mode (no auth, local storage)
	go run ./cmd/massive-storage --data-dir ./data --listen :8080

lint: ## Run golangci-lint (same as CI)
	go run github.com/golangci/golangci-lint/cmd/golangci-lint@v1.64.8 run --timeout=5m

format: ## Format Go code with gofmt and goimports
	@echo "Running gofmt..."
	gofmt -s -w .
	@echo "Running goimports..."
	go run golang.org/x/tools/cmd/goimports@latest -w -local github.com/kamijin-fanta/massive-storage .
