package access

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/contract-to-cash/console/port"
	"github.com/contract-to-cash/core/domain/shared"
)

var fixedNow = time.Date(2026, 7, 1, 12, 0, 0, 0, time.UTC)

type staticResolver struct {
	identity *port.Identity
	err      error
}

func (r *staticResolver) Resolve(*http.Request) (*port.Identity, error) {
	return r.identity, r.err
}

type allowlistAuthorizer struct{ allowed map[string]bool }

func (a *allowlistAuthorizer) Authorize(_ context.Context, id port.Identity, _ *http.Request) error {
	if !a.allowed[id.UserID] {
		return errors.New("not on the allowlist")
	}
	return nil
}

type memoryAudit struct {
	mu      sync.Mutex
	entries []port.AuditEntry
	err     error
}

func (m *memoryAudit) Record(_ context.Context, e port.AuditEntry) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.err != nil {
		return m.err
	}
	m.entries = append(m.entries, e)
	return nil
}

func (m *memoryAudit) all() []port.AuditEntry {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]port.AuditEntry(nil), m.entries...)
}

func alice() *port.Identity {
	return &port.Identity{UserID: "alice@example.com", Name: "Alice", Email: "alice@example.com"}
}

// echoIdentity is the wrapped handler: it records that it ran and can see
// the identity placed in the request context.
func newEchoHandler(t *testing.T, sawIdentity *bool, sawUserID *string) http.Handler {
	t.Helper()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if id, ok := IdentityFrom(r.Context()); ok {
			*sawIdentity = true
			*sawUserID = id.UserID
		}
		w.WriteHeader(http.StatusOK)
	})
}

func do(h http.Handler, path string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, path, nil)
	req.Header.Set("User-Agent", "test-agent")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestNoResolverPassesThrough(t *testing.T) {
	var ran bool
	h := Middleware(Options{Clock: shared.FixedClock{FixedTime: fixedNow}},
		http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { ran = true }))
	rec := do(h, "/api/v1/accounts/acc-1")
	if rec.Code != http.StatusOK || !ran {
		t.Fatalf("expected passthrough, got %d ran=%v", rec.Code, ran)
	}
}

func TestResolvedIdentityReachesHandler(t *testing.T) {
	var sawIdentity bool
	var userID string
	h := Middleware(Options{
		Resolver: &staticResolver{identity: alice()},
		Clock:    shared.FixedClock{FixedTime: fixedNow},
	}, newEchoHandler(t, &sawIdentity, &userID))
	rec := do(h, "/api/v1/accounts/acc-1")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	if !sawIdentity || userID != "alice@example.com" {
		t.Errorf("identity not propagated: saw=%v id=%q", sawIdentity, userID)
	}
}

func TestUnresolvedIdentityIs401(t *testing.T) {
	tests := []struct {
		name     string
		resolver port.IdentityResolver
	}{
		{"nil identity", &staticResolver{}},
		{"resolver error", &staticResolver{err: errors.New("no session")}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var ran bool
			h := Middleware(Options{Resolver: tt.resolver, Clock: shared.FixedClock{FixedTime: fixedNow}},
				http.HandlerFunc(func(http.ResponseWriter, *http.Request) { ran = true }))
			rec := do(h, "/api/v1/accounts/acc-1")
			if rec.Code != http.StatusUnauthorized {
				t.Fatalf("status = %d, want 401", rec.Code)
			}
			if ran {
				t.Error("handler must not run for unauthenticated requests")
			}
			if !strings.Contains(rec.Body.String(), "unauthenticated") {
				t.Errorf("unexpected body: %s", rec.Body.String())
			}
		})
	}
}

func TestUIAssetsAreGatedToo(t *testing.T) {
	h := Middleware(Options{Resolver: &staticResolver{}, Clock: shared.FixedClock{FixedTime: fixedNow}},
		http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }))
	rec := do(h, "/")
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("UI must be gated as well: status = %d, want 401", rec.Code)
	}
}

func TestAuthorizerDenyIs403(t *testing.T) {
	var ran bool
	h := Middleware(Options{
		Resolver:   &staticResolver{identity: alice()},
		Authorizer: &allowlistAuthorizer{allowed: map[string]bool{"someone-else": true}},
		Clock:      shared.FixedClock{FixedTime: fixedNow},
	}, http.HandlerFunc(func(http.ResponseWriter, *http.Request) { ran = true }))
	rec := do(h, "/api/v1/accounts/acc-1")
	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", rec.Code)
	}
	if ran {
		t.Error("handler must not run for denied requests")
	}
}

