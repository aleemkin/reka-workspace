package app

import (
	"context"

	"github.com/aleemkin/reka/internal/knowledge/notes"
	"github.com/aleemkin/reka/internal/knowledge/notes/couchdb"
	"github.com/aleemkin/reka/internal/model"
	"github.com/aleemkin/reka/internal/persistence"
)

func (application *App) configureIngestion(cfg Config, persistence *store.Store, clock model.Clock, ids model.IDGen) error {
	couch, err := couchdb.New(cfg.CouchDBURL, cfg.CouchDBUser, cfg.CouchDBPassword)
	if err != nil {
		return err
	}
	feed := notes.NewService(persistence, persistence.NewJobQueue(), ids, clock, application.logger)
	application.readiness = application.lifecycle.readiness(application.db, []func(context.Context) error{couch.Ping})
	application.backgroundTask = func(ctx context.Context) {
		feed.Follow(ctx, couch)
	}
	return nil
}
