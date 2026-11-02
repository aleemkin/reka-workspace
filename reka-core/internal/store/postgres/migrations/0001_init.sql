-- Explicit PostgreSQL schema. FSRS values use DOUBLE PRECISION.
-- ==============================================================================
-- Migration 0001: Initial Schema for Reka Knowledge & Spaced Repetition Engine
-- ==============================================================================
-- Design Principles:
-- 1. PostgreSQL Types: Columns use explicit PostgreSQL types and constraints.
-- 2. Unix Milliseconds: All timestamps are stored as BIGINT Unix milliseconds UTC.
-- 3. ULID Identifiers: All entity IDs are 26-character Crockford Base32 ULIDs.
-- 4. Pure Go Driver: Accessed through the pgx database/sql driver (CGO_ENABLED=0).
-- ==============================================================================

-- ==============================================================================
-- 1. IDENTITY & CONFIGURATION
-- ==============================================================================

-- User-managed knowledge repositories (e.g. an Obsidian vault directory).
CREATE TABLE vaults (
  id TEXT PRIMARY KEY,
  name TEXT NOT NULL,
  created_at BIGINT NOT NULL
);

-- Learning parameters, target retention, and algorithm settings per vault.
CREATE TABLE vault_settings (
  vault_id TEXT PRIMARY KEY REFERENCES vaults(id) ON DELETE CASCADE,
  desired_retention DOUBLE PRECISION NOT NULL DEFAULT 0.90 CHECK (desired_retention BETWEEN 0.70 AND 0.97),
  new_concepts_per_day BIGINT NOT NULL DEFAULT 10,
  new_every_n_reviews BIGINT NOT NULL DEFAULT 3,
  concept_cooldown_min BIGINT NOT NULL DEFAULT 10,
  relearn_delay_min BIGINT NOT NULL DEFAULT 10,
  max_interval_days BIGINT NOT NULL DEFAULT 365,
  allow_practice_ahead BIGINT NOT NULL DEFAULT 1,
  day_start_hour BIGINT NOT NULL DEFAULT 4,
  timezone TEXT NOT NULL DEFAULT 'UTC',
  language TEXT NOT NULL DEFAULT 'auto',
  default_feedback_mode TEXT NOT NULL DEFAULT 'deferred',  -- deferred: rapid-fire oral reviews evaluated in background
  fsrs_version TEXT NOT NULL DEFAULT 'fsrs6',              -- fsrs6 (21 parameters) or fsrs5 (19 parameters)
  fsrs_params TEXT,                                        -- Custom weight vector JSON (or NULL for defaults)
  extra TEXT NOT NULL DEFAULT '{}'
);

-- ==============================================================================
-- 2. NOTES & CONTENT REVISIONS
-- ==============================================================================

-- Markdown notes synchronized into a vault.
CREATE TABLE cards (
  id TEXT PRIMARY KEY,
  vault_id TEXT NOT NULL REFERENCES vaults(id) ON DELETE CASCADE,
  path TEXT NOT NULL,                                       -- Vault-relative path (e.g. "Physics/Entropy.md")
  title TEXT NOT NULL,
  lifecycle TEXT NOT NULL CHECK (lifecycle IN ('active','archived','excluded')),
  enrolled BIGINT NOT NULL DEFAULT 0,                      -- 1 if enrolled for active oral practice
  knowledge_state TEXT NOT NULL DEFAULT 'unseen' CHECK (knowledge_state IN ('unseen','learning','familiar','mastered')),
  importance TEXT NOT NULL DEFAULT 'supporting' CHECK (importance IN ('core','supporting','detail')),
  marked_for_review_at BIGINT,
  current_revision_id TEXT,
  last_seen_at BIGINT NOT NULL,
  updated_at BIGINT NOT NULL,
  archived_at BIGINT
);
CREATE UNIQUE INDEX cards_path_live ON cards(vault_id, path) WHERE lifecycle <> 'archived';

-- Immutable snapshots of note content captured when note files are modified.
CREATE TABLE card_revisions (
  id TEXT PRIMARY KEY,
  card_id TEXT NOT NULL REFERENCES cards(id) ON DELETE CASCADE,
  raw_hash TEXT NOT NULL,                                   -- SHA-256 of raw file content for fast sync detection
  semantic_hash TEXT NOT NULL,                              -- SHA-256 of normalized text (ignores whitespace changes)
  word_count BIGINT NOT NULL,
  minhash BYTEA NOT NULL,                                    -- 256-byte MinHash fingerprint for move/rename detection
  sections TEXT NOT NULL,                                   -- JSON array of parsed note headings and sections
  content BYTEA,                                             -- Compressed raw text content for diffing
  client_mtime BIGINT,
  observed_at BIGINT NOT NULL,
  extraction_state TEXT NOT NULL DEFAULT 'pending' CHECK (extraction_state IN ('pending','running','done','failed','skipped'))
);

