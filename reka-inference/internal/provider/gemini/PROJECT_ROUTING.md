# Gemini project routing

Use stable internal project labels; Google project IDs are optional. All keys
assigned to a label must belong to the same Google project. Keep the label when
rotating its credentials. Never relabel an exhausted project to reset quota.

Configure the LLM secret `GEMINI_PROJECT_KEYS_JSON` as a JSON string:

```json
[
  {"project":"gemini-project-01","api_keys":["KEY_FOR_PROJECT_ONE"]},
  {"project":"gemini-project-02","api_keys":["KEY_FOR_PROJECT_TWO"]}
]
```

This replaces the legacy `GEMINI_API_KEYS` pool when present. The legacy pool is
still supported for keys that all belong to one project. Empty groups, duplicate
labels, and credentials assigned more than once are rejected without logging
credentials.

In release.json set `gemini_projects` to the same labels. The renderer gives
Commerce an explicit `GEMINI_PROJECTS_JSON` allowlist. Unknown labels are rejected
at reservation, cooldown and waiter-cleanup boundaries. Each project's quotas,
fairness, cooldown and circuit state are separate. Defaults apply to each project
individually; key count never multiplies a project's allowance. To override
limits by project and model, set `gemini_project_model_quotas`, for example:

```json
{"gemini-project-01":{"gemini-flash-latest":{"rpm":15,"tpm":100000,"rpd":100,"tpd":0}}}
```

Zero token/daily limits mean no *local* cap, not unlimited Google quota. Set
limits according to each project's actual tier. A project cooling down does not
block the others: routing starts round-robin and tries another configured
project on quota deferral, open circuit, or confirmed transient upstream 5xx.
If all projects are unavailable, work defers until the earliest retry. Unknown
execution outcomes, billing errors and accounting conflicts do not fail over.
Successful checkpoints and invocation identities remain authoritative across
projects so switching projects does not intentionally repeat completed work.

Deployment needs new Commerce and LLM images, the updated LLM secret and runtime
configuration. Deploy Commerce's allowlist first, then the LLM configuration.
No schema migration is required. The quota tables already key by project/model.
Keep historical generic quota rows for audit; do not assign their combined usage
to a guessed project or delete invocation/checkpoint records. Existing queued
jobs retain their identity/model/tariff; after rollout only their scheduling time
may need advancing so they can use the corrected router. Never reset a live
claim.
