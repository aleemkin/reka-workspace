CREATE TABLE vaults (
  id TEXT PRIMARY KEY,
  name TEXT NOT NULL,
  user_id TEXT,
  created_at BIGINT NOT NULL
);
CREATE INDEX vaults_user_id ON vaults(user_id);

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

CREATE TABLE notes (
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
CREATE UNIQUE INDEX notes_path ON notes(vault_id,path);

CREATE TABLE note_revisions (
  id TEXT PRIMARY KEY,
  note_id TEXT NOT NULL REFERENCES notes(id) ON DELETE CASCADE,
  raw_hash TEXT NOT NULL,                                   -- SHA-256 of raw file content for fast sync detection
  semantic_hash TEXT NOT NULL,                              -- SHA-256 of normalized text (ignores whitespace changes)
  word_count BIGINT NOT NULL,
  content BYTEA,                                             -- Compressed raw text content for diffing
  observed_at BIGINT NOT NULL,
  processing_progress TEXT NOT NULL DEFAULT '',
  extraction_state TEXT NOT NULL DEFAULT 'pending' CHECK (extraction_state IN ('pending','running','done','failed','skipped'))
);

CREATE TABLE concepts (
  id TEXT PRIMARY KEY,
  note_id TEXT NOT NULL REFERENCES notes(id) ON DELETE CASCADE,
  key TEXT NOT NULL,                                        -- Stable slug key unique within a note (e.g. "heat-death")
  status TEXT NOT NULL CHECK (status IN ('active','suspended','retired')),
  current_version_id TEXT,
  position BIGINT NOT NULL DEFAULT 0,
  created_at BIGINT NOT NULL,
  updated_at BIGINT NOT NULL,
  UNIQUE(note_id, key)
);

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
  missing_prerequisites TEXT NOT NULL DEFAULT '[]',
  generation_metadata TEXT NOT NULL DEFAULT '{}',
  created_at BIGINT NOT NULL,
  UNIQUE(concept_id, version)
);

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

CREATE TABLE questions (
  id TEXT PRIMARY KEY,
  vault_id TEXT NOT NULL,
  primary_concept_id TEXT NOT NULL REFERENCES concepts(id) ON DELETE CASCADE,
  qtype TEXT NOT NULL CHECK (qtype IN ('explain','contrast','scenario','edge_case')),
  status TEXT NOT NULL CHECK (status IN ('active','retired')),
  created_at BIGINT NOT NULL
);

CREATE TABLE question_versions (
  id TEXT PRIMARY KEY,
  question_id TEXT NOT NULL REFERENCES questions(id) ON DELETE CASCADE,
  version BIGINT NOT NULL,
  question_text TEXT NOT NULL,                              -- Spoken question presented to the learner
  expected_answer TEXT NOT NULL,                            -- Ground-truth reference answer used by LLM judge
  rubric TEXT NOT NULL,                                     -- JSON array of weighted criteria points
  concept_version_ids TEXT NOT NULL,
  est_answer_seconds BIGINT,
  generation_metadata TEXT NOT NULL DEFAULT '{}',
  gen_model TEXT,
  prompt_version TEXT,
  times_asked BIGINT NOT NULL DEFAULT 0,
  last_asked_at BIGINT,
  created_at BIGINT NOT NULL,
  UNIQUE(question_id, version)
);

CREATE TABLE question_version_concepts (
  question_version_id TEXT NOT NULL REFERENCES question_versions(id) ON DELETE CASCADE,
  concept_id TEXT NOT NULL REFERENCES concepts(id) ON DELETE CASCADE,
  concept_version_id TEXT NOT NULL,
  PRIMARY KEY (question_version_id, concept_id)
);

CREATE TABLE attempts (
  id TEXT PRIMARY KEY,
  vault_id TEXT NOT NULL REFERENCES vaults(id) ON DELETE CASCADE,
  concept_id TEXT NOT NULL REFERENCES concepts(id) ON DELETE CASCADE,
  question_version_id TEXT NOT NULL REFERENCES question_versions(id) ON DELETE CASCADE,
  note_id TEXT NOT NULL REFERENCES notes(id) ON DELETE CASCADE,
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
  resolved_at BIGINT,
  upload_digest TEXT,
  upload_owner TEXT,
  upload_until BIGINT,
  submitted_at BIGINT,
  transcribed_at BIGINT,
  evaluated_at BIGINT
);
CREATE UNIQUE INDEX attempts_idem ON attempts(idempotency_key) WHERE idempotency_key IS NOT NULL;
CREATE INDEX attempts_concept ON attempts(concept_id, created_at);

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
  generation_metadata TEXT NOT NULL DEFAULT '{}',
  model TEXT,
  prompt_version TEXT,
  usage TEXT,
  created_at BIGINT NOT NULL,
  UNIQUE(attempt_id, version)
);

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
ALTER TABLE vaults ADD CONSTRAINT vaults_user_fk FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE;
CREATE TABLE oauth_states (
 state TEXT PRIMARY KEY,
 redirect_uri TEXT NOT NULL,
 client_redirect TEXT,
 code_verifier TEXT NOT NULL DEFAULT '',
 client_id TEXT NOT NULL DEFAULT '',
 client_state TEXT NOT NULL DEFAULT '',
 client_challenge TEXT NOT NULL DEFAULT '',
 login_intent TEXT NOT NULL DEFAULT '',
 created_at BIGINT NOT NULL,
 expires_at BIGINT NOT NULL
);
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
CREATE UNIQUE INDEX evaluations_current ON evaluations(attempt_id) WHERE is_current=1;
CREATE UNIQUE INDEX review_log_attempt_current ON review_log(attempt_id,concept_id) WHERE voided_at IS NULL AND source='attempt';
CREATE INDEX oauth_states_expiry ON oauth_states(expires_at);
CREATE TABLE audio_admission_leases (lease_id TEXT PRIMARY KEY, user_id TEXT NOT NULL, expires_at BIGINT NOT NULL);
CREATE INDEX audio_admission_expiry ON audio_admission_leases(expires_at);

