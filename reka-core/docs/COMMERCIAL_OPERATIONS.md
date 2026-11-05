# Commercial operations

Workspace deployment: use `../../reka-deploy/README.md`. Commerce now owns the
checkpoint key and rate configuration; Core talks to it over mTLS gRPC. Run
operator commands using `../../reka-deploy/scripts/operator-job.py`, which mounts
the separate operator identity. The financial policy below is preserved.


Hosted Reka supports prepaid service balance in INR through Razorpay. Hosted deployments default to `BILLING_MODE=shadow`; successful measured invocations record pricing without debiting customers. Moving to `enforced` is a separate operator rollout after recovery and reconciliation pass.

## Prices and measured usage

Configure `BILLING_RATES_JSON` and `BILLING_CHECKPOINT_KEY` only in Commerce. Core and LLM obtain the authoritative commercial configuration through mTLS gRPC. A rate card is immutable and its `version` is globally unique. Publish a new version to change a price; never reuse a version with different rates. Rates are operator-selected integer **paise per million tokens**, not automatically copied from Gemini's published prices. Every enabled paid model needs a rate. Example shape, with illustrative values that are not a pricing recommendation:

```json
[{"version":"starter-2026-01","model":"YOUR_CONFIGURED_MODEL","input_paise_per_million":100,"cached_paise_per_million":25,"output_paise_per_million":400}]
```

Queued work retains its tariff/model snapshot, including dependent jobs and repairs. Keep retained models allowed until their work drains. Actual returned model identity remains in the invocation record. The financial journal uses integer `10^-8 INR` units: one paise is 1,000,000 units and one rupee is 100,000,000 units. It charges uncached prompt tokens, cached prompt tokens, and candidate-plus-thinking output independently. `total_tokens` is diagnostic and is not charged again.

Paid generation reserves conservative funds before dispatch and caps input at 32,768 tokens by default. Each successful measured call is chargeable, including a malformed JSON result, its successful repair, and calls preceding an operation failure. Definite failures release holds. Missing metadata and interrupted calls stay unresolved; after 24 hours their customer holds release without estimated charges. Late evidence becomes a platform expense.

Logical calls have stable identities and fingerprints. Encrypted response checkpoints prevent completed calls from being repeated after a lost response or resumed repair. Reusing an identity with different input is `409`. Unknown dispatches do not silently retry. Checkpoint payloads are removed 24 hours after the owning job becomes terminal. Preserve the checkpoint encryption key securely across deployment and recovery; rotating it requires draining outstanding calls.

Insufficient funds blocks paid work without spending retries. Top-up capture makes it eligible again through storage polling. Reads and note synchronization remain available. Practice obtains a preliminary grading hold before buffering audio; ASR/upload failure releases it. Standalone hosted transcription is disabled; speech remains included in practice.

## Razorpay, portal, and API

Configure `RAZORPAY_ENVIRONMENT=test`, key ID, key secret, and webhook secret in Commerce's protected operator files. Register the exact HTTPS endpoint `/api/v1/billing/razorpay/webhook`. It validates the raw signed body and persists an event inbox. Checkout verification validates server-side signatures and capture against order, amount, currency, environment, and payment identity. Redirects alone never credit balance. Keep test and live environments separate. See [Razorpay checkout verification](https://razorpay.com/docs/payments/payment-gateway/web-integration/standard/integration-steps/) and [webhook verification](https://razorpay.com/docs/webhooks/validate-test/).

Payment processing requires hosted PostgreSQL, `shadow` or `enforced` billing, a nonempty merchant name, and a complete gateway key pair and webhook secret. `off` mode cannot dispatch gateway mutations. Keep `shadow` during payment reconciliation or refunds when generation charging is paused; gateway-free metering and shadow pricing do not require a merchant name.