-- ==============================================================================
-- 3. CONCEPTS, VERSIONS, SCHEDULES & AUDIT LOGS
-- ==============================================================================

-- Atomic, testable knowledge elements extracted from note revisions.
CREATE TABLE concepts (
  id TEXT PRIMARY KEY,
  card_id TEXT NOT NULL REFERENCES cards(id) ON DELETE CASCADE,
  key TEXT NOT NULL,                                        -- Stable slug key unique within card (e.g. "heat-death")
  status TEXT NOT NULL CHECK (status IN ('active','suspended','retired')),
  current_version_id TEXT,
  position BIGINT NOT NULL DEFAULT 0,
  created_at BIGINT NOT NULL,
  updated_at BIGINT NOT NULL,
  UNIQUE(card_id, key)
);

-- Immutable historical revisions of concept statements and key terminology.
CREATE TABLE concept_versions (
  id TEXT PRIMARY KEY,
  concept_id TEXT NOT NULL REFERENCES concepts(id) ON DELETE CASCADE,
  version BIGINT NOT NULL,
  title TEXT NOT NULL,
  statement TEXT NOT NULL,                                  -- Atomic, speakable knowledge statement (<= 60 words)
  kind TEXT NOT NULL CHECK (kind IN ('definition','mechanism','rule','fact')),
  importance TEXT NOT NULL CHECK (importance IN ('core','supporting','detail')),
  key_terms TEXT NOT NULL,                                  -- JSON array of required terminology strings
  anchors TEXT NOT NULL,                                    -- JSON array of source quotes and headings
  change_kind TEXT NOT NULL CHECK (change_kind IN ('initial','minor','major')),
  source_revision_id TEXT,
  created_at BIGINT NOT NULL,
  UNIQUE(concept_id, version)
);

-- Active FSRS memory stability, difficulty, and scheduled due timestamps.
CREATE TABLE concept_schedule (
  concept_id TEXT PRIMARY KEY REFERENCES concepts(id) ON DELETE CASCADE,
  stability DOUBLE PRECISION NOT NULL DEFAULT 0,                        -- Memory stability in days (interval to 90% retention)
  difficulty DOUBLE PRECISION NOT NULL DEFAULT 0,                       -- Intrinsic concept difficulty in [1.0, 10.0]
  due_at BIGINT NOT NULL,                                  -- Due timestamp in Unix milliseconds (indexed)
  last_reviewed_at BIGINT,
  reps BIGINT NOT NULL DEFAULT 0,
  lapses BIGINT NOT NULL DEFAULT 0,
  state TEXT NOT NULL DEFAULT 'new' CHECK (state IN ('new','learning','review','relearning')),
  active_misconception BIGINT NOT NULL DEFAULT 0,          -- 1 if learner holds an uncorrected misconception
  misconception_clear_streak BIGINT NOT NULL DEFAULT 0,   -- 2 consecutive Good ratings needed to clear
  updated_at BIGINT NOT NULL
);
CREATE INDEX schedule_due ON concept_schedule(due_at);

-- Immutable, append-only spaced repetition review history for FSRS replay & analytics.
CREATE TABLE review_log (
  id TEXT PRIMARY KEY,
  concept_id TEXT NOT NULL REFERENCES concepts(id) ON DELETE CASCADE,
  attempt_id TEXT,
  rating BIGINT NOT NULL CHECK (rating BETWEEN 1 AND 4),   -- Again(1), Hard(2), Good(3), Easy(4)
  source TEXT NOT NULL CHECK (source IN ('attempt','override','import')),
  reviewed_at BIGINT NOT NULL,
  elapsed_days DOUBLE PRECISION NOT NULL,
  state_before TEXT NOT NULL,
  stability_before DOUBLE PRECISION NOT NULL,
  difficulty_before DOUBLE PRECISION NOT NULL,
  retrievability DOUBLE PRECISION,                                      -- Recall probability at moment of review
  stability_after DOUBLE PRECISION NOT NULL,
  difficulty_after DOUBLE PRECISION NOT NULL,
  interval_days DOUBLE PRECISION NOT NULL,                              -- Next interval assigned by FSRS scheduler
  params_version TEXT NOT NULL,
  voided_at BIGINT                                         -- Populated if superseded by manual grade override
);
CREATE INDEX review_log_concept ON review_log(concept_id, reviewed_at);

