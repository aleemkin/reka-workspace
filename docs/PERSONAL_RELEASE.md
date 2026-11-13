# Personal ChatGPT release

Google authenticates Reka accounts. Android Account settings separately connect a
ChatGPT registration. Language tasks run in Core; only Whisper uses Cloudflare.
Payments are disabled (`billing.mode: off`); infrastructure credentials and the
Cloudflare coordinator's usage/cooldown records remain in place.

## Phone connection

The Android foreground service opens a temporary listener on `127.0.0.1`, starts
the system browser, and uses `/auth/callback` with random state, nonce and S256
PKCE. The notification provides Cancel. The listener expires after ten minutes;
process death does not restore provider credentials. A successful browser page
links back to Reka. This implements the documented loopback protocol on Android;
a real phone must establish browser/OS compatibility.

The Google-authenticated API creates a ten-minute import bound to that exact Reka
session. It verifies the OpenAI ID-token signature, issuer, audience, nonce,
expiry and account identity, checks inference scopes and catalog access, consumes
the import once, and encrypts the credentials using AES-256-GCM. The deployment's
`CHATGPT_CREDENTIAL_KEY` is base64 of exactly 32 random bytes and lives outside
PostgreSQL. Back it up separately with the deployment secrets. Database records
are bound to their owning user as authenticated encryption data.

The phone and VM have distinct persistent UUIDs. The VM UUID is established before
import and never replaced with the phone UUID. The phone clears its temporary
credentials after transfer; the VM alone refreshes. PostgreSQL row locks serialize
refreshes across replicas and rotating tokens are committed together. Disconnect
removes local access and pending imports. OpenAI's preview does not yet provide
host-specific attribution/revocation of transferred sessions; disconnect does not
promise remote revocation. Reauthorization verifies the original identity/client.

After import, Android performs a small JSON inference check. A valid Google login
never expires merely because ChatGPT needs reconnection. Provider failures are
reported separately as reconnect, unavailable model/settings, allowance exhaustion
or temporary failure. Reconnecting wakes connection-paused jobs. Failed model
choices are not saved and never silently replaced with another model.

Protocol references (verified 2026-11-13):

