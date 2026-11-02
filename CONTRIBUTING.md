# Contributing

Start with [developer onboarding](docs/ONBOARDING.md) and the [domain glossary](docs/GLOSSARY.md). Work from the root so `go.work` resolves all five modules together.

## Names and boundaries

- Use **Note** for a synchronized Markdown document, **Concept** for atomic knowledge and **Question** for learner-facing retrieval content. Use **prompt** for LLM instructions. `fsrs.Card` names algorithmic memory state; `RateCard` names prices.
- Use descriptive business variables such as `invocation`, `usage`, `balance`, `hold`, `questionVersion` and `request`. Conventional `ctx`, `err` and short loop indices are appropriate when their scope and meaning are obvious.
- Name files after the responsibility they own: reservation, settlement, checkpoint replay, reconciliation or lifecycle. Prefer cohesive files below roughly 300 lines; split at responsibilities rather than arbitrary line counts. Keep a transaction together when its atomicity matters.
- Separate orchestration, persistence and provider adapters. Keep network calls outside domain transactions. Preserve vault locks, job fencing, tariff snapshots, settlement independence and accounting invariants when moving code.
- Keep fixtures separate from scenario tests. Preserve assertions when splitting tests; use named helpers for substantial setup and distinct workflow phases.
- Remove obsolete aliases and routes when making a deliberate breaking change. Update callers, documentation, schemas and fixtures together. Preserve historical SQL migrations and introduce a new numbered migration for schema changes.
- Edit protobuf sources and run `make generate` with the pinned tools described in [getting started](docs/GETTING_STARTED.md). Commit generated files with the schema change. Change the learning task version when its prompt/JSON/validation contract changes; never silently relabel persisted task snapshots.

## Validation

```sh
make postgres-test
make build
```

`postgres-test` runs all Go tests, architecture checks, vet and deployment tests against disposable PostgreSQL. For concurrency, worker, quota or accounting changes, also run:

```sh
./scripts/test-postgres.sh make race
```

Use fake provider/payment responses for local validation. Describe externally visible changes and required database/deployment steps in the review. Runtime startup must remain migration-free.
