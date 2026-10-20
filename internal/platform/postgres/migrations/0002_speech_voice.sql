ALTER TABLE users ADD COLUMN speech_voice TEXT NOT NULL DEFAULT 'alba'
    CHECK (speech_voice IN ('alba', 'mary', 'vera', 'anna', 'marius', 'charles'));
