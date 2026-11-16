package curriculum

import (
	"context"

	"github.com/aleemkin/reka/internal/contracts/learning"
	"github.com/aleemkin/reka/internal/core/store/db"
)

// LearningHistory is restricted to this concept version and evaluated attempts.
func (r *QuestionRepo) LearningHistory(ctx context.Context, concept, version string, answers bool) ([]learning.AttemptContext, []string, error) {
	var history []learning.AttemptContext
	recent := []string{}
	rows, err := db.Bind(r.SQL()).QueryContext(ctx, `SELECT qv.question_text FROM questions q JOIN question_versions qv ON qv.question_id=q.id JOIN question_version_concepts qc ON qc.question_version_id=qv.id WHERE q.primary_concept_id=? AND qc.concept_id=? AND qc.concept_version_id=? ORDER BY qv.created_at DESC,qv.id DESC LIMIT 8`, concept, concept, version)
	if err != nil {
		return nil, nil, err
	}
	for rows.Next() {
		var text string
		if err = rows.Scan(&text); err != nil {
			rows.Close()
			return nil, nil, err
		}
		recent = append(recent, text)
	}
	err = rows.Err()
	rows.Close()
	if err != nil || !answers {
		return history, recent, err
	}
	rowsAns, err := db.Bind(r.SQL()).QueryContext(ctx, `SELECT qv.question_text,COALESCE(a.transcript,''),qv.expected_answer,e.detail,qv.rubric FROM attempts a JOIN evaluations e ON e.attempt_id=a.id AND e.is_current=1 JOIN question_versions qv ON qv.id=a.question_version_id JOIN question_version_concepts qc ON qc.question_version_id=qv.id AND qc.concept_id=a.concept_id WHERE a.concept_id=? AND qc.concept_version_id=? ORDER BY e.created_at DESC,e.id DESC LIMIT 3`, concept, version)
	if err != nil {
		return nil, nil, err
	}
	defer rowsAns.Close()
	for rowsAns.Next() {
		var h learning.AttemptContext
		if err = rowsAns.Scan(&h.Question, &h.Answer, &h.ExpectedAnswer, &h.Verdicts, &h.Rubric); err != nil {
			return nil, nil, err
		}
		history = append(history, h)
	}
	return history, recent, rowsAns.Err()
}
