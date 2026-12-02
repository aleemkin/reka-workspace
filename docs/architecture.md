# System Architecture & Technical Design

This document details the software architecture, domain models, distributed workflows, algorithms, and security boundaries of **Reka**.

---

## 1. Architectural Principles & Isolation Boundaries

Reka is built upon strict hexagonal and clean-architecture principles, enforced by automated static architecture tests (`tests/architecture/imports_test.go`):

1. **Protocol Separation**
   - Obsidian uses HTTPS for the API and CouchDB replication proxy and uploads recordings directly to private R2.
   - Ingestion, transcription, and learning are independent deployments. PostgreSQL and River carry their durable handoffs.
   - The API proxies authorized speech synthesis to Pocket TTS over internal HTTP.
2. **Persistence Independence**: Each feature keeps its queries in its own `postgres` package. `internal/persistence` binds the repositories and job metadata to the same transaction. `internal/platform/postgres` owns the driver and migration history, and `internal/platform/jobs` runs River queues.
3. **Task Ownership**: `internal/knowledge/learning` owns extraction and question generation, and `internal/practice/grading/judge` owns the judge prompt. Prompt building, response validation, and document outlining use the provider-neutral contract in `internal/ai/llm` and run independently of database and HTTP adapters.
4. **Tenant Isolation**: Multi-tenancy is enforced at every layer using authenticated Principals (`identity.Principal`), vault-level row filtering, advisory locks, and separate CouchDB database namespaces (`reka_v_<hash>`).

---

## 2. Runtime topology

The release uses four binaries and five deployments. Ingestion and learning share an image. The API also provides the `migrate`, `token`, and `health` commands.

- **`reka-api api`** serves auth, replication, practice, results, and read-aloud. It issues short-lived, create-only PUT URLs bound to an attempt revision and verifies the uploaded object before queuing it.
- **`reka-learning ingest`** follows CouchDB with one active reader per vault. Note projection, extraction enqueueing, and checkpoint advancement commit together under the vault lock.
- **`reka-learning worker`** reads PostgreSQL and dispatches the learner's configured AI provider. `WORKER_INTERACTIVE` governs grading and `WORKER_BACKGROUND` governs concept extraction and question generation.
- **`reka-transcribe`** consumes its own River queue. It validates the R2 object identity, size, SHA-256 digest, and media before dispatching Workers AI. A persisted dispatch marker prevents an automatic second provider call after an ambiguous interruption. Known safe deferrals are bounded by the attempt limit and an elapsed-time deadline.

### 2.4 `reka-tts`
- **Primary Role**: Local text-to-speech synthesis daemon.
- **Entry Point**: `cmd/reka-tts/main.go`.
- **Engine**: Spawns an internal `pocket-tts` process (`/opt/pocket-tts/pocket-tts`) under low priority (`nice -n 19`) listening on `127.0.0.1:9093`.
- **Voices Supported**: 6 neural safetensors models (`alba`, `mary`, `vera`, `anna`, `marius`, `charles`).
- **Endpoints**:
  - `POST /tts`: Accepts URL-encoded `text` and `voice`. Validates account concurrency (max 6 req/min/tenant), streams 16kHz WAV audio.
  - `GET /previews/{voice}`: Delivers sample static audio clips.
  - `GET /health`: Probes internal pocket-tts engine readiness.

### 2.5 Coordinated Host Backup
- **Primary Role**: Disaster recovery, automated encryption, and snapshot pruning.
- **Implementation**: The host timer runs `backup-coordinated.py` to drain the API and workers, stop CouchDB, and capture both databases. The application reopens before the restic upload. The stop hook and `reka-backup-recover.service` resume pending workloads and clean up interrupted staging files.
- **Storage Target**: Off-host S3 or Cloudflare R2 bucket with client-side restic encryption.
- **Schedule & Retention**: Runs once daily at 03:00 IST (`Asia/Kolkata`), retaining the latest 3 coordinated snapshots across temporary staging paths (`--group-by host,tags --keep-last 3 --prune`).

