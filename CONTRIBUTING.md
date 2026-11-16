# Contributing

Start with [Architecture](docs/ARCHITECTURE.md), [Development](docs/DEVELOPMENT.md),
and the [glossary](docs/GLOSSARY.md). Run Go commands from the repository root;
the server is one module.

## Boundaries and changes

Core owns learning workflows, grading, scheduling, and HTTP. Pure learning prompts
and validation live in `internal/learning`; Inference owns speech and Cloudflare
dispatch. Core's billing module owns money, payments,
checkpoints, and account balancing. Contracts and Platform provide shared APIs
and runtime support. Architecture tests enforce production dependencies.

Preserve tenant checks, vault serialization, claim fencing, tariff/ceiling
snapshots, checkpoint replay, and accounting invariants when changing a workflow.
Keep external calls outside domain transactions and commit related state together.
Use explicit model/provider fakes at external boundaries in tests.

Core uses GORM for module queries and explicit SQL for complex transactions.
Use the transaction-bound query handle throughout a workflow. Specify conflict
and update columns, preserve writes of false/zero/null values and use numbered
SQL migrations; never enable automatic schema migration or query-value logging.

Prefer descriptive business names and cohesive responsibilities. Note, Concept,
Question, Attempt, and Evaluation have distinct meanings. An LLM prompt is not a
learner-facing question. Avoid aliases, historical migration comments, duplicate
configuration, and abstractions without a concrete caller.

Edit protobuf sources and regenerate with `make generate`; commit generated code
with the schema. Change the learning contract version only for an incompatible
task contract, and never relabel persisted snapshots. Use forward migrations for the live database; see [Database](docs/DATABASE.md). Finalized prompt instructions
must remain unchanged during provider and infrastructure maintenance.

## Validation

```sh
make test-unit
make test
make race
make lint
make build
make chart-test
make images
```

Run focused checks while developing, then the relevant full checks before
submitting. `make test` and `make race` create disposable PostgreSQL unless
`REKA_TEST_POSTGRES_DSN` is set. Tests use no paid providers. Helm validation
requires Helm and kubeconform; container validation requires local Docker.
Report any unavailable checks explicitly. Describe the behavior change, test
coverage, and operational consequences in the review.
