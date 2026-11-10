.DEFAULT_GOAL := test

.PHONY: test test-unit vet race lint build images chart-test generate generate-sql check-sql load-test dev-certs clean

SQLC := go run github.com/sqlc-dev/sqlc/cmd/sqlc@v1.31.1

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

# SQL query code is committed; normal builds do not run the generator.
generate-sql:
	$(SQLC) generate

check-sql:
	$(SQLC) diff

# Disposable PostgreSQL, real HTTP handlers, and fake inference. Requires k6.
load-test:
	REKA_RUN_LOADTEST=1 ./scripts/test-postgres.sh go test -count=1 -timeout=15m -v ./tools/loadtest -run '^TestK6$$'

# mTLS certificates for running the services locally.
dev-certs:
	go run ./tools/devcerts --out .secrets/dev-pki

# Remove generated server and client outputs; retain sources, dependencies and credentials.
clean:
	rm -rf -- bin dist \
		mobile_app/build mobile_app/.dart_tool mobile_app/.widget_preview \
		mobile_app/.flutter-plugins-dependencies mobile_app/android/.gradle mobile_app/android/.kotlin \
		obsidian_plugin/dist obsidian_plugin/main.js obsidian_plugin/main.js.map
