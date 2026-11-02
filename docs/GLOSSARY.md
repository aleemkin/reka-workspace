# Domain glossary

| Term | Meaning in Reka | Code |
| --- | --- | --- |
| Vault | A user's knowledge repository and its learning settings; the ownership boundary for notes and practice. | [knowledge types](../reka-core/internal/store/knowledge/types.go) |
| Note | One synchronized Markdown document. Its path can change without losing its identity or review history. | [note repository](../reka-core/internal/store/knowledge/notes.go) |
| Note revision | An immutable content snapshot with raw/semantic hashes and extraction state. | [revision repository](../reka-core/internal/store/knowledge/note_revisions.go) |
| Concept | An atomic testable knowledge element extracted from a note. Concept versions preserve the statements used for questions and grading. | [cognitive types](../reka-core/internal/store/cognitive/types.go) |
| Question | A learner-facing retrieval question with an expected answer and weighted rubric, stored as immutable versions. | [curriculum types](../reka-core/internal/store/curriculum/types.go) |
| LLM prompt | System/user instructions sent to a model. `PromptVersion` records the instruction version used for generation or judging; it is distinct from `QuestionVersion`. | [Inference tasks](../reka-inference/internal/tasks/tasks.go) |
| Attempt | One learner response to a particular question version, including transcript, confidence and pipeline state. | [practice types](../reka-core/internal/store/practice/types.go) |
| Evaluation | Rubric evidence from the semantic judge plus Core's deterministic grade, feedback and scheduling effect. | [grading policy](../reka-core/internal/domain/evaluation/policy.go) |
| Review log | Immutable before/after scheduling evidence used for audit and deterministic replay. | [review logs](../reka-core/internal/store/practice/review_logs.go) |
| FSRS | Free Spaced Repetition Scheduler. Computes difficulty, stability, recall probability and the next review interval from a concept's history and rating. | [scheduler](../reka-core/internal/domain/fsrs/scheduler.go) |
| FSRS Card | The scheduler's memory-state struct for a concept. It is distinct from a synchronized Note. | [FSRS types](../reka-core/internal/domain/fsrs/types.go) |
| Stability / difficulty / retrievability | Memory persistence, learning difficulty, and estimated probability of recall now. The due time follows the desired retention and interval settings. | [FSRS guide](../reka-core/docs/FSRS_AND_EVALUATION.md) |
| Claim token / fencing | A job ownership token checked at commit so a worker whose lease expired cannot overwrite a newer worker's result. | [job repository](../reka-core/internal/store/system/jobs.go) |
| Task version | The persisted prompt/validation/repair contract, currently `learning-v3`. Unsupported versions fail before calling a provider. | [learning contract](../reka-contracts/learning/wire.go) |
| Logical call / checkpoint | Stable identity and encrypted response for one provider attempt. Successful responses can be replayed without dispatching another paid call. | [checkpoints](../reka-commerce/accounting/checkpoints.go) |
| Unknown outcome | A dispatched request might have executed, but there is no definite outcome. It blocks automatic redispatch; it must not be treated as a failed free retry. | [Gemini replay](../reka-inference/internal/provider/gemini/generation_replay.go) |
| Rate card / tariff snapshot | Immutable model prices and their version. A job retains its selected tariff so a later price publication cannot change admission/settlement rules for that job. | [rates](../reka-commerce/accounting/rates.go) |
| Double-entry ledger | Every financial journal event writes equal and opposite signed entries; their sum is zero. The customer account balance must equal its journal entries. Corrections use compensating entries. | [journal posting](../reka-commerce/accounting/money.go), [invariants](../reka-commerce/accounting/invariants.go) |
| Funding lot | Remaining money attributed to a captured payment or adjustment, allowing holds and refunds to track the source of funds. | [hold allocation](../reka-commerce/accounting/money.go) |
| Hold | Reserved customer funds. Available balance is balance minus active reservations. A hold is consumed or released during settlement; reserving is not itself a journal charge. | [money](../reka-commerce/accounting/money.go) |
| Quota reservation | Admission against shared provider request/token limits before dispatch. It coordinates across API keys and replicas and is distinct from a customer money hold. | [quota reservation](../reka-commerce/quota/reservation.go) |
| Settlement | Persist measured usage, billing disposition, hold release/consumption and checkpoint atomically. Successful provider work is settled even after worker ownership is lost. | [settlement](../reka-commerce/accounting/invocation_settlement.go) |
| Shadow / enforced billing | Shadow records usage without charging the customer. Enforced billing requires admission and charges measured usage under the saved tariff, subject to the reservation cap. | [commercial operations](../reka-core/docs/COMMERCIAL_OPERATIONS.md) |
| Reconciliation | Resolve uncertain checkouts, refunds and webhook events against gateway evidence using bounded claims; do not infer success from a timeout. | [payment reconciliation](../reka-commerce/internal/billing/reconciliation.go) |
| mTLS | Mutual TLS: both RPC peers validate certificates. Certificate roles restrict which service can invoke which methods; user authorization remains a separate check. | [transport](../reka-platform/transport/grpc.go) |
| Recovery gate | A billing control requiring recovery and reconciliation readiness before admitting paid work. | [Commerce engine](../reka-commerce/accounting/engine.go) |

Money uses integer units: INR 1 = 100,000,000 units; one paise = 1,000,000 units. A INR 1 credit adds 100,000,000 to the customer entry and subtracts the same amount from its platform counterpart. A usage charge reverses the signs. This zero-sum bookkeeping records money movement; provider quotas track capacity separately.