func TestAuthorizerAllowPasses(t *testing.T) {
	h := Middleware(Options{
		Resolver:   &staticResolver{identity: alice()},
		Authorizer: &allowlistAuthorizer{allowed: map[string]bool{"alice@example.com": true}},
		Clock:      shared.FixedClock{FixedTime: fixedNow},
	}, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }))
	if rec := do(h, "/api/v1/accounts/acc-1"); rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
}

func TestAuditRecordsAPIAccess(t *testing.T) {
	audit := &memoryAudit{}
	h := Middleware(Options{
		Resolver: &staticResolver{identity: alice()},
		Audit:    audit,
		Clock:    shared.FixedClock{FixedTime: fixedNow},
	}, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }))

	do(h, "/api/v1/accounts/acc-1")
	do(h, "/api/v1/customers?q=alice")

	entries := audit.all()
	if len(entries) != 2 {
		t.Fatalf("expected 2 audit entries, got %d", len(entries))
	}
	first := entries[0]
	if first.Action != "view_account" || first.ResourceType != "account" || first.ResourceID != "acc-1" {
		t.Errorf("unexpected first entry: %+v", first)
	}
	if first.User.UserID != "alice@example.com" {
		t.Errorf("audit user = %q", first.User.UserID)
	}
	if !first.Time.Equal(fixedNow) {
		t.Errorf("audit time = %v, want fixed clock time", first.Time)
	}
	if first.UserAgent != "test-agent" || first.RemoteAddr == "" {
		t.Errorf("request context missing: %+v", first)
	}
	second := entries[1]
	if second.Action != "search_customers" || second.Query != "q=alice" {
		t.Errorf("unexpected second entry: %+v", second)
	}
}

func TestAllowedAccessRecordsOutcome(t *testing.T) {
	audit := &memoryAudit{}
	h := Middleware(Options{
		Resolver: &staticResolver{identity: alice()},
		Audit:    audit,
		Clock:    shared.FixedClock{FixedTime: fixedNow},
	}, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }))

	do(h, "/api/v1/accounts/acc-1")

	entries := audit.all()
	if len(entries) != 1 {
		t.Fatalf("expected 1 entry, got %d", len(entries))
	}
	if entries[0].Outcome != port.OutcomeAllowed {
		t.Errorf("outcome = %q, want allowed", entries[0].Outcome)
	}
}

func TestUnauthenticatedAccessIsAudited(t *testing.T) {
	audit := &memoryAudit{}
	h := Middleware(Options{
		Resolver: &staticResolver{}, // resolves to nil → 401
		Audit:    audit,
		Clock:    shared.FixedClock{FixedTime: fixedNow},
	}, http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("handler must not run") }))

	rec := do(h, "/api/v1/accounts/acc-1")
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", rec.Code)
	}

	entries := audit.all()
	if len(entries) != 1 {
		t.Fatalf("expected 1 rejection audit entry, got %d", len(entries))
	}
	e := entries[0]
	if e.Outcome != port.OutcomeUnauthenticated {
		t.Errorf("outcome = %q, want unauthenticated", e.Outcome)
	}
	if e.Action != "view_account" || e.ResourceID != "acc-1" {
		t.Errorf("unexpected entry: %+v", e)
	}
	if e.User.UserID != "" {
		t.Errorf("unauthenticated entry should have empty user, got %q", e.User.UserID)
	}
}

func TestDeniedAccessIsAudited(t *testing.T) {
	audit := &memoryAudit{}
	h := Middleware(Options{
		Resolver:   &staticResolver{identity: alice()},
		Authorizer: &allowlistAuthorizer{allowed: map[string]bool{"someone-else": true}},
		Audit:      audit,
		Clock:      shared.FixedClock{FixedTime: fixedNow},
	}, http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("handler must not run") }))

	rec := do(h, "/api/v1/accounts/acc-1")
	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", rec.Code)
	}

	entries := audit.all()
	if len(entries) != 1 {
		t.Fatalf("expected 1 rejection audit entry, got %d", len(entries))
	}
	e := entries[0]
	if e.Outcome != port.OutcomeDenied {
		t.Errorf("outcome = %q, want denied", e.Outcome)
	}
	if e.User.UserID != "alice@example.com" {
		t.Errorf("denied entry should carry the resolved operator, got %q", e.User.UserID)
	}
}

