# Billing and operations

Commerce owns prepaid balances, funding lots, holds, the double-entry journal,
payments, refunds, encrypted call checkpoints, and Workers AI account usage.
Core uses its authenticated RPC client for ordinary billing. The shared
transaction helper transfers an admitted audio hold to the resulting grading job.

## Prices and holds

A tariff has one immutable `paisePerMillionNeurons` rate for every language model.
Model cost is already represented by neurons. A ledger unit is 10^-8 INR:
100,000,000 units per rupee and 1,000,000 units per paise. Therefore:

```text
charge_units = measured_neurons × paise_per_million_neurons
```

Pricing uses checked integer arithmetic. There is no model-specific token price
or floating-point currency rounding. Fractional provider neurons are rounded
up before settlement. Speech uses the same account pool and records capacity
usage, but carries no customer charge.

`billing.taskNeuronCeilings` configures extract, question, and judge ceilings
(default 20,000 each). These must not exceed `billing.maxCallNeurons`. A job
snapshots its task ceiling at enqueue. Admission rejects estimates beyond its
ceiling, reserves funds under the job's tariff, and releases unused funds on
known settlement. Audio admission reserves the judge ceiling before buffering
or transcription, then transfers that hold transactionally to the grading job.

An upstream call is reserved and recorded before dispatch. Known failures
release its funds; measured successes charge once and checkpoint the response.
Calls that may have run retain conservative capacity and funds. Missing neuron
metadata is unknown usage, never a measured zero. Hold expiry and late evidence
follow the ledger's recovery rules; operators must inspect unresolved calls
before reopening billing after recovery.

## Billing modes

| Mode | Behavior |
|---|---|
| `off` | Records nonbillable calls without customer charges |
| `shadow` | Measures usage without collecting charges |
| `enforced` | Requires balance, encrypted checkpoints, recovery gates, and a published tariff |

Jobs snapshot their billing exemption and tariff. Changing the current mode or
publishing a new tariff does not silently reprice queued work. Repairs are
separate upstream attempts and successful repairs are charged. An operation can
fail after incurring valid charges for earlier successful calls.

## Payments

The browser portal at `/billing` shows balance, tariffs, usage, receipts, and
payments. Commerce creates Razorpay orders, verifies checkout signatures and raw
webhook signatures, and reconciles uncertain outcomes. Captures, webhook
processing, refunds, and settlements use durable idempotency keys. Receipts use
the configured merchant name and the supported non-GST-registered status.
Razorpay credentials and the checkpoint encryption key go only to Commerce.

## Operator commands

Run commands with the same database and private Commerce configuration used by
the service. In Kubernetes use `kubectl exec deploy/reka-commerce --` as a prefix.

```sh
reka-commerce billing balance --user-id <id>
reka-commerce billing check
reka-commerce billing reconcile
reka-commerce billing recovery-pause
reka-commerce billing recovery-verify --recovery-verified --reconciliation-verified
reka-commerce billing suspend --user-id <id> --reason '<reason>'
reka-commerce billing resume --user-id <id> --reason '<reason>'
reka-commerce billing adjust --user-id <id> --amount-units <signed-units> \
  --idempotency-key <stable-key> --reason '<reason>'
reka-commerce billing refund --user-id <id> --payment-id <payment-id> \
  --amount-paise <paise> --idempotency-key <stable-key> --reason '<reason>'
```

Adjustments are audited compensating entries. Positive adjustments are not
refundable payment funding. Refunds require the original captured payment and
eligible unspent funding lots. Do not edit journal rows directly.

After restoring a database, keep billing paused. Check ledger invariants,
reconcile gateway state and uncertain provider calls, verify the restored
checkpoint key, then explicitly verify recovery and reconciliation. A successful
schema activation alone is not evidence that financial recovery is complete.
See [Deployment](DEPLOYMENT.md) for backup and restore commands.
