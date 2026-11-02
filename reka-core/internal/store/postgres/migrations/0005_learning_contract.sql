-- New jobs use canonical rubric and judge fields; existing snapshots remain unchanged.
ALTER TABLE jobs ALTER COLUMN task_version SET DEFAULT 'learning-v3';
