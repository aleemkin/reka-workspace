package auth_test

import (
	"context"
	"testing"

	"github.com/aleemkin/reka/internal/auth"
	storeAuth "github.com/aleemkin/reka/internal/auth/postgres"
	"github.com/aleemkin/reka/internal/model"
	storedb "github.com/aleemkin/reka/internal/platform/postgres/db"
	testdb "github.com/aleemkin/reka/internal/testkit/storetest"
)

type mockGoogleClient struct {
	userInfoFunc func(context.Context, string) (*auth.GoogleUserInfo, error)
}

func (*mockGoogleClient) AuthCodeURL(state, _ string) string {
	return "https://accounts.google.com/o/oauth2/v2/auth?state=" + state
}

func (*mockGoogleClient) Exchange(context.Context, string, string) (*auth.GoogleTokens, error) {
	return &auth.GoogleTokens{AccessToken: "mock-access-token"}, nil
}

func (m *mockGoogleClient) UserInfo(ctx context.Context, token string) (*auth.GoogleUserInfo, error) {
	if m.userInfoFunc != nil {
		return m.userInfoFunc(ctx, token)
	}
	return &auth.GoogleUserInfo{Sub: "google-sub", Email: "alex@example.com", EmailVerified: true}, nil
}

func setupTestAuthService(t *testing.T, googleClient auth.GoogleClient) (*auth.Service, storedb.Database) {
	t.Helper()
	database := testdb.Open(t)
	return auth.NewService(storeAuth.NewAuthRepo(database), googleClient, model.NewULIDGen(), model.RealClock{}), database
}
