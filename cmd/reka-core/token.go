package main

import (
	"context"
	"database/sql"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"
	"time"

	"github.com/aleemkin/reka/internal/core/billing/bootstrap"
	"github.com/aleemkin/reka/internal/core/domain/model"
	"github.com/aleemkin/reka/internal/core/identity"
	serviceAuth "github.com/aleemkin/reka/internal/core/service/auth"
	"github.com/aleemkin/reka/internal/core/store"
	storeAuth "github.com/aleemkin/reka/internal/core/store/auth"
	"github.com/aleemkin/reka/internal/core/store/db"
	"github.com/aleemkin/reka/internal/core/store/knowledge"
	"github.com/aleemkin/reka/internal/core/store/postgres"
)

func runTokenCommand(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: reka-core token <create|list|revoke> [--user-id ID | --user email] [flags]")
	}
	command := args[0]
	if command != "create" && command != "list" && command != "revoke" {
		return fmt.Errorf("unknown token subcommand %q", command)
	}
	fs := flag.NewFlagSet("token "+command, flag.ContinueOnError)
	email := fs.String("user", "", "Unambiguous account email (use --user-id for authoritative selection)")
	userID := fs.String("user-id", "", "Authoritative account ID")
	name := fs.String("name", "CLI API Token", "Descriptive token name")
	tokenID := fs.String("token", "", "Token ID to revoke")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	if (*userID == "") == (*email == "") {
		return fmt.Errorf("select exactly one of --user-id or --user")
	}
	if command == "revoke" && *tokenID == "" {
		return fmt.Errorf("--token is required")
	}
	database, svc, err := initTokenStorage()
	if err != nil {
		return err
	}
	defer database.Close()
	ctx := context.Background()
	repo := storeAuth.NewAuthRepo(database)
	var user *storeAuth.User
	if *userID != "" {
		user, err = repo.GetUserByID(ctx, *userID)
	} else {
		user, err = repo.GetUserByEmail(ctx, *email)
	}
	if command == "create" && *userID == "" && errors.Is(err, sql.ErrNoRows) {
		var token string
		user, token, err = svc.CreateUserWithToken(ctx, *email, *email, *name)
		if err != nil {
			return fmt.Errorf("creating token: %w", err)
		}
		printCreatedToken(user, token)
		return nil
	}
	if err != nil {
		return fmt.Errorf("selecting account: %w", err)
	}
	ctx = identity.WithPrincipal(ctx, identity.Principal{UserID: user.ID})
	switch command {
	case "create":
		token, _, err := svc.CreateAPIToken(ctx, user.ID, *name)
		if err != nil {
			return err
		}
		printCreatedToken(user, token)
	case "list":
		tokens, err := svc.ListTokens(ctx, user.ID)
		if err != nil {
			return err
		}
		fmt.Printf("Active tokens for %s (User ID: %s):\n", user.Email, user.ID)
		for _, token := range tokens {
			lastUsed := "never"
			if token.LastUsedAt != nil {
				lastUsed = time.UnixMilli(*token.LastUsedAt).Format(time.RFC3339)
			}
			fmt.Printf(" - ID: %s | Prefix: %s... | Name: %q | Created: %s | Last Used: %s\n", token.ID, token.TokenPrefix, token.Name, time.UnixMilli(token.CreatedAt).Format(time.RFC3339), lastUsed)
		}
	case "revoke":
		if err := svc.RevokeToken(ctx, user.ID, *tokenID); err != nil {
			return err
		}
		fmt.Printf("Token %s revoked for user %s.\n", *tokenID, user.ID)
	}
	return nil
}

func printCreatedToken(user *storeAuth.User, token string) {
	fmt.Printf("Token generated for %s (User ID: %s):\n\n  %s\n\nStore this token securely; it will not be displayed again.\n", user.Email, user.ID, token)
}

func initTokenStorage() (db.Database, *serviceAuth.Service, error) {
	dbPath := os.Getenv("DATABASE_URL")
	if dbPath != "" {
		if !strings.HasPrefix(dbPath, "postgres://") && !strings.HasPrefix(dbPath, "postgresql://") {
			return nil, nil, fmt.Errorf("DATABASE_URL must be a PostgreSQL URL")
		}
	} else {
		return nil, nil, fmt.Errorf("DATABASE_URL is required")
	}

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	st, err := store.Open(dbPath, logger)
	if err != nil {
		return nil, nil, fmt.Errorf("opening database: %w", err)
	}

	db := st.DB()
	if err := bootstrap.RequireReady(context.Background(), db.Writer()); err != nil {
		_ = db.Close()
		return nil, nil, err
	}
	if err := postgres.CheckSchema(context.Background(), db.Reader()); err != nil {
		_ = db.Close()
		return nil, nil, fmt.Errorf("checking schema: %w", err)
	}

	authRepo := storeAuth.NewAuthRepo(db)
	vaultRepo := knowledge.NewVaultRepo(db)
	clock := model.RealClock{}
	idGen := model.NewULIDGen()

	svc := serviceAuth.NewService(authRepo, vaultRepo, nil, idGen, clock)
	return db, svc, nil
}
