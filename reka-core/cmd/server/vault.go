package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/aleemkin/reka-core/internal/jobs"
	"github.com/aleemkin/reka-core/internal/store/knowledge"
	"github.com/aleemkin/reka-core/internal/store/system"
)

// runVaultCommand provides deliberate local ownership assignment for legacy data.
func runVaultCommand(args []string) error {
	if len(args) == 0 || args[0] != "assign" {
		return fmt.Errorf("usage: reka-server vault assign --user-id ID --vaults id1,id2 [--data path]")
	}
	defaultData := ".reka"
	if home, err := os.UserHomeDir(); err == nil {
		defaultData = filepath.Join(home, ".reka")
	}
	fs := flag.NewFlagSet("vault assign", flag.ContinueOnError)
	data := fs.String("data", defaultData, "Root directory for persistent server data")
	userID := fs.String("user-id", "", "Existing account ID to assign selected ownerless vaults to")
	vaults := fs.String("vaults", "", "Comma-separated IDs of ownerless vaults")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	if strings.TrimSpace(*userID) == "" || strings.TrimSpace(*vaults) == "" {
		return fmt.Errorf("--user-id and --vaults are required")
	}
	ids := strings.Split(*vaults, ",")
	seen := make(map[string]bool)
	for i := range ids {
		ids[i] = strings.TrimSpace(ids[i])
		if ids[i] == "" || seen[ids[i]] {
			return fmt.Errorf("vault IDs must be nonempty and unique")
		}
		seen[ids[i]] = true
	}
	database, _, err := initTokenStorage(*data)
	if err != nil {
		return err
	}
	defer database.Close()
	if err := knowledge.NewVaultRepo(database).AssignLegacyVaults(context.Background(), *userID, ids); err != nil {
		return err
	}
	if err := jobs.NewJobQueue(system.NewJobRepo(database)).BackfillOwnership(context.Background()); err != nil {
		return fmt.Errorf("ownership assigned; resuming legacy work failed: %w", err)
	}
	fmt.Printf("Assigned %d legacy vault(s) to user %s.\n", len(ids), *userID)
	return nil
}
