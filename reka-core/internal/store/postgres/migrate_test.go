package postgres

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/aleemkin/reka-contracts/learning"
	"github.com/aleemkin/reka-platform/testdb"
)

func TestDomainNamesMigrationPreservesLearningData(t *testing.T) {
	pool, dsn := testdb.Open(t)
	// Start with the actual previous release schema, rather than a hand-built approximation.
	for _, name := range []string{"0001_init.sql", "0002_commercial.sql", "0003_task_version.sql"} {
		script, err := migrations.ReadFile("migrations/" + name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = pool.Exec(string(script)); err != nil {
			t.Fatal(err)
		}
	}
	_, err := pool.Exec(`
 CREATE TABLE reka_schema_migrations(version BIGINT PRIMARY KEY, applied_at BIGINT NOT NULL);
 INSERT INTO reka_schema_migrations VALUES (1,0),(2,0),(3,0);
 INSERT INTO vaults(id,name,created_at) VALUES ('vault','Physics',1);
 INSERT INTO cards(id,vault_id,path,title,lifecycle,last_seen_at,updated_at)
 VALUES ('note','vault','Entropy.md','Entropy','active',1,1);
 INSERT INTO card_revisions(id,card_id,raw_hash,semantic_hash,word_count,minhash,sections,content,observed_at)
 VALUES ('revision','note','raw','semantic',1,''::bytea,'[]',convert_to('original content','UTF8'),1);
 INSERT INTO concepts(id,card_id,key,status,created_at,updated_at)
 VALUES ('concept','note','entropy','active',1,1);
 INSERT INTO questions(id,vault_id,primary_concept_id,qtype,status,created_at)
 VALUES ('question','vault','concept','explain','active',1);
 INSERT INTO question_versions(id,question_id,version,prompt_text,expected_answer,rubric,concept_version_ids,created_at)
 VALUES ('question-version','question',1,'Explain entropy','An answer','[]','[]',1);
 INSERT INTO attempts(id,vault_id,concept_id,question_version_id,card_id,input_mode,feedback_mode,pipeline_state,created_at)
 VALUES ('attempt','vault','concept','question-version','note','text','deferred','received',1);
 INSERT INTO jobs(id,kind,priority,payload,status,run_after,created_at,updated_at)
 VALUES ('job','extract_card',1,'{"card_id":"note","revision_id":"revision","vault_id":"vault"}','queued',1,1,1);
 INSERT INTO jobs(id,kind,priority,payload,status,run_after,created_at,updated_at,task_version)
 VALUES ('v2-job','extract_card',1,'{}','queued',1,1,1,'learning-v2');
 `)
	if err != nil {
		t.Fatal(err)
	}
	database, err := Open(dsn, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close() })
	if err = database.Migrate(); err != nil {
		t.Fatal(err)
	}
	if err = database.Migrate(); err != nil {
		t.Fatal("repeat migration:", err)
	}
	if err = CheckSchema(context.Background(), pool); err != nil {
		t.Fatal(err)
	}
	var noteID, content, question, attemptNoteID string
	err = pool.QueryRow(`SELECT n.id,convert_from(r.content,'UTF8'),q.question_text,a.note_id
 FROM notes n JOIN note_revisions r ON r.note_id=n.id
 JOIN concepts c ON c.note_id=n.id
 JOIN questions parent ON parent.primary_concept_id=c.id
 JOIN question_versions q ON q.question_id=parent.id
 JOIN attempts a ON a.question_version_id=q.id`).Scan(&noteID, &content, &question, &attemptNoteID)
	if err != nil {
		t.Fatal(err)
	}
	if noteID != "note" || attemptNoteID != noteID || content != "original content" || question != "Explain entropy" {
		t.Fatalf("learning graph changed: %q %q %q %q", noteID, content, question, attemptNoteID)
	}
	var kind, payload, version string
	if err = pool.QueryRow("SELECT kind,payload,task_version FROM jobs WHERE id='job'").Scan(&kind, &payload, &version); err != nil {
		t.Fatal(err)
	}
	var fields map[string]string
	if err = json.Unmarshal([]byte(payload), &fields); err != nil {
		t.Fatal(err)
	}
	if kind != "extract_note" || fields["note_id"] != "note" || fields["revision_id"] != "revision" || fields["vault_id"] != "vault" {
		t.Fatalf("job identity changed: %s %s", kind, payload)
	}
	if _, exists := fields["card_id"]; exists {
		t.Fatal("obsolete payload key retained")
	}
	// Persisted task snapshots are never silently upgraded to a different prompt contract.
	if version != "learning-v1" {
		t.Fatalf("task snapshot changed: %s", version)
	}
	if err = pool.QueryRow("SELECT task_version FROM jobs WHERE id='v2-job'").Scan(&version); err != nil || version != "learning-v2" {
		t.Fatalf("v2 snapshot changed: %s %v", version, err)
	}
	if _, err = pool.Exec(`INSERT INTO jobs(id,kind,priority,payload,status,run_after,created_at,updated_at)
 VALUES ('new-job','extract_note',1,'{}','queued',1,1,1)`); err != nil {
		t.Fatal(err)
	}
	if err = pool.QueryRow("SELECT task_version FROM jobs WHERE id='new-job'").Scan(&version); err != nil || version != learning.TaskVersion {
		t.Fatalf("new task default: %s %v", version, err)
	}
	if _, err = pool.Exec("DELETE FROM notes WHERE id='note'"); err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"note_revisions", "concepts", "questions", "question_versions", "attempts"} {
		var remaining int
		if err = pool.QueryRow("SELECT COUNT(*) FROM " + table).Scan(&remaining); err != nil || remaining != 0 {
			t.Fatalf("cascade %s: %d %v", table, remaining, err)
		}
	}
}
