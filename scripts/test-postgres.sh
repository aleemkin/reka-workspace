#!/usr/bin/env bash
# Every database test uses isolated schemas; never point this at production.
set -euo pipefail
cd "$(dirname "$0")/.."
if [[ -z "${REKA_TEST_POSTGRES_DSN:-}" ]]; then
  postgres_bin=''
  if command -v pg_config >/dev/null 2>&1; then postgres_bin="$(pg_config --bindir)"; fi
  if [[ ! -x "$postgres_bin/initdb" ]] && command -v initdb >/dev/null 2>&1; then postgres_bin="$(dirname "$(command -v initdb)")"; fi
  if [[ -x "$postgres_bin/initdb" ]]; then
    postgres_work="$(mktemp -d /tmp/reka-postgres-test.XXXXXXXX)"
    postgres_port="$(python3 -c 'import socket; s=socket.socket(); s.bind(("127.0.0.1",0)); print(s.getsockname()[1]); s.close()')"
    cleanup() {
      "$postgres_bin/pg_ctl" -D "$postgres_work/data" -m immediate stop >/dev/null 2>&1 || true
      rm -rf -- "$postgres_work"
    }
    trap cleanup EXIT
    "$postgres_bin/initdb" -D "$postgres_work/data" -U reka --auth=trust --no-locale >/dev/null
    "$postgres_bin/pg_ctl" -D "$postgres_work/data" -l "$postgres_work/server.log" -o "-k $postgres_work -h 127.0.0.1 -p $postgres_port" -w start >/dev/null
    "$postgres_bin/createdb" -h 127.0.0.1 -p "$postgres_port" -U reka reka_test
    export REKA_TEST_POSTGRES_DSN="postgres://reka@127.0.0.1:$postgres_port/reka_test?sslmode=disable"
  else
    if command -v docker >/dev/null 2>&1; then container_runtime=docker
    elif command -v podman >/dev/null 2>&1; then container_runtime=podman
    else printf 'Install PostgreSQL server tools or Docker/Podman, or set REKA_TEST_POSTGRES_DSN.\n' >&2; exit 1; fi
    database_container="$("$container_runtime" run --rm -d -e POSTGRES_USER=reka -e POSTGRES_PASSWORD=fixture-only -e POSTGRES_DB=reka_test -p 127.0.0.1::5432 docker.io/library/postgres:16-alpine)"
    cleanup() { "$container_runtime" stop -t 3 "$database_container" >/dev/null 2>&1 || true; }
    trap cleanup EXIT
    postgres_port="$("$container_runtime" port "$database_container" 5432/tcp | sed -n 's/^127\.0\.0\.1://p')"
    if [[ ! "$postgres_port" =~ ^[0-9]+$ ]]; then printf 'Could not discover isolated database port.\n' >&2; exit 1; fi
    for ((try=0; try<60; try++)); do
      if "$container_runtime" exec "$database_container" pg_isready -U reka -d reka_test >/dev/null 2>&1; then break; fi
      sleep 1
    done
    "$container_runtime" exec "$database_container" pg_isready -U reka -d reka_test >/dev/null
    export REKA_TEST_POSTGRES_DSN="postgres://reka:fixture-only@127.0.0.1:$postgres_port/reka_test?sslmode=disable"
  fi
fi
if [[ $# -eq 0 ]]; then set -- go test ./...; fi
"$@"
