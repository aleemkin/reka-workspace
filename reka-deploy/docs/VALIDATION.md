# Architecture refactor validation — 2 November 2026

This report covers the current staged workspace. Checks used disposable local PostgreSQL schemas, local workload certificates and fake upstreams. The four-service smoke test made no provider or payment requests.

| Check | Result |
| --- | --- |
| Full Go suites across all five modules | Passed with mandatory PostgreSQL fixtures |
| Race detector across all five modules | Passed |
| `go vet` | Passed |
| Production dependency boundaries | Passed: Inference has no SQL pool, registered database driver, Core dependency or Commerce implementation dependency; Core uses only Commerce bootstrap/coordination packages |
| Static native Linux builds | All six commands built with `CGO_ENABLED=0`, `-trimpath`, and stripped symbols |
| Four compiled services | Passed mTLS startup, unauthenticated API rejection, hosted TLS metadata, readiness withdrawal during Whisper loss, liveness and dependency recovery |
| Source-copy portability | Copied workspace passed PostgreSQL tests, vet, deployment checks, static builds and module resolution outside the original repository |
| Deployment tests | 19 passed |
| Webhook forwarding | Signed bytes preserved through Core HTTP and typed Commerce RPC, including whitespace and malformed JSON; oversized bodies rejected before forwarding |
| Learning task ownership | Typed RPC executes prompt repair in Inference, preserves model/tenant/job/claim/tariff and stable repair IDs, rejects unsupported task versions and unauthorized workloads |
| Startup version gate | Rejects absent, older and newer schemas; checks succeed in a read-only transaction and never create migration tables |
| Durable work drain | Active job finishes and commits its persisted task version after new claims stop |
| Accounting and concurrency | Existing PostgreSQL tests pass for exact integer money, tenant/role restrictions, atomic quota/fund admission, idempotent settlement/checkpoint replay, lease fencing and replica-wide speech allowance |
| FSRS/evaluation | Mathematical source files are unchanged; domain and worker suites pass |

Repeat the main checks with:

```sh
make postgres-test
./scripts/test-postgres.sh make race
make build
./scripts/test-postgres.sh python3 reka-deploy/tests/test_stack.py
make standalone-check
```

An existing isolated server can be supplied through `REKA_TEST_POSTGRES_DSN`. The test wrapper otherwise starts and cleans up a disposable PostgreSQL server. Ordinary integration tests fail when the database is unavailable.

The refactor has not been deployed or published. Container images, ARM64 runtime behavior, live Razorpay/Gemini/Workers AI requests, production load, recovery exercises and infrastructure-specific rollout checks require their respective environments. Earlier validation of the previous architecture does not establish those results for this refactor. Billing remains shadow by default and autoscaling remains opt-in.
