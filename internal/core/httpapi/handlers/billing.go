package handlers

import (
	"errors"
	"html/template"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"github.com/aleemkin/reka/internal/contracts/commerce"
	"github.com/aleemkin/reka/internal/core/httpapi/httputil"
	"github.com/aleemkin/reka/internal/core/httpapi/middleware"
	"github.com/aleemkin/reka/internal/core/identity"
	"github.com/aleemkin/reka/internal/core/jobs"
	"github.com/aleemkin/reka/internal/core/service/auth"
	"github.com/aleemkin/reka/internal/core/store/db"
)

func BillingHeaders(w http.ResponseWriter) {
	authResponseHeaders(w)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; script-src https://checkout.razorpay.com; frame-src https://api.razorpay.com https://checkout.razorpay.com; connect-src 'self' https://api.razorpay.com; form-action 'self'; frame-ancestors 'none'")
}
func billingError(w http.ResponseWriter, r *http.Request, err error) {
	status, message := 500, "billing request failed"
	switch {
	case errors.Is(err, commerce.ErrInvalidRequest):
		status, message = 400, "invalid billing request"
	case errors.Is(err, commerce.ErrPaymentsUnavailable):
		status, message = 503, "payments unavailable"
	case errors.Is(err, commerce.ErrBillingRequired):
		status, message = 402, "billing_required"
	case errors.Is(err, commerce.ErrNotFound):
		status, message = 404, "billing record not found"
	case errors.Is(err, commerce.ErrConflict):
		status, message = 409, "billing conflict"
	case errors.Is(err, commerce.ErrSuspended):
		status, message = 403, "billing account suspended"
	case errors.Is(err, commerce.ErrRecoveryPaused):
		status, message = 503, "billing temporarily paused"
	case errors.Is(err, commerce.ErrUnknownCall):
		status, message = 409, "payment outcome requires reconciliation"
	}
	if status >= 500 {
		slog.ErrorContext(r.Context(), "billing request failed", "error", err)
	}
	httputil.WriteJSONError(w, status, message, "")
}
func BillingAPI(backend commerce.Backend, authSvc *auth.Service, origin string, kind string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		BillingHeaders(w)
		if r.Method != "GET" && strings.TrimSpace(r.Header.Get("Authorization")) == "" {
			cookie, e := r.Cookie("__Host-reka_billing")
			if e != nil || authSvc == nil || origin == "" || r.Header.Get("Origin") != origin || !authSvc.CheckBrowserCSRF(r.Context(), cookie.Value, r.Header.Get("X-CSRF-Token")) {
				httputil.WriteJSONError(w, 403, "invalid browser request", "")
				return
			}
		}
		p, e := identity.Require(r.Context())
		if e != nil {
			httputil.WriteJSONError(w, 401, "unauthorized", "")
			return
		}
		user := p.UserID
		limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
		if limit <= 0 || limit > 100 {
			limit = 50
		}
		page := commerce.Page{Limit: limit, Before: r.URL.Query().Get("before")}
		var result any
		switch kind {
		case "prices":
			var rates []commerce.RateCard
			rates, e = backend.ListRates(r.Context())
			config := backend.Config()
			result = map[string]any{
				"currency": "INR", "unit": "neuron", "rates": rates,
				"gateway_key_id": config.GatewayKeyID, "payments_enabled": config.PaymentsEnabled,
				"merchant_name": config.MerchantName, "environment": config.Environment,
				"min_topup_paise": config.MinTopupPaise, "max_topup_paise": config.MaxTopupPaise,
				"billing_policy": "Each successful language model call is charged by the Workers AI neurons it used, including repairs and calls that precede an operation failure. Speech recognition is included.",
			}
		case "balance":
			result, e = backend.Balance(r.Context(), user)
		case "usage":
			result, e = backend.ListUsage(r.Context(), user, page)
		case "payments":
			result, e = backend.ListPayments(r.Context(), user, page)
		case "receipts":
			result, e = backend.ListReceipts(r.Context(), user, page)
		case "checkout":
			var req struct {
				AmountPaise int64 `json:"amount_paise"`
			}
			if err := httputil.DecodeJSONWithLimit(w, r, &req, 4096); err != nil {
				httputil.WriteJSONError(w, 400, "invalid billing request", "")
				return
			}
			key := r.Header.Get("Idempotency-Key")
			if !validBillingKey(key) {
				httputil.WriteJSONError(w, 400, "valid Idempotency-Key required", "")
				return
			}
			result, e = backend.Checkout(r.Context(), user, key, req.AmountPaise)
		case "verify":
			var req struct {
				CheckoutID string `json:"checkout_id"`
				PaymentID  string `json:"payment_id"`
				Signature  string `json:"signature"`
			}
			if err := httputil.DecodeJSONWithLimit(w, r, &req, 4096); err != nil || !validBillingKey(r.Header.Get("Idempotency-Key")) {
				httputil.WriteJSONError(w, 400, "invalid billing request or Idempotency-Key", "")
				return
			}
			result, e = backend.VerifyCheckout(r.Context(), user, r.Header.Get("Idempotency-Key"), req.CheckoutID, req.PaymentID, req.Signature)
		}
		if e != nil {
			billingError(w, r, e)
			return
		}
		httputil.WriteJSON(w, 200, result)
	}
}
func validBillingKey(s string) bool {
	if len(s) < 8 || len(s) > 128 {
		return false
	}
	for _, r := range s {
		if r < 33 || r > 126 {
			return false
		}
	}
	return true
}
func RazorpayWebhook(backend commerce.Backend) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		BillingHeaders(w)
		r.Body = http.MaxBytesReader(w, r.Body, 512<<10)
		b, e := io.ReadAll(r.Body)
		if e != nil {
			var large *http.MaxBytesError
			if errors.As(e, &large) {
				httputil.WriteJSONError(w, 413, "webhook too large", "")
			} else {
				httputil.WriteJSONError(w, 400, "invalid webhook", "")
			}
			return
		}
		if e = backend.ReceiveWebhook(r.Context(), r.Header.Get("X-Razorpay-Event-Id"), b, r.Header.Get("X-Razorpay-Signature")); e != nil {
			httputil.WriteJSONError(w, 400, "invalid webhook", "")
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

var billingTemplate = template.Must(template.New("billing").Funcs(template.FuncMap{"inr": formatINR}).Parse(`<!doctype html><html><head><meta charset="utf-8"><meta name="viewport" content="width=device-width"><title>Reka billing</title><style>body{font:16px system-ui;max-width:960px;margin:3rem auto;padding:1rem;color:#172431}table{border-collapse:collapse;width:100%}td,th{padding:.6rem;text-align:left;border-bottom:1px solid #ddd}button,input{font:inherit;padding:.5rem}section{margin:2rem 0}</style></head><body><h1>Reka billing</h1><p>{{.Email}} · INR · {{.Mode}}</p><p>Available {{inr .Balance.AvailableUnits}} · Reserved {{inr .Balance.ReservedUnits}}</p>{{if .Balance.Suspended}}<p>Paid work is suspended. Contact the operator.</p>{{end}}<section><h2>Add service balance</h2><p>Each successful language model call is charged by the Workers AI neurons it used, including repairs and calls made before an operation fails. Speech recognition is included.</p><form method="post" action="/billing/checkout"><input type="hidden" name="csrf" value="{{.CSRF}}"><input type="hidden" name="idempotency_key" value="{{.Key}}"><label>Amount in rupees <input name="amount_rupees" type="number" min="{{.MinTopup}}" max="{{.MaxTopup}}" step="0.01" required></label> <button>Continue to payment</button></form><p>Unused balance does not expire. Refund requests are reviewed by the operator.</p></section><section><h2>Published prices</h2><table><tr><th>Version</th><th>Paise per million neurons</th></tr>{{range .Rates}}<tr><td>{{.Version}}</td><td>{{.PaisePerMillionNeurons}}</td></tr>{{end}}</table></section><section><h2>Usage statement</h2><table><tr><th>Model</th><th>Input / output tokens</th><th>Neurons</th><th>Charge</th><th>Disposition</th></tr>{{range .Usage}}<tr><td>{{.Model}}</td><td>{{.InputTokens}} / {{.OutputTokens}}</td><td>{{.Neurons}}</td><td>{{inr .ChargeUnits}}</td><td>{{.Disposition}}</td></tr>{{end}}</table></section><section><h2>Payments</h2><table>{{range .Payments}}<tr><td>{{.ID}}</td><td>{{.AmountPaise}} paise</td><td>{{.State}}</td></tr>{{end}}</table></section><section><h2>Receipts</h2><p>Ordinary receipts; merchant is not GST registered. No GST has been collected.</p><table>{{range .Receipts}}<tr><td>{{.ID}}</td><td>{{.PaymentID}}</td><td>{{.AmountPaise}} paise</td><td>{{.MerchantName}}</td></tr>{{end}}</table></section><section><h2>Billing-blocked work</h2>{{range .Blocked}}<p>{{.}}</p>{{else}}<p>No blocked work.</p>{{end}}</section><form method="post" action="/billing/logout"><input type="hidden" name="csrf" value="{{.CSRF}}"><button>Sign out</button></form></body></html>`))

func formatINR(units int64) string {
	raw := strconv.FormatInt(units, 10)
	sign := ""
	if strings.HasPrefix(raw, "-") {
		sign = "-"
		raw = raw[1:]
	}
	for len(raw) < 9 {
		raw = "0" + raw
	}
	cut := len(raw) - 8
	return "₹" + sign + raw[:cut] + "." + raw[cut:]
}
func amountPaise(raw string) (int64, error) {
	parts := strings.Split(raw, ".")
	if len(parts) > 2 || len(parts[0]) > 8 || parts[0] == "" {
		return 0, errors.New("invalid amount")
	}
	for _, ch := range strings.Join(parts, "") {
		if ch < '0' || ch > '9' {
			return 0, errors.New("invalid amount")
		}
	}
	fraction := "00"
	if len(parts) == 2 {
		if len(parts[1]) < 1 || len(parts[1]) > 2 {
			return 0, errors.New("invalid amount")
		}
		fraction = parts[1]
		if len(fraction) == 1 {
			fraction += "0"
		}
	}
	return strconv.ParseInt(parts[0]+fraction, 10, 64)
}
func displayPaise(value int64) string {
	return strconv.FormatInt(value/100, 10) + "." + fmtPaise(value%100)
}
func fmtPaise(value int64) string {
	raw := strconv.FormatInt(value, 10)
	if len(raw) < 2 {
		return "0" + raw
	}
	return raw
}
func BillingPortal(backend commerce.Backend, database db.Database, authSvc *auth.Service, origin string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		BillingHeaders(w)
		cookie, e := r.Cookie("__Host-reka_billing")
		if e != nil {
			http.Redirect(w, r, "/api/v1/auth/google/login?intent=billing", http.StatusSeeOther)
			return
		}
		u, e := authSvc.AuthenticateBrowserSession(r.Context(), cookie.Value)
		if e != nil {
			http.Redirect(w, r, "/api/v1/auth/google/login?intent=billing", http.StatusSeeOther)
			return
		}
		ctx := middleware.ContextWithUser(r.Context(), u)
		r = r.WithContext(ctx)
		csrfCookie, e := r.Cookie("__Host-reka_billing_csrf")
		if e != nil {
			http.Error(w, "invalid browser session", http.StatusForbidden)
			return
		}
		if r.Method == "POST" {
			r.Body = http.MaxBytesReader(w, r.Body, 8192)
			if r.ParseForm() != nil || origin == "" || r.Header.Get("Origin") != origin || !authSvc.CheckBrowserCSRF(ctx, cookie.Value, r.PostForm.Get("csrf")) {
				http.Error(w, "invalid browser request", http.StatusForbidden)
				return
			}
			switch r.URL.Path {
			case "/billing/logout":
				_ = authSvc.RevokeBrowserSession(ctx, cookie.Value)
				for _, name := range []string{"__Host-reka_billing", "__Host-reka_billing_csrf"} {
					http.SetCookie(w, &http.Cookie{Name: name, Path: "/", MaxAge: -1, Secure: true, HttpOnly: true})
				}
				http.Redirect(w, r, "/billing", http.StatusSeeOther)
				return
			case "/billing/checkout":
				amount, e := amountPaise(r.PostForm.Get("amount_rupees"))
				if e != nil || amount < 1 || amount > backend.Config().MaxTopupPaise {
					http.Error(w, "invalid amount", 400)
					return
				}
				c, e := backend.Checkout(ctx, u.ID, r.PostForm.Get("idempotency_key"), amount)
				if e != nil {
					billingError(w, r, e)
					return
				}
				renderCheckout(w, c, backend.Config().GatewayKeyID, csrfCookie.Value)
				return
			case "/billing/verify":
				checkoutID := r.PostForm.Get("checkout_id")
				paymentID := r.PostForm.Get("razorpay_payment_id")
				signature := r.PostForm.Get("razorpay_signature")
				key := "browser:" + checkoutID + ":" + paymentID
				if _, e = backend.VerifyCheckout(ctx, u.ID, key, checkoutID, paymentID, signature); e != nil {
					billingError(w, r, e)
					return
				}
				http.Redirect(w, r, "/billing", http.StatusSeeOther)
				return
			}
		}
		balance, e := backend.Balance(ctx, u.ID)
		if e != nil {
			billingError(w, r, e)
			return
		}
		rates, e := backend.ListRates(ctx)
		if e != nil {
			billingError(w, r, e)
			return
		}
		usage, e := backend.ListUsage(ctx, u.ID, commerce.Page{Limit: 50})
		if e != nil {
			billingError(w, r, e)
			return
		}
		payments, e := backend.ListPayments(ctx, u.ID, commerce.Page{Limit: 50})
		if e != nil {
			billingError(w, r, e)
			return
		}
		receipts, e := backend.ListReceipts(ctx, u.ID, commerce.Page{Limit: 50})
		if e != nil {
			billingError(w, r, e)
			return
		}
		key, _ := auth.GenerateRandomState()
		blocked, _ := jobs.BlockedJobs(ctx, database, u.ID)
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_ = billingTemplate.Execute(w, map[string]any{"Email": u.Email, "Mode": backend.Mode(), "Balance": balance, "Rates": rates, "Usage": usage, "Payments": payments, "Receipts": receipts, "CSRF": csrfCookie.Value, "Key": key, "Blocked": blocked, "MinTopup": displayPaise(backend.Config().MinTopupPaise), "MaxTopup": displayPaise(backend.Config().MaxTopupPaise)})
	}
}

var checkoutTemplate = template.Must(template.New("checkout").Parse(`<!doctype html><html><head><title>Reka payment</title></head><body><h1>Complete your top-up</h1><form action="/billing/verify" method="post"><input type="hidden" name="csrf" value="{{.CSRF}}"><input type="hidden" name="checkout_id" value="{{.Checkout.ID}}"><script src="https://checkout.razorpay.com/v1/checkout.js" data-key="{{.Key}}" data-order_id="{{.Checkout.OrderID}}" data-amount="{{.Checkout.AmountPaise}}" data-currency="INR" data-name="Reka" data-description="Prepaid service balance" data-buttontext="Pay securely"></script></form><p>Your balance updates after the captured payment is verified.</p><a href="/billing">Back to billing</a></body></html>`))

func renderCheckout(w http.ResponseWriter, c commerce.Checkout, key, csrf string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if c.OrderID == "" {
		http.Error(w, "Payment creation is being reconciled; return to billing shortly.", http.StatusAccepted)
		return
	}
	_ = checkoutTemplate.Execute(w, map[string]any{"Checkout": c, "Key": key, "CSRF": csrf})
}
