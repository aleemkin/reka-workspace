package httpapi_test

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	commerce "github.com/aleemkin/reka-commerce/accounting"
	"github.com/aleemkin/reka-commerce/migrations"
	"github.com/aleemkin/reka-core/internal/domain/model"
	"github.com/aleemkin/reka-core/internal/httpapi"
	"github.com/aleemkin/reka-core/internal/identity"
	"github.com/aleemkin/reka-core/internal/service/auth"
	"github.com/aleemkin/reka-core/internal/service/billing"
	storeAuth "github.com/aleemkin/reka-core/internal/store/auth"
	"github.com/aleemkin/reka-core/internal/store/knowledge"
	"github.com/aleemkin/reka-core/internal/store/testdb"
)

func TestBillingBrowserSessionAndOAuthIntent(t *testing.T) {
	database := testdb.Open(t)
	authSvc := auth.NewService(storeAuth.NewAuthRepo(database), knowledge.NewVaultRepo(database), &mockOAuthClient{email: "billing@example.test", sub: "google-billing", name: "Billing"}, model.NewULIDGen(), model.RealClock{})
	user, token, e := authSvc.CreateUserWithToken(context.Background(), "existing@example.test", "Existing", "API")
	if e != nil {
		t.Fatal(e)
	}
	if err := migrations.Apply(context.Background(), database.Writer()); err != nil {
		t.Fatal(err)
	}
	engine, e := commerce.New(context.Background(), database.Writer(), commerce.Config{Mode: "off"})
	if e != nil {
		t.Fatal(e)
	}
	router := httpapi.NewRouter(httpapi.RouterConfig{Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), AuthService: authSvc, BillingService: &billing.Service{Engine: remoteCommerce(t, engine), Database: database}, PublicBaseURL: "https://reka.example", Hosted: true, StartTime: time.Now()})
	request := func(method, path, body, bearer string, cookies []*http.Cookie, origin, csrf string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set("Origin", origin)
		r.Header.Set("Content-Type", "application/json")
		if csrf != "" {
			r.Header.Set("X-CSRF-Token", csrf)
		}
		if bearer != "" {
			if strings.TrimSpace(bearer) == "" {
				r.Header.Set("Authorization", bearer)
			} else {
				r.Header.Set("Authorization", "Bearer "+bearer)
			}
		}
		for _, c := range cookies {
			r.AddCookie(c)
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		return w
	}
	session, csrf, e := authSvc.CreateBrowserSession(identity.WithPrincipal(context.Background(), identity.Principal{UserID: user.ID}), user.ID)
	if e != nil {
		t.Fatal(e)
	}
	cookies := []*http.Cookie{{Name: "__Host-reka_billing", Value: session}, {Name: "__Host-reka_billing_csrf", Value: csrf}}
	for _, scenario := range []struct {
		name, method, path, body, bearer string
		cookies                          []*http.Cookie
		origin, csrf                     string
		status                           int
	}{
		{name: "anonymous balance", method: "GET", path: "/api/v1/billing/balance", status: 401},
		{name: "browser balance", method: "GET", path: "/api/v1/billing/balance", cookies: cookies, status: 200},
		{name: "browser cookie cannot access vaults", method: "GET", path: "/api/v1/vaults", cookies: cookies, status: 401},
		{name: "foreign origin", method: "POST", path: "/api/v1/billing/checkouts", body: `{"amount_paise":10000}`, cookies: cookies, origin: "https://evil.example", csrf: csrf, status: 403},
		{name: "wrong CSRF", method: "POST", path: "/api/v1/billing/checkouts", body: `{"amount_paise":10000}`, cookies: cookies, origin: "https://reka.example", csrf: "wrong", status: 403},
		{name: "missing CSRF", method: "POST", path: "/api/v1/billing/checkouts", body: `{"amount_paise":10000}`, cookies: cookies, status: 403},
		{name: "whitespace bearer cannot bypass CSRF", method: "POST", path: "/api/v1/billing/checkouts", body: `{"amount_paise":10000}`, bearer: "   ", cookies: cookies, status: 403},
		{name: "API bearer balance", method: "GET", path: "/api/v1/billing/balance", bearer: token, status: 200},
		{name: "oversized webhook", method: "POST", path: "/api/v1/billing/razorpay/webhook", body: strings.Repeat("x", 512<<10+1), status: 413},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			response := request(scenario.method, scenario.path, scenario.body, scenario.bearer, scenario.cookies, scenario.origin, scenario.csrf)
			if response.Code != scenario.status || strings.Contains(response.Body.String(), session) {
				t.Fatalf("status=%d want=%d body=%s", response.Code, scenario.status, response.Body.String())
			}
			if scenario.path == "/api/v1/billing/balance" && response.Header().Get("Cache-Control") != "no-store" {
				t.Fatal("balance response can be cached")
			}
		})
	}
	var stored string
	if e := database.Reader().QueryRow("SELECT session_hash FROM browser_sessions WHERE user_id=$1", user.ID).Scan(&stored); e != nil || stored == session || stored != auth.HashToken(session) {
		t.Fatal("session not hashed", e)
	}
	login := request("GET", "/api/v1/auth/google/login?intent=billing", "", "", nil, "", "")
	stateURL, _ := url.Parse(login.Header().Get("Location"))
	state := stateURL.Query().Get("state")
	if state == "" {
		t.Fatal(login.Body.String())
	}
	callback := request("GET", "/api/v1/auth/google/callback?code=ok&state="+state, "", "", login.Result().Cookies(), "", "")
	if callback.Code != 303 || callback.Header().Get("Location") != "/billing" {
		t.Fatalf("%d %s", callback.Code, callback.Body.String())
	}
	if strings.Contains(callback.Body.String(), "rk_live_") {
		t.Fatal("portal OAuth exposed bearer")
	}
	var portalSession string
	for _, cookie := range callback.Result().Cookies() {
		if cookie.Name == "__Host-reka_billing" {
			portalSession = cookie.Value
			if !cookie.Secure || !cookie.HttpOnly || cookie.MaxAge != 86400 {
				t.Fatalf("insecure session %+v", cookie)
			}
		}
	}
	if portalSession == "" {
		t.Fatal("missing portal session")
	}
	if w := request("GET", "/billing", "", "", callback.Result().Cookies(), "", ""); w.Code != 200 || !strings.Contains(w.Body.String(), "Reka billing") || w.Header().Get("Content-Security-Policy") == "" {
		t.Fatalf("portal response %d %s", w.Code, w.Body.String())
	}
	var googleTokens int
	if e := database.Reader().QueryRow("SELECT COUNT(*) FROM auth_tokens WHERE user_id=(SELECT id FROM users WHERE google_id='google-billing')").Scan(&googleTokens); e != nil || googleTokens != 0 {
		t.Fatal("portal minted bearer", e, googleTokens)
	}
	if _, e := database.Writer().Exec("UPDATE browser_sessions SET expires_at=0 WHERE session_hash=$1", auth.HashToken(session)); e != nil {
		t.Fatal(e)
	}
	if w := request("GET", "/api/v1/billing/balance", "", "", cookies, "", ""); w.Code != 401 {
		t.Fatal("expired session accepted", w.Code)
	}
}
