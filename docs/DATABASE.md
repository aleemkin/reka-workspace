# Database

Core owns one PostgreSQL database. API and worker share its transaction boundary;
Inference has no SQL connection. Existing financial tables retain their
`commerce_*` names and migration history so production data is preserved.

Core's numbered migrations live in `internal/core/store/postgres/migrations`.
Billing migrations live in `internal/core/billing/migrations`.

```sh
reka-core migrate
```

This explicitly applies both histories and activates the database after version
checks. Runtime startup checks exact schema compatibility and activation but
never creates/upgrades tables. Add forward migrations; do not edit applied
baselines, reset databases, relabel old task versions or discard payment history.

Migration 3 cancels older duplicate pending questions without grading them,
enforces one `awaiting_input` attempt per vault and adds upload digest/ownership,
deadline and resolution metadata. Submitted attempts and financial history remain.

Entity groups: users/sessions/native grants; owned vaults/settings; notes and
immutable revisions; concepts/versions; questions/versions; attempts/evaluations;
FSRS schedules/review logs; durable jobs; billing journal/holds; payments/webhooks;
provider reservations/usage and encrypted checkpoints.

Vault row locks serialize conflicting writes. Queue claims use `SKIP LOCKED`,
leases and fresh fencing tokens; stale workers cannot commit learning effects.
Notifications wake workers/status polls, with database polling as a fallback.
No request transcript or authorization decision is carried in a notification.
External calls occur outside transactions. A committed transcript, grading job
and its billing hold move together. Financial settlement/checkpoints use the
same authoritative ledger rather than process-local usage counters.

Practice selection/history/analytics SQL uses committed sqlc output alongside
its queries. After editing schema/queries, run `make generate-sql`; CI rejects
stale bindings with `make check-sql`.

Connection budgeting includes query pools, notification listeners, maximum
replicas, rollout surge and administrative capacity. Keep recovery credentials
and checkpoint encryption keys available outside database backups. Test restores
in an isolated database; see [Deployment](DEPLOYMENT.md).
