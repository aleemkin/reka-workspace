# Reka

> **Spoken recall practice, atomic concept extraction, and offline-first learning system for Obsidian.**

Reka turns your Obsidian notes into an active voice-driven learning and spaced repetition system. It automatically extracts atomic concepts from your notes, creates multi-angle test questions with strict rubrics, listens to your spoken answers, grades them with high precision using an LLM-powered judge and the FSRS spaced repetition algorithm, and provides real-time conversational voice feedback.

---

## Table of Contents

- [Overview](#overview)
- [Key Features](#key-features)
- [System Architecture](#system-architecture)
- [Core Components & Services](#core-components--services)
- [Workflow: From Note to Spoken Recall](#workflow-from-note-to-spoken-recall)
- [Repository Structure](#repository-structure)
- [Getting Started](#getting-started)
  - [Prerequisites](#prerequisites)
  - [Quick Start (Local Development)](#quick-start-local-development)
  - [Running Tests](#running-tests)
- [Documentation Index](#documentation-index)
- [License & Attributions](#license--attributions)

---

## Overview

Traditional flashcards require manual question formulation and passive text reviews. Reka eliminates this friction:

1. **Synchronize:** You write markdown notes in Obsidian. Changes automatically synchronize offline-first via PouchDB and CouchDB to the Reka backend.
2. **Deconstruct:** Background workers analyze updated notes, isolating atomic, speakable concept statements, key terminology, source anchors, and initial recall questions.
3. **Prompt & Listen:** When review is due, Reka selects questions using the **FSRS** (Free Spaced Repetition Scheduler) algorithm. You speak your answer directly into Obsidian or a mobile client.
4. **Evaluate & Schedule:** Reka transcribes the audio using Whisper on Cloudflare Workers AI, verifies spoken claims against an evidence-based rubric, detects contradictions, calculates memory stability and retrievability, and reschedules future practice.
5. **Listen & Discuss:** Hear verbal feedback spoken in natural voices via local Pocket TTS synthesis, or launch an interactive conversational chat thread with an AI tutor anchored to the concept or attempt.

---

## Key Features

- **Offline-First Vault Synchronization**: Powered by PouchDB in the Obsidian plugin and CouchDB on the server, with conflict preservation and rename tracking.
- **Automated Concept Extraction & Reconciliation**: Long-form notes (even >20,000 tokens) are outlined and decomposed into atomic concepts (`definition`, `mechanism`, `rule`, `fact`) with zero information loss.
- **Multi-Angle Spoken Questions**: Questions test recall across angles (`explain`, `scenario`, `contrast`, `edge_case`) with strict word counts and weighted, required rubric criteria.
- **Accurate Speech-to-Text**: Low-latency ASR through Cloudflare Workers AI Whisper Large v3 Turbo with connection pooling, automatic failover across accounts, and speech token verification.
- **FSRS-6 / FSRS-5 Spaced Repetition**: State-of-the-art memory modeling computing stability, difficulty, retrievability, and optimal review intervals with randomized fuzzing to prevent review clumping.
- **Rigorous Evaluation Engine**: Transcript evidence quotes are verified with normalized Levenshtein similarity. Detects both internal self-contradictions and external source contradictions.
- **Local Text-to-Speech (TTS)**: Built-in high-quality Pocket TTS / Piper speech synthesis offering 6 voices (`alba`, `mary`, `vera`, `anna`, `marius`, `charles`) with low latency audio streaming.
- **Direct OpenAI / ChatGPT OAuth Integration**: Uses your own ChatGPT account directly via PKCE OAuth and AES-GCM encrypted tokens—no shared API key billing needed.
- **Enterprise-Grade Security & Isolation**: Cloudflare public HTTPS, K3s WireGuard networking, in-cluster PostgreSQL StatefulSet with strict NetworkPolicies, scoped recording uploads, and database locks.

---

## System Architecture

Cloudflare Tunnel routes requests to the private `reka-api` HTTP service on port 8080. Four Go binaries provide five application deployments:

| Deployment | Command | Responsibility |
| --- | --- | --- |
| API | `reka-api api` | Sessions, vault sync proxy, practice, upload confirmation, and feedback |
| Ingestion | `reka-learning ingest` | CouchDB change feeds, PostgreSQL checkpoints, and extraction jobs |
| Learning | `reka-learning worker` | Concept extraction, question generation, grading, and FSRS |
| Transcription | `reka-transcribe` | Read recordings from R2, call Workers AI, and enqueue grading |
| TTS | `reka-tts` | Pocket TTS speech streaming and voice previews |

Obsidian syncs Markdown through the API to CouchDB. The ingestion deployment reads the change feed and enqueues extraction in the same transaction as the note projection and checkpoint. Learning replicas claim the resulting jobs through River. [System architecture](docs/architecture.md)

## Workflow: From Note to Spoken Recall

1. Obsidian syncs an enrolled note. Ingestion projects the note into PostgreSQL and queues extraction and question generation.
2. The learner acquires a due question and records an answer. The API issues a signed URL for one recording. Obsidian uploads the audio directly to private R2 and then confirms it through the API.
3. Transcription reads the queued recording and saves the transcript with a grading job. Learning commits feedback and the FSRS review together.
4. The plugin polls for status and reads the completed feedback. The API proxies read-aloud to Pocket TTS.

---

## Repository Structure

```text
├── api/               # OpenAPI and replication and streaming protocols
├── cmd/               # API/admin, ingestion/learning, transcription, and TTS
├── internal/
│   ├── httpapi/       # HTTP routes, request handling, and middleware
│   ├── auth/          # Sign-in, sessions, and tokens
│   ├── knowledge/
│   │   ├── vault/     # Ownership, settings, and concept library
│   │   ├── notes/     # CouchDB sync, enrollment, and note revisions
│   │   └── learning/  # Extraction, concept reconciliation, and questions
│   ├── practice/      # Attempt workflow, grading, and FSRS
│   ├── ai/            # Provider connections, model settings, and tutor chat
│   ├── speech/        # Recording storage, transcription, and TTS
│   ├── app/           # Workload wiring, startup, and shutdown
│   ├── persistence/   # Transaction-scoped repositories and job metadata
│   ├── model/         # Shared value types, IDs, and clock
│   ├── platform/      # PostgreSQL migrations, River, probes, and telemetry
│   └── testkit/       # Test fixtures and fakes
├── obsidian/         # TypeScript plugin and its tests
├── tests/            # Architecture, integration, E2E, smoke, and load suites
├── deploy/           # Helm, host provisioning, and TTS images
├── scripts/          # Development and test launchers
└── docs/             # Architecture, development, plugin, and operations guides
```

---

## Getting Started

### Prerequisites

- **Go**: Version 1.27.4 or newer
- **Node.js**: Version 22.x or newer (for Obsidian plugin)
- **Docker & Docker Compose**: For local PostgreSQL, CouchDB, and test harness
- **OpenSSL**: For local credential key generation

### Quick Start (Local Development)

The repository provides a complete development environment script that sets up dependencies, runs database migrations, and boots all services:

```bash
# 1. Start local dependencies and backend services
make dev
```

Compose supplies PostgreSQL, CouchDB, local S3 storage, and deterministic AI fixtures. The launcher migrates the database and starts the API, ingestion, learning, and transcription commands. Set `REKA_DEV_TTS=1` to start Pocket TTS too.

### Building the Obsidian Plugin

In another terminal, build the Obsidian plugin:

```bash
cd obsidian
npm install
REKA_BASE_URL=http://localhost:8080 npm run dev
```

To install the plugin into an Obsidian test vault:
1. Symlink or copy the `obsidian/` directory (containing `manifest.json`, `styles.css`, and compiled `main.js`) into `<Your-Vault>/.obsidian/plugins/reka`.
2. Enable community plugins in Obsidian and toggle **Reka** on.
3. Use the command `Sign in with Google` or the development login button to connect.

### Running Tests

Execute the comprehensive test suites across the project:

```bash
# Run unit tests across all pure packages
make test-unit

# Run full integration test suite (requires Docker for test PostgreSQL and CouchDB containers)
make test

# Run race detector across all tests
make race

# Run linter and staticcheck
make lint

# Run architecture constraint tests
go test ./tests/architecture/...
```

---

## Documentation Index

Deep dive into specific aspects of Reka with our detailed guides:

- **[System Architecture Guide](docs/architecture.md)**: Detailed breakdown of microservices, database schemas, FSRS algorithms, evaluation rules, and security boundaries.
- **[HTTP API contract](api/openapi.yaml)** defines endpoints and wire formats.
- **[Obsidian Plugin Guide](docs/obsidian.md)**: Plugin internals, PouchDB sync engine, recording lifecycle, practice cards, and UI components.
- **[Development](docs/development.md)** covers local setup and tests. **[Operations](docs/operations.md)** covers Helm, backups, and observability.

---

## License & Attributions

Proprietary / Private Codebase. Developed by Aleem Khan and the Reka project contributors.
All third-party notices for speech models and assets are documented in [THIRD_PARTY_NOTICES](deploy/images/tts/THIRD_PARTY_NOTICES).
