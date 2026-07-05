package console

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/contract-to-cash/core/domain/shared"
	"github.com/contract-to-cash/core/infrastructure/inmemory"
)

func newDeps(t *testing.T) Deps {
	t.Helper()
	clock := shared.FixedClock{FixedTime: time.Date(2026, 7, 1, 12, 0, 0, 0, time.UTC)}
	store := inmemory.NewInMemoryEventStore(clock)
	return Deps{
		Contracts:  inmemory.NewInMemoryContractRepository(store, clock),
		Invoices:   inmemory.NewInMemoryInvoiceRepository(clock),
		Payments:   inmemory.NewInMemoryPaymentRepository(),
		Balances:   inmemory.NewInMemoryBalanceRepository(clock),
		EventStore: store,
		Clock:      clock,
		// These tests exercise serving, not auth; opt out of the
		// secure-by-default identity requirement explicitly.
		AllowUnauthenticated: true,
	}
}

func TestNewRequiresIdentityByDefault(t *testing.T) {
	deps := newDeps(t)
	deps.AllowUnauthenticated = false // secure-by-default
	_, err := New(deps)
	if err == nil {
		t.Fatal("expected New to reject a handler with no Identity and AllowUnauthenticated=false")
	}
	if !strings.Contains(err.Error(), "Identity") || !strings.Contains(err.Error(), "AllowUnauthenticated") {
		t.Fatalf("error should mention Identity and AllowUnauthenticated, got %v", err)
	}

	// Opting in explicitly is accepted.
	deps.AllowUnauthenticated = true
	if _, err := New(deps); err != nil {
		t.Fatalf("New with AllowUnauthenticated=true: %v", err)
	}
}

func TestNewRequiresRepositories(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*Deps)
		want   string
	}{
		{"missing contracts", func(d *Deps) { d.Contracts = nil }, "Contracts"},
		{"missing invoices", func(d *Deps) { d.Invoices = nil }, "Invoices"},
		{"missing payments", func(d *Deps) { d.Payments = nil }, "Payments"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			deps := newDeps(t)
			tt.mutate(&deps)
			_, err := New(deps)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("expected error mentioning %s, got %v", tt.want, err)
			}
		})
	}
}

func TestNewServesAPIAndUI(t *testing.T) {
	h, err := New(newDeps(t))
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	t.Run("meta endpoint", func(t *testing.T) {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/meta", nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("meta status = %d", rec.Code)
		}
		if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "application/json") {
			t.Errorf("meta content type = %q", ct)
		}
		// EventStore was provided, so the timeline feature must be on.
		if !strings.Contains(rec.Body.String(), `"timeline":true`) {
			t.Errorf("expected timeline feature enabled: %s", rec.Body.String())
		}
	})

	t.Run("index page", func(t *testing.T) {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("index status = %d", rec.Code)
		}
		if !strings.Contains(rec.Body.String(), "<html") {
			t.Errorf("index does not look like HTML: %.100s", rec.Body.String())
		}
	})

	t.Run("static asset", func(t *testing.T) {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/assets/app.js", nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("asset status = %d", rec.Code)
		}
	})
}

func TestNewWithoutOptionalDeps(t *testing.T) {
	deps := newDeps(t)
	deps.Balances = nil
	deps.EventStore = nil
	h, err := New(deps)
	if err != nil {
		t.Fatalf("New without optional deps: %v", err)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/meta", nil))
	body := rec.Body.String()
	if !strings.Contains(body, `"timeline":false`) || !strings.Contains(body, `"balances":false`) {
		t.Errorf("expected timeline/balances disabled: %s", body)
	}
}

func TestNewDefaultCurrencies(t *testing.T) {
	h, err := New(newDeps(t))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/meta", nil))
	if !strings.Contains(rec.Body.String(), `"JPY"`) {
		t.Errorf("expected default currencies to include JPY: %s", rec.Body.String())
	}
}
