# Reka Commerce

Commerce owns exact integer INR accounting, immutable tariffs, balance holds, provider quotas, measured settlement and encrypted response checkpoints. It also owns Razorpay order creation, signature verification, webhook parsing, capture reconciliation and refunds.

Typed APIs live in [reka-contracts](../reka-contracts/README.md). Each RPC has an explicit role policy. Financial administration requires the operator identity. There is no dynamic method dispatcher or JSON argument array.

Core and Commerce share an explicit PostgreSQL coordination contract: Commerce checks current Core claims while atomically admitting quota and funds; Core transfers an audio hold in its job-write transaction through `coordination`. Provider calls run outside transactions. Settlement remains valid after lease loss, while Core domain commits remain fenced.

`reka-commerce db migrate` applies accounting, LLM quota and speech quota schemas. `reka-commerce db activate` checks both Core and Commerce schema versions before activation. Runtime constructors only check schema versions. Operator billing commands now run through `reka-commerce billing ...`, including reconciliation, refunds and recovery gates.

Only Commerce receives Razorpay secrets and the checkpoint encryption key. Core receives the public checkout key through the typed public configuration response. PostgreSQL integration tests are mandatory; run `../scripts/test-postgres.sh` or the root Makefile.

Implementation packages: [`accounting`](accounting/engine.go) owns the ledger Engine and its atomic money operations; [`pricing`](pricing/pricing.go) owns pure token-cost arithmetic; [`migrations`](migrations/commerce.go) owns explicit schema changes. Gateway orchestration remains in `internal/billing`, provider access in `internal/payment/razorpay`, and authenticated transport in `rpcserver`. The module root has no Go package; import the package that owns the needed behavior. Shared transport models remain in Contracts.
