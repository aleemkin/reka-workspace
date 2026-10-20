ALTER TABLE attempts
  DROP COLUMN upload_digest,
  DROP COLUMN upload_owner,
  DROP COLUMN upload_until,
  ADD COLUMN recording_key TEXT,
  ADD COLUMN recording_digest TEXT,
  ADD COLUMN recording_size BIGINT,
  ADD COLUMN recording_expires_at BIGINT,
  ADD COLUMN recording_etag TEXT,
  ADD COLUMN recording_dispatches SMALLINT NOT NULL DEFAULT 0;

DROP TABLE audio_admission_leases;

CREATE INDEX attempts_recording_grants ON attempts(vault_id, recording_expires_at)
  WHERE recording_expires_at IS NOT NULL;
