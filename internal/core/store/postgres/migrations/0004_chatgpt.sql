-- Personal ChatGPT connections are owned by an existing Google-authenticated user.
CREATE TABLE ai_connections (
 user_id TEXT PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
 client_id TEXT NOT NULL, subject TEXT NOT NULL, email TEXT NOT NULL,
 credentials BYTEA NOT NULL, expires_at BIGINT NOT NULL,
 status TEXT NOT NULL DEFAULT 'connected', updated_at BIGINT NOT NULL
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
 context TEXT NOT NULL, created_at BIGINT NOT NULL, expires_at BIGINT NOT NULL,
 CHECK ((concept_id IS NOT NULL)::int + (evaluation_id IS NOT NULL)::int = 1)
);
CREATE INDEX chat_threads_owner ON chat_threads(user_id,expires_at);
CREATE TABLE chat_messages (
 id TEXT PRIMARY KEY, thread_id TEXT NOT NULL REFERENCES chat_threads(id) ON DELETE CASCADE,
 role TEXT NOT NULL CHECK(role IN ('user','assistant')), content TEXT NOT NULL,
 created_at BIGINT NOT NULL
);
CREATE INDEX chat_messages_thread ON chat_messages(thread_id,created_at,id);
ALTER TABLE jobs ADD COLUMN ai_configuration TEXT NOT NULL DEFAULT '';
ALTER TABLE note_revisions ADD COLUMN processing_progress TEXT NOT NULL DEFAULT '';
ALTER TABLE chat_threads ADD COLUMN busy_until BIGINT NOT NULL DEFAULT 0;

ALTER TABLE concept_versions ADD COLUMN missing_prerequisites TEXT NOT NULL DEFAULT '[]';

ALTER TABLE ai_connections ADD COLUMN verified_at BIGINT;

ALTER TABLE concept_versions ADD COLUMN generation_metadata TEXT NOT NULL DEFAULT '{}';
ALTER TABLE question_versions ADD COLUMN generation_metadata TEXT NOT NULL DEFAULT '{}';
ALTER TABLE evaluations ADD COLUMN generation_metadata TEXT NOT NULL DEFAULT '{}';
ALTER TABLE chat_messages ADD COLUMN generation_metadata TEXT NOT NULL DEFAULT '{}';

CREATE TABLE ai_model_checks (
 user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
 model TEXT NOT NULL, reasoning TEXT NOT NULL, profile TEXT NOT NULL, checked_at BIGINT NOT NULL,
 PRIMARY KEY(user_id,model,reasoning,profile)
);

ALTER TABLE jobs ALTER COLUMN task_version SET DEFAULT 'learning-v6';
