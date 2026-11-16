# Local workload tests

`make load-test` starts disposable PostgreSQL, seeds independent learners and
vaults, serves the real Core HTTP router on loopback, runs the job worker, and
executes k6. Audio decoding, authorization, SQL, notifications, evaluation
commits, and scheduling use production code. Speech and learning providers are
deterministic local fakes; no credentials or paid provider calls are needed.

Install the pinned k6 CLI once:

```sh
go install go.k6.io/k6/v2@v2.0.0
make load-test
```

Each iteration reads practice summary, analytics and history, uploads a note,
selects a question, submits a generated WAV, and waits for evaluation. Uploaded
notes retain the production two-minute extraction quiet period. Short runs
exercise enqueueing; they do not measure extraction throughput. Evaluation and
follow-up question jobs execute during the run.

| Variable | Default | Meaning |
|---|---|---|
| `K6_VUS` | `5` | Concurrent learners; VUs share vaults when this exceeds the seeded user count |
| `K6_DURATION` | `30s` | Workload duration, plus time to finish in-flight iterations |
| `REKA_LOAD_USERS` | `5` | Independent tenants |
| `REKA_LOAD_CONCEPTS` | `200` | Seeded concepts and questions per vault |
| `REKA_LOAD_AUDIO_LIMIT` | User count | Fleet-wide audio admission slots; per-tenant limit remains one |
| `REKA_LOAD_ASR_MS` | `10` | Fake speech-provider delay in milliseconds |
| `REKA_LOAD_SUMMARY` | `.generated/loadtest/summary.json` at repository root | JSON summary destination; custom paths are relative to `tools/loadtest` |

For example, exercise larger vaults and contention between clients:

```sh
K6_VUS=10 REKA_LOAD_USERS=5 REKA_LOAD_CONCEPTS=1000 K6_DURATION=2m make load-test
```

Thresholds fail the command on request errors, failed business checks, slow
summary/sync operations, or slow answer-to-feedback completion. At least one
question must be served and completed. Submitted/skipped concepts enter the production cooldown, so use enough concepts for longer runs and inspect the
`practice_served` count to distinguish useful practice traffic from empty queues.
Audio admission rejections count as failures; lower the audio limit explicitly
when exploring saturation.

The fixture is one API and worker process with a shared database pool. Its
latency is a local regression baseline, not a prediction of production provider
latency, billing performance, or capacity across replicas. Cross-service mTLS
and accounting invariants remain covered by `internal/e2e`.

Tests remove their schemas and temporary bearer tokens on exit. The JSON summary
contains aggregate metrics; request tags omit URLs and credentials.
