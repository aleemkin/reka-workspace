# syntax=docker/dockerfile:1

FROM golang:1.27.4-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download
COPY cmd ./cmd
COPY internal ./internal
ARG TARGETOS TARGETARCH
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    set -eu; for service in reka-api reka-learning reka-transcribe; do \
      CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags="-s -w" -o /out/$service ./cmd/$service; \
    done

FROM alpine:3.22 AS runtime
RUN apk add --no-cache ca-certificates tzdata \
 && addgroup -g 10001 -S reka && adduser -u 10001 -S reka -G reka
USER 10001:10001

FROM runtime AS api
COPY --from=build /out/reka-api /usr/local/bin/reka-api
ENTRYPOINT ["/usr/local/bin/reka-api"]

FROM runtime AS learning
COPY --from=build /out/reka-learning /usr/local/bin/reka-learning
ENTRYPOINT ["/usr/local/bin/reka-learning"]

FROM runtime AS transcribe
COPY --from=build /out/reka-transcribe /usr/local/bin/reka-transcribe
ENTRYPOINT ["/usr/local/bin/reka-transcribe"]
