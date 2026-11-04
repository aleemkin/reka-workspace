# Persistence and migrations

Core and Commerce use PostgreSQL exclusively. Core owns identities, notes, practice, schedules, evaluations and durable jobs. Commerce owns financial, provider quota and speech allowance tables. The shared database is an explicit transaction coordination contract.

Timestamps are BIGINT UTC milliseconds, scheduling values are DOUBLE PRECISION, binary values are BYTEA, and flags/structured text retain their integer/JSON-text representation. Repository executors apply PostgreSQL parameter binding and telemetry to both pools and transactions. Vault row locks serialize conflicting domain mutations; job claims use `FOR UPDATE SKIP LOCKED` and claim-token fencing.

## Entity groups

- `users`, `auth_tokens`, `oauth_states`, `native_auth_grants`: immutable identity, hashed bearer credentials, upstream flow state, and hashed native exchange grants.
- `vaults`, `vault_settings`: owner and learning/model preferences. `model_mode` defaults to `balanced`.
- `notes`, `note_revisions`: vault-relative notes and immutable content revisions.
- `concepts`, `concept_versions`, `concept_schedule`: extracted knowledge and FSRS memory state.
- `questions`, `question_versions`, `question_version_concepts`: generated questions, rubrics, and version relationships.
- `attempts`, `attempt_takes`, `confidence_records`: accepted answer inputs and processing state.
- `evaluations`, `concept_results`, `review_log`: deterministic verdicts and scheduling effects. Uniqueness prevents multiple current evaluations or duplicate active attempt review effects.
- `jobs`: priority, payload, dedupe key, eligibility, retry count, lease owner/token, trace context, model/tariff/task-version snapshots, and domain-commit marker.
- `flagged_items`: disputes linked to the evaluated attempt.
- `llm_usage`: retained historical data only; active usage accounting belongs to Commerce.

Relationships are checked before external processing and again in short commit transactions. A provider call never holds a vault transaction open. Lease fencing and current revision checks prevent stale worker results from committing. Evaluation reloads the schedule and computes FSRS inside the transaction to preserve concurrent reviews.

## Explicit migrations and startup gating

Run `reka-server db migrate`, `reka-commerce db migrate`, then `reka-commerce db activate`. Migration commands serialize their transactional changes using advisory locks. Activation checks Core, accounting, LLM quota and speech quota schema versions. Runtime constructors reject absent, older and newer versions without applying DDL. The Kubernetes initialization Job uses the same sequence.

The current Core schema includes durable `task_version` alongside model/tariff snapshots, so task retries select the same prompt and repair contract. New tasks use `learning-v4`. Migration `0006_document_content.sql` removes the obsolete `note_revisions.sections` column; original document content and source-revision references remain. The matching Commerce activation command requires Core schema version 6. Domain writes remain fenced independently of provider settlement.

This release starts from a fresh PostgreSQL database. Legacy SQLite storage and offline import are retired. An operator may still assign a selected ownerless vault to an existing identity through `reka-server vault assign`; startup never invents ownership.

## Commerce quota and usage

Commerce owns `llm_project_quota`, `llm_project_limits` and `llm_upstream_invocations`. Project/model counters apply across keys and replicas. Each actual provider attempt records tenant, operation, job, configured/actual model, quota reservation, outcome and measured token categories. Reservation and settlement are idempotent; interrupted dispatch stays unknown.

Financial tables include immutable rate cards, accounts, funding lots, holds, invocation dispositions, encrypted checkpoints, checkouts, webhook inboxes, receipts, refunds and operator audit. `commerce_journal` and `commerce_entries` form an append-only double-entry journal; `commerce_control` stores recovery gates. `asr_project_quota` and `asr_invocations` bound account-wide audio use without customer charges. See [commercial operations](COMMERCIAL_OPERATIONS.md).

Core links an audio hold to its evaluation job through the narrow `coordination.TransferHold` helper in the same transaction. Commerce checks live Core claims while admitting quota and funds. Successful measured settlement can commit after lease loss; Core domain commits cannot.

Backups contain all database namespaces. Restore into an isolated environment and validate schema, ownership and financial invariants before switching traffic. Credentials and checkpoint keys use a separate protected recovery process.