func TestRejectionAuditIsBestEffort(t *testing.T) {
	// A failing audit sink must not upgrade a 401/403 into a 500.
	audit := &memoryAudit{err: errors.New("audit store down")}
	h := Middleware(Options{
		Resolver: &staticResolver{}, // → 401
		Audit:    audit,
		Clock:    shared.FixedClock{FixedTime: fixedNow},
	}, http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("handler must not run") }))

	rec := do(h, "/api/v1/accounts/acc-1")
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401 (rejection audit is best-effort, not fail-closed)", rec.Code)
	}
}

func TestRejectionAuditSkipsNoiseAndAssets(t *testing.T) {
	audit := &memoryAudit{}
	h := Middleware(Options{
		Resolver: &staticResolver{}, // everything → 401
		Audit:    audit,
		Clock:    shared.FixedClock{FixedTime: fixedNow},
	}, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))

	do(h, "/")
	do(h, "/assets/app.js")
	do(h, "/api/v1/meta")
	do(h, "/api/v1/me")

	if entries := audit.all(); len(entries) != 0 {
		t.Fatalf("expected no rejection audit for UI/meta/me, got %+v", entries)
	}
}

func TestAuditSkipsNoiseAndAssets(t *testing.T) {
	audit := &memoryAudit{}
	h := Middleware(Options{Audit: audit, Clock: shared.FixedClock{FixedTime: fixedNow}},
		http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }))

	do(h, "/api/v1/meta")
	do(h, "/api/v1/me")
	do(h, "/")
	do(h, "/assets/app.js")

	if entries := audit.all(); len(entries) != 0 {
		t.Fatalf("expected no audit entries for meta/me/assets, got %+v", entries)
	}
}

func TestAuditFailureIsFailClosed(t *testing.T) {
	audit := &memoryAudit{err: errors.New("audit store down")}
	var ran bool
	h := Middleware(Options{
		Resolver: &staticResolver{identity: alice()},
		Audit:    audit,
		Clock:    shared.FixedClock{FixedTime: fixedNow},
	}, http.HandlerFunc(func(http.ResponseWriter, *http.Request) { ran = true }))

	rec := do(h, "/api/v1/accounts/acc-1")
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500 (fail-closed)", rec.Code)
	}
	if ran {
		t.Error("handler must not run when the audit write fails")
	}
}

func TestActionForPath(t *testing.T) {
	tests := []struct {
		path         string
		action       string
		resourceType string
		resourceID   string
	}{
		{"/api/v1/customers", "search_customers", "customer", ""},
		{"/api/v1/accounts/a1", "view_account", "account", "a1"},
		{"/api/v1/accounts/a1/contracts", "list_account_contracts", "account", "a1"},
		{"/api/v1/accounts/a1/invoices", "list_account_invoices", "account", "a1"},
		{"/api/v1/accounts/a1/payments", "list_account_payments", "account", "a1"},
		{"/api/v1/accounts/a1/balances", "view_account_balances", "account", "a1"},
		{"/api/v1/contracts/c1", "view_contract", "contract", "c1"},
		{"/api/v1/contracts/c1/timeline", "view_contract_timeline", "contract", "c1"},
		{"/api/v1/contracts/c1/invoices", "list_contract_invoices", "contract", "c1"},
		{"/api/v1/invoices", "list_invoices", "invoice", ""},
		{"/api/v1/invoices/i1", "view_invoice", "invoice", "i1"},
		{"/api/v1/invoices/i1/payments", "list_invoice_payments", "invoice", "i1"},
		{"/api/v1/views/renewals", "view_renewals", "contract", ""},
		{"/api/v1/views/trials-ending", "view_trials_ending", "contract", ""},
		{"/api/v1/something-new", "api_request", "", ""},
	}
	for _, tt := range tests {
		t.Run(tt.path, func(t *testing.T) {
			action, resourceType, resourceID := actionForPath(tt.path)
			if action != tt.action || resourceType != tt.resourceType || resourceID != tt.resourceID {
				t.Errorf("actionForPath(%s) = (%s, %s, %s), want (%s, %s, %s)",
					tt.path, action, resourceType, resourceID, tt.action, tt.resourceType, tt.resourceID)
			}
		})
	}
}
