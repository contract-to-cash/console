package api

import (
	"encoding/json"
	"errors"
	"io"
	"math/big"
	"net/http"
	"time"

	"github.com/contract-to-cash/console/internal/access"
	"github.com/contract-to-cash/console/port"
	"github.com/contract-to-cash/core/domain/contract"
	"github.com/contract-to-cash/core/domain/shared"
)

// registerCommandRoutes adds the write endpoints. Each handler requires an
// operator identity in the request context (put there by the access
// middleware) and returns 501 when the corresponding command port was not
// provided by the host.
func (s *Server) registerCommandRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/v1/contracts/{id}/suspend", s.handleContractSuspend)
	mux.HandleFunc("POST /api/v1/contracts/{id}/resume", s.handleContractResume)
	mux.HandleFunc("POST /api/v1/contracts/{id}/cancel", s.handleContractCancel)
	mux.HandleFunc("POST /api/v1/invoices/{id}/finalize", s.handleInvoiceFinalize)
	mux.HandleFunc("POST /api/v1/invoices/{id}/void", s.handleInvoiceVoid)
	mux.HandleFunc("POST /api/v1/accounts/{id}/credits", s.handleGrantCredit)
}

// operatorFor extracts the operator or writes 401. Commands must always be
// attributable, even if the host misconfigured the access layer.
func (s *Server) operatorFor(w http.ResponseWriter, r *http.Request) (port.Identity, bool) {
	identity, ok := access.IdentityFrom(r.Context())
	if !ok || identity.UserID == "" {
		writeError(w, http.StatusUnauthorized, "unauthenticated",
			"write operations require an operator identity (configure Deps.Identity)")
		return port.Identity{}, false
	}
	return identity, true
}

// decodeBody parses the JSON request body. An empty body is fine — commands
// with no parameters accept a bare POST.
func decodeBody(w http.ResponseWriter, r *http.Request, into any) bool {
	err := json.NewDecoder(r.Body).Decode(into)
	if err == nil || errors.Is(err, io.EOF) {
		return true
	}
	writeError(w, http.StatusBadRequest, "invalid_body", "request body must be valid JSON")
	return false
}

type suspendBody struct {
	Reason          string     `json:"reason"`
	ResumeDate      *time.Time `json:"resume_date"`
	BillingBehavior string     `json:"billing_behavior"`
	ExtendContract  bool       `json:"extend_contract"`
}

func (s *Server) handleContractSuspend(w http.ResponseWriter, r *http.Request) {
	cmds := s.cfg.Commands.Contracts
	if cmds == nil {
		writeCommandUnavailable(w, "contract")
		return
	}
	operator, ok := s.operatorFor(w, r)
	if !ok {
		return
	}
	var body suspendBody
	if !decodeBody(w, r, &body) {
		return
	}
	err := cmds.Suspend(r.Context(), operator, shared.ContractID(r.PathValue("id")), port.SuspendContractInput{
		Reason:          body.Reason,
		ResumeDate:      body.ResumeDate,
		BillingBehavior: contract.SuspensionBillingBehavior(body.BillingBehavior),
		ExtendContract:  body.ExtendContract,
	})
	s.finishCommand(w, r, err)
}

func (s *Server) handleContractResume(w http.ResponseWriter, r *http.Request) {
	cmds := s.cfg.Commands.Contracts
	if cmds == nil {
		writeCommandUnavailable(w, "contract")
		return
	}
	operator, ok := s.operatorFor(w, r)
	if !ok {
		return
	}
	s.finishCommand(w, r, cmds.Resume(r.Context(), operator, shared.ContractID(r.PathValue("id"))))
}

type reasonBody struct {
	Reason string `json:"reason"`
}

func (s *Server) handleContractCancel(w http.ResponseWriter, r *http.Request) {
	cmds := s.cfg.Commands.Contracts
	if cmds == nil {
		writeCommandUnavailable(w, "contract")
		return
	}
	operator, ok := s.operatorFor(w, r)
	if !ok {
		return
	}
	var body reasonBody
	if !decodeBody(w, r, &body) {
		return
	}
	if body.Reason == "" {
		writeError(w, http.StatusBadRequest, "missing_reason", "cancelling a contract requires a reason")
		return
	}
	s.finishCommand(w, r, cmds.Cancel(r.Context(), operator, shared.ContractID(r.PathValue("id")), body.Reason))
}

