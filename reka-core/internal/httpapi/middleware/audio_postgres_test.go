package middleware_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/aleemkin/reka-core/internal/httpapi/middleware"
	storeAuth "github.com/aleemkin/reka-core/internal/store/auth"
	"github.com/aleemkin/reka-core/internal/store/testdb"
)

func TestPostgresAudioAdmissionAcrossReplicasAndLeaseLoss(t *testing.T) {
	if os.Getenv("REKA_TEST_POSTGRES_DSN") == "" {
		t.Fatal("REKA_TEST_POSTGRES_DSN is required")
	}
	database := testdb.Open(t)
	peer := testdb.Peer(t, database)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	entered := make(chan string, 2)
	lost := make(chan string, 2)
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u, _ := middleware.UserFromContext(r.Context())
		entered <- u.ID
		<-r.Context().Done()
		lost <- u.ID
	})
	replicas := []http.Handler{
		middleware.AudioLimitsWithDatabase(1024, 2, 1, database)(handler),
		middleware.AudioLimitsWithDatabase(1024, 2, 1, peer)(handler),
		middleware.AudioLimitsWithDatabase(1024, 2, 1, database)(handler),
	}
	request := func(user string) *http.Request {
		r := httptest.NewRequest("POST", "/api/v1/attempts/attempt/audio", nil)
		return r.WithContext(middleware.ContextWithUser(ctx, &storeAuth.User{ID: user}))
	}
	var requests sync.WaitGroup
	defer func() { cancel(); requests.Wait() }()
	start := func(replica int, user string) {
		requests.Add(1)
		go func() { defer requests.Done(); replicas[replica].ServeHTTP(httptest.NewRecorder(), request(user)) }()
		select {
		case got := <-entered:
			if got != user {
				t.Fatal(got)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("admission did not complete")
		}
	}
	start(0, "one")
	for _, test := range []struct {
		user    string
		replica int
	}{{"one", 1}, {"two", 1}, {"three", 2}} {
		if test.user == "two" {
			start(test.replica, test.user)
			continue
		}
		w := httptest.NewRecorder()
		replicas[test.replica].ServeHTTP(w, request(test.user))
		if w.Code != 429 || w.Header().Get("Retry-After") == "" {
			t.Fatalf("fleet limit not enforced for %s: %d", test.user, w.Code)
		}
	}
	if _, err := database.Writer().ExecContext(ctx, `DELETE FROM audio_admission_leases WHERE user_id='one'`); err != nil {
		t.Fatal(err)
	}
	select {
	case user := <-lost:
		if user != "one" {
			t.Fatal("wrong lease canceled", user)
		}
	case <-time.After(13 * time.Second):
		t.Fatal("processing continued after lease loss")
	}
}

func TestPostgresAudioAdmissionDatabaseContentionIsBounded(t *testing.T) {
	if os.Getenv("REKA_TEST_POSTGRES_DSN") == "" {
		t.Fatal("REKA_TEST_POSTGRES_DSN is required")
	}
	database := testdb.Open(t)
	tx, err := database.Writer().BeginTx(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if _, err = tx.Exec(`SELECT pg_advisory_xact_lock(1380272962)`); err != nil {
		t.Fatal(err)
	}
	limited := middleware.AudioLimitsWithDatabase(1024, 2, 1, database)(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("admitted through locked database") }))
	r := httptest.NewRequest("POST", "/api/v1/audio/transcribe", nil)
	r = r.WithContext(middleware.ContextWithUser(r.Context(), &storeAuth.User{ID: "tenant"}))
	w := httptest.NewRecorder()
	start := time.Now()
	limited.ServeHTTP(w, r)
	if w.Code != 503 || w.Header().Get("Retry-After") == "" || time.Since(start) > 4*time.Second {
		t.Fatalf("unbounded or misclassified database admission: status=%d elapsed=%s", w.Code, time.Since(start))
	}
}
