#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
# Override only with a compatible Compose command, for example COMPOSE='podman compose'.
read -r -a compose_cmd <<< "${COMPOSE:-docker compose}"
"${compose_cmd[@]}" up -d --wait postgres
"${compose_cmd[@]}" up -d fake-ai
make build
if [[ -f .secrets/dev-pki/ca.crt ]]; then
  go run ./tools/devcerts --out .secrets/dev-pki --renew
else
  make dev-certs
fi
mkdir -p .secrets/dev
if [[ ! -f .secrets/dev/chatgpt.key ]]; then
  (umask 077; openssl rand -base64 32 > .secrets/dev/chatgpt.key)
fi
export CHATGPT_CREDENTIAL_KEY="$(cat .secrets/dev/chatgpt.key)"
printf '%s\n' '[{"name":"development","accountId":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","apiToken":"development-only","weight":1}]' > .secrets/dev/accounts.json
chmod 600 .secrets/dev/accounts.json
export DATABASE_URL='postgres://reka:development-only@127.0.0.1:5432/reka?sslmode=disable'
export WORKERS_AI_ACCOUNTS_FILE="$PWD/.secrets/dev/accounts.json"
export BILLING_MODE=off PUBLIC_BASE_URL=https://localhost:8443
export REKA_DEVELOPMENT=1 HTTPS_ADDR=127.0.0.1:8443 ADMISSION_LISTEN=127.0.0.1:9093
export INFERENCE_RPC_TARGET=localhost:9091 CORE_RPC_TARGET=localhost:9093
export RPC_CA_FILE="$PWD/.secrets/dev-pki/ca.crt"
export RPC_CERT_FILE="$PWD/.secrets/dev-pki/core/tls.crt" RPC_KEY_FILE="$PWD/.secrets/dev-pki/core/tls.key"
export TLS_CERT_FILE="$RPC_CERT_FILE" TLS_KEY_FILE="$RPC_KEY_FILE"
export NATIVE_CLIENTS='[{"client_id":"obsidian","redirect_uris":["obsidian://reka/auth"]}]'
bin/reka-core migrate
PROBE_ADDR=127.0.0.1:8081 bin/reka-core serve &
core_pid=$!
cleanup() { kill "$core_pid" "${inference_pid:-$core_pid}" 2>/dev/null || true; wait || true; }
trap cleanup EXIT INT TERM
RPC_CERT_FILE="$PWD/.secrets/dev-pki/inference/tls.crt" RPC_KEY_FILE="$PWD/.secrets/dev-pki/inference/tls.key" RPC_LISTEN=127.0.0.1:9091 PROBE_ADDR=127.0.0.1:8082 WORKERS_AI_BASE_URL=http://127.0.0.1:9080 bin/reka-inference &
inference_pid=$!
printf 'Development backend: https://localhost:8443 (trust .secrets/dev-pki/ca.crt for Obsidian).\nBuild plugin with REKA_BASE_URL=https://localhost:8443 npm run dev.\n'
wait -n "$core_pid" "$inference_pid"
