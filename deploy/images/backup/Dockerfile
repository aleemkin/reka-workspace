ARG POSTGRES_IMAGE=postgres:16-alpine
FROM ${POSTGRES_IMAGE}
RUN apk add --no-cache restic python3 ca-certificates && addgroup -g 10001 -S reka && adduser -u 10001 -G reka -S reka && mkdir /work && chown 10001:10001 /work
COPY backup.py /usr/local/lib/reka-backup.py
USER 10001:10001
WORKDIR /work
ENTRYPOINT ["python3", "/usr/local/lib/reka-backup.py"]
