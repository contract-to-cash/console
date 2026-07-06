package access

import (
	"net/http"
	"strings"
	"testing"
)

func TestSecurityHeadersSet(t *testing.T) {
	h := SecurityHeaders(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	rec := do(h, "/")

	want := map[string]string{
		"X-Content-Type-Options": "nosniff",
		"X-Frame-Options":        "DENY",
	}
	for k, v := range want {
		if got := rec.Header().Get(k); got != v {
			t.Errorf("%s = %q, want %q", k, got, v)
		}
	}

	csp := rec.Header().Get("Content-Security-Policy")
	if csp == "" {
		t.Fatal("Content-Security-Policy header missing")
	}
	// The SPA is dependency-free: no inline scripts/styles, no external
	// origins. The policy must stay strict (no 'unsafe-inline', framing denied).
	for _, must := range []string{"default-src 'self'", "frame-ancestors 'none'", "object-src 'none'"} {
		if !strings.Contains(csp, must) {
			t.Errorf("CSP %q missing directive %q", csp, must)
		}
	}
	if strings.Contains(csp, "unsafe-inline") || strings.Contains(csp, "unsafe-eval") {
		t.Errorf("CSP must not permit unsafe-inline/unsafe-eval: %q", csp)
	}
}

// TestSecurityHeadersOnErrorResponse confirms the headers are present even when
// the wrapped handler returns a non-200 status (SecurityHeaders sits outermost,
// so 401/403/500 pages must carry them too).
func TestSecurityHeadersOnErrorResponse(t *testing.T) {
	h := SecurityHeaders(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "nope", http.StatusUnauthorized)
	}))
	rec := do(h, "/api/v1/accounts/acc-1")
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", rec.Code)
	}
	if rec.Header().Get("Content-Security-Policy") == "" {
		t.Error("CSP header missing on error response")
	}
	if rec.Header().Get("X-Frame-Options") != "DENY" {
		t.Error("X-Frame-Options missing on error response")
	}
}

// TestReferrerPolicySet confirms every response carries Referrer-Policy:
// no-referrer so console URLs (which embed account/invoice IDs) never leak via
// the Referer header (issue #9). It applies regardless of path.
func TestReferrerPolicySet(t *testing.T) {
	h := SecurityHeaders(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	for _, path := range []string{"/", "/api/v1/accounts/acc-1", "/assets/app.js"} {
		rec := do(h, path)
		if got := rec.Header().Get("Referrer-Policy"); got != "no-referrer" {
			t.Errorf("Referrer-Policy for %q = %q, want %q", path, got, "no-referrer")
		}
	}
}

// TestCacheControlNoStoreOnAPI confirms API responses (paths under /api/v1/)
// carry Cache-Control: no-store so customer billing JSON is not retained by
// intermediary caches or a shared workstation's disk cache (issue #9). The
// header must be present even on API error responses.
func TestCacheControlNoStoreOnAPI(t *testing.T) {
	ok := SecurityHeaders(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	for _, path := range []string{"/api/v1/accounts/acc-1", "/api/v1/invoices/inv-1"} {
		rec := do(ok, path)
		if got := rec.Header().Get("Cache-Control"); got != "no-store" {
			t.Errorf("Cache-Control for %q = %q, want %q", path, got, "no-store")
		}
	}

	fail := SecurityHeaders(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "nope", http.StatusUnauthorized)
	}))
	rec := do(fail, "/api/v1/accounts/acc-1")
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", rec.Code)
	}
	if got := rec.Header().Get("Cache-Control"); got != "no-store" {
		t.Errorf("Cache-Control on API error response = %q, want %q", got, "no-store")
	}
}

// TestCacheControlNotSetOnUIAssets confirms the middleware leaves UI asset
// responses cacheable — no-store is scoped to the API. The dependency-free SPA's
// static files may legitimately be cached by the browser.
func TestCacheControlNotSetOnUIAssets(t *testing.T) {
	h := SecurityHeaders(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	for _, path := range []string{"/", "/assets/app.js", "/index.html"} {
		rec := do(h, path)
		if got := rec.Header().Get("Cache-Control"); got != "" {
			t.Errorf("Cache-Control for %q = %q, want unset", path, got)
		}
	}
}
