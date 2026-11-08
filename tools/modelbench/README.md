# Model evaluation

`modelbench` runs Reka's production extraction, question and judging tasks,
with their real prompts and validators, against Workers AI models on synthetic
cases. Use it to compare models before changing the task routing in
[configuration](../../docs/CONFIGURATION.md#workers-ai).

It makes billable Workers AI calls. It never connects to a Reka database, job
queue or billing ledger.

## Run

From the repository root:

```sh
go run ./tools/modelbench \
  -accounts .secrets/workers-ai-accounts.json \
  -models @cf/qwen/qwen3.8-27b,@cf/google/gemma-4-26b-a4b-it \
  -cases tools/modelbench/testdata/judge.json \
  -out .generated/modelbench/judge.jsonl
```

| Flag | Default | Meaning |
|---|---|---|
| `-accounts` | `.secrets/workers-ai-accounts.json` | Accounts file (see [configuration](../../docs/CONFIGURATION.md#workers-ai)). |
| `-account` | first account | Account name to bill. |
| `-models` | Qwen 3.8 27B, Gemma 4 26B | Comma-separated model IDs. |
| `-cases` | `testdata/extract.json` | Case file. |
| `-out` | `.generated/modelbench/results.jsonl` | Results, one JSON object per task run. |
| `-judge-repeats` / `-extract-repeats` | 2 / 1 | Independent runs per case. |
| `-workers` | 1 | Concurrent requests per model. |
| `-extract-tokens` | 16384 | Extraction output limit. |
| `-request-timeout` | 240s | Per-request deadline. |
| `-thinking` | `default` | Reasoning mode for models that support it. |
| `-filter` | | Run only case IDs containing this text. |

Runs resume: cases already present in the output file are skipped, so use a
new output file when you change prompts or settings. A model stops at the
first HTTP 401, 403 or 429 instead of exhausting an account.

## Cases

| File | Contents |
|---|---|
| `extract.json` | Notes with the ideas a good extraction should contain (`expected_ideas`) and what it must avoid (`review_checks`). |
| `extract_large.json` | Long notes that test completeness and the request time limit. |
| `question.json` | Concepts with a requested question type. |
| `judge.json` | Spoken answers with gold verdicts, contradictions and no-answer flags. |

Judge results are scored automatically against the gold labels. Extraction
and question results need human review against the case notes; each result
records the output, every provider call, token usage and neurons.
