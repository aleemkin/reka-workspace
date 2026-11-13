# HTTP API

The api component serves HTTPS. All protected requests require `Authorization: Bearer rk_live_…`. A Server ID is public discovery metadata and is rejected as a credential. Tokens identify one user/tenant. Missing and inaccessible tenant entities both return `404`; internal error details are omitted.

## Document ingestion

`POST /api/v1/vaults/{id}/sync/notes` accepts batches of up to 50 items with `path`,
`content`, optional `raw_hash`, `mtime`, and optional `enrolled`. Content is original
UTF-8 text, whether prose or Markdown; there is no format field or heading requirement.
Titles use the filename without its extension. Opt-out tags and frontmatter
settings (see [Learning](LEARNING.md#opting-notes-out)) are sync controls; the extraction pipeline does not parse document structure.

Each document is capped at **5,000,000 UTF-8 bytes** before normalization or
tokenization. The JSON envelope is bounded to **32 MiB**. Model-aware admission
includes instructions, references and source, output/reasoning reserve and a
4,096-token margin. Failed per-item admission creates no note, revision or job;
its error includes token counts or a connection-required code. Other items remain
independent. Large notes should be uploaded individually.

Raw hashes detect byte changes. The second (`semantic_hash`) hash collapses Unicode
whitespace to single spaces and trims the ends, preserving every other character.
Only whitespace changes to successfully extracted content can skip extraction;
markup, punctuation and code changes trigger it. Indentation and paragraph-only
edits deliberately count as unchanged. Stored revisions preserve the original text.

Extraction reconciles only after the complete source passes coverage and batch
validation. Completed batches are checkpointed. `processing_progress` in note
content reports the stage and completed/total batches.

## ChatGPT and explanations

All routes below require the current Google-authenticated Reka bearer session.

| Method | Route | Behavior |
|---|---|---|
| GET | `/api/v1/ai/connection` | Connection metadata and four task settings; no provider tokens. |
| POST | `/api/v1/ai/connection/start` | `{phone_host_id}` → session-bound ten-minute `{id,nonce,client_id,expires_at}`. |
| POST | `/api/v1/ai/connection/import` | `{id,credentials}` → validate and consume once; VM owns refresh. |
| POST | `/api/v1/ai/connection/check` | Small model-format request; records inference verification and wakes reconnect-paused jobs. |
| DELETE | `/api/v1/ai/connection` | Remove credentials and pending imports. |
| GET | `/api/v1/ai/models` | Account catalog with supported capability profiles. |
| PATCH | `/api/v1/ai/settings/{task}` | `{model,reasoning}`; tasks `study`, `question`, `judge`, `chat`; validate before saving. |
| POST | `/api/v1/ai/preflight` | `{title,content}` → content/request/context tokens, output reserve, margin, measurement, allowed and rejection reason. |
| POST / GET | `/api/v1/chats` | Create with exactly one `{concept_id}` or `{evaluation_id}`; list owned, unexpired threads. |
| GET / DELETE | `/api/v1/chats/{id}` | Read pinned thread + messages or delete. |
| POST | `/api/v1/chats/{id}/messages` | `{id,content}` → SSE `ready`, `heartbeat`, `delta`, `done`/`error`; stable client ID makes completed replay idempotent. |

Threads expire seven days after creation. `404` covers foreign, deleted and
expired threads. Concurrent replies are serialized per thread. Reusing a message
ID with different content returns `409`. No chat body is logged.


## Authentication

| Method | Route | Behavior |
| --- | --- | --- |
| GET | `/api/v1/auth/google/login` | Browser Google login; sets a ten-minute secure state cookie. |
| GET | `/api/v1/auth/google/callback` | Validates browser state, consumes upstream state, completes Google login. |
| POST | `/api/v1/auth/exchange` | Exchanges a native single-use code and PKCE verifier for a 24-hour bearer token. |
| GET | `/api/v1/auth/me` | Authenticated user profile. |
| POST | `/api/v1/auth/logout` | Revoke the bearer token used by this request; other sessions remain active. |
| GET / POST | `/api/v1/auth/tokens` | List or create named API tokens for the current user. |
| DELETE | `/api/v1/auth/tokens/{id}` | Revoke the current user's token. |

Browser login without native parameters displays the copy-token page, or returns JSON when explicitly requested. Credential responses set `Cache-Control: no-store` and `Referrer-Policy: no-referrer`.

Native login supplies all of:

```text
client_id=obsidian
redirect_uri=obsidian://reka/auth
client_state=<client-generated-random-state>
code_challenge=<base64url-SHA256-of-client-verifier>
code_challenge_method=S256
```

`client_id` and the byte-for-byte redirect URI must be registered in `NATIVE_CLIENTS`. Google PKCE and native client PKCE are independent. The callback redirects with only `code` and the original client `state`. The code expires after 60 seconds and can be exchanged once:

```http
POST /api/v1/auth/exchange
Content-Type: application/json

{"code":"…","client_id":"obsidian","redirect_uri":"obsidian://reka/auth","verifier":"…"}
```

Success returns `{token, token_type:"Bearer", expires_in:86400, user}`. Invalid bindings, wrong verifier, expiry, and replay return `400 invalid_grant`. Code consumption and token persistence are atomic. The endpoint accepts at most 8 KiB and is subject to public authentication admission limits. The `client_redirect` and `redirect_to` parameters are not accepted; native clients use a registered `client_id` and `redirect_uri`.

## Vaults and notes

| Method | Route | Behavior |
| --- | --- | --- |
| GET / POST | `/api/v1/vaults` | List owned vaults or create/update an owned vault. |
| GET | `/api/v1/vaults/{id}` | Vault and learning settings. |
| PATCH | `/api/v1/vaults/{id}/settings` | Patch learning settings. |
| POST | `/api/v1/vaults/{id}/sync/manifest` | Compare vault-relative paths and hashes. |
| POST | `/api/v1/vaults/{id}/sync/notes` | Ingest note content and atomically enqueue extraction, which runs once the note has been unchanged for two minutes. |
| GET | `/api/v1/vaults/{id}/notes` | Cursor-paginated notes; `lifecycle=active` by default, or `archived`, `excluded`, `all`; maximum 200 per page. |
| GET | `/api/v1/notes/{id}/content` | Current original UTF-8 content and revision metadata; ownership required, no-store. |
| GET | `/api/v1/vaults/{id}/concepts` | Current active concept definitions, source paths/anchors/terms and learning schedules; `limit` up to 200, `cursor`, `next_cursor`. |
| PATCH | `/api/v1/notes/{id}` | Patch owned note metadata. |
| POST | `/api/v1/notes/{id}/extraction/retry` | Queue a new extraction for a note whose extraction failed; `202 {extraction_state:"pending"}`, or `409` unless the state is `failed`. |
| POST | `/api/v1/vaults/{id}/notes/rename` | Rename a note using `old_path` and `new_path`. |
| DELETE | `/api/v1/vaults/{id}/notes?path=…` | Archive a vault-relative note path. |

Settings example:

```json
{"desired_retention":0.9,"fsrs_version":"fsrs6"}
```

Upload example:

```json
{"notes":[{"path":"Memory.md","content":"# Memory\n\nNotes…","enrolled":true}]}
```

Manifest comparisons accept optional `enrolled`: omit it to preserve the note's current practice preference, or send an explicit boolean to change it. Uploads have the same optional-enrollment behavior for existing notes. New notes default to unenrolled unless explicitly enrolled. Manifest responses include `preserves_enrollment: true`; clients can check an empty `{ "full": false, "notes": [] }` request before publishing to detect this contract without changing notes. Partial inventories must use `full: false`; `full: true` archives absent paths and is unsuitable for independent devices with different folder selections.

Each result reports the note's status and `note_id`. Practice responses use `question_text` and `note_title`; history entries use `question_text`. A note revision and its required job commit together. Caller-selected vault IDs cannot update or reveal another user's vault.

## Practice, audio, and evaluations

| Method | Route | Behavior |
| --- | --- | --- |
| POST | `/api/v1/vaults/{id}/practice/start` | Start a session; optional `note_ids` stay vault-scoped. |
| GET | `/api/v1/vaults/{id}/practice/next` | Transactionally select a question and create an attempt; optional comma-separated `note_ids` (maximum 100), constrained to this vault. |
| GET | `/api/v1/vaults/{id}/practice/summary` | Current queue counts. |
| GET | `/api/v1/vaults/{id}/practice/history` | Review history, with limit/time filters. |
| GET | `/api/v1/vaults/{id}/analytics` | Learning analytics. |
| POST | `/api/v1/vaults/{id}/practice/finish` | Finish the session. |
| POST | `/api/v1/attempts/{id}/audio` | Authorize, accept raw audio, transcribe, and enqueue evaluation. |
| GET | `/api/v1/attempts/{id}/status` | Wait up to 15 seconds for completion, with shared-storage rechecks. |
| GET | `/api/v1/attempts/{id}/evaluation` | Current owned evaluation. |
| POST | `/api/v1/evaluations/{id}/flag` | Record a dispute linked to its actual attempt. |
| POST | `/api/v1/audio/transcribe` | Returns `404` in hosted mode; available to non-hosted router configurations for standalone raw or multipart transcription. |

Audio defaults: 32 MiB request cap, five-minute decoded duration, two concurrent operations per process, one per tenant. `AUDIO_MAX_BYTES` can lower the cap; values above 32 MiB are rejected. Multipart limits apply to the whole envelope. Oversized payloads return `413`; capacity rejection returns `429` and `Retry-After`. Missing/foreign attempts return `404` before body consumption or processing. A conflicting/already-submitted attempt returns `409`.

Accepted audio submissions return `202` with `{attempt_id, transcript, status:"processing"}` only after durable writes succeed. Status returns `processing`, `completed`, or `failed`; `?wait=0` returns immediately. Status includes `pipeline_state`, the submitted transcript when available, and any billing `blocked_reason`. A terminal evaluation job is reported as failed without exposing its private diagnostic. Completed results include evaluation ID, overall result, and rating. The evaluation endpoint also returns the submitted transcript, question rubric, and active review schedule after grading. Raw audio is discarded after transcription.

A flag body contains `reason` and optional `note`. Reasons are `bad_question`, `wrong_evaluation`, `bad_asr`, `concept_incorrect`, or `other`.

The native Android client uses `client_id=android` and `redirect_uri=in.aleemk.reka://oauth/callback` in Core's registry. Google continues to use Core's web-client HTTPS callback; the Google Android client ID is a separate registration and is not this identifier.

Content responses contain `{note_id,revision_id,content,word_count,extraction_state,updated_at}`, and note listings include `extraction_state` for each note's current revision: `pending`, `done`, `skipped` or `failed`. An extraction is `failed` after its retries, including one more try after the next 00:00 UTC, are used up; offer the retry endpoint then. Concepts return `{concepts:[],next_cursor:""}`; each concept includes its current version and source revision, source note ID/title/path, terms/anchors as JSON arrays, and a `schedule` object. Suspended/retired concepts are excluded. Notes may be active, archived, or excluded; lifecycle remains a note-level preference.

## Health and internal RPC

`GET /healthz` and `GET /api/v1/health` expose public health/discovery metadata. Audio health checks the speech connection. Internal service connections use configured mTLS gRPC targets.

The worker calls the typed `ExtractConcepts`, `GenerateQuestion` and `JudgeAttempt` gRPC methods with task inputs, the persisted task version, tenant, operation, job, claim token and tariff. Inference chooses the model for each task, builds the prompt, validates and repairs the response, and returns typed results. It admits and settles every Workers AI call through Commerce. Internal errors carry typed status and retry details; the job runner defers work when no Workers AI capacity is available without spending a retry.

Core forwards Razorpay webhooks through a typed Commerce RPC, preserving the bounded raw body and signature. Commerce verifies the signature and parses the payload. Public billing routes and the browser portal are documented in [Billing](BILLING.md).
