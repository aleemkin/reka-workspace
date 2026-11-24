#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
read -r -a compose_cmd <<< "${COMPOSE:-docker compose}"
export COUCHDB_USER="${COUCHDB_USER:-reka}" COUCHDB_PASSWORD="${COUCHDB_PASSWORD:-development-only}"
"${compose_cmd[@]}" up -d --wait postgres couchdb fake-ai recordings
for attempt in {1..30}; do
  if curl -fsS http://127.0.0.1:9000/ >/dev/null; then break; fi
  sleep 1
done
curl -fsS -X PUT http://127.0.0.1:9000/reka-recordings >/dev/null
if [[ "${REKA_DEV_TTS:-0}" == 1 ]]; then
  "${compose_cmd[@]}" --profile tts up -d tts
  export TTS_URL=http://127.0.0.1:9092
fi
make build
mkdir -p .secrets/dev
if [[ ! -f .secrets/dev/chatgpt.key ]]; then
  (umask 077; openssl rand -base64 32 > .secrets/dev/chatgpt.key)
fi
export CHATGPT_CREDENTIAL_KEY="$(cat .secrets/dev/chatgpt.key)"
(umask 077; printf '%s\n' '[{"name":"development","accountId":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","apiToken":"development-only","weight":1}]' > .secrets/dev/accounts.json)
export COUCHDB_URL=http://127.0.0.1:5984
export DATABASE_URL='postgres://reka:development-only@127.0.0.1:5432/reka?sslmode=disable'
export WORKERS_AI_ACCOUNTS_FILE="$PWD/.secrets/dev/accounts.json"
export WORKERS_AI_BASE_URL=http://127.0.0.1:9080
export REKA_DEV_AI_URL=http://127.0.0.1:9080/learning
export RECORDINGS_ENDPOINT=http://127.0.0.1:9000 RECORDINGS_BUCKET=reka-recordings
export RECORDINGS_ACCESS_KEY_ID=reka-dev RECORDINGS_SECRET_ACCESS_KEY=development-only
export PUBLIC_BASE_URL=http://localhost:8080
export REKA_DEVELOPMENT=1 HTTP_ADDR=127.0.0.1:8080
export NATIVE_CLIENTS='[{"client_id":"obsidian","redirect_uris":["obsidian://reka/auth"]}]'
bin/reka-api migrate
pids=()
cleanup() { if (("${#pids[@]}")); then kill "${pids[@]}" 2>/dev/null || true; fi; wait || true; }
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM
PROBE_ADDR=127.0.0.1:8081 bin/reka-api api & pids+=("$!")
PROBE_ADDR=127.0.0.1:8082 bin/reka-transcribe & pids+=("$!")
PROBE_ADDR=127.0.0.1:8083 bin/reka-learning worker & pids+=("$!")
PROBE_ADDR=127.0.0.1:8084 bin/reka-learning ingest & pids+=("$!")
printf 'Development backend at http://localhost:8080.\nBuild the plugin with REKA_BASE_URL=http://localhost:8080 npm run dev.\n'
wait -n "${pids[@]}"
