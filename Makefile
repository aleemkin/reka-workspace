.DEFAULT_GOAL := test

.PHONY: test test-unit vet race lint build images chart-test generate dev-certs clean

# Full suite against a disposable PostgreSQL (or REKA_TEST_POSTGRES_DSN).
test:
	./scripts/test-postgres.sh go test ./...

# Tests that need no database.
test-unit:
	go test ./internal/inference/... ./internal/platform/probes/... ./internal/platform/workersai/... ./internal/contracts/... ./internal/commerce/pricing/... ./internal/core/domain/... ./internal/archtest/...

vet:
	go vet ./...

race:
	./scripts/test-postgres.sh go test -race ./...

lint: vet
	staticcheck ./...
	deadcode -test ./...

build:
	mkdir -p bin
	for service in reka-core reka-inference reka-commerce; do \
		CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o bin/$$service ./cmd/$$service; \
	done

# Builds every image locally; see docker-bake.hcl to publish.
images:
	docker buildx bake

# Lints and renders the chart in each observability mode and validates the manifests.
chart-test:
	./scripts/test-chart.sh

# Regenerates protobuf code (requires buf, protoc-gen-go and protoc-gen-go-grpc).
generate:
	cd internal/contracts && buf generate

# mTLS certificates for running the services locally.
dev-certs:
	go run ./tools/devcerts --out .secrets/dev-pki

# Remove reproducible local binaries and release outputs.
clean:
	rm -rf -- bin dist
