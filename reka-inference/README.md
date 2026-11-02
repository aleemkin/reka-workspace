# Reka Inference

One Go module builds two binaries:

| Command | Responsibility |
| --- | --- |
| `cmd/server` | Typed learning tasks, prompts, output validation, repair loops and Gemini execution |
| `cmd/whisper` | Bounded audio transcription through Cloudflare Workers AI |

The LLM service exposes extraction, question generation and answer judging. Task version `learning-v3` requires canonical rubric `text`, judge `points` and `feedback_spoken` fields and identifies the prompt and repair policy. Core stores that version with each job. Initial calls and repairs retain stable logical call IDs so Commerce checkpoints can be replayed safely.

Production binaries contain no SQL driver or database access. They use typed Commerce RPCs for provider quota admission, billing and settlement. Cross-service integration tests intentionally launch Commerce against isolated PostgreSQL; this is a test-only dependency.

Learning tasks allow 330 seconds in total; each provider generation allows 110 seconds. Requests propagate cancellation and durable tenant/job/claim identity. Configure explicit model profiles, `GEMINI_PROJECT`, Gemini keys, `COMMERCE_RPC_TARGET` and mTLS identity files. There is no local inference or Unix-socket fallback.

Whisper accepts canonical PCM16 mono 16kHz WAV up to five minutes, reserves account-wide audio allowance before dispatch, and never invents word timings. Configure `CLOUDFLARE_ACCOUNT_ID`, `CLOUDFLARE_AI_TOKEN_FILE`, `COMMERCE_RPC_TARGET` and mTLS files. Core retains decoding, resampling, VAD and deterministic speech analysis.

Run tests through the root [Makefile](../Makefile). The shared Dockerfile selects `SERVICE=server` or `SERVICE=whisper`.
