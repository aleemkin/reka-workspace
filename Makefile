.DEFAULT_GOAL := test
GO_MODULES := ./reka-core/... ./reka-inference/... ./reka-commerce/... ./reka-contracts/... ./reka-platform/...
.PHONY: test test-fast vet race build pki deployment-test standalone-check release-artifacts observability-test generate architecture-check postgres-test
# Focused deterministic checks without PostgreSQL; the full suite remains `test`.
FAST_PACKAGES := ./reka-core/internal/domain/... ./reka-core/internal/service/practice/... ./reka-core/internal/httpapi/httputil/... ./reka-commerce/pricing/... ./reka-inference/internal/tasks/...
test-fast:
	go test $(FAST_PACKAGES)

test:
	go test $(GO_MODULES)
	python3 scripts/check-architecture.py
vet:
	go vet $(GO_MODULES)
race:
	go test -race $(GO_MODULES)
build:
	mkdir -p bin
	CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o bin/reka-server ./reka-core/cmd/server
	CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o bin/reka-llm ./reka-inference/cmd/server
	CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o bin/reka-whisper ./reka-inference/cmd/whisper
	CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o bin/reka-commerce ./reka-commerce/cmd/server
	CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o bin/rpc-health ./reka-platform/cmd/health
	CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o bin/reka-pki ./reka-platform/cmd/pki
pki:
	go run ./reka-platform/cmd/pki --out .secrets/pki
deployment-test:
	python3 -m unittest discover -s reka-deploy/tests -v
standalone-check:
	python3 scripts/check-standalone.py --build
release-artifacts:
	python3 scripts/build-release.py
observability-test:
	docker build -t ghcr.io/aleemkin/reka-collector:workspace reka-deploy/observability/collector
	python3 reka-deploy/observability/test.py
generate:
	protoc -I reka-contracts --go_out=reka-contracts --go_opt=paths=source_relative --go-grpc_out=reka-contracts --go-grpc_opt=paths=source_relative reka-contracts/rpc/v1/commerce.proto reka-contracts/rpc/v1/learning.proto reka-contracts/rpc/v1/services.proto
postgres-test:
	./scripts/test-postgres.sh

architecture-check:
	python3 scripts/check-architecture.py