---

## 3. Data Storage & Schema Design

Reka uses a dual-database persistence architecture:
1. **CouchDB**: Document-oriented sync engine for conflict-tolerant markdown files between Obsidian and the backend.
2. **PostgreSQL**: Relational truth, transactional queues, and analytical domain data.

### 3.1 Entity Relationship Diagram

```mermaid
erDiagram
    users ||--o{ auth_tokens : has
    users ||--o{ vaults : owns
    users ||--o| ai_connections : connects
    users ||--o{ chat_threads : creates

    vaults ||--|| vault_settings : configures
    vaults ||--o{ notes : contains
    vaults ||--o{ couch_checkpoints : tracks

    notes ||--o{ note_revisions : versions
    notes ||--o{ concepts : extracts

    concepts ||--o{ concept_versions : versions
    concepts ||--|| concept_schedule : schedules
    concepts ||--o{ review_log : logs
    concepts ||--o{ questions : prompts

    questions ||--o{ question_versions : versions
    question_versions ||--o{ attempts : tests

    attempts ||--o{ attempt_takes : records
    attempts ||--o{ evaluations : receives
    evaluations ||--o{ concept_results : scores

    chat_threads ||--o{ chat_messages : contains
```

### 3.2 Key Database Tables

| Table | Primary Key | Description |
| :--- | :--- | :--- |
| `vaults` | `id` (TEXT) | Represents an enrolled vault; owned by a `users.id`. |
| `vault_settings` | `vault_id` (TEXT) | FSRS configurations (retention target 0.70-0.97, new cards/day, day start hour, timezone, custom weights). |
| `notes` | `id` (TEXT) | Represents a markdown file in a vault (`path`, `lifecycle`, `enrolled`, `knowledge_state`). |
| `note_revisions` | `id` (TEXT) | Immutable record of file versions storing raw hash, semantic hash, word count, compressed content, and extraction state. |
| `concepts` | `id` (TEXT) | Atomic unit of knowledge extracted from a note (`note_id`, `key`, `status`, `position`). |
| `concept_versions` | `id` (TEXT) | Immutable version of a concept statement, kind (`definition`, `mechanism`, `rule`, `fact`), importance, key terms, and anchors. |
| `concept_schedule` | `concept_id` (TEXT) | Live FSRS state: stability ($S$), difficulty ($D$), due date timestamp, repetitions, lapses, state (`new`, `learning`, `review`, `relearning`), and active misconception streaks. |
| `review_log` | `id` (TEXT) | Historical ledger of every practice review: rating (1-4), elapsed days, stability before/after, difficulty before/after, retrievability, and scheduled interval. |
| `questions` | `id` (TEXT) | Spoken question entity testing a primary concept; categorized by `qtype` (`explain`, `contrast`, `scenario`, `edge_case`). |
| `question_versions` | `id` (TEXT) | Specific question text, expected reference answer, and JSON rubric criteria points. |
| `attempts` | `id` (TEXT) | An instance of a learner practicing a question (`input_mode`, `feedback_mode`, `pipeline_state`, `transcript`, `upload_digest`). |
| `attempt_takes` | `(attempt_id, take_no)` | Multi-take audio storage recording duration, byte size, audio path, and transcript. |
| `evaluations` | `id` (TEXT) | LLM judge output: overall grade (`correct`, `partially_correct`, `incorrect`, `no_answer`), weighted coverage %, FSRS rating, contradiction kind, evidence breakdown, and spoken feedback. |
| `chat_threads` | `id` (TEXT) | Follow-up conversation threads pinned to either a `concept_id` or an `evaluation_id`. |
| `chat_messages` | `id` (TEXT) | Individual user and AI tutor messages within a chat thread. |
| `ai_connections` | `user_id` (TEXT) | AES-GCM encrypted OAuth credentials (`access_token`, `refresh_token`, `id_token`) for direct user ChatGPT API access. |
| `ai_checkpoints` | `id` (TEXT) | Idempotency store for LLM responses preventing duplicate execution and billing. |
| `workers_ai_accounts` | `name` (TEXT) | Cloudflare Workers AI accounts pool with weight and daily neuron caps. |
| `river_job` | `id` (BIGINT) | Managed transactional queue table for the River runner. |

