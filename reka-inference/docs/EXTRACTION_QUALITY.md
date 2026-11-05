# Learning quality evaluation

The fixed [subject/format corpus](../internal/tasks/extract/testdata/quality.json)
contains programming, biology, history and general learning documents, with equivalent
plain-text/Markdown versions, required coverage and prohibited claims. These are human
review criteria, not expected word-for-word model responses. Deterministic tests verify
content preservation and contract enforcement; they do not measure model understanding.

Before releasing a prompt/model change, process every corpus variant through the normal
authenticated upload and worker flow in a disposable development environment. Keep
real provider calls and billing configuration explicit; do not bypass Commerce admission
or reuse production learning data. Save model, task version, prompt revision, usage,
completion reason and full task results for each case. Repeat three times per variant.
Compare with saved baseline results from the previous prompt/model.

Review gates:

- Every required idea is represented, with no prohibited or unsupported factual claims.
  A quote alone does not prove all the statement's claims are supported.
- Concepts are independently reviewable, with related mechanism steps together and no
  unrelated topics merged. Equivalent formats provide comparable coverage and depth;
  identical concept counts or wording are not required.
- Extracted statements stay supported by the complete note. Supporting excerpts are
  optional context; their length or Markdown formatting does not gate extraction.
  Dates, negation, conditions and exceptions survive extraction; code behavior and
  invariants retain their depth.
- Question scenarios require no untaught facts, are speakable without viewing the source,
  and use subject-appropriate reasoning. Rubrics distinguish correct, partial and false
  answers. Judging accepts paraphrases and clear ASR slips without forgiving real errors.
- Reorder and reformat the source, then make a small factual edit and remove one idea.
  Inspect identity matches, retirement and persisted FSRS state under the existing change
  policy. Test shopping reminders separately: empty extraction needs an explicit reason.
- Include a dense document near 32,768 UTF-8 bytes and a multilingual document, retaining
  the same coverage review. Inspect token use and completion reason. Deliberately return
  MAX_TOKENS with parseable JSON: no reconciliation may occur. A 65,536-token allowance
  is headroom, not a guarantee of completeness, and the task deadline still applies.

Do not raise the input limit or lower output headroom based only on passing fake-provider
checks. Live evaluations are separate from `make test-fast` and require a configured
model/service environment; they are not run automatically by the repository tests.
