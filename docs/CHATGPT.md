# ChatGPT learning and recovery

Google authenticates the Reka user. A separate ChatGPT OAuth registration funds
extraction with initial questions, follow-up questions, judging and explanation
chat. Core owns those calls; Inference runs Whisper. The service preserves
origin/main's coverage batching, task preferences, history, metadata and encrypted
response checkpoints. Flutter remains outside this refactored codebase.

Set `CHATGPT_CREDENTIAL_KEY` to base64 of 32 random bytes on API and worker, or
`secrets.chatGPTCredentialKey` in Helm. Retain it across upgrades/restores. Losing
the key makes saved connections and response checkpoints unreadable. An empty or
invalid key prevents startup. Billing defaults to `off`.

Protected endpoints require the Reka bearer token. Provider tokens are transferred
only in the import body over HTTPS; never put them in URLs, logs or support output.

| Method | Route below `/api/v1/` | Purpose |
|---|---|---|
| GET | `ai/connection` | Connection status and the four task settings |
| POST | `ai/connection/start` | Begin a session-bound import with `phone_host_id` |
| POST | `ai/connection/import` | Validate the returned identity and encrypt credentials |
| POST | `ai/connection/check` | Verify JSON inference and wake reconnection-paused jobs |
| DELETE | `ai/connection` | Delete the local connection and pending imports |
| GET | `ai/models` | Current connected account's eligible model catalog |
| PATCH | `ai/settings/{task}` | Save `{model,reasoning}` for `study`, `question`, `judge` or `chat` |
| POST | `ai/preflight` | Check `{title,content}` against the full token budget |
| POST / GET | `chats` | Create a concept/evaluation thread, or list owned threads |
| GET / DELETE | `chats/{id}` | Read/delete an owned, unexpired thread |
| POST | `chats/{id}/messages` | Stream a reply to `{id,content}`; reuse the ID only for the same message |
| GET | `ai/requests` | List pending checkpoint IDs and their recovery time |
| POST | `ai/requests/{id}/recover` | Explicitly allow retry of one interrupted request |

Registration follows [OpenAI's loopback OAuth protocol](https://developers.openai.com/siwc/token-sharing-open-source/sign-in).
Keep the existing connection active until a replacement's identity is verified.
The import validates nonce, issuer, audience, expiry and inference permission,
then consumes the Reka-session-bound attempt once. Transferred sessions follow
[the VM guidance](https://developers.openai.com/siwc/token-sharing-open-source/self-hosted-vms).
Core serializes rotating-token refreshes across replicas. Disconnect removes local
credentials; it does not promise remote revocation.

Notes have a 5,000,000 UTF-8-byte safeguard and a separate model token budget;
the upload envelope is bounded to 32 MiB. Nothing is truncated. Extraction waits
ten seconds for edits to settle, and superseded revisions are skipped. Sources
over 10,000 content tokens use complete evidence coverage and validated batches.
Reconciliation applies only after all batches validate. Initial questions commit
with concepts; invalid questions queue repair without discarding study material.

Chat threads expire after seven days. The worker starts expiry maintenance,
which deletes expired threads/messages and stale imports. Requests also enforce
expiry during reads and streams.

## Interrupted requests

A lost response may have consumed ChatGPT allowance. Automatic retries preserve
the pending checkpoint and return `request_outcome_unknown`. Reconnecting does
not clear it. Completed checkpoints remain reusable even while disconnected.

1. Call `GET /api/v1/ai/requests` with the owning user's Reka bearer token.
2. Review usage in [ChatGPT settings](https://chatgpt.com/settings/usage).
3. Wait until `recover_after` (20 minutes after dispatch). This exceeds the
   background request's 15-minute deadline and bounded cleanup.
4. Call `POST /api/v1/ai/requests/{id}/recover` with JSON
   `{"accept_duplicate_usage":true}`. Recovery may consume allowance again.

Recovery cannot delete a completed checkpoint or another user's request, and it
wakes only the owner's jobs. Unknown checkpoints for other requests still fence
their dispatches. Subscription usage limits pause jobs without spending retry
attempts; temporary provider failures use bounded retries. Permanent plan/route
restrictions stop instead of looping. See [OpenAI's recovery codes](https://developers.openai.com/siwc/token-sharing-open-source/errors-and-recovery).
