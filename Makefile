.DEFAULT_GOAL := test

.PHONY: test test-unit vet race lint build images chart-test load-test clean

test:
	./scripts/test-couchdb.sh ./scripts/test-postgres.sh go test ./...

test-unit:
	go test ./internal/app ./internal/httpapi/... ./internal/knowledge/learning/extract \
		./internal/knowledge/notes/couchdb \
		./internal/practice/fsrs ./internal/practice/grading/... \
		./internal/speech/workersai/... ./internal/speech/recordings ./tests/architecture/...

vet:
	go vet ./...

race:
	./scripts/test-couchdb.sh ./scripts/test-postgres.sh go test -race ./...

lint: vet
	go run honnef.co/go/tools/cmd/staticcheck@2026.2.2 ./...
	go run golang.org/x/tools/cmd/deadcode@v0.52.0 -test ./...

build:
	mkdir -p bin
	set -e; for service in reka-api reka-learning reka-transcribe reka-tts; do \
		CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o bin/$$service ./cmd/$$service; \
	done

images:
	docker buildx bake

chart-test:
	./scripts/test-chart.sh

load-test:
	REKA_RUN_LOADTEST=1 ./scripts/test-couchdb.sh ./scripts/test-postgres.sh go test -count=1 -timeout=15m -v ./tests/load -run '^TestK6$$'

clean:
	rm -rf -- bin dist \
		obsidian/dist obsidian/main.js obsidian/main.js.map

.PHONY: dev
dev:
	./scripts/dev.sh
