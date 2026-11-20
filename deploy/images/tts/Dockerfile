# syntax=docker/dockerfile:1
FROM golang:1.27.4-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
COPY cmd/reka-tts ./cmd/reka-tts
COPY internal/speech/tts ./internal/speech/tts
COPY internal/speech/pockettts ./internal/speech/pockettts
COPY internal/platform/telemetry ./internal/platform/telemetry
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/reka-tts ./cmd/reka-tts

FROM ubuntu:24.04 AS assets
RUN apt-get update && apt-get install -y --no-install-recommends ca-certificates curl libstdc++6 && rm -rf /var/lib/apt/lists/*
COPY deploy/images/tts/fetch-assets.sh deploy/images/tts/THIRD_PARTY_NOTICES /build/
RUN REKA_TTS_NOTICES=/build/THIRD_PARTY_NOTICES sh /build/fetch-assets.sh /opt/pocket-tts

FROM ubuntu:24.04
RUN apt-get update && apt-get install -y --no-install-recommends ca-certificates libstdc++6 && rm -rf /var/lib/apt/lists/* \
 && useradd --uid 10001 --user-group --home-dir /tmp --no-create-home reka
COPY --from=assets /opt/pocket-tts /opt/pocket-tts
COPY deploy/images/tts/previews/ /opt/pocket-tts/previews/
COPY --from=build /out/reka-tts /usr/local/bin/reka-tts
USER 10001:10001
EXPOSE 9092
ENTRYPOINT ["/usr/local/bin/reka-tts"]
