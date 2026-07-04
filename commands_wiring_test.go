package console

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/contract-to-cash/console/port"
	"github.com/contract-to-cash/core/domain/shared"
)

type noopContractCommands struct{ called *[]string }

func (c noopContractCommands) Suspend(_ context.Context, _ port.Identity, id shared.ContractID, _ port.SuspendContractInput) error {
	*c.called = append(*c.called, "suspend:"+id.String())
	return nil
}
func (c noopContractCommands) Resume(_ context.Context, _ port.Identity, id shared.ContractID) error {
	*c.called = append(*c.called, "resume:"+id.String())
	return nil
}
func (c noopContractCommands) Cancel(_ context.Context, _ port.Identity, id shared.ContractID, _ string) error {
	*c.called = append(*c.called, "cancel:"+id.String())
	return nil
}

func TestNewCommandsRequireIdentity(t *testing.T) {
	deps := newDeps(t)
	var calls []string
	deps.Commands = port.Commands{Contracts: noopContractCommands{called: &calls}}
	_, err := New(deps)
	if err == nil || !strings.Contains(err.Error(), "Identity") {
		t.Fatalf("expected error mentioning Identity, got %v", err)
	}
}

func TestNewCommandsEndToEnd(t *testing.T) {
	deps := newDeps(t)
	var calls []string
	audit := &memoryAudit{}
	deps.Identity = &staticResolver{identity: &port.Identity{UserID: "ops@example.com"}}
	deps.Audit = audit
	deps.Commands = port.Commands{Contracts: noopContractCommands{called: &calls}}
	h, err := New(deps)
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	// meta advertises the capability
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/meta", nil))
	if !strings.Contains(rec.Body.String(), `"contracts":true`) {
		t.Fatalf("meta missing command capability: %s", rec.Body.String())
	}

	// the operation runs and is audited with a command action
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/contracts/c-1/resume", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("resume status = %d: %s", rec.Code, rec.Body.String())
	}
	if len(calls) != 1 || calls[0] != "resume:c-1" {
		t.Fatalf("calls = %v", calls)
	}
	audit.mu.Lock()
	defer audit.mu.Unlock()
	if len(audit.entries) != 1 || audit.entries[0].Action != "resume_contract" {
		t.Fatalf("audit entries = %+v", audit.entries)
	}
	if audit.entries[0].User.UserID != "ops@example.com" {
		t.Errorf("audit user = %q", audit.entries[0].User.UserID)
	}
}