CREATE UNIQUE INDEX attempts_pending_vault ON attempts(vault_id) WHERE pipeline_state='awaiting_input';

CREATE TABLE ai_connections (
 user_id TEXT PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
 client_id TEXT NOT NULL, subject TEXT NOT NULL, email TEXT NOT NULL,
 credentials BYTEA NOT NULL, expires_at BIGINT NOT NULL,
 status TEXT NOT NULL DEFAULT 'connected', verified_at BIGINT, updated_at BIGINT NOT NULL
);
CREATE TABLE ai_imports (
 id TEXT PRIMARY KEY, user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
 session_hash TEXT NOT NULL, nonce TEXT NOT NULL, phone_host_id TEXT NOT NULL,
 expires_at BIGINT NOT NULL, consumed_at BIGINT
);
CREATE TABLE ai_settings (
 user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
 task TEXT NOT NULL CHECK(task IN ('study','question','judge','chat')),
 model TEXT NOT NULL, reasoning TEXT NOT NULL,
 PRIMARY KEY(user_id,task)
);
CREATE TABLE ai_hosts (name TEXT PRIMARY KEY, host_id TEXT NOT NULL);
CREATE TABLE ai_checkpoints (
 id TEXT PRIMARY KEY, user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
 fingerprint TEXT NOT NULL, configuration TEXT NOT NULL, content BYTEA,
 model TEXT NOT NULL, input_tokens BIGINT NOT NULL DEFAULT 0,
 output_tokens BIGINT NOT NULL DEFAULT 0, created_at BIGINT NOT NULL,
 completed_at BIGINT
);
CREATE TABLE chat_threads (
 id TEXT PRIMARY KEY, user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
 concept_id TEXT REFERENCES concepts(id) ON DELETE CASCADE,
 evaluation_id TEXT REFERENCES evaluations(id) ON DELETE CASCADE,
 context TEXT NOT NULL, created_at BIGINT NOT NULL, expires_at BIGINT NOT NULL, busy_until BIGINT NOT NULL DEFAULT 0,
 CHECK ((concept_id IS NOT NULL)::int + (evaluation_id IS NOT NULL)::int = 1)
);
CREATE INDEX chat_threads_owner ON chat_threads(user_id,expires_at);
CREATE TABLE chat_messages (
 id TEXT PRIMARY KEY, thread_id TEXT NOT NULL REFERENCES chat_threads(id) ON DELETE CASCADE,
 generation_metadata TEXT NOT NULL DEFAULT '{}',
 role TEXT NOT NULL CHECK(role IN ('user','assistant')), content TEXT NOT NULL,
 created_at BIGINT NOT NULL
);
CREATE INDEX chat_messages_thread ON chat_messages(thread_id,created_at,id);
CREATE TABLE ai_model_checks (
 user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
 model TEXT NOT NULL, reasoning TEXT NOT NULL, profile TEXT NOT NULL, checked_at BIGINT NOT NULL,
 PRIMARY KEY(user_id,model,reasoning,profile)
);

CREATE TABLE vault_sync_state (
    vault_id TEXT PRIMARY KEY REFERENCES vaults(id) ON DELETE CASCADE,
    version BIGINT NOT NULL DEFAULT 0
);
CREATE TABLE couch_checkpoints (
 vault_id TEXT PRIMARY KEY REFERENCES vaults(id) ON DELETE CASCADE,
 sequence TEXT NOT NULL
);
CREATE TABLE couch_documents (
 vault_id TEXT NOT NULL REFERENCES vaults(id) ON DELETE CASCADE,
 path TEXT NOT NULL,
 revision TEXT NOT NULL,
 note_id TEXT NOT NULL,
 PRIMARY KEY(vault_id,path)
);

CREATE TABLE workers_ai_accounts(
  name TEXT PRIMARY KEY,
  weight BIGINT NOT NULL CHECK(weight>0),
  daily_neuron_limit BIGINT NOT NULL DEFAULT 0 CHECK(daily_neuron_limit>=0),
  active INTEGER NOT NULL DEFAULT 1 CHECK(active IN(0,1)),
  cooldown_until BIGINT NOT NULL DEFAULT 0,
  cooldown_reason TEXT NOT NULL DEFAULT '');
CREATE TABLE workers_ai_usage(
  account TEXT NOT NULL REFERENCES workers_ai_accounts(name),
  day BIGINT NOT NULL,
  reserved_neurons BIGINT NOT NULL DEFAULT 0 CHECK(reserved_neurons>=0),
  used_neurons BIGINT NOT NULL DEFAULT 0 CHECK(used_neurons>=0),
  PRIMARY KEY(account,day));
CREATE TABLE workers_ai_calls(
  id TEXT PRIMARY KEY,
  account TEXT NOT NULL REFERENCES workers_ai_accounts(name),
  day BIGINT NOT NULL,
  task TEXT NOT NULL,
  model TEXT NOT NULL,
  tenant_id TEXT NOT NULL,
  operation_id TEXT NOT NULL,
  estimated_neurons BIGINT NOT NULL CHECK(estimated_neurons>0),
  neurons BIGINT NOT NULL DEFAULT 0,
  outcome TEXT NOT NULL DEFAULT 'unknown' CHECK(outcome IN('unknown','success','failed')),
  reserved_at BIGINT NOT NULL,
  settled_at BIGINT);
CREATE INDEX workers_ai_calls_tenant ON workers_ai_calls(tenant_id,reserved_at);
