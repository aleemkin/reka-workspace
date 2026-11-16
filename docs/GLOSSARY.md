# Domain glossary

| Term | Meaning in Reka | Code |
| --- | --- | --- |
| Vault | A user's knowledge repository and its learning settings; the ownership boundary for notes and practice. | [knowledge types](../internal/core/store/knowledge/types.go) |
| Note | One synchronized Markdown document. Its path can change without losing its identity or review history. | [note repository](../internal/core/store/knowledge/notes.go) |
| Note revision | An immutable content snapshot with raw/semantic hashes and extraction state. | [revision repository](../internal/core/store/knowledge/note_revisions.go) |
| Concept | An atomic testable knowledge element extracted from a note. Concept versions preserve the statements used for questions and grading. | [cognitive types](../internal/core/store/cognitive/types.go) |
| Question | A learner-facing retrieval question with an expected answer and weighted rubric, stored as immutable versions. | [curriculum types](../internal/core/store/curriculum/types.go) |
| LLM prompt | System/user instructions sent to a model. `PromptVersion` records the instruction version used for generation or judging; it is distinct from `QuestionVersion`. | [Inference tasks](../internal/inference/tasks) |
| Attempt | One learner response to a particular question version, including transcript, confidence and pipeline state. | [practice types](../internal/core/store/practice/types.go) |
| Evaluation | Rubric evidence from the semantic judge plus Core's deterministic grade, feedback and scheduling effect. | [grading policy](../internal/core/domain/evaluation/policy.go) |
| Review log | Immutable before/after scheduling evidence used for audit and deterministic replay. | [review logs](../internal/core/store/practice/review_logs.go) |
| FSRS | Free Spaced Repetition Scheduler. Computes difficulty, stability, recall probability and the next review interval from a concept's history and rating. | [scheduler](../internal/core/domain/fsrs/scheduler.go) |
| FSRS Card | The scheduler's memory-state struct for a concept. It is distinct from a synchronized Note. | [FSRS types](../internal/core/domain/fsrs/types.go) |
| Stability / difficulty / retrievability | Memory persistence, learning difficulty, and estimated probability of recall now. The due time follows the desired retention and interval settings. | [FSRS guide](LEARNING.md) |
| Claim token / fencing | A job ownership token checked at commit so a worker whose lease expired cannot overwrite a newer worker's result. | [job repository](../internal/core/store/system/jobs.go) |
| Task version | The persisted prompt/validation/repair contract, currently `learning-v5`. Unsupported versions fail before calling a provider. | [learning contract](../internal/contracts/learning/wire.go) |
| Logical call / checkpoint | Stable identity and encrypted response for one provider attempt. Successful responses can be replayed without dispatching another paid call. | [checkpoints](../internal/core/billing/accounting/checkpoints.go) |
| Unknown outcome | A dispatched request might have executed, but there is no definite outcome. It blocks automatic redispatch; it must not be treated as a failed free retry. | [Workers AI replay](../internal/inference/workersai/generation.go) |
| Rate card / tariff snapshot | Immutable neuron prices and their version. A job retains its selected tariff so a later price publication cannot change admission/settlement rules for that job. | [rates](../internal/core/billing/accounting/rates.go) |
| Double-entry ledger | Every financial journal event writes equal and opposite signed entries; their sum is zero. The customer account balance must equal its journal entries. Corrections use compensating entries. | [journal posting](../internal/core/billing/accounting/money.go), [invariants](../internal/core/billing/accounting/invariants.go) |
| Funding lot | Remaining money attributed to a captured payment or adjustment, allowing holds and refunds to track the source of funds. | [hold allocation](../internal/core/billing/accounting/money.go) |
| Hold | Reserved customer funds. Available balance is balance minus active reservations. A hold is consumed or released during settlement; reserving is not itself a journal charge. | [money](../internal/core/billing/accounting/money.go) |
| Account reservation | Estimated neurons recorded before dispatch, shared across speech and language-model calls and all replicas. Separate from a customer money hold. | [account ledger](../internal/core/billing/workersai/ledger.go) |
| Settlement | Persist measured usage, billing disposition, hold release/consumption and checkpoint atomically. Successful provider work is settled even after worker ownership is lost. | [settlement](../internal/core/billing/accounting/invocation_settlement.go) |
| Shadow / enforced billing | Shadow records usage without charging the customer. Enforced billing requires admission and charges measured usage under the saved tariff, subject to the reservation cap. | [commercial operations](BILLING.md) |
| Reconciliation | Resolve uncertain checkouts, refunds and webhook events against gateway evidence using bounded claims; do not infer success from a timeout. | [payment reconciliation](../internal/core/billing/payments/reconciliation.go) |
| mTLS | Mutual TLS: both RPC peers validate certificates. Certificate roles restrict which service can invoke which methods; user authorization remains a separate check. | [transport](../internal/platform/transport/grpc.go) |
| Recovery gate | A billing control requiring recovery and reconciliation readiness before admitting paid work. | [Billing engine](../internal/core/billing/accounting/engine.go) |

Money uses integer units: INR 1 = 100,000,000 units; one paise = 1,000,000 units. A INR 1 credit adds 100,000,000 to the customer entry and subtracts the same amount from its platform counterpart. A usage charge reverses the signs. This zero-sum bookkeeping records money movement; Workers AI account reservations track capacity separately.
