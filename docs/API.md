# HTTP API

The api component serves HTTPS. All protected requests require `Authorization: Bearer rk_live_…`. A Server ID is public discovery metadata and is rejected as a credential. Tokens identify one user/tenant. Missing and inaccessible tenant entities both return `404`; internal error details are omitted.

## Document ingestion

`POST /api/v1/vaults/{id}/sync/notes` accepts batches of up to 50 items with `path`,
`content`, optional `raw_hash`, `mtime`, and optional `enrolled`. Content is original
UTF-8 text, whether prose or Markdown; there is no format field or heading requirement.
Titles use the filename without its extension. Opt-out tags and frontmatter
settings (see [Learning](LEARNING.md#opting-notes-out)) are sync controls; the extraction pipeline does not parse document structure.

Each document is limited to **5,000,000 UTF-8 bytes**, measured before normalization.
The upload envelope has a separate 32 MiB limit (`413` when exceeded).
The batch response remains HTTP 200 with per-item results. Rejected items have
`status: "failed"` and an `error` containing actual and maximum byte sizes; they create
no note, revision, or job. Other items in the batch are processed normally.
Core also checks the connected ChatGPT model's complete token budget before accepting a note.

Raw hashes detect byte changes. The second (`semantic_hash`) hash collapses Unicode
whitespace to single spaces and trims the ends, preserving every other character.
Only whitespace changes to successfully extracted content can skip extraction;
markup, punctuation and code changes trigger it. Indentation and paragraph-only
edits deliberately count as unchanged. Stored revisions preserve the original text.

Extraction covers the complete document. Large sources use a coverage outline and
validated batches; incomplete output never applies partial concept changes.
Successful whole-document reconciliation retires unmatched concepts and retains
the existing identity/schedule rules for matched concepts. See [ChatGPT](CHATGPT.md)
for connection, task settings, chat and interrupted-request recovery endpoints.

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
| GET | `/api/v1/vaults/{id}/practice/pending` | Observe an existing pending question without creating one. |
| POST | `/api/v1/vaults/{id}/practice/acquire` | Resume the valid pending question or create one under the vault lock; optional `note_ids`. |
| POST | `/api/v1/vaults/{id}/practice/{attempt}/skip` | Idempotently skip that pending attempt; no review/charge. |
| POST | `/api/v1/vaults/{id}/practice/{attempt}/recover-upload` | Explicitly unlock an interrupted upload after its deadline plus the ten-minute recovery window. |
| GET | `/api/v1/vaults/{id}/practice/summary` | Current queue counts. |
| GET | `/api/v1/vaults/{id}/practice/history` | Review history, with limit/time filters. |
| GET | `/api/v1/vaults/{id}/analytics` | Learning analytics. |
| POST | `/api/v1/attempts/{id}/audio` | Authorize, accept raw audio, transcribe, and enqueue evaluation. |
| GET | `/api/v1/attempts/{id}/status` | Wait up to 15 seconds for completion, with shared-storage rechecks. |
| GET | `/api/v1/attempts/{id}/evaluation` | Current owned evaluation. |
| POST | `/api/v1/evaluations/{id}/flag` | Record a dispute linked to its actual attempt. |
| POST | `/api/v1/audio/transcribe` | Returns `404` in hosted mode; available to non-hosted router configurations for standalone raw or multipart transcription. |

Audio defaults: 32 MiB request cap, five-minute decoded duration, two concurrent operations per process, one per tenant. `AUDIO_MAX_BYTES` can lower the cap; values above 32 MiB are rejected. Multipart limits apply to the whole envelope. Oversized payloads return `413`; capacity rejection returns `429` and `Retry-After`. Missing/foreign attempts return `404` before body consumption or processing. A conflicting/already-submitted attempt returns `409`.

Accepted audio submissions return `202` with `{attempt_id, transcript, status:"processing"}` only after durable writes succeed. Status returns `processing`, `completed`, or `failed`; `?wait=0` returns immediately. Status includes `pipeline_state`, the submitted transcript when available, and any billing `blocked_reason`. A terminal evaluation job is reported as failed without exposing its private diagnostic. Completed results include evaluation ID, overall result, and rating. The evaluation endpoint also returns the submitted transcript, question rubric, and active review schedule after grading. Raw audio is discarded after transcription.

A flag body contains `reason` and optional `note`. Reasons are `bad_question`, `wrong_evaluation`, `bad_asr`, `concept_incorrect`, or `other`.

The Obsidian client uses `client_id=obsidian` and
`redirect_uri=obsidian://reka/auth` in Core's registry. Google uses Core's
web-client HTTPS callback. Native PKCE grants and the single-use exchange
remain required for the plugin.

Content responses contain `{note_id,revision_id,content,word_count,extraction_state,updated_at}`, and note listings include `extraction_state` for each note's current revision: `pending`, `done`, `skipped` or `failed`. An extraction is `failed` after its retries, including one more try after the next 00:00 UTC, are used up; offer the retry endpoint then. Concepts return `{concepts:[],next_cursor:""}`; each concept includes its current version and source revision, source note ID/title/path, terms/anchors as JSON arrays, and a `schedule` object. Suspended/retired concepts are excluded. Notes may be active, archived, or excluded; lifecycle remains a note-level preference.

## Pending questions and retries

Acquisition returns the same attempt/question version until submitted, explicitly
skipped or invalidated by source changes. One unanswered attempt per owned vault
is enforced across replicas/devices. `scope_conflict:true` with HTTP 409 returns
that authorized pending question; continue it or explicitly skip before changing
note scope. `uploading:true` means an upload is active/interrupted, so skip and
new dispatch are blocked. Acquisition never calls a model or updates FSRS.

Uploads use a payload digest and an exclusive owner before provider dispatch.
Replaying identical accepted bytes returns acceptance without another STT/job;
a different payload conflicts. After response loss, read status before retrying.
Ambiguous provider outcomes stay interrupted until explicit recovery; a crash
without a transcript checkpoint may require resending retained client audio.
Empty/silent transcription is rejected without scheduling a graded review.
Evaluation details include `source_path` for a local Obsidian source link.

## Health and internal RPC

`/startupz`, `/livez`, `/readyz` expose lifecycle checks. Readiness does not
recursively depend on the other service/provider. The worker calls typed
`ExtractConcepts`, `GenerateQuestion`, `JudgeAttempt`; Core API calls `Transcribe`.
Inference owns prompts/validation and sends admission/usage to Core privately.

The Admission service exposes only `PublicConfig`, `LookupCall`, `LatestCall`,
`WorkersAIReserve`, `WorkersAISettle`, `WorkersAIReportFailure`. Calls use mTLS,
service-role authorization and persisted tenant/job/claim/tariff identities.
There is no remote payment/admin Commerce service. Core handles Razorpay raw
webhooks through its local billing module; signature verification precedes parsing.
See [Billing](BILLING.md) for the browser portal and financial contract.
