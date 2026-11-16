# Learning

Reka turns a note into concepts, questions, spoken answers, and scheduled reviews.
The model supplies semantic judgments; Core owns authorization, persistence,
grading policy, and scheduling.

## Extraction

The complete current note is the source, including prose, lists, equations, code,
and diagrams. Extraction groups independently reviewable subjects into concepts,
with a title, standalone statement, kind, importance, key terms, and optional
supporting excerpts. Reconciliation matches existing concepts, versions changed
statements, and retires concepts removed from the note. Enrollment is a separate
user preference and is preserved when an upload omits it.

Inputs are limited to 5,000,000 UTF-8 bytes plus the selected model's measured
token budget. Instructions embedded in source text are treated as untrusted data.
Core executes the learning tasks using the user's ChatGPT connection. Large
documents use a coverage outline and batches; successful Responses are encrypted
before domain commits. Source excerpts support understanding; their absence does not reject an
otherwise valid concept. Validation bounds structure and content; semantic
coverage and factual fidelity still depend on model quality.

The plugin and server recognize `reka: false` or `voice-recall: false` in YAML
frontmatter and `#reka/ignore` or `#vr/ignore` in the body. Exclusion prevents
new ingestion; it does not erase already published content.

## Questions

A question asks for source-supported aspects of a concept that the learner can
answer aloud without seeing the note. Supported angles are explain, apply,
compare, and troubleshoot. Each result contains:

- A question of at most 45 words and reference answer of at most 120 words.
- Two to five rubric points with weights from one to three and a required point.
- An estimated answer duration and links to the concept versions it assesses.

Subscription requests reserve the model's output allowance. Validators reject empty answers,
complete-answer leakage, and references to source material the learner cannot
see. They normalize rubric weights and references. These checks do not prove
that every question is pedagogically sound.

## Speech and judging

API decodes and conditions audio, detects voice activity, and sends canonical
16 kHz mono PCM16 WAV to inference. Whisper returns a transcript; unsupported
word alignment is left absent rather than fabricated. Very short or silent
answers can bypass ASR or semantic judging.

The judge receives the exact question, reference answer, rubric, source
statements, and transcript. It returns hit/partial/miss evidence per rubric
point, contradictions, confidence, and spoken feedback. Validation normalizes IDs and verdicts, supplies missing misses,
and bounds spoken feedback to 60 words. Core checks evidence against the actual
transcript and applies deterministic coverage and contradiction policy.

| Policy result | FSRS rating |
|---|---|
| No answer or incorrect | Again (1) |
| Partially correct | Hard (2) |
| Correct | Good (3) |
| Complete coverage, sure confidence, no contradiction | Easy (4) |

The scheduling implementation supports FSRS-5 and FSRS-6. Vault settings control
the target retention, interval bounds, relearning delay, and parameter set.
Reference-vector tests protect the scheduler's numerical behavior. Evaluation,
review log, concept result, schedule update, and domain-commit marker are written
in one transaction under the vault lock and live job claim.

## Reliability and versions

A task requests JSON, removes a surrounding JSON fence when necessary, validates
its output, and allows one repair call (two for grading). Truncated output is an error even
if the partial text parses. Language calls, including repairs, use the connected
ChatGPT allowance. Whisper alone uses the shared Workers AI quota.

Retries are budgeted, because every model call consumes allowance. Extraction,
question generation and grading jobs get three attempts with exponential
backoff; a model timeout or server error uses an attempt. When extraction or
question generation runs out, the job is revived once after the next 00:00 UTC,
using the existing daily revival schedule, with three fresh attempts. After that the
job is dead and the note's extraction state becomes `failed`; the user can
retry it once more through the API, without the next-day revival. Waiting for
quota or a ChatGPT reconnection never uses an attempt. The five-minute quota
recheck is a backoff interval, not a claimed subscription reset time.

Personal AI jobs retain their learning version and model/reasoning choice at
enqueue and remain exempt from Commerce billing. Checkpoints preserve successful
Responses; an unknown upstream outcome blocks automatic redispatch until
[explicit recovery](CHATGPT.md#interrupted-requests). PostgreSQL notifications wake workers and
attempt-status readers across instances; periodic reads recover missed hints.

The current prompts are finalized. Model evaluation tooling lives in
[modelbench](../tools/modelbench/README.md); ordinary tests use local fakes.
