# Reka simplification: implementation record

16 November 2026. This replaces the planning draft; current behavior is documented
in [README](README.md) and [Architecture](docs/ARCHITECTURE.md).

## Result

- **Two services:** Core and Inference.
- **Three application Deployments:** Core API, Core worker and Inference.
- **One database:** PostgreSQL owns product state, jobs, billing and provider quotas.
- **One client:** the TypeScript Obsidian plugin. Flutter is deleted.
- **Production:** Kubernetes/Helm. **Development:** local Compose dependencies and two Go binaries.

Commerce's accounting/payment/quota implementation moved into Core. The Commerce
binary/workload and broad payment/admin RPC API are deleted. Inference keeps its
own provider credentials, task prompts, response validation and STT, with no SQL.
Only a narrow six-method mTLS Admission contract remains for capacity/funds,
usage and replay checkpoints.

Practice now observes/resumes an existing pending attempt, acquires under a vault
lock, and skips explicitly. A forward migration resolves duplicate pending
attempts and enforces uniqueness. Upload digest/ownership checks prevent concurrent
or accepted replay from launching another transcription/evaluation. Interrupted
calls require explicit recovery after the safety window. Closing practice does
not update FSRS or create a grade.

The plugin includes practice/results, recording/preview/rerecord, device TTS,
source navigation, learning settings, browser billing and restart recovery.
Backend STT stays authoritative. Local voices are preferred; remote TTS voices
require consent. There is no client-side model bundle or backend TTS service.

Telemetry uses direct OTLP and one official node Collector, with container logs,
privacy allowlists and bounded export. Application sidecars, custom collector
image/launcher and unused local monitoring stacks are removed. The PostgreSQL +
restic backup image and recovery checks are retained.

Unconsumed phonetic/key-term/delivery analysis, fake session start/finish APIs,
old build targets, stale docs, the original plan, deployment scratch files and
old generated scratch directories are removed. No legacy Flutter compatibility
layer or second billing implementation remains.

## Safeguards retained

Tenant authorization, source/version validation, immutable task/tariff snapshots,
PostgreSQL transactions, queue leases/fencing, bounded retries, replay checkpoints,
integer double-entry money, quota reservations, verified payments, mTLS, default-deny
network policy, probes/drain, image pinning, encrypted backups and restore checks.

Provider execution is not claimed to be exactly once. A single VM is not HA.

## Handoff

[Development](docs/DEVELOPMENT.md) explains `make dev`, builds and tests.
[Deployment](docs/DEPLOYMENT.md) gives the controlled schema/topology cutover,
private-values migration and rollback limitations. [Plugin instructions](obsidian_plugin/README.md)
cover installation and voice practice.

## Verification

The complete Go suite and the actual TypeScript-to-Core publisher/auth bridge
passed against isolated PostgreSQL. The backend race suite passed, including
cross-connection upload fencing, pending-question acquisition, and the version-2
to version-3 migration with duplicate/stale pending attempts. Vet, staticcheck,
deadcode and the generated SQL comparison passed.

Go is pinned to 1.26.11 in the module, CI and container builder after the scan
identified [GO-2026-6859](https://pkg.go.dev/vuln/GO-2026-6859). The patched-toolchain
race suite and vulnerability scan passed; no reachable vulnerabilities were
reported. Protobuf regeneration also reproduced the checked-in output.

The plugin's 28 checks and production bundle/package build passed. Core,
Inference and backup images built locally. Helm lint, chart regression tests and
Kubernetes schema validation passed for both telemetry modes; cert-manager CRDs
were intentionally skipped by the generic schema validator. The official
Collector accepted the rendered configuration. An offline encrypted-backup
restore exercised data fidelity, ledger invariants and recovery gates.

A real local Core/Inference run with the development fake provider completed
publishing, extraction, question generation, pending resume, STT, grading and
FSRS update. The five-second k6 fixture completed 18 practice flows with 162/162
checks passing and zero HTTP failures. This is a functional smoke check, not a
production capacity measurement. The disposable PostgreSQL helper also created
and removed its own container successfully.

Local code/artifact checks do not deploy Azure. Actual installed Obsidian,
Google browser return and device microphone/TTS checks remain operational
acceptance tasks; no real payments or paid model calls are implied.
