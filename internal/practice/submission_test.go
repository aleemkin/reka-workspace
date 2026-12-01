package practice_test

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"sync"
	"testing"

	store "github.com/aleemkin/reka/internal/persistence"
	"github.com/aleemkin/reka/internal/practice"
	"github.com/aleemkin/reka/internal/testkit"
	"github.com/aleemkin/reka/internal/testkit/fakes"
	testdb "github.com/aleemkin/reka/internal/testkit/storetest"
)

func TestConcurrentConfirmationEnqueuesOnce(t *testing.T) {
	db := testdb.Open(t)
	f := testkit.NewLearning(t, db).BuildQuestion()
	q, err := practice.NewService(f.Store).GetNextItem(f.Context, f.Vault.ID)
	testkit.RequireNoError(t, err)
	objects := &fakes.Recordings{}
	services := make([]*practice.Submissions, 0, 2)
	for _, backend := range []*store.Store{f.Store, store.New(testdb.Peer(t, db))} {
		services = append(services, practice.NewSubmissions(backend, objects, backend.NewJobQueue(), nil, nil))
	}
	wav := []byte("RIFF....WAVE")
	firstGrant, err := services[0].AuthorizeUpload(f.Context, q.AttemptID, int64(len(wav)), fmt.Sprintf("%x", sha256.Sum256(wav)))
	testkit.RequireNoError(t, err)
	if _, err := services[0].ConfirmUpload(f.Context, q.AttemptID, firstGrant.Key); !errors.Is(err, practice.ErrRecordingPending) {
		t.Fatalf("confirmation before upload: %v", err)
	}
	wav = []byte("RIFF....WAVE!")
	grant, err := services[0].AuthorizeUpload(f.Context, q.AttemptID, int64(len(wav)), fmt.Sprintf("%x", sha256.Sum256(wav)))
	testkit.RequireNoError(t, err)
	if grant.Key == firstGrant.Key {
		t.Fatalf("rerecord reused superseded key %s", grant.Key)
	}
	objects.Put(grant.Key, wav)
	var wg sync.WaitGroup
	for _, service := range services {
		wg.Go(func() {
			result, err := service.ConfirmUpload(f.Context, q.AttemptID, grant.Key)
			if err != nil || result.PipelineState != "received" {
				t.Errorf("confirmation: %+v %v", result, err)
			}
		})
	}
	wg.Wait()
	var count int
	if err := db.Reader().QueryRow("SELECT count(*) FROM river_job WHERE queue='transcription'").Scan(&count); err != nil || count != 1 {
		t.Fatalf("transcription jobs: %d %v", count, err)
	}
}
