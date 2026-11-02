# Reka Core

Core owns HTTPS, authentication and tenant authorization, notes/practice state, FSRS, deterministic grading and durable job leases. Typed learning RPCs delegate prompt construction, output validation and repair to Inference. Typed billing RPCs delegate payment workflows and accounting to Commerce.

The billing portal retains browser sessions and CSRF checks. Webhooks forward their exact bounded body bytes and signature without JSON decoding. Core receives no Razorpay secret or checkpoint key.

Core uses PostgreSQL only. `reka-server db migrate` is an explicit operator command; runtime startup checks activation and schema versions. Every job snapshots model, tariff and learning-task version. Domain writes remain fenced by the claim token. The small `reka-commerce/coordination` package attaches audio holds within the same transaction as evaluation-job creation.

Run `../scripts/test-postgres.sh` from this directory, or use the root Makefile. Configuration requires PostgreSQL, operator-managed HTTPS certificates, the three RPC targets, an HTTPS public origin and explicit model profiles. See [architecture](../reka-deploy/docs/ARCHITECTURE.md) and [deployment](../reka-deploy/README.md).