- [Registration](https://developers.openai.com/siwc/token-sharing-open-source/sign-in)
- [VM credential transfer](https://developers.openai.com/siwc/token-sharing-open-source/self-hosted-vms)
- [Sol 6.1](https://developers.openai.com/api/docs/models/gpt-6.1-sol)
- [Token counting](https://developers.openai.com/api/docs/guides/token-counting)

## Models, tokens and batches

Four independent model/reasoning choices control study + initial questions,
follow-up questions, evaluation and chat. Defaults are `gpt-6.1-sol`, `low`.
Choices come from the connected account catalog. Known GPT-6 subscription profiles
use a conservative 500,000-token context and 128,000-token output reservation;
explicit route limits override these. The profile is versioned in
`internal/core/service/ai/models.go`. Unknown models stay unavailable until their
context, output, reasoning settings and tokenizer are supported. Selecting a
model sends a small JSON request; successful checks are cached for 24 hours for
that account, profile and reasoning setting.

Every note has an independent **5,000,000 UTF-8 byte** cap, checked before model
access or tokenization. The upload JSON envelope is bounded to **32 MiB**. The
Obsidian plugin checks file metadata before reading and uploads large notes
individually. Admission counts the complete prompt, source, identity references
and request envelope, reserving the profile output capacity (including reasoning)
and a 4,096-token structural margin. Queued jobs snapshot their model choice and
check current account capabilities again at dispatch. Nothing is truncated.

The exact `/responses/input_tokens` endpoint is preferred. If that route rejects
counting as unsupported, a local `o200k_base` count uses the embedded vocabulary
from `tiktoken-go/tokenizer v0.7.0`, tokenizes roles and instruction/message text,
and adds 16 structural tokens per message/instruction. Large inputs use an
exact-rank heap merge implementation checked against the upstream implementation,
so long unbroken fragments do not trigger quadratic counting. Its measurement label
explicitly distinguishes it from an exact provider count. The structural margin
covers unexposed framing differences. This is tokenization, not a byte/character
ratio. Local profile/vector and Unicode/code-boundary tests run without providers.

Sources over 10,000 content tokens first produce a subject/evidence outline.
Separated sections for a subject can be gathered together. Every source block
must be covered before any extraction is accepted. Text splits preserve every
UTF-8 byte; even very long code lines are split on valid rune boundaries using
measured tokens. Each batch generates study material and first questions together,
targeting at most 24,000 visible tokens. Incomplete/oversized batches split further.
Completed Responses are encrypted and checkpointed before domain commits. Retries
reuse successful responses. Reconciliation and retirement happen only after all
batches validate; note content exposes batch progress.

All calls stream Responses with `store:false` and explicit history. Subscription
requests omit unsupported temperature/output-limit/background/previous-response
parameters. A broken stream with unknown upstream outcome pauses automatic
redispatch (`request_outcome_unknown`) rather than potentially charging twice.
An operator may review usage and explicitly clear the affected NULL checkpoint
before retrying. Application logs contain codes and identifiers, never chat bodies
or upstream response bodies.

## Study, practice and chat

Study material contains source-supported explanations, Markdown/code, references
and missing prerequisites. There are no fixed concept-count or statement word
budgets. Valid concepts survive an invalid first question; a repair job supplies
that question. Subsequent questions use the follow-up model and the latest three
evaluated attempts for the current concept version, including expected answers,
rubrics and verdicts. A concept is mastered after introduction, stability >=60
days and no active misconception. Mastered concepts omit answer history while
keeping recent-question duplicate tracking; a lapse resumes adaptation. Selection
prefers unasked, recent questions for the current version. Questions and grading
retain model, reasoning, actual provider model and prompt version provenance.

Concept and evaluation chats pin their source versions. They stream answers,
reopen from Account → Saved conversations, and support deletion. Each thread
expires exactly seven days after creation, without sliding renewal. Reads/listing
exclude expired threads immediately, active replies are cancelled at expiry,
and hourly cleanup deletes threads with cascading messages and pinned context.
Chat has no summaries/checkpoints that could outlive the thread. Reading/chatting
does not update grades or FSRS schedules.

Backups are encrypted but can retain chat snapshots past seven days: current
Restic policy keeps the last 14 days and eight weekly snapshots. Seven days is
application availability, not immediate erasure from historical backups. After a
restore, expired rows remain inaccessible and the startup/hourly purge removes
them before they can become visible. Never restore by rewriting expiry dates.

## Deployment and gated reset

Use schema 3 Core/Commerce binaries together; migration and activation precede
new workloads. Preserve the existing secrets file, signing keystore, Google
registration, Cloudflare accounts, backups, and operational quota state. Add a
fresh credential encryption key and allow Core api/worker HTTPS egress. Pin each
runtime image by digest. For an offline containerd import, explicitly register
the repository@digest alias using `k3s ctr -n k8s.io images tag TAG PINNED_REF`;
importing a tagged image alone does not make that pinned name resolvable by CRI. Optional `downloads.hostPath` mounts only public release
artifacts read-only; `/downloads/reka.apk`, `/downloads/reka-obsidian.zip`,
`/downloads/SHA256SUMS` and `/downloads/release.json` are the only public files.

**Do not reset existing personal data until a physical phone completes Google →
ChatGPT browser → phone callback → credential import → inference.** Automated
fixtures do not establish this milestone. Then stop API/worker processing and run
`reka-core reset-personal` for counts; `--execute --phone-verified` performs the
approved reset. It clears users/sessions, vaults/notes, learning, chats and jobs,
preserving deployment secrets, host UUID and Cloudflare operational tables. The
reset rejects active worker leases. Fresh setup requires both logins again.

## Physical acceptance record

Automated tests cover imports, replay/session isolation, JWT claims, encryption,
refresh races, catalog/setting checks, token boundaries, changed model limits,
Unicode/code splitting, incomplete/duplicate streams, outline coverage, initial
question repair, adaptive source-version history and expired/foreign chat access.
Flutter uses platform/HTTP fixtures; Cloudflare speech tests remain separate.

Device checks still require the owner: install the signed APK, complete real
Google/OpenAI consent, publish SSH.md and advanced.md plus a note over 32 KiB from
Obsidian Android, inspect study material + first questions, record an answer,
verify evaluation and an adaptive follow-up, then chat about that evaluation.
Report actual consent, microphone and source-quality outcomes separately from
automated passes. Do not attest `--phone-verified` based only on mocked tests.

## 2026-11-13 deployment record

The current Android release is 1.1.1 (build 3) at https://reka.aleemk.in.
The stable download links are
[reka.apk](https://reka.aleemk.in/downloads/reka.apk) and
[reka-obsidian.zip](https://reka.aleemk.in/downloads/reka-obsidian.zip).
The download responses disable browser and CDN storage so the same URLs can
serve replacement releases. APKs retain the original Android signing identity.
Runtime images are pinned by digest in `/opt/reka-v1/release-v1.1.1.yaml` on the
VM. Use that file with the existing private values and secrets for upgrades.

The refreshed Android experience includes phone-only setup steps, a direct
Obsidian-plugin download, a connection card with an existing-connection check,
separate task-model sheets, larger reading text, a bundled Source Code Pro font,
source navigation, a persistent practice action, and explanation conversations
with prompts, streamed replies and retry using the same message identifier.
Light/dark previews are generated by `mobile_app/tool/capture_release_ui_test.dart`.

Before the reset, the owner completed phone authorization and credential import,
then reported `chatgpt_reconnect_required`. Diagnostics confirmed model discovery
and Responses accepted those credentials, while `/responses/input_tokens`
returned HTTP 401 with `hardened_oauth_rule_missing`. The backend now falls back
to its labeled local token count for the optional route; genuine Responses
authentication failures still require reconnecting. Both cases have regression
and race tests. A real Reka connection check passed using the imported account,
and a 52,011-byte Unicode/code note passed preflight: 16,004 content tokens and
17,186 request tokens. The temporary diagnostic Reka token was removed.

The owner explicitly requested the personal reset after that verification. The
fresh encrypted backup job `reka-backup-before-personal-reset` completed first.
API, worker and Commerce were stopped for an atomic reset, then restarted. All
personal tables were checked empty, including old Commerce inference responses,
accounts and payment-test records. Hash comparisons confirmed the preserved
Cloudflare tables and infrastructure state were unchanged: six Cloudflare
accounts, seven daily-usage rows and 88 call-bookkeeping rows. Deployment secrets,
Google registration, signing material and the VM host identifier remain intact.
Fresh setup requires Google login and a new ChatGPT connection.

Validation includes 36 Flutter tests, narrow-screen enlarged-text checks,
connection recovery without repeating OAuth, task preference saving, rendered
phone previews, analyzer checks, stable-download replacement tests, Core command
checks, and Helm tests. The preceding full Go suite, personal-AI race tests,
Obsidian tests and encrypted-backup checks also passed. Real microphone,
SSH.md/advanced.md study quality, and complete phone practice/evaluation/chat
acceptance remain separate owner checks; the reset does not attest those checks.
