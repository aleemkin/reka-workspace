# Reka Contracts

Versioned protobuf schemas and generated Go bindings for learning, transcription and Commerce. The `commerce` package provides plain DTOs, explicit protobuf conversions, typed error details and a bounded client. `learning` defines transport models and `invocation` defines provider accounting identity.

This module has no service implementation, SQL driver, gateway credential or telemetry dependency. Generate bindings from the workspace with `make generate` using `protoc`, `protoc-gen-go` and `protoc-gen-go-grpc`. Commit both `.proto` files and generated output.

Learning requests carry a task version as well as the persisted model/tariff/claim identity. Monetary amounts use int64 throughout. Schema and task changes must be coordinated within the workspace before independent release versioning begins.

Learning contract `learning-v4` extracts from original UTF-8 `content` rather than Markdown sections. Anchors contain exact source quotes without heading paths; retirement is owned by whole-document reconciliation. The maximum document size is 32,768 bytes. Prompts are subject-neutral, extraction output is validated strictly, and incomplete generations fail. Removed protobuf field numbers and names are reserved. Update Core, Inference and the Commerce activation gate together and apply Core migration 0006; old persisted task versions remain unchanged and are rejected by Inference.
