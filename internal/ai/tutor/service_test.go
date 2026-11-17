package tutor

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/aleemkin/reka/internal/ai"
	"github.com/aleemkin/reka/internal/auth/identity"
	"github.com/aleemkin/reka/internal/testkit/storetest"
)

type replyFunc func(context.Context, string, string, []ai.Message, func(string) error) (ai.Reply, error)

func (f replyFunc) StreamReply(ctx context.Context, user, instructions string, messages []ai.Message, delta func(string) error) (ai.Reply, error) {
	return f(ctx, user, instructions, messages, delta)
}

func TestReplyStreamsAndReplaysPersistedAnswer(t *testing.T) {
	database := storetest.Open(t)
	for _, statement := range []string{
		`INSERT INTO users(id,google_id,email,created_at,updated_at) VALUES('owner','google-owner','owner@example.com',1,1)`,
		`INSERT INTO vaults(id,name,user_id,created_at) VALUES('vault','Test vault','owner',1)`,
		`INSERT INTO notes(id,vault_id,path,title,lifecycle,last_seen_at,updated_at) VALUES('note','vault','note.md','Note','active',1,1)`,
		`INSERT INTO concepts(id,note_id,key,status,created_at,updated_at) VALUES('concept','note','orbit','active',1,1)`,
		`INSERT INTO concept_versions(id,concept_id,version,title,statement,kind,importance,key_terms,anchors,change_kind,created_at) VALUES('version','concept',1,'Orbit','An orbit curves.','fact','core','[]','[]','initial',1)`,
		`UPDATE concepts SET current_version_id='version' WHERE id='concept'`,
	} {
		if _, err := database.Writer().Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	ctx := identity.WithPrincipal(context.Background(), identity.Principal{UserID: "owner"})
	calls := 0
	service := New(database, replyFunc(func(_ context.Context, user, instructions string, history []ai.Message, delta func(string) error) (ai.Reply, error) {
		calls++
		if user != "owner" || !strings.Contains(instructions, "An orbit curves.") || !reflect.DeepEqual(history, []ai.Message{{Role: "user", Content: "Explain the orbit."}}) {
			t.Fatalf("unexpected generation request for %q with history %+v: %s", user, history, instructions)
		}
		err := delta("The orbit curves.")
		return ai.Reply{Text: "The orbit curves.", Model: "actual", SelectedModel: "selected", Reasoning: "low"}, err
	}))
	thread, err := service.CreateThread(ctx, "concept", "")
	if err != nil {
		t.Fatal(err)
	}
	input := ChatInput{ID: "client-message-01", Content: "Explain the orbit."}
	for range 2 {
		var events []string
		err := service.Reply(ctx, thread.ID, input, func(kind string, value any) error {
			events = append(events, kind)
			if kind == "delta" && !reflect.DeepEqual(value, map[string]string{"text": "The orbit curves."}) {
				t.Fatalf("unexpected delta: %+v", value)
			}
			return nil
		})
		if err != nil || !reflect.DeepEqual(events, []string{"ready", "delta", "done"}) {
			t.Fatalf("reply events %v, error %v", events, err)
		}
	}
	if calls != 1 {
		t.Fatalf("provider called %d times, want 1", calls)
	}
	var metadata string
	if err := database.Reader().QueryRow(`SELECT generation_metadata FROM chat_messages WHERE thread_id=$1 AND role='assistant'`, thread.ID).Scan(&metadata); err != nil {
		t.Fatal(err)
	}
	var saved map[string]string
	want := map[string]string{"actual_model": "actual", "selected_model": "selected", "reasoning": "low", "prompt_version": "explanation-v1"}
	if err := json.Unmarshal([]byte(metadata), &saved); err != nil || !reflect.DeepEqual(saved, want) {
		t.Fatalf("generation metadata %q, error %v", metadata, err)
	}
	if err := service.ExpireThreads(ctx, time.UnixMilli(thread.ExpiresAt)); err != nil {
		t.Fatal(err)
	}
	var remaining int
	if err := database.Reader().QueryRow(`SELECT count(*) FROM chat_messages WHERE thread_id=$1`, thread.ID).Scan(&remaining); err != nil || remaining != 0 {
		t.Fatalf("expired thread has %d messages, error %v", remaining, err)
	}
}
