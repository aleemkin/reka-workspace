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

Migration 4 contains ChatGPT connections, task preferences, chats and Responses
checkpoints. Migration 5 backfills question/concept-version links for older writers.
The migrator also recognizes origin's version-3 ChatGPT schema: it adds pending
practice, adopts the identical ChatGPT migration as version 4, and continues to 5.
Existing credentials, notes and migration records are retained. Both histories
have isolated PostgreSQL upgrade tests.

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

Core uses GORM over the existing PostgreSQL pool. Models map the existing schema;
runtime never runs `AutoMigrate`. Module queries use explicit conflict/update
columns so false values, zero counters and immutable ownership retain their
meaning. A small shared handle binds GORM and explicit SQL to the same transaction.
Complex eligibility, aggregation, queue and accounting operations keep explicit
SQL. Query code is maintained directly; there is no SQL code generator.

Connection budgeting includes query pools, notification listeners, maximum
replicas, rollout surge and administrative capacity. Keep recovery credentials
and checkpoint encryption keys available outside database backups. Test restores
in an isolated database; see [Deployment](DEPLOYMENT.md).
