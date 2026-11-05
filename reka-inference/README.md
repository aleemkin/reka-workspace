# Reka Inference

One Go module builds two binaries:

| Command | Responsibility |
| --- | --- |
| `cmd/server` | Typed learning tasks, prompts, output validation, repair loops and Gemini execution |
| `cmd/whisper` | Bounded audio transcription through Cloudflare Workers AI |

The LLM service exposes extraction, question generation and answer judging. Task version `learning-v5` accepts the original UTF-8 document as `content`, limited to 32,768 bytes. It uses subject-neutral prompts, independently reviewable concepts, optional supporting excerpts, and unique validated identity matches. Extraction has an explicit 65,536-token output allowance and up to three validation attempts. Generations marked incomplete (including token-limit termination) fail even when their JSON parses. Core stores the version with each job; initial calls and repairs retain stable logical call IDs for checkpoint replay.

Apply Core migration 0006 and deploy matching Core, Inference and Commerce binaries together. Existing task snapshots are not rewritten. See [quality evaluation](docs/EXTRACTION_QUALITY.md) for the subject/format corpus and release checks.

Production binaries contain no SQL driver or database access. They use typed Commerce RPCs for provider quota admission, billing and settlement. Cross-service integration tests intentionally launch Commerce against isolated PostgreSQL; this is a test-only dependency.

Learning tasks allow 330 seconds in total; extraction generations allow 300 seconds and other provider generations allow 110 seconds. Requests propagate cancellation and durable tenant/job/claim identity. Configure explicit model profiles, `GEMINI_PROJECT`, Gemini keys, `COMMERCE_RPC_TARGET` and mTLS identity files. There is no local inference or Unix-socket fallback.

Whisper accepts canonical PCM16 mono 16kHz WAV up to five minutes, reserves account-wide audio allowance before dispatch, and never invents word timings. Configure `CLOUDFLARE_ACCOUNT_ID`, `CLOUDFLARE_AI_TOKEN_FILE`, `COMMERCE_RPC_TARGET` and mTLS files. Core retains decoding, resampling, VAD and deterministic speech analysis.

Run tests through the root [Makefile](../Makefile). The shared Dockerfile selects `SERVICE=server` or `SERVICE=whisper`.

For keys from multiple projects, configure explicit [project routing](internal/provider/gemini/PROJECT_ROUTING.md). Keys from different projects must not share the legacy single-project pool.

`learning-v5` removes mandatory anchors, quote length caps and exact source/Markdown matching from extraction acceptance. The complete note remains the factual source; JSON structure and concept identity checks remain. This prompt/validation change requires matching Core, Inference and Commerce versions; it adds no database migration.
