# Reka Platform

Shared infrastructure: telemetry, mTLS gRPC transport, health probes, workload PKI tooling and read-only schema-version checks. Platform packages do not import service modules. SQL pool metrics live in the separate `telemetry/sqlmetrics` package, keeping the default telemetry package free of SQL pools.

Transport uses active-call keepalives at 60 seconds with a 20-second timeout and matching server enforcement. Learning calls have a 330-second budget, provider generations 110 seconds, and Commerce calls 10 seconds. Servers allow 345 seconds to drain; Kubernetes allows 360 seconds before termination.

`cmd/pki` creates operator-managed workload identities. `cmd/health` probes HTTPS and gRPC. `testdb` creates isolated PostgreSQL schemas for integration tests; its SQL driver is excluded from production Inference dependency graphs. Telemetry retains its local Unix socket transport.
