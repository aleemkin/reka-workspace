#!/usr/bin/env bash
# Run integration checks with an isolated PostgreSQL server, or a supplied test DSN.
set -euo pipefail
cd "$(dirname "$0")/.."
if [[ -z "${REKA_TEST_POSTGRES_DSN:-}" ]]; then
  if command -v pg_config >/dev/null 2>&1; then
    postgres_bin="$(pg_config --bindir)"
  else
    postgres_bin="$(dirname "$(command -v initdb)")"
  fi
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
fi
export COMMERCE_TEST_DATABASE_URL="$REKA_TEST_POSTGRES_DSN"
export LLM_TEST_DATABASE_URL="$REKA_TEST_POSTGRES_DSN"
if [[ $# -eq 0 ]]; then
  set -- make test vet deployment-test
fi
"$@"
