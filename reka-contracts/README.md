# Reka Contracts

Versioned protobuf schemas and generated Go bindings for learning, transcription and Commerce. The `commerce` package provides plain DTOs, explicit protobuf conversions, typed error details and a bounded client. `learning` defines transport models and `invocation` defines provider accounting identity.

This module has no service implementation, SQL driver, gateway credential or telemetry dependency. Generate bindings from the workspace with `make generate` using `protoc`, `protoc-gen-go` and `protoc-gen-go-grpc`. Commit both `.proto` files and generated output.

Learning requests carry a task version as well as the persisted model/tariff/claim identity. Monetary amounts use int64 throughout. Schema and task changes must be coordinated within the workspace before independent release versioning begins.
