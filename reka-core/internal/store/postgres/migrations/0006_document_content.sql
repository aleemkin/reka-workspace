-- Whole-document extraction replaces Markdown section persistence.
ALTER TABLE note_revisions DROP COLUMN sections;
-- Preserve existing task snapshots; new jobs use the new extraction contract.
ALTER TABLE jobs ALTER COLUMN task_version SET DEFAULT 'learning-v4';
