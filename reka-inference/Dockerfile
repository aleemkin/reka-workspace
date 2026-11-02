FROM golang:1.26-alpine AS build
WORKDIR /src
COPY go.work go.work.sum ./
COPY reka-core ./reka-core
COPY reka-inference ./reka-inference
COPY reka-commerce ./reka-commerce
COPY reka-contracts ./reka-contracts
COPY reka-platform ./reka-platform
ARG SERVICE=server
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/reka-service ./reka-inference/cmd/${SERVICE}
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/rpc-health ./reka-platform/cmd/health
FROM alpine:3.22
RUN apk add --no-cache ca-certificates tzdata && addgroup -g 10001 -S reka && adduser -u 10001 -S reka -G reka && mkdir /data && chown 10001:10001 /data
COPY --from=build /out/ /usr/local/bin/
USER 10001:10001
ENTRYPOINT ["/usr/local/bin/reka-service"]
