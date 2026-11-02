package auth

import (
	"context"
	"testing"
	"time"

	"github.com/aleemkin/reka-core/internal/store/db"
	"github.com/aleemkin/reka-core/internal/store/testdb"
)

func setupTestDB(t *testing.T) (db.Database, *AuthRepo) {
	t.Helper()
	database := testdb.Open(t)
	return database, NewAuthRepo(database)
}

func TestAuthRepo_UserOperations(t *testing.T) {
	_, repo := setupTestDB(t)
	ctx := context.Background()
	now := time.Now().UnixMilli()

	// 1. Upsert Google User
	user, err := repo.UpsertGoogleUser(ctx, "u1", "google-sub-123", "user@example.com", "Test User", "https://photo.jpg", now)
	if err != nil {
		t.Fatalf("UpsertGoogleUser failed: %v", err)
	}
	if user.ID != "u1" || user.Email != "user@example.com" {
		t.Fatalf("unexpected user: %+v", user)
	}

	// 2. Upsert again with updated name
	updated, err := repo.UpsertGoogleUser(ctx, "u_ignored", "google-sub-123", "user@example.com", "Updated Name", "https://photo.jpg", now+1000)
	if err != nil {
		t.Fatalf("UpsertGoogleUser update failed: %v", err)
	}
	if updated.ID != "u1" || updated.Name != "Updated Name" {
		t.Fatalf("expected updated name with same id: %+v", updated)
	}

	// 3. Get User By ID
	byID, err := repo.GetUserByID(ctx, "u1")
	if err != nil || byID.Name != "Updated Name" {
		t.Fatalf("GetUserByID failed: %v, %+v", err, byID)
	}

	// 4. Get User By Google ID
	byGoogle, err := repo.GetUserByGoogleID(ctx, "google-sub-123")
	if err != nil || byGoogle.ID != "u1" {
		t.Fatalf("GetUserByGoogleID failed: %v, %+v", err, byGoogle)
	}

	// 5. Get User By Email
	byEmail, err := repo.GetUserByEmail(ctx, "user@example.com")
	if err != nil || byEmail.ID != "u1" {
		t.Fatalf("GetUserByEmail failed: %v, %+v", err, byEmail)
	}
}

func TestAuthRepo_TokenOperations(t *testing.T) {
	_, repo := setupTestDB(t)
	ctx := context.Background()
	now := time.Now().UnixMilli()

	// Create user first
	_, err := repo.UpsertGoogleUser(ctx, "u1", "google-sub-1", "user@test.com", "User 1", "", now)
	if err != nil {
		t.Fatalf("UpsertGoogleUser: %v", err)
	}

	// 1. Create Token
	token := &AuthToken{
		ID:          "tok_1",
		UserID:      "u1",
		Name:        "Obsidian Plugin",
		TokenHash:   "hash_abc_123",
		TokenPrefix: "rk_live_abc",
		CreatedAt:   now,
	}
	if err := repo.CreateToken(ctx, token); err != nil {
		t.Fatalf("CreateToken failed: %v", err)
	}

	// 2. Validate Token Hash
	u, tok, err := repo.ValidateTokenHash(ctx, "hash_abc_123", now+100)
	if err != nil {
		t.Fatalf("ValidateTokenHash failed: %v", err)
	}
	if u.ID != "u1" || tok.ID != "tok_1" {
		t.Fatalf("unexpected validation result: user=%+v tok=%+v", u, tok)
	}

	// 3. List Tokens
	tokens, err := repo.ListTokensByUser(ctx, "u1")
	if err != nil || len(tokens) != 1 {
		t.Fatalf("ListTokensByUser: %v (len=%d)", err, len(tokens))
	}

	// 4. Revoke Token
	if err := repo.RevokeToken(ctx, "u1", "tok_1", now+200); err != nil {
		t.Fatalf("RevokeToken failed: %v", err)
	}

	// 5. Validation after revocation must fail
	_, _, err = repo.ValidateTokenHash(ctx, "hash_abc_123", now+300)
	if err == nil {
		t.Fatalf("expected error validating revoked token, got nil")
	}

	// List tokens should now be empty (revoked excluded)
	tokens, err = repo.ListTokensByUser(ctx, "u1")
	if err != nil || len(tokens) != 0 {
		t.Fatalf("expected 0 active tokens, got %d", len(tokens))
	}
}

func TestAuthRepo_OAuthStateOperations(t *testing.T) {
	_, repo := setupTestDB(t)
	ctx := context.Background()
	now := time.Now().UnixMilli()

	state := &OAuthState{
		State:          "state_xyz",
		RedirectURI:    "https://localhost/callback",
		ClientRedirect: "obsidian://auth",
		CodeVerifier:   "verifier_123",
		CreatedAt:      now,
		ExpiresAt:      now + 60000,
	}

	// 1. Save state
	if err := repo.SaveOAuthState(ctx, state); err != nil {
		t.Fatalf("SaveOAuthState: %v", err)
	}

	// 2. Consume state
	consumed, err := repo.ConsumeOAuthState(ctx, "state_xyz", now+1000)
	if err != nil {
		t.Fatalf("ConsumeOAuthState failed: %v", err)
	}
	if consumed.CodeVerifier != "verifier_123" || consumed.ClientRedirect != "obsidian://auth" {
		t.Fatalf("unexpected state: %+v", consumed)
	}

	// 3. Consume again must fail (single-use replay prevention)
	_, err = repo.ConsumeOAuthState(ctx, "state_xyz", now+2000)
	if err == nil {
		t.Fatalf("expected replay consumption to fail, got nil")
	}
}
