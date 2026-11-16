-- Older writers stored version IDs without populating the normalized links.
-- Preserve those questions when selecting against the current concept version.
INSERT INTO question_version_concepts(question_version_id,concept_id,concept_version_id)
SELECT qv.id,cv.concept_id,cv.id
FROM question_versions qv
JOIN LATERAL jsonb_array_elements_text(COALESCE(NULLIF(NULLIF(qv.concept_version_ids,''),'null'),'[]')::jsonb) source(version_id) ON true
JOIN concept_versions cv ON cv.id=source.version_id
ON CONFLICT DO NOTHING;