-- ==============================================================================
-- 4. QUESTION GENERATION & RUBRICS
-- ==============================================================================

-- Containers for generated pedagogical questions linked to primary concepts.
CREATE TABLE questions (
  id TEXT PRIMARY KEY,
  vault_id TEXT NOT NULL,
  primary_concept_id TEXT NOT NULL REFERENCES concepts(id) ON DELETE CASCADE,
  qtype TEXT NOT NULL CHECK (qtype IN ('explain','contrast','scenario','edge_case')),
  status TEXT NOT NULL CHECK (status IN ('active','retired')),
  created_at BIGINT NOT NULL
);

-- Immutable revisions of question prompts, ground-truth answers, and grading rubrics.
CREATE TABLE question_versions (
  id TEXT PRIMARY KEY,
  question_id TEXT NOT NULL REFERENCES questions(id) ON DELETE CASCADE,
  version BIGINT NOT NULL,
  prompt_text TEXT NOT NULL,                                -- Spoken prompt presented to user (<= 35 words)
  expected_answer TEXT NOT NULL,                            -- Ground-truth reference answer used by LLM judge
  rubric TEXT NOT NULL,                                     -- JSON array of weighted criteria points
  concept_version_ids TEXT NOT NULL,
  est_answer_seconds BIGINT,
  gen_model TEXT,
  prompt_version TEXT,
  times_asked BIGINT NOT NULL DEFAULT 0,
  last_asked_at BIGINT,
  created_at BIGINT NOT NULL,
  UNIQUE(question_id, version)
);

-- Explicit join table linking question versions to tested concept versions.
CREATE TABLE question_version_concepts (
  question_version_id TEXT NOT NULL REFERENCES question_versions(id) ON DELETE CASCADE,
  concept_id TEXT NOT NULL REFERENCES concepts(id) ON DELETE CASCADE,
  concept_version_id TEXT NOT NULL,
  PRIMARY KEY (question_version_id, concept_id)
);

-- ==============================================================================
-- 5. ATTEMPT PIPELINE
-- ==============================================================================

-- State machine tracking an answer attempt through recording, transcription, and grading.
CREATE TABLE attempts (
  id TEXT PRIMARY KEY,
  vault_id TEXT NOT NULL REFERENCES vaults(id) ON DELETE CASCADE,
  concept_id TEXT NOT NULL REFERENCES concepts(id) ON DELETE CASCADE,
  question_version_id TEXT NOT NULL REFERENCES question_versions(id) ON DELETE CASCADE,
  card_id TEXT NOT NULL REFERENCES cards(id) ON DELETE CASCADE,
  input_mode TEXT NOT NULL CHECK (input_mode IN ('voice','text')),
  feedback_mode TEXT NOT NULL CHECK (feedback_mode IN ('immediate','confirm','deferred')),
  pipeline_state TEXT NOT NULL CHECK (pipeline_state IN
    ('awaiting_input','received','transcribing','transcribed','awaiting_confirmation','evaluating','evaluated','failed','cancelled','skipped')),
  rev BIGINT NOT NULL DEFAULT 1,                           -- Monotonic revision integer for long-polling
  takes BIGINT NOT NULL DEFAULT 0,
  final_take BIGINT,                                       -- 1-based index of chosen audio take
  transcript TEXT,                                          -- Whisper ASR or user-corrected transcript
  asr_meta TEXT,                                            -- Confidence scores and word timings JSON
  speech_meta TEXT,                                         -- WPM, pause counts, filler words JSON
  error TEXT,
  idempotency_key TEXT,                                     -- Prevents duplicate mobile uploads
  created_at BIGINT NOT NULL,
  submitted_at BIGINT,
  transcribed_at BIGINT,
  evaluated_at BIGINT
);
CREATE UNIQUE INDEX attempts_idem ON attempts(idempotency_key) WHERE idempotency_key IS NOT NULL;
CREATE INDEX attempts_concept ON attempts(concept_id, created_at);

