package auth_test

import (
	"context"
	"encoding/base64"
	"strings"
	"testing"
	"time"

	"github.com/aleemkin/reka/internal/auth"
	"github.com/aleemkin/reka/internal/auth/identity"
	authstore "github.com/aleemkin/reka/internal/auth/postgres"
	"github.com/aleemkin/reka/internal/model"
	testdb "github.com/aleemkin/reka/internal/testkit/storetest"
)

func TestSignedSessionsSurviveRestartAndSupportRevocation(t *testing.T) {
	database := testdb.Open(t)
	key := base64.StdEncoding.EncodeToString(make([]byte, 32))
	newService := func() *auth.Service {
		service := auth.NewService(authstore.NewAuthRepo(database), nil, model.NewULIDGen(), model.RealClock{})
		if err := service.ConfigureSessions(key); err != nil {
			t.Fatal(err)
		}
		return service
	}
	service := newService()
	user, token, err := service.CreateUserWithToken(context.Background(), "session@example.test", "Session", "Native Login Session", time.Now().Add(time.Hour).UnixMilli())
	if err != nil || strings.Count(token, ".") != 2 {
		t.Fatalf("signed session missing: %v", err)
	}
	restarted := newService()
	if actual, err := restarted.AuthenticateBearerToken(context.Background(), token); err != nil || actual.ID != user.ID {
		t.Fatalf("restart lost session: %v", err)
	}
	parts := strings.Split(token, ".")
	if parts[2][0] == 'a' {
		parts[2] = "b" + parts[2][1:]
	} else {
		parts[2] = "a" + parts[2][1:]
	}
	if _, err := restarted.AuthenticateBearerToken(context.Background(), strings.Join(parts, ".")); err == nil {
		t.Fatal("altered signature accepted")
	}
	ctx := identity.WithPrincipal(context.Background(), identity.Principal{UserID: user.ID})
	if err := service.RevokeBearerToken(ctx, token); err != nil {
		t.Fatal(err)
	}
	if _, err := restarted.AuthenticateBearerToken(context.Background(), token); err == nil {
		t.Fatal("revoked session accepted")
	}
}
