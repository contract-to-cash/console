package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/contract-to-cash/console/internal/access"
	"github.com/contract-to-cash/console/port"
	"github.com/contract-to-cash/core/domain/shared"
)

// recordingCommands records every call so tests can assert the operator and
// arguments the handlers forwarded. err, when set, is returned from all
// methods.
type recordingCommands struct {
	err   error
	calls []string
	op    port.Identity
	// captured inputs
	suspendIn SuspendIn
	grantIn   port.GrantCreditInput
	reason    string
}

type SuspendIn = port.SuspendContractInput

func (c *recordingCommands) Suspend(_ context.Context, op port.Identity, id shared.ContractID, in port.SuspendContractInput) error {
	c.calls = append(c.calls, "suspend:"+id.String())
	c.op, c.suspendIn = op, in
	return c.err
}
func (c *recordingCommands) Resume(_ context.Context, op port.Identity, id shared.ContractID) error {
	c.calls = append(c.calls, "resume:"+id.String())
	c.op = op
	return c.err
}
func (c *recordingCommands) Cancel(_ context.Context, op port.Identity, id shared.ContractID, reason string) error {
	c.calls = append(c.calls, "cancel:"+id.String())
	c.op, c.reason = op, reason
	return c.err
}
func (c *recordingCommands) Finalize(_ context.Context, op port.Identity, id shared.InvoiceID) error {
	c.calls = append(c.calls, "finalize:"+id.String())
	c.op = op
	return c.err
}
func (c *recordingCommands) Void(_ context.Context, op port.Identity, id shared.InvoiceID, reason string) error {
	c.calls = append(c.calls, "void:"+id.String())
	c.op, c.reason = op, reason
	return c.err
}
func (c *recordingCommands) GrantCredit(_ context.Context, op port.Identity, id shared.AccountID, in port.GrantCreditInput) error {
	c.calls = append(c.calls, "grant:"+id.String())
	c.op, c.grantIn = op, in
	return c.err
}

func operator() port.Identity {
	return port.Identity{UserID: "op@example.com", Email: "op@example.com"}
}

// post sends an authenticated JSON POST (operator identity in context).
func post(t *testing.T, h http.Handler, path, body string, authenticated bool) (int, map[string]any) {
	t.Helper()
	var reader *strings.Reader
	if body == "" {
		reader = strings.NewReader("{}")
	} else {
		reader = strings.NewReader(body)
	}
	req := httptest.NewRequest(http.MethodPost, path, reader)
	req.Header.Set("Content-Type", "application/json")
	if authenticated {
		req = req.WithContext(access.WithIdentity(req.Context(), operator()))
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec.Code, decode(t, rec)
}

func newCommandFixture(t *testing.T, cmds *recordingCommands) fixture {
	t.Helper()
	f := newFixture(t, false)
	return f.withCommands(t, cmds)
}

func TestCommandsNotConfiguredIs501(t *testing.T) {
	f := newFixture(t, false) // no commands wired
	code, body := post(t, f.handler, "/api/v1/contracts/c1/suspend", `{"reason":"x"}`, true)
	if code != http.StatusNotImplemented {
		t.Fatalf("status = %d, want 501: %v", code, body)
	}
}

func TestCommandRequiresOperatorIdentity(t *testing.T) {
	cmds := &recordingCommands{}
	f := newCommandFixture(t, cmds)
	code, body := post(t, f.handler, "/api/v1/contracts/"+f.contractID.String()+"/resume", "", false)
	if code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401: %v", code, body)
	}
	if len(cmds.calls) != 0 {
		t.Errorf("command must not run without an operator: %v", cmds.calls)
	}
}

func TestSuspendContract(t *testing.T) {
	cmds := &recordingCommands{}
	f := newCommandFixture(t, cmds)
	code, _ := post(t, f.handler, "/api/v1/contracts/"+f.contractID.String()+"/suspend",
		`{"reason":"fraud check","billing_behavior":"skip","extend_contract":true,"resume_date":"2026-08-01T00:00:00Z"}`, true)
	if code != http.StatusOK {
		t.Fatalf("status = %d", code)
	}
	if len(cmds.calls) != 1 || cmds.calls[0] != "suspend:"+f.contractID.String() {
		t.Fatalf("calls = %v", cmds.calls)
	}
	if cmds.op.UserID != "op@example.com" {
		t.Errorf("operator = %q", cmds.op.UserID)
	}
	if cmds.suspendIn.Reason != "fraud check" || string(cmds.suspendIn.BillingBehavior) != "skip" || !cmds.suspendIn.ExtendContract {
		t.Errorf("suspend input = %+v", cmds.suspendIn)
	}
	if cmds.suspendIn.ResumeDate == nil || !cmds.suspendIn.ResumeDate.Equal(time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("resume date = %v", cmds.suspendIn.ResumeDate)
	}
}

