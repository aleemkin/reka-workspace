package worker_test

import (
	"context"
	"testing"

	storeAuth "github.com/aleemkin/reka-core/internal/store/auth"
	dbpkg "github.com/aleemkin/reka-core/internal/store/db"
	"github.com/aleemkin/reka-core/internal/store/testdb"
)

func setupTestDB(t *testing.T) dbpkg.Database {
	t.Helper()
	database := testdb.Open(t)
	if err := storeAuth.NewAuthRepo(database).CreateUser(context.Background(), &storeAuth.User{ID: "test-owner", GoogleID: "worker-test-sub", Email: "worker@example.test", CreatedAt: 1, UpdatedAt: 1}); err != nil {
		t.Fatal(err)
	}
	return database
}
