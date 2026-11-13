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

Notes have a 5,000,000-byte UTF-8 cap and must fit the selected model's measured
request budget. Long sources use a document-wide coverage outline and resumable
subject batches. Each concept includes independently studyable Markdown and an
initial question/expected answer/rubric in the same response. Invalid individual
questions queue repair without discarding valid study material. See the
[token/batch contract](PERSONAL_RELEASE.md#models-tokens-and-batches).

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

Follow-up generation uses the selected account model and reasoning preference. Validators reject empty answers,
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
point, contradictions, confidence, and spoken feedback. Its output reserve follows the selected model profile. Validation normalizes IDs and verdicts, supplies missing misses,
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
if the partial text parses. Successful language calls, including repairs, consume the connected ChatGPT allowance.

Jobs snapshot model/reasoning choices and recheck capacity at dispatch. Successful
streamed Responses are encrypted and checkpointed before committing learning
results. Reconnect and allowance waits do not spend attempts; unknown upstream
outcomes pause redispatch. Whole-document reconciliation and grading commits keep
the existing live-claim and vault-lock fences.

Non-mastered concepts receive three recent evaluated attempts from their current
version. Mastery requires introduction, stability >=60 days and no misconception;
answer history is omitted for mastered concepts. Recent questions remain available
for duplicate avoidance. Concept/evaluation explanation chats expire seven days
after creation and never count as successful recall. Details and backup limits:
[personal release](PERSONAL_RELEASE.md).
