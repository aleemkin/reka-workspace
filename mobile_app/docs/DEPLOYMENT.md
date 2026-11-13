# Android and backend deployment handoff

## OAuth configuration

The app opens Core's browser login. Core performs Google OAuth using its existing **web** client, then sends a single-use Reka code to Android. The Android Google client ID supplied by the operator is not consumed by this browser-based implementation; it is distinct from Reka's public native-client identifier `android`.

Google Cloud's authorized web-client redirect must exactly match:

```text
https://reka.aleemk.in/api/v1/auth/google/callback
```

The Google client secret remains in `.secrets/core.json`. Configure the Google consent audience and branding for the intended users. This implementation asks for `openid email profile` only. Google login identifies the account; account-owned note data is stored by Reka, not automatically in Google Drive.

Core also needs this string-valued `NATIVE_CLIENTS` configuration (JSON inside the string), preserving any additional operator registrations:

```json
[
  {"client_id":"obsidian","redirect_uris":["obsidian://reka/auth"]},
  {"client_id":"android","redirect_uris":["in.aleemk.reka://oauth/callback"]}
]
```

The local private configuration has been updated with both registrations. The Android manifest handles the second URI. The HTTPS callback belongs in Google Cloud; the custom Android callback belongs in Core's registry. They are separate redirect steps. Exchange JSON uses `verifier`, matching Core's actual handler.

K3s renders `GOOGLE_REDIRECT_URL` from the release hostname; explicit environment entries take precedence over `envFrom` secret values. Keep those values consistent. Apply the updated Core Secret and roll Core after rebuilding its image; registry changes are read at startup. Changing secret files locally does not update the live cluster.

## Backend release

The backend changes add authenticated note content, current concepts and schedule analysis, native logout, optional note-scoped next questions, nonblocking attempt status with terminal failure detection, post-evaluation rubric/transcript/review details, and public checkout configuration. Analytics now queries the correct schedule table, handles SQL errors, and excludes inactive concepts from upcoming-work aggregates. No schema migration was introduced.

From the workspace root:

```sh
make postgres-test
make build
./scripts/test-postgres.sh go test -race ./reka-core/tests/integration/httpapi/... ./reka-core/tests/integration/auth/... ./reka-core/tests/integration/worker/...
```

Build/publish a fresh Core image through the existing [deployment runbook](../../reka-deploy/README.md), update its pinned digest in the private release configuration, re-render the runtime manifest, apply updated secrets/runtime resources, and roll Core. Reusing the old image digest will not deploy this code. The live deployment remains an operator action.

Verify `/readyz`, login/callback/exchange, the new content/concept reads, foreign-resource `404` responses, scoped practice, and feedback status. Core's domain boundary and the independently deployed Commerce/LLM/Whisper services remain intact.

## Payments

The supplied Commerce credentials currently select Razorpay **test** mode. Keep that mode for verification. Webhooks must reach:

```text
https://reka.aleemk.in/api/v1/billing/razorpay/webhook
```

A configured secret does not prove the webhook is registered at Razorpay. Configure the existing payment/capture/refund/dispute event subscriptions, then run test checkout and webhook reconciliation. Check server balance and receipt persistence, duplicate notification handling, cancellation and interrupted verification. Never use an actual charge as an automated build check.

Live payments require operator-provided live credentials and corresponding webhook configuration. Generation charging stays at the configured billing mode until the existing recovery/reconciliation rollout permits enforcement. The app obtains the public key and payment availability from the server; gateway secrets never enter the APK.

## Android release and device verification

Run the signing helper and release builds in the app README. Keep the generated key/password backup private. For Play distribution, preserve the upload key and configure Play App Signing as appropriate for the release account.

Install the signed APK on Android and verify browser return/cancellation, session restoration/logout, microphone permission denial/approval, recording interruption, accepted-upload recovery, background feedback, both themes, learning settings, and an exact-file Obsidian link. Verify real Google login after Core is deployed with the new registry. Test microphone quality on a physical device even after emulator checks.

The [Obsidian publishing plugin](../../obsidian_plugin/README.md) is now implemented separately in `obsidian_plugin/`. Install its built package in your vault, sign in with the same Google account, connect the vault, and review/publish a small folder. Deploy the latest Core first: its manifest contract must preserve enrollment when omitted (`preserves_enrollment: true`). The plugin checks this before publishing. Source files still need to be available locally in Obsidian on Android; Google account metadata does not distribute those files.
