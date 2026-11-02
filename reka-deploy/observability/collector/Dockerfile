FROM golang:1.26.0-alpine AS launcher
WORKDIR /src
COPY launcher.go .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /collector-entrypoint launcher.go

FROM otel/opentelemetry-collector-contrib:0.164.0
COPY --from=launcher /collector-entrypoint /collector-entrypoint
USER 10001:10001
ENTRYPOINT ["/collector-entrypoint"]
CMD ["--config=/etc/otelcol/config.yaml"]
