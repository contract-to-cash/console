package console

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/contract-to-cash/console/port"
)

type staticResolver struct{ identity *port.Identity }

func (r *staticResolver) Resolve(*http.Request) (*port.Identity, error) {
	if r.identity == nil {
		return nil, errors.New("no session")
	}
	return r.identity, nil
}

type denyAll struct{}

func (denyAll) Authorize(context.Context, port.Identity, *http.Request) error {
	return errors.New("denied")
}

type memoryAudit struct {
	mu      sync.Mutex
	entries []port.AuditEntry
}

func (m *memoryAudit) Record(_ context.Context, e port.AuditEntry) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.entries = append(m.entries, e)
	return nil
}

func TestNewAuthorizeRequiresIdentity(t *testing.T) {
	deps := newDeps(t)
	deps.Authorize = denyAll{}
	_, err := New(deps)
	if err == nil || !strings.Contains(err.Error(), "Identity") {
		t.Fatalf("expected error mentioning Identity, got %v", err)
	}
}

func TestNewWithIdentityGatesEverything(t *testing.T) {
	operator := &port.Identity{UserID: "alice@example.com", Name: "Alice"}
	audit := &memoryAudit{}
	deps := newDeps(t)
	deps.Identity = &staticResolver{identity: operator}
	deps.Audit = audit
	h, err := New(deps)
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	t.Run("me returns the operator", func(t *testing.T) {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/me", nil))
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "alice@example.com") {
			t.Fatalf("me = %d %s", rec.Code, rec.Body.String())
		}
	})

	t.Run("meta reports identity feature", func(t *testing.T) {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/meta", nil))
		if !strings.Contains(rec.Body.String(), `"identity":true`) {
			t.Fatalf("meta = %s", rec.Body.String())
		}
	})

	t.Run("data access is audited", func(t *testing.T) {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/accounts/acc-1/invoices", nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d", rec.Code)
		}
		audit.mu.Lock()
		defer audit.mu.Unlock()
		if len(audit.entries) != 1 {
			t.Fatalf("expected 1 audit entry, got %d", len(audit.entries))
		}
		e := audit.entries[0]
		if e.User.UserID != "alice@example.com" || e.Action != "list_account_invoices" || e.ResourceID != "acc-1" {
			t.Errorf("unexpected audit entry: %+v", e)
		}
	})
}

func TestNewUnauthenticatedIs401EvenForUI(t *testing.T) {
	deps := newDeps(t)
	deps.Identity = &staticResolver{identity: nil}
	h, err := New(deps)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	for _, path := range []string{"/", "/assets/app.js", "/api/v1/meta", "/api/v1/accounts/x"} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != http.StatusUnauthorized {
			t.Errorf("%s: status = %d, want 401", path, rec.Code)
		}
	}
}

func TestNewAuthorizerDenyIs403(t *testing.T) {
	deps := newDeps(t)
	deps.Identity = &staticResolver{identity: &port.Identity{UserID: "bob@example.com"}}
	deps.Authorize = denyAll{}
	h, err := New(deps)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/meta", nil))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", rec.Code)
	}
}

func TestNewSlogAuditLogWrites(t *testing.T) {
	var buf strings.Builder
	logger := slog.New(slog.NewJSONHandler(&buf, nil))
	log := NewSlogAuditLog(logger)
	err := log.Record(context.Background(), port.AuditEntry{
		User:   port.Identity{UserID: "alice@example.com"},
		Method: "GET",
		Action: "view_invoice", ResourceType: "invoice", ResourceID: "inv-1",
	})
	if err != nil {
		t.Fatalf("Record: %v", err)
	}
	out := buf.String()
	if !strings.Contains(out, "alice@example.com") || !strings.Contains(out, "view_invoice") || !strings.Contains(out, "inv-1") {
		t.Errorf("audit line missing fields: %s", out)
	}
	if !strings.Contains(out, `"method":"GET"`) {
		t.Errorf("audit line missing method field: %s", out)
	}
}
