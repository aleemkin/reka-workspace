-- A job whose attempts run out may be revived once on a later day, after the
-- Workers AI daily quotas reset, before it is finally marked dead.
ALTER TABLE jobs
  ADD COLUMN revivals BIGINT NOT NULL DEFAULT 0 CHECK (revivals >= 0),
  ADD COLUMN max_revivals BIGINT NOT NULL DEFAULT 0 CHECK (max_revivals >= 0);