---

## 4. Spaced Repetition Engine: FSRS-6 & FSRS-5

Reka implements the **Free Spaced Repetition Scheduler** (FSRS), supporting both FSRS-6 (21 parameters) and FSRS-5 (19 parameters).

### 4.1 Retrievability Formula
The probability $R$ that a learner recalls a concept at time $t$ (days since last review) given memory stability $S$ is:

$$R(t, S) = \left(1 + \text{factor} \cdot \frac{t}{S}\right)^{-\text{power}}$$

Where:
- $\text{factor} = \frac{19}{81}$ in FSRS-6, or $0.9^{-\frac{1}{\text{power}}} - 1$ in FSRS-5.
- $\text{power} = w_{20}$ in FSRS-6, or $w_{18}$ in FSRS-5 (or $0.5$ by default).

### 4.2 Stability and Difficulty Updates

```mermaid
flowchart TD
    Review([Review Event]) --> CheckState{Is Initial Review?}
    
    CheckState -- Yes --> InitS[Initial Stability: w_g-1]
    InitS --> InitD[Initial Difficulty: w_4 - e^w_5*g-1 + 1]
    
    CheckState -- No --> Elapsed{Elapsed < 1 Day?}
    Elapsed -- Yes --> SameDay[Same-Day Stability Formula]
    
    Elapsed -- No --> Rating{Rating?}
    Rating -- Again (1) --> Lapse[Lapse Stability: min Long-term, Short-term]
    Rating -- Hard, Good, Easy --> Recall[Recall Stability: S * 1 + exp w_8 * 11-D * S^-w_9 * ...]
    
    Lapse --> UpdateD[Update Difficulty: D' = D + delta * 10-D / 9]
    Recall --> UpdateD
    SameDay --> UpdateD
    
    UpdateD --> CalcInterval[Calculate Next Interval from Desired Retention]
    CalcInterval --> ApplyFuzz[Apply Random Fuzzing if Interval >= 2.5 days]
    ApplyFuzz --> FinalDue([Set Next Due Date])
```

- **Desired Retention**: Set per vault between $0.70$ and $0.97$ (default $0.90$).
- **Fuzzing**: For intervals $\ge 2.5$ days, randomized jitter prevents artificial clustering of review cards on the same day.
- **Misconception Tracking**: If an uncorrected misconception is flagged during judging, Reka sets `active_misconception = 1`. Two consecutive `Good` (3) or `Easy` (4) ratings are required to clear the misconception streak.

---

## 5. Evaluation Engine & Policy

The evaluation subsystem converts spoken audio transcripts into deterministic grades and spaced repetition ratings:

```mermaid
flowchart LR
    Audio["Spoken Audio"] --> ASR["Whisper Large v3 Turbo"]
    ASR --> Transcript["Transcript & Key Terms"]
    Transcript --> LLMJudge["LLM Judge Task"]
    Rubric["Question Rubric & Expected Answer"] --> LLMJudge
    
    LLMJudge --> RawVerdicts["Verdicts, Quotes, Contradictions"]
    RawVerdicts --> Policy["Deterministic Policy Engine"]
    
    subgraph PolicyChecks ["Policy Validations"]
        Levenshtein["Levenshtein Fuzzy Match<br/>(0.85 Threshold on Quotes)"]
        WeightedCoverage["Weighted Rubric Coverage<br/>Sum(Weights * Verdict)"]
        ContradictionCheck["Contradiction Evaluation<br/>(Source vs Self)"]
    end
    
    Policy --> PolicyChecks
    PolicyChecks --> Overall["Overall: correct / partially_correct / incorrect / no_answer"]
    PolicyChecks --> Rating["FSRS Rating: Again(1), Hard(2), Good(3), Easy(4)"]
```

