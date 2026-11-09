package postgres

import (
	"context"
	"database/sql"
)

type Thread struct {
	ID           string  `json:"id"`
	ConceptID    *string `json:"concept_id,omitempty"`
	EvaluationID *string `json:"evaluation_id,omitempty"`
	Context      string  `json:"-"`
	CreatedAt    int64   `json:"created_at"`
	ExpiresAt    int64   `json:"expires_at"`
}

type Message struct {
	ID        string `json:"id"`
	Role      string `json:"role"`
	Content   string `json:"content"`
	CreatedAt int64  `json:"created_at"`
}

func ConceptContext(ctx context.Context, db *sql.DB, user, conceptID string) (string, error) {
	var source string
	err := db.QueryRowContext(ctx, `SELECT json_build_object('concept_version',cv.id,'title',cv.title,'statement',cv.statement,'source_quotes',cv.anchors)::text FROM concepts c JOIN concept_versions cv ON cv.id=c.current_version_id JOIN notes n ON n.id=c.note_id JOIN vaults v ON v.id=n.vault_id WHERE c.id=$1 AND v.user_id=$2 AND c.status='active'`, conceptID, user).Scan(&source)
	return source, err
}

func EvaluationContext(ctx context.Context, db *sql.DB, user, evaluationID string) (string, error) {
	var source string
	err := db.QueryRowContext(ctx, `SELECT json_build_object('evaluation',e.id,'question',qv.question_text,'expected_answer',qv.expected_answer,'rubric',qv.rubric,'answer',a.transcript,'verdicts',e.detail,'feedback',e.feedback_spoken,'concept_version',cv.id,'statement',cv.statement)::text FROM evaluations e JOIN attempts a ON a.id=e.attempt_id JOIN vaults v ON v.id=a.vault_id JOIN question_versions qv ON qv.id=a.question_version_id JOIN question_version_concepts qc ON qc.question_version_id=qv.id AND qc.concept_id=a.concept_id JOIN concept_versions cv ON cv.id=qc.concept_version_id WHERE e.id=$1 AND v.user_id=$2`, evaluationID, user).Scan(&source)
	return source, err
}

func InsertThread(ctx context.Context, db *sql.DB, user string, thread Thread) error {
	_, err := db.ExecContext(ctx, `INSERT INTO chat_threads(id,user_id,concept_id,evaluation_id,context,created_at,expires_at) VALUES($1,$2,$3,$4,$5,$6,$7)`, thread.ID, user, thread.ConceptID, thread.EvaluationID, thread.Context, thread.CreatedAt, thread.ExpiresAt)
	return err
}

func ListThreads(ctx context.Context, db *sql.DB, user string, now int64) ([]Thread, error) {
	rows, err := db.QueryContext(ctx, `SELECT id,concept_id,evaluation_id,created_at,expires_at FROM chat_threads WHERE user_id=$1 AND expires_at>$2 ORDER BY created_at DESC LIMIT 100`, user, now)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	threads := []Thread{}
	for rows.Next() {
		var thread Thread
		if err := rows.Scan(&thread.ID, &thread.ConceptID, &thread.EvaluationID, &thread.CreatedAt, &thread.ExpiresAt); err != nil {
			return threads, err
		}
		threads = append(threads, thread)
	}
	return threads, rows.Err()
}

func ReadThread(ctx context.Context, db *sql.DB, user, id string, now int64) (Thread, error) {
	var thread Thread
	err := db.QueryRowContext(ctx, `SELECT id,concept_id,evaluation_id,created_at,expires_at FROM chat_threads WHERE id=$1 AND user_id=$2 AND expires_at>$3`, id, user, now).Scan(&thread.ID, &thread.ConceptID, &thread.EvaluationID, &thread.CreatedAt, &thread.ExpiresAt)
	return thread, err
}

func Messages(ctx context.Context, db *sql.DB, user, id string, now int64) ([]Message, error) {
	rows, err := db.QueryContext(ctx, `SELECT m.id,m.role,m.content,m.created_at FROM chat_messages m JOIN chat_threads t ON t.id=m.thread_id WHERE t.id=$1 AND t.user_id=$2 AND t.expires_at>$3 ORDER BY m.created_at,m.id`, id, user, now)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	messages := []Message{}
	for rows.Next() {
		var message Message
		if err := rows.Scan(&message.ID, &message.Role, &message.Content, &message.CreatedAt); err != nil {
			return nil, err
		}
		messages = append(messages, message)
	}
	return messages, rows.Err()
}

func DeleteThread(ctx context.Context, db *sql.DB, user, id string) error {
	_, err := db.ExecContext(ctx, `DELETE FROM chat_threads WHERE id=$1 AND user_id=$2`, id, user)
	return err
}

func ReplyContext(ctx context.Context, db *sql.DB, user, id string, now int64) (string, int64, error) {
	var source string
	var expires int64
	err := db.QueryRowContext(ctx, `SELECT context,expires_at FROM chat_threads WHERE id=$1 AND user_id=$2 AND expires_at>$3`, id, user, now).Scan(&source, &expires)
	return source, expires, err
}

func LockReply(ctx context.Context, db *sql.DB, user, id string, now, until int64) error {
	var locked string
	return db.QueryRowContext(ctx, `UPDATE chat_threads SET busy_until=$1 WHERE id=$2 AND user_id=$3 AND expires_at>$4 AND busy_until<=$4 RETURNING id`, until, id, user, now).Scan(&locked)
}

func UnlockReply(ctx context.Context, db *sql.DB, user, id string) error {
	_, err := db.ExecContext(ctx, `UPDATE chat_threads SET busy_until=0 WHERE id=$1 AND user_id=$2`, id, user)
	return err
}

func InsertUserMessage(ctx context.Context, db *sql.DB, threadID, id, content string, now int64) error {
	_, err := db.ExecContext(ctx, `INSERT INTO chat_messages(id,thread_id,role,content,created_at) VALUES($1,$2,'user',$3,$4) ON CONFLICT DO NOTHING`, id, threadID, content, now)
	return err
}

func InsertAnswer(ctx context.Context, db *sql.DB, user, threadID, id, content string, now int64, metadata string) (bool, error) {
	result, err := db.ExecContext(ctx, `INSERT INTO chat_messages(id,thread_id,role,content,created_at,generation_metadata) SELECT $1,id,'assistant',$2,$3,$6 FROM chat_threads WHERE id=$4 AND user_id=$5 AND expires_at>$3 ON CONFLICT DO NOTHING`, id, content, now, threadID, user, metadata)
	if err != nil {
		return false, err
	}
	count, _ := result.RowsAffected()
	return count == 1, nil
}

func ExpireThreads(ctx context.Context, db *sql.DB, now int64) error {
	_, err := db.ExecContext(ctx, `DELETE FROM chat_threads WHERE expires_at<=$1`, now)
	return err
}
