package main

import (
	"context"
	"strings"
	"testing"

	storeAuth "github.com/aleemkin/reka-core/internal/store/auth"
)

func TestTokenCLIRejectsAmbiguousEmailAndSelectsUserID(t *testing.T) {
	cliDatabase(t)
	data := t.TempDir()
	database, _, err := initTokenStorage(data)
	if err != nil {
		t.Fatal(err)
	}
	repo := storeAuth.NewAuthRepo(database)
	for _, id := range []string{"first", "second"} {
		if err := repo.CreateUser(context.Background(), &storeAuth.User{ID: id, GoogleID: id, Email: "same@example.com"}); err != nil {
			t.Fatal(err)
		}
	}
	if err := database.Close(); err != nil {
		t.Fatal(err)
	}
	if err := runTokenCommand([]string{"create", "--data", data, "--user", "same@example.com"}); err == nil || !strings.Contains(err.Error(), "multiple accounts") {
		t.Fatalf("ambiguous account selected: %v", err)
	}
	if err := runTokenCommand([]string{"list", "--data", data, "--user-id", "second"}); err != nil {
		t.Fatalf("authoritative user selection failed: %v", err)
	}
	if err := runTokenCommand([]string{"list", "--data", data, "--user-id", "second", "--user", "same@example.com"}); err == nil {
		t.Fatal("conflicting selectors accepted")
	}
}
