package httpapi_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/aleemkin/reka/internal/core/domain/model"
	"github.com/aleemkin/reka/internal/core/httpapi"
	"github.com/aleemkin/reka/internal/core/service/auth"
	storeAuth "github.com/aleemkin/reka/internal/core/store/auth"
	"github.com/aleemkin/reka/internal/core/store/knowledge"
	"github.com/aleemkin/reka/internal/core/store/testdb"
)

func TestBrowserBoundOAuthAndNativeCodeExchange(t *testing.T) {
	database := testdb.Open(t)
	svc := auth.NewService(storeAuth.NewAuthRepo(database), knowledge.NewVaultRepo(database), &mockOAuthClient{sub: "verified-subject", email: "verified@example.com"}, model.NewULIDGen(), model.RealClock{})
	if err := svc.SetNativeClients([]auth.NativeClient{{ClientID: "native", RedirectURIs: []string{"reka://oauth/callback"}}}); err != nil {
		t.Fatal(err)
	}
	router := httpapi.NewRouter(httpapi.RouterConfig{AuthService: svc})
	do := func(method, path, body string, cookie *http.Cookie) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		if cookie != nil {
			req.AddCookie(cookie)
		}
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		return rec
	}
	if rec := do("GET", "/api/v1/auth/google/login?client_redirect=reka://oauth/callback", "", nil); rec.Code != http.StatusBadRequest {
		t.Fatal("unregistered redirect parameter accepted")
	}
	if rec := do("POST", "/api/v1/auth/exchange", `{"code":"value"}`+strings.Repeat(" ", 8192), nil); rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized native exchange status: %d", rec.Code)
	}
	if rec := do("POST", "/api/v1/auth/exchange", `{} {}`, nil); rec.Code != http.StatusBadRequest {
		t.Fatalf("multiple JSON payloads accepted: %d", rec.Code)
	}
	verifier, challenge, err := auth.GeneratePKCE()
	if err != nil {
		t.Fatal(err)
	}
	query := url.Values{"client_id": {"native"}, "redirect_uri": {"reka://oauth/callback"}, "client_state": {"caller-state"}, "code_challenge": {challenge}, "code_challenge_method": {"S256"}}
	login := do("GET", "/api/v1/auth/google/login?"+query.Encode(), "", nil)
	if login.Code != http.StatusFound {
		t.Fatalf("login failed: %d %s", login.Code, login.Body.String())
	}
	cookies := login.Result().Cookies()
	if len(cookies) != 1 {
		t.Fatalf("state cookies: %+v", cookies)
	}
	cookie := cookies[0]
	if !cookie.Secure || !cookie.HttpOnly || cookie.SameSite != http.SameSiteLaxMode || cookie.MaxAge != 600 || cookie.Path != "/" {
		t.Fatalf("insecure browser state cookie: %+v", cookie)
	}
	callback := "/api/v1/auth/google/callback?code=google-code&state=" + cookie.Value
	if rec := do("GET", callback, "", nil); rec.Code != http.StatusBadRequest {
		t.Fatal("callback accepted without browser cookie")
	}
	wrongCookie := *cookie
	wrongCookie.Value = "attacker"
	if rec := do("GET", callback, "", &wrongCookie); rec.Code != http.StatusBadRequest {
		t.Fatal("mismatched browser cookie accepted")
	}
	complete := do("GET", callback, "", cookie)
	if complete.Code != http.StatusFound {
		t.Fatalf("native callback failed: %d %s", complete.Code, complete.Body.String())
	}
	if complete.Header().Get("Cache-Control") != "no-store" || complete.Header().Get("Referrer-Policy") != "no-referrer" {
		t.Fatal("missing credential response headers")
	}
	redirect, err := url.Parse(complete.Header().Get("Location"))
	if err != nil {
		t.Fatal(err)
	}
	if redirect.Scheme != "reka" || redirect.Query().Get("code") == "" || redirect.Query().Get("state") != "caller-state" || redirect.Query().Has("token") || redirect.Query().Has("email") {
		t.Fatalf("unsafe native redirect: %s", redirect)
	}
	if replay := do("GET", callback, "", cookie); replay.Code != http.StatusBadRequest {
		t.Fatal("callback replay accepted")
	}
	body, _ := json.Marshal(map[string]string{"code": redirect.Query().Get("code"), "client_id": "native", "redirect_uri": "reka://oauth/callback", "verifier": verifier})
	exchange := do("POST", "/api/v1/auth/exchange", string(body), nil)
	if exchange.Code != http.StatusOK || !strings.Contains(exchange.Body.String(), `"token":"rk_live_`) {
		t.Fatalf("native exchange failed: %d %s", exchange.Code, exchange.Body.String())
	}
	if replay := do("POST", "/api/v1/auth/exchange", string(body), nil); replay.Code != http.StatusBadRequest {
		t.Fatal("native code replay accepted")
	}
	browserLogin := do("GET", "/api/v1/auth/google/login", "", nil)
	if browserLogin.Code != http.StatusFound {
		t.Fatalf("browser login: %d", browserLogin.Code)
	}
	browserCookie := browserLogin.Result().Cookies()[0]
	browserCallback := do("GET", "/api/v1/auth/google/callback?code=browser-code&state="+browserCookie.Value, "", browserCookie)
	if browserCallback.Code != http.StatusOK || !strings.Contains(browserCallback.Body.String(), "Copy Bearer Token") || !strings.Contains(browserCallback.Body.String(), "rk_live_") {
		t.Fatalf("copy-token page unavailable: %d", browserCallback.Code)
	}
	if browserCallback.Header().Get("Cache-Control") != "no-store" || browserCallback.Header().Get("Referrer-Policy") != "no-referrer" {
		t.Fatal("browser credential response can be cached or referred")
	}
}