### 5.1 Verification Rules
1. **Evidence Grounding**: Any evidence quote cited by the LLM judge must match a substring of the transcript with a normalized Levenshtein similarity $\ge 0.85$. If unverified, the verdict is forced to `miss`, and `needs_review` is flagged.
2. **Contradiction Policy**:
   - **Source Contradiction**: A claim conflicts with the vault note statement.
   - **Self Contradiction**: Two claims in the spoken answer conflict with each other.
   - If a required rubric point has a contradiction, the attempt cannot be graded `correct`.
3. **No-Answer Threshold**: Audio with speech duration $<400$ ms, empty transcripts, or transcripts with $<3$ words are automatically graded `no_answer` with rating `Again` (1).

---

## 6. Note Synchronization & Reconciliation

Reka uses an offline-first, conflict-preserving note reconciliation pipeline:

1. **CouchDB Document Format**:
   ```json
   {
     "_id": "Physics/Thermodynamics.md",
     "note_id": "01J...ULID",
     "content": "# Thermodynamics\n...",
     "_rev": "1-..."
   }
   ```
2. **Hash Identification**:
   - `raw_hash`: SHA-256 of the exact file bytes. Used for rapid no-op checks.
   - `semantic_hash`: SHA-256 of normalized text (ignoring leading/trailing whitespace and line ending differences).
3. **Chunking Strategy for Large Notes**:
   - Notes $\le 20,000$ tokens: Extracted in a single prompt call.
   - Notes $> 20,000$ tokens: An outline planning pass segments the note into ~6,000 token spans based on semantic boundaries, extracting concepts in recursive batches while ensuring full coverage.
4. **Reconciliation Actions**:
   - `ActionCreateNew`: Concept is newly discovered; creates a new `concept` record and triggers initial question generation.
   - `ActionUpdate`: Concept content has evolved; creates an incremented `concept_version` and flags obsolete questions.
   - `ActionNoChange`: Concept content is semantically identical; keeps current version.
   - `ActionRetire`: Concept is no longer present in note; status set to `retired`.

---

## 7. Security & Authentication Architecture

- **User Authentication**:
  - Web & Mobile: Google OAuth 2.0 with PKCE.
  - Native & Plugin: Native OAuth exchange (`/api/v1/auth/exchange`) issuing revocable API bearer tokens (`rk_live_...`) or 24-hour HMAC-SHA256 signed JWTs.
- **Direct OpenAI ChatGPT OAuth**:
  - Users authenticate their own ChatGPT account directly via browser redirect (`https://auth.openai.com/api/accounts/authorize`) with PKCE.
  - Tokens (`access_token`, `refresh_token`, `id_token`) are encrypted at rest in PostgreSQL using AES-256-GCM.
- **Workload access**
  - `cloudflared` connects to the private API over HTTP on port 8080; Cloudflare supplies public HTTPS. K3s uses the `wireguard-native` Flannel backend for encrypted cross-node pod traffic. Stateful database pods (`reka-postgres` and `reka-couchdb`) are pinned to the primary `nodeName` with `local-path` volumes, while stateless pods (`reka-api`, `reka-learning`, `reka-ingest`, `reka-transcribe`, `reka-tts`, `reka-tunnel`) can schedule across any node in the cluster.
  - Default-deny Kubernetes NetworkPolicies restrict pod-to-pod access (admitting PostgreSQL `5432` only from Reka database client pods and denying all PostgreSQL/CouchDB egress).
  - Kubernetes gives only the API and ingestion CouchDB credentials. Recording writer credentials go to the API, and recording reader credentials and Workers AI tokens go to transcription.
- **Zero Inbound Attack Surface**:
  - The entire production cluster operates behind Cloudflare Tunnels (`cloudflared`). The host firewall (`lock-inbound.sh` using nftables) drops all unsolicited public inbound traffic, optionally permitting only explicit cluster peer IPs (`51820`/`51821` UDP WireGuard, `6443`/`10250` TCP K3s) and SSH if enabled.