Top-ups default to ₹100–₹5,000. `BILLING_TOPUP_MIN_PAISE` and `BILLING_TOPUP_MAX_PAISE` configure the bounds. There is no automatic trial credit, recurring subscription, auto top-up, or balance expiry. Gateway fees remain a platform expense. Unused paid funds can be refunded by an operator to the original payment method, excluding active reservations. Funding lots are consumed oldest first; pending and uncertain refunds keep their holds. Disputes suspend new paid work and reversals use compensating journal entries. Refund dispatches reuse the persisted idempotency key. [Razorpay refund idempotency](https://razorpay.com/docs/api/refunds/normal-refunds-idempotent).

Open `/billing` to sign in through the existing browser OAuth flow. The portal uses its own hashed, 24-hour Secure/HttpOnly session, CSRF token, and origin validation. Bearer credentials are never placed in URLs or browser storage. The copy-token page and native PKCE remain available independently. The portal shows prices, balance/holds, usage, payments, ordinary receipts, and billing-blocked work.

The tenant-scoped API accepts bearer authentication or the restricted billing session:

| Method | Path | Behavior |
|---|---|---|
| GET | `/api/v1/billing/prices` | Published rates, model modes, public gateway key ID, payment availability, environment, merchant name and top-up bounds; no gateway secrets |
| GET | `/api/v1/billing/balance` | Available/reserved balance and suspension |
| GET | `/api/v1/billing/usage` | Paginated invocation statement |
| GET | `/api/v1/billing/payments` | Paginated checkout/payment history |
| GET | `/api/v1/billing/receipts` | Paginated ordinary receipts |
| POST | `/api/v1/billing/checkouts` | Persist intent and create an INR checkout |
| POST | `/api/v1/billing/verify` | Verify checkout result; capture is authoritative |

Mutations require an `Idempotency-Key`. Unfunded synchronous paid operations return `402` with `billing_required`; asynchronous status exposes `blocked_reason`. Cookie-authenticated mutations also require the session CSRF token and configured public origin. No financial-administration API is public.

## Operator commands and merchant status

Use the production launcher's `operator --command ...` action, or run these commands with `DATABASE_URL` and billing configuration supplied by a protected environment. Never pass gateway keys or DSNs as command-line arguments.

```sh
reka-commerce billing check
reka-commerce billing balance --user-id USER_ID
reka-commerce billing reconcile
reka-commerce billing recovery-pause
reka-commerce billing recovery-verify --recovery-verified --reconciliation-verified
reka-commerce billing adjust --user-id USER_ID --idempotency-key KEY --amount-units SIGNED_INTEGER --reason 'operator explanation'
reka-commerce billing refund --user-id USER_ID --payment-id PAYMENT_ID --amount-paise INTEGER --idempotency-key KEY --reason 'refund explanation'
reka-commerce billing suspend --user-id USER_ID --reason 'operator explanation'
reka-commerce billing resume --user-id USER_ID --reason 'operator explanation'
```

Select accounts by user ID. Adjustments require a reason and stable idempotency key; they append records rather than rewriting history. Run reconciliation after ambiguous gateway calls, missed webhooks, restore, and before enabling charging. `recovery-verify` reruns reconciliation before opening durable gates.

Set `BILLING_MERCHANT_STATUS=non_gst_registered` and the actual `BILLING_MERCHANT_NAME`. Reka issues ordinary receipts and usage statements, collects no GST, and does not issue GST tax invoices. This is an explicit operator status; income alone does not select it. Changing merchant registration requires an implemented and reviewed tax workflow. [CBIC section 32](https://cbic-gst.gov.in/hindi/CGST-bill-e.html).

## Rollout and recovery gates

1. Run metering and shadow pricing, publish actual rates, and verify reconciled financial statements under concurrent use.
2. Run Razorpay test-mode capture, duplicate/reordered webhook, missed-event reconciliation, and idempotent refund exercises.
3. Verify encrypted off-host backups and a complete restore within four hours. Restore leaves both durable billing gates paused; missing usage is never estimated into customer charges.
4. Run reconciliation, verify recovery gates, and select `BILLING_MODE=enforced` in Commerce. Rate notes, gateway credentials and the checkpoint key belong to Commerce. Core and Inference consume its authoritative RPC configuration. The durable database gates must also be open.
5. Validate a small live payment and refund under the merchant's real Razorpay account, then expand the paid cohort before general availability.

Repository tests use gateway fixtures and do not prove merchant eligibility, real capture/refund behavior, public DNS, or the operator's off-host recovery time. Keep charging in shadow mode until those deployment-specific checks are recorded. Subscriptions, international payments, and team accounts remain outside this release.