func TestCancelRequiresReason(t *testing.T) {
	cmds := &recordingCommands{}
	f := newCommandFixture(t, cmds)
	code, body := post(t, f.handler, "/api/v1/contracts/"+f.contractID.String()+"/cancel", `{"reason":""}`, true)
	if code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400: %v", code, body)
	}
	if len(cmds.calls) != 0 {
		t.Errorf("command must not run without a reason: %v", cmds.calls)
	}
}

func TestVoidInvoiceForwardsReason(t *testing.T) {
	cmds := &recordingCommands{}
	f := newCommandFixture(t, cmds)
	code, _ := post(t, f.handler, "/api/v1/invoices/"+f.invoiceID.String()+"/void", `{"reason":"duplicate"}`, true)
	if code != http.StatusOK {
		t.Fatalf("status = %d", code)
	}
	if cmds.reason != "duplicate" {
		t.Errorf("reason = %q", cmds.reason)
	}
}

func TestFinalizeInvoice(t *testing.T) {
	cmds := &recordingCommands{}
	f := newCommandFixture(t, cmds)
	code, _ := post(t, f.handler, "/api/v1/invoices/"+f.invoiceID.String()+"/finalize", "", true)
	if code != http.StatusOK {
		t.Fatalf("status = %d", code)
	}
	if len(cmds.calls) != 1 || !strings.HasPrefix(cmds.calls[0], "finalize:") {
		t.Fatalf("calls = %v", cmds.calls)
	}
}

func TestGrantCreditParsesMoney(t *testing.T) {
	cmds := &recordingCommands{}
	f := newCommandFixture(t, cmds)
	code, _ := post(t, f.handler, "/api/v1/accounts/"+f.accountID.String()+"/credits",
		`{"amount":"1500","currency":"JPY","description":"goodwill"}`, true)
	if code != http.StatusOK {
		t.Fatalf("status = %d", code)
	}
	if cmds.grantIn.Amount.Currency() != shared.CurrencyJPY || cmds.grantIn.Amount.Int64() != 1500 {
		t.Errorf("amount = %+v", cmds.grantIn.Amount)
	}
	if cmds.grantIn.Description != "goodwill" {
		t.Errorf("description = %q", cmds.grantIn.Description)
	}
}

func TestGrantCreditRejectsBadAmounts(t *testing.T) {
	cmds := &recordingCommands{}
	f := newCommandFixture(t, cmds)
	for _, body := range []string{
		`{"amount":"-100","currency":"JPY"}`,
		`{"amount":"0","currency":"JPY"}`,
		`{"amount":"abc","currency":"JPY"}`,
		`{"amount":"100","currency":""}`,
	} {
		code, _ := post(t, f.handler, "/api/v1/accounts/"+f.accountID.String()+"/credits", body, true)
		if code != http.StatusBadRequest {
			t.Errorf("body %s: status = %d, want 400", body, code)
		}
	}
	if len(cmds.calls) != 0 {
		t.Errorf("no command should have run: %v", cmds.calls)
	}
}

func TestCommandDomainErrorsMapToConflict(t *testing.T) {
	cmds := &recordingCommands{
		err: shared.NewDomainError(shared.ErrCodeInvalidStateTransition, "cannot suspend a cancelled contract"),
	}
	f := newCommandFixture(t, cmds)
	code, body := post(t, f.handler, "/api/v1/contracts/"+f.contractID.String()+"/suspend", `{"reason":"x"}`, true)
	if code != http.StatusConflict {
		t.Fatalf("status = %d, want 409: %v", code, body)
	}
	errObj := asMap(t, body["error"])
	msg, _ := errObj["message"].(string)
	if !strings.Contains(msg, "cannot suspend") {
		t.Errorf("error message should surface the domain reason: %v", errObj)
	}
}

func TestMetaReportsCommandCapabilities(t *testing.T) {
	cmds := &recordingCommands{}
	f := newCommandFixture(t, cmds)
	_, body := get(t, f.handler, "/api/v1/meta")
	commands := asMap(t, body["commands"])
	if commands["contracts"] != true || commands["invoices"] != true || commands["balances"] != true {
		t.Errorf("unexpected commands capabilities: %v", commands)
	}

	plain := newFixture(t, false)
	_, body = get(t, plain.handler, "/api/v1/meta")
	commands = asMap(t, body["commands"])
	if commands["contracts"] != false {
		t.Errorf("commands should be off without command ports: %v", commands)
	}
}
