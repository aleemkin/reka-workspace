# Database

Core and Commerce share PostgreSQL 16. Inference has no database connection.
The SQL baselines are the authoritative definitions:

- [Core schema](../internal/core/store/postgres/migrations/0001_schema.sql)
- [Commerce and Workers AI schema](../internal/commerce/migrations/commerce.go)

## Entity groups

| Owner | Tables and responsibility |
|---|---|
| Core identity | Users, browser/native login state, sessions, and bearer tokens |
| Knowledge | Vault ownership/settings, notes, immutable note revisions |
| Cognitive | Concepts, concept versions, schedules, review logs |
| Curriculum | Questions, immutable question versions, concept-version links |
| Practice | Attempts, takes, confidence, evaluations, concept results, flags |
| Jobs | Durable jobs, claim fencing, fair dispatch state, audio admission leases |
| Commerce | Accounts, tariffs, journal/entries, funding lots, holds and allocations |
| Calls | Invocation usage, dispositions, and encrypted replay checkpoints |
| Payments | Checkouts, verifications, receipts, refunds, disputes, webhook inbox, audit |
| Workers AI | Account configuration/cooldowns, daily UTC usage, reserved and settled calls |

## Initialization and compatibility

The project uses fresh database baselines; old development databases have no
upgrade path. With `DATABASE_URL` set, initialize an empty database explicitly:

```sh
reka-core migrate
reka-commerce migrate
reka-commerce activate
```

Runtime startup only checks schema versions and activation. It never creates or
upgrades tables. Migrations use database locks to serialize concurrent operators.
The Helm migration hook runs the same sequence before a release starts.

The Core schema is baseline version 1. Jobs store their learning contract
version, tariff, billing exemption, hold, and neuron ceiling. These are snapshots,
not values recomputed from current deployment settings. An incompatible learning
contract is rejected before calling a model.

## Transactions and replicas

A vault row lock serializes conflicting note, practice, evaluation, and settings
writes across independent processes. Claims use row locks with `SKIP LOCKED`,
leases, and fresh tokens. A worker must recheck its claim before committing
results. Network calls happen outside domain write transactions.

Enqueue sends `reka_jobs` notifications within the write transaction, so rollback
never wakes another process for uncommitted work. Evaluation insertion sends the
attempt ID on `reka_attempts`. Listeners reconnect and wake readers to recover
missed hints. Workers and status long polls also poll committed database state.
A notification contains no transcript, evaluation, or authorization decision.

Account selection locks the Workers AI pool and records capacity plus customer
admission in a single transaction. A successful settlement updates account
usage, invocation outcome, charge, and checkpoint atomically. Speech updates
account usage without creating a customer invocation. Journal, receipt, and
rate-card immutability are enforced by database triggers.

## Connections and recovery

Each API and worker keeps one dedicated notification connection in addition to
its query pool. The Helm budget includes these sessions, maximum replica counts,
rolling-update surge pods, Commerce pools, and reserved administrative capacity.
The chart's default query pool is seven connections; standalone Core defaults to
eight query connections.

Use an isolated database for tests. The test helper creates a separate schema
per test and drops it afterward. Production backups use encrypted restic storage
and PostgreSQL tooling from the backup image. Preserve the checkpoint encryption
key outside the database backup. Restore and financial recovery are described
in [Deployment](DEPLOYMENT.md) and [Billing](BILLING.md).
