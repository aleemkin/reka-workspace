#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
if [[ -z "${REKA_TEST_COUCHDB_URL:-}" ]]; then
  if command -v docker >/dev/null 2>&1; then runtime=docker; else runtime=podman; fi
  couch_container="$("$runtime" create -e COUCHDB_USER=test-admin -e COUCHDB_PASSWORD=fixture-only -e 'ERL_FLAGS=+S 2:2 +SDio 1 +SDcpu 1' -p 127.0.0.1::5984 docker.io/library/couchdb:3.5.1)"
  cleanup() { "$runtime" rm -f -v "$couch_container" >/dev/null 2>&1 || true; }
  trap cleanup EXIT
  if ! "$runtime" start "$couch_container" >/dev/null; then
    "$runtime" logs --tail 30 "$couch_container" >&2
    exit 1
  fi
  port="$("$runtime" port "$couch_container" 5984/tcp | sed -n 's/^127\.0\.0\.1://p')"
  [[ "$port" =~ ^[0-9]+$ ]]
  export REKA_TEST_COUCHDB_URL="http://127.0.0.1:$port"
  export REKA_TEST_COUCHDB_USER=test-admin REKA_TEST_COUCHDB_PASSWORD=fixture-only
  for ((attempt=0; attempt<60; attempt++)); do
    if curl -fsS -u test-admin:fixture-only "$REKA_TEST_COUCHDB_URL/_up" >/dev/null 2>&1; then break; fi
    sleep 1
  done
  if ! curl -fsS -u test-admin:fixture-only "$REKA_TEST_COUCHDB_URL/_up" >/dev/null; then
    "$runtime" logs --tail 30 "$couch_container" >&2
    exit 1
  fi
fi
if [[ $# -eq 0 ]]; then set -- ./scripts/test-postgres.sh go test ./...; fi
"$@"
