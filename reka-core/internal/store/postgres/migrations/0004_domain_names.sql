-- Use the same domain terms in persistence, job payloads, and public APIs.
ALTER TABLE cards RENAME TO notes;
ALTER TABLE card_revisions RENAME TO note_revisions;
ALTER TABLE note_revisions RENAME COLUMN card_id TO note_id;
ALTER TABLE concepts RENAME COLUMN card_id TO note_id;
ALTER TABLE attempts RENAME COLUMN card_id TO note_id;
ALTER TABLE question_versions RENAME COLUMN prompt_text TO question_text;
ALTER INDEX cards_path_live RENAME TO notes_path_live;

UPDATE jobs
SET kind = 'extract_note',
    payload = (payload::jsonb - 'card_id' ||
        jsonb_build_object('note_id', payload::jsonb -> 'card_id'))::text
WHERE kind = 'extract_card';

ALTER TABLE jobs ALTER COLUMN task_version SET DEFAULT 'learning-v2';
