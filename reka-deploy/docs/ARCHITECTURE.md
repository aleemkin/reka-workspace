# Architecture

The workspace has five Go modules and one deployment directory. Core, Inference, Commerce, Contracts, Platform and Deploy are the six eventual repository boundaries. Inference builds separate LLM and Whisper services. Module publication is deferred; all coordinated builds use `go.work`.

## Ownership and dependencies

Core owns identity, authorization, HTTP/CSRF, domain state, FSRS, deterministic grading and job orchestration. Inference owns learning prompts, validation and repair, Gemini execution and hosted Whisper. Commerce owns all provider accounting and payment workflows, including Razorpay and reconciliation. Contracts owns typed wire schemas; Platform owns shared infrastructure.

Production Inference imports Contracts and Platform, with no database drivers. Core imports Commerce only through the explicit bootstrap/coordination packages, never its accounting engine or payment implementation. Test fixtures may instantiate services to verify end-to-end boundaries.

## Shared PostgreSQL contract

Core and Commerce own separate tables in one PostgreSQL database. Commerce locks a Core job claim, admits project quota, reserves funds and records the invocation in one transaction. Provider dispatch occurs after commit. Measured settlement, encrypted checkpoint persistence and quota adjustment commit together. Unknown dispatch remains unresolved; retries do not blindly repeat paid work.

Core attaches a preliminary audio hold to an evaluation job through `coordination.TransferHold` inside the same transaction as the domain/job write. The account-before-hold lock order matches Commerce. Published tariffs are immutable, so routing snapshots can resolve tariffs through RPC while Core enqueues a job. Core domain commits still require the live claim token.

Schema changes run explicitly through Core migration, Commerce migration and deployment activation commands. Constructors perform read-only version checks and reject older, newer or absent schemas. Activation checks all four schema ledgers. This version assumes a fresh PostgreSQL database; legacy SQLite imports are retired.

## Learning and transport

A job persists its model, tariff and task version. `learning-v3` selects the prompt/validation/repair behavior moved from Core. Inference derives a stable logical call ID for each initial or repair step, preserving checkpoint replay. Unsupported versions are rejected before provider execution.

All internal APIs use named protobuf RPCs with typed request/response fields and explicit role authorization. Money is int64. Core forwards webhook body bytes and the signature exactly; Commerce verifies the raw-body signature before JSON parsing.

Learning RPCs allow 330 seconds, extraction generations 300 seconds and other individual generations 110 seconds, Commerce calls 10 seconds. gRPC pings every 60 seconds during active calls, waits 20 seconds for a reply, and matches the server's minimum ping interval. Idle pings are disabled. Services stop admitting new work and drain for up to 345 seconds; Kubernetes grants 360 seconds. Core readiness reuses the production RPC connections.

## Hosted operation

Core retains bounded audio decoding, FFmpeg, resampling and VAD. Whisper is a Go gateway to Workers AI, with canonical WAV validation and persistent account-wide audio admission. Missing alignment is explicitly unavailable. Only Core and Commerce have PostgreSQL credentials; only Commerce has Razorpay secrets and checkpoint encryption keys.

SQLite, native Whisper/C++, inference Unix-socket adapters, LAN discovery and automatic public certificates are removed. Telemetry's local Unix socket remains. Billing defaults to shadow; autoscaling is opt-in after environment validation. Backups contain the shared database; encryption keys and credentials have a separate protected recovery process.
