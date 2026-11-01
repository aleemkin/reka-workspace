// Package notes coordinates note synchronization, CouchDB changes projection, and semantic reconciliation.
package notes

import (
	"context"
	"sync"
	"time"

	"github.com/aleemkin/reka/internal/auth/identity"
	"github.com/aleemkin/reka/internal/knowledge/notes/couchdb"
	"github.com/aleemkin/reka/internal/platform/telemetry"
)

// Follow continuously watches all active vaults' CouchDB change feeds and projects changes.
func (s *Service) Follow(ctx context.Context, client *couchdb.Client) {
	running := map[string]bool{}
	var group sync.WaitGroup
	defer group.Wait()
	for {
		vaults, err := s.store.Vaults().ListOwned(ctx)
		if err == nil {
			for _, v := range vaults {
				if running[v.ID] {
					continue
				}
				running[v.ID] = true
				group.Add(1)
				go func() {
					defer group.Done()
					s.followVault(identity.WithPrincipal(ctx, identity.Principal{UserID: v.UserID}), client, v.ID)
				}()
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(2 * time.Second):
		}
	}
}

func (s *Service) followVault(ctx context.Context, client *couchdb.Client, vault string) {
	for ctx.Err() == nil {
		err := client.Provision(ctx, vault)
		since := "0"
		if err == nil {
			since, err = s.store.Notes().Checkpoint(ctx, vault)
		}
		if err == nil {
			var batch couchdb.Changes
			batch, err = client.Changes(ctx, vault, since, true)
			if err == nil {
				err = s.ConsumeChanges(ctx, vault, since, batch)
				if err == nil {
					telemetry.NoteSyncBacklog(ctx, batch.Pending)
				}
			}
		}
		if err != nil && ctx.Err() == nil {
			s.logger.WarnContext(ctx, "note change feed will reconnect", "vault_id", vault, "error", err)
			select {
			case <-ctx.Done():
				return
			case <-time.After(2 * time.Second):
			}
		}
	}
}