func (s *Server) handleInvoiceFinalize(w http.ResponseWriter, r *http.Request) {
	cmds := s.cfg.Commands.Invoices
	if cmds == nil {
		writeCommandUnavailable(w, "invoice")
		return
	}
	operator, ok := s.operatorFor(w, r)
	if !ok {
		return
	}
	s.finishCommand(w, r, cmds.Finalize(r.Context(), operator, shared.InvoiceID(r.PathValue("id"))))
}

func (s *Server) handleInvoiceVoid(w http.ResponseWriter, r *http.Request) {
	cmds := s.cfg.Commands.Invoices
	if cmds == nil {
		writeCommandUnavailable(w, "invoice")
		return
	}
	operator, ok := s.operatorFor(w, r)
	if !ok {
		return
	}
	var body reasonBody
	if !decodeBody(w, r, &body) {
		return
	}
	if body.Reason == "" {
		writeError(w, http.StatusBadRequest, "missing_reason", "voiding an invoice requires a reason")
		return
	}
	s.finishCommand(w, r, cmds.Void(r.Context(), operator, shared.InvoiceID(r.PathValue("id")), body.Reason))
}

type grantCreditBody struct {
	Amount      string     `json:"amount"`
	Currency    string     `json:"currency"`
	Description string     `json:"description"`
	ExpiresAt   *time.Time `json:"expires_at"`
}

func (s *Server) handleGrantCredit(w http.ResponseWriter, r *http.Request) {
	cmds := s.cfg.Commands.Balances
	if cmds == nil {
		writeCommandUnavailable(w, "balance")
		return
	}
	operator, ok := s.operatorFor(w, r)
	if !ok {
		return
	}
	var body grantCreditBody
	if !decodeBody(w, r, &body) {
		return
	}
	if body.Currency == "" {
		writeError(w, http.StatusBadRequest, "missing_currency", "a currency is required")
		return
	}
	amount, valid := new(big.Rat).SetString(body.Amount)
	if !valid || amount.Sign() <= 0 {
		writeError(w, http.StatusBadRequest, "invalid_amount", "amount must be a positive decimal number")
		return
	}
	err := cmds.GrantCredit(r.Context(), operator, shared.AccountID(r.PathValue("id")), port.GrantCreditInput{
		Amount:      shared.NewMoney(amount, shared.Currency(body.Currency)),
		Description: body.Description,
		ExpiresAt:   body.ExpiresAt,
	})
	s.finishCommand(w, r, err)
}

// finishCommand maps host/domain errors onto HTTP statuses. Domain errors
// surface their message (they are operator-actionable); everything else is
// an opaque 500.
func (s *Server) finishCommand(w http.ResponseWriter, r *http.Request, err error) {
	if err == nil {
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
		return
	}
	var domainErr *shared.DomainError
	if errors.As(err, &domainErr) {
		status := http.StatusConflict
		code := string(domainErr.Code)
		switch domainErr.Code {
		case shared.ErrCodeNotFound:
			status = http.StatusNotFound
		case shared.ErrCodeValidation, shared.ErrCodeInvalidDateRange, shared.ErrCodeCurrencyMismatch:
			status = http.StatusBadRequest
		case shared.ErrCodeInvalidStateTransition, shared.ErrCodeBusinessRule,
			shared.ErrCodeConflict, shared.ErrCodeVersionConflict, shared.ErrCodeDuplicateRequest:
			status = http.StatusConflict
		case shared.ErrCodeUnknownEvent:
			status = http.StatusInternalServerError
		}
		writeError(w, status, code, domainErr.Message)
		return
	}
	if errors.Is(err, port.ErrNotFound) {
		writeError(w, http.StatusNotFound, "not_found", err.Error())
		return
	}
	s.writeInternal(w, r, err)
}

func writeCommandUnavailable(w http.ResponseWriter, kind string) {
	writeError(w, http.StatusNotImplemented, "commands_not_configured",
		"the host did not provide "+kind+" commands; this console is read-only for them")
}