-- Multi-take audio recordings uploaded for an attempt (supports user re-recording).
CREATE TABLE attempt_takes (
  attempt_id TEXT NOT NULL REFERENCES attempts(id) ON DELETE CASCADE,
  take_no BIGINT NOT NULL,
  audio_path TEXT,                                          -- Filesystem path to conditioned 16kHz WAV take
  audio_bytes BIGINT,
  duration_ms BIGINT,
  transcript TEXT,
  asr_meta TEXT,
  created_at BIGINT NOT NULL,
  PRIMARY KEY (attempt_id, take_no)
);

-- ==============================================================================
-- 6. EVALUATIONS & METABILITY
-- ==============================================================================

-- Deterministic evaluation verdicts and LLM judge rationale.
CREATE TABLE evaluations (
  id TEXT PRIMARY KEY,
  attempt_id TEXT NOT NULL REFERENCES attempts(id) ON DELETE CASCADE,
  version BIGINT NOT NULL,
  is_current BIGINT NOT NULL DEFAULT 1,
  overall TEXT NOT NULL CHECK (overall IN ('correct','partially_correct','incorrect','no_answer')),
  coverage DOUBLE PRECISION NOT NULL,                                   -- Weighted rubric coverage percentage [0.0, 1.0]
  rating BIGINT NOT NULL CHECK (rating BETWEEN 1 AND 4),   -- Deterministic FSRS rating
  rating_source TEXT NOT NULL CHECK (rating_source IN ('policy','override')),
  contradiction_kind TEXT NOT NULL CHECK (contradiction_kind IN ('none','source','self')),
  misconception_tags TEXT NOT NULL DEFAULT '[]',
  explanation TEXT NOT NULL,                                -- Rationale text
  feedback_spoken TEXT,                                     -- Conversational feedback for audio playback (TTS)
  detail TEXT NOT NULL,                                     -- Rubric points hit/missed with verbatim evidence quotes
  needs_review BIGINT NOT NULL DEFAULT 0,
  needs_review_reason TEXT,
  model TEXT,
  prompt_version TEXT,
  usage TEXT,
  created_at BIGINT NOT NULL,
  UNIQUE(attempt_id, version)
);

-- Maps evaluation results to each individual tested concept.
CREATE TABLE concept_results (
  id TEXT PRIMARY KEY,
  evaluation_id TEXT NOT NULL REFERENCES evaluations(id) ON DELETE CASCADE,
  attempt_id TEXT NOT NULL,
  concept_id TEXT NOT NULL,
  concept_version_id TEXT NOT NULL,
  overall TEXT NOT NULL,
  coverage DOUBLE PRECISION NOT NULL,
  rating BIGINT NOT NULL,
  points_hit TEXT NOT NULL,
  points_missed TEXT NOT NULL,
  contradiction_kind TEXT NOT NULL,
  review_log_id TEXT
);

-- Learner metacognitive confidence self-assessments (1=Guessing, 2=Unsure, 3=Sure).
CREATE TABLE confidence_records (
  attempt_id TEXT PRIMARY KEY REFERENCES attempts(id) ON DELETE CASCADE,
  value BIGINT NOT NULL CHECK (value BETWEEN 1 AND 3),
  phase TEXT NOT NULL CHECK (phase IN ('before','after')),
  recorded_at BIGINT NOT NULL
);

-- User-reported flags for misleading questions, transcription bugs, or grading errors.
CREATE TABLE flagged_items (
  id TEXT PRIMARY KEY,
  attempt_id TEXT,
  concept_id TEXT,
  question_version_id TEXT,
  reason TEXT NOT NULL CHECK (reason IN ('bad_question','wrong_evaluation','bad_asr','concept_incorrect','other')),
  note TEXT,
  status TEXT NOT NULL CHECK (status IN ('open','resolved','dismissed')),
  created_at BIGINT NOT NULL,
  resolved_at BIGINT
);

-- ==============================================================================
-- 7. ASYNCHRONOUS WORKER QUEUE & TELEMETRY
-- ==============================================================================

-- PostgreSQL-backed durable task queue for background workers.
CREATE TABLE jobs (
  id TEXT PRIMARY KEY,
  kind TEXT NOT NULL,
  priority BIGINT NOT NULL,                                -- 0=interactive, 1=background, 2=maintenance
  payload TEXT NOT NULL,
  dedupe_key TEXT,
  status TEXT NOT NULL CHECK (status IN ('queued','running','done','failed','dead')),
  attempts BIGINT NOT NULL DEFAULT 0,
  max_attempts BIGINT NOT NULL DEFAULT 8,
  run_after BIGINT NOT NULL,
  lease_until BIGINT,
  last_error TEXT,
  created_at BIGINT NOT NULL,
  updated_at BIGINT NOT NULL
);
CREATE UNIQUE INDEX jobs_dedupe ON jobs(dedupe_key) WHERE dedupe_key IS NOT NULL AND status IN ('queued','running');
CREATE INDEX jobs_claim ON jobs(status, priority, run_after);

