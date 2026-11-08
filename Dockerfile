# syntax=docker/dockerfile:1
# Builds every Reka service image. Select one with --target (core, inference,
# commerce); docker-bake.hcl builds them all.

FROM golang:1.26-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download
COPY cmd ./cmd
COPY internal ./internal
ARG TARGETOS TARGETARCH
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    for service in reka-core reka-inference reka-commerce; do \
      CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags="-s -w" -o /out/$service ./cmd/$service; \
    done

FROM alpine:3.22 AS runtime
RUN apk add --no-cache ca-certificates tzdata \
 && addgroup -g 10001 -S reka && adduser -u 10001 -S reka -G reka \
 && mkdir /data && chown 10001:10001 /data
USER 10001:10001

FROM runtime AS core
USER root
RUN apk add --no-cache ffmpeg
USER 10001:10001
COPY --from=build /out/reka-core /usr/local/bin/reka-core
ENTRYPOINT ["/usr/local/bin/reka-core"]
CMD ["api"]

FROM runtime AS inference
COPY --from=build /out/reka-inference /usr/local/bin/reka-inference
ENTRYPOINT ["/usr/local/bin/reka-inference"]

FROM runtime AS commerce
COPY --from=build /out/reka-commerce /usr/local/bin/reka-commerce
ENTRYPOINT ["/usr/local/bin/reka-commerce"]
CMD ["serve"]
