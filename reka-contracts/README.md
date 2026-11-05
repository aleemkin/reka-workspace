# Reka Contracts

Versioned protobuf schemas and generated Go bindings for learning, transcription and Commerce. The `commerce` package provides plain DTOs, explicit protobuf conversions, typed error details and a bounded client. `learning` defines transport models and `invocation` defines provider accounting identity.

This module has no service implementation, SQL driver, gateway credential or telemetry dependency. Generate bindings from the workspace with `make generate` using `protoc`, `protoc-gen-go` and `protoc-gen-go-grpc`. Commit both `.proto` files and generated output.

Learning requests carry a task version as well as the persisted model/tariff/claim identity. Monetary amounts use int64 throughout. Schema and task changes must be coordinated within the workspace before independent release versioning begins.

Learning contract `learning-v5` extracts from original UTF-8 `content` rather than Markdown sections. Anchors are optional supporting excerpts without heading paths or acceptance limits on quote length/Markdown formatting; retirement is owned by whole-document reconciliation. The maximum document size is 32,768 bytes. Prompts are subject-neutral, extraction structure and identity are validated, and incomplete generations fail. Removed protobuf field numbers and names are reserved. Update Core, Inference and the Commerce activation gate together. The original document schema requires Core migration 0006, but the v5 anchor-rule removal needs no new migration; old persisted task versions remain unchanged and are rejected by Inference.