-- LLM token usage and latency telemetry audit log.
CREATE TABLE llm_usage (
  id TEXT PRIMARY KEY,
  at BIGINT NOT NULL,
  purpose TEXT NOT NULL,
  model TEXT NOT NULL,
  input_tokens BIGINT,
  output_tokens BIGINT,
  latency_ms BIGINT,
  ok BIGINT NOT NULL,
  error TEXT
);
-- v2 upgrades either known version-1 layout. The migration runner verifies
-- whether these staged tables already exist before executing this DDL.
CREATE TABLE users (
 id TEXT PRIMARY KEY,
 google_id TEXT UNIQUE NOT NULL,
 email TEXT NOT NULL,
 name TEXT NOT NULL DEFAULT '',
 avatar_url TEXT NOT NULL DEFAULT '',
 created_at BIGINT NOT NULL,
 updated_at BIGINT NOT NULL
);
CREATE INDEX users_email ON users(email);
CREATE INDEX users_google_id ON users(google_id);
CREATE TABLE auth_tokens (
 id TEXT PRIMARY KEY,
 user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
 name TEXT NOT NULL DEFAULT '',
 token_hash TEXT UNIQUE NOT NULL,
 token_prefix TEXT NOT NULL,
 created_at BIGINT NOT NULL,
 expires_at BIGINT,
 last_used_at BIGINT,
 revoked_at BIGINT
);
CREATE INDEX auth_tokens_hash ON auth_tokens(token_hash);
CREATE INDEX auth_tokens_user ON auth_tokens(user_id);
CREATE TABLE oauth_states (
 state TEXT PRIMARY KEY,
 redirect_uri TEXT NOT NULL,
 client_redirect TEXT,
 code_verifier TEXT NOT NULL DEFAULT '',
 created_at BIGINT NOT NULL,
 expires_at BIGINT NOT NULL
);
ALTER TABLE vaults ADD COLUMN user_id TEXT REFERENCES users(id) ON DELETE CASCADE;
CREATE INDEX vaults_user_id ON vaults(user_id);
ALTER TABLE oauth_states ADD COLUMN client_id TEXT NOT NULL DEFAULT '';
ALTER TABLE oauth_states ADD COLUMN client_state TEXT NOT NULL DEFAULT '';
ALTER TABLE oauth_states ADD COLUMN client_challenge TEXT NOT NULL DEFAULT '';
CREATE TABLE native_auth_grants (
 code_hash TEXT PRIMARY KEY,
 user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
 client_id TEXT NOT NULL,
 redirect_uri TEXT NOT NULL,
 code_challenge TEXT NOT NULL,
 created_at BIGINT NOT NULL,
 expires_at BIGINT NOT NULL
);
CREATE INDEX native_auth_grants_expiry ON native_auth_grants(expires_at);
ALTER TABLE vault_settings ADD COLUMN model_mode TEXT NOT NULL DEFAULT 'balanced' CHECK(model_mode IN ('starter','balanced','flagship'));
ALTER TABLE jobs ADD COLUMN lease_owner TEXT;
ALTER TABLE jobs ADD COLUMN claim_token TEXT;
ALTER TABLE jobs ADD COLUMN trace_parent TEXT;
ALTER TABLE jobs ADD COLUMN trace_state TEXT;
ALTER TABLE jobs ADD COLUMN mode TEXT NOT NULL DEFAULT 'balanced';
ALTER TABLE jobs ADD COLUMN model TEXT NOT NULL DEFAULT '';
ALTER TABLE jobs ADD COLUMN model_config_revision TEXT NOT NULL DEFAULT '';
CREATE UNIQUE INDEX evaluations_current ON evaluations(attempt_id) WHERE is_current=1;
CREATE UNIQUE INDEX review_log_attempt_current ON review_log(attempt_id,concept_id) WHERE voided_at IS NULL AND source='attempt';

ALTER TABLE jobs ADD COLUMN domain_committed_at BIGINT;

CREATE INDEX oauth_states_expiry ON oauth_states(expires_at);
