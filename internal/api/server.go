// Package api serves the console's internal JSON API. The API exists solely
// for the embedded web UI; it is not a stable integration surface.
package api

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/contract-to-cash/console/internal/access"
	"github.com/contract-to-cash/console/port"
	"github.com/contract-to-cash/core/domain/invoice"
	"github.com/contract-to-cash/core/domain/shared"
)

// statusOverdue is the pseudo status value routed to ListOverdue (the
// repository derives overdueness from due dates rather than a stored status).
const statusOverdue = "overdue"

// defaultTrialHorizon is how far ahead the trials-ending view looks when the
// request does not pass an explicit bound.
const defaultTrialHorizon = 14 * 24 * time.Hour

// isKnownInvoiceStatus reports whether s is a status the core invoice model
// defines. The ?status= endpoint uses it to reject typos with 400 instead of
// forwarding an unknown value to the repository (which yields 200 + an empty
// list). The switch has no default on purpose: if core adds a new invoice
// status the exhaustive linter flags this function, so the console's accepted
// set cannot silently drift away from core's.
func isKnownInvoiceStatus(s invoice.InvoiceStatus) bool {
	switch s {
	case invoice.InvoiceStatusDraft,
		invoice.InvoiceStatusFinalized,
		invoice.InvoiceStatusIssued,
		invoice.InvoiceStatusPaid,
		invoice.InvoiceStatusPartialPaid,
		invoice.InvoiceStatusOverdue,
		invoice.InvoiceStatusVoided,
		invoice.InvoiceStatusRefunded:
		return true
	}
	return false
}

// Config wires the readers the server exposes. Contracts, Invoices and
// Payments are required; the rest are optional capabilities surfaced via
// /api/v1/meta so the UI can hide what is not available.
type Config struct {
	Customers  port.CustomerDirectory
	Contracts  port.ContractReader
	Invoices   port.InvoiceReader
	Payments   port.PaymentReader
	Balances   port.BalanceReader
	Currencies []shared.Currency
	Clock      shared.Clock
	Timeline   bool
	// Identity reports whether an IdentityResolver is enforced upstream, so
	// the UI can show who is logged in.
	Identity bool
	Logger   *slog.Logger
}

// Server handles the JSON API.
type Server struct {
	cfg    Config
	logger *slog.Logger
}

func NewServer(cfg Config) *Server {
	logger := cfg.Logger
	if logger == nil {
		logger = slog.Default()
	}
	return &Server{cfg: cfg, logger: logger}
}

// Handler returns the API routes mounted under /api/v1/.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/meta", s.handleMeta)
	mux.HandleFunc("GET /api/v1/me", s.handleMe)
	mux.HandleFunc("GET /api/v1/customers", s.handleCustomerSearch)
	mux.HandleFunc("GET /api/v1/accounts/{id}", s.handleAccountProfile)
	mux.HandleFunc("GET /api/v1/accounts/{id}/contracts", s.handleAccountContracts)
	mux.HandleFunc("GET /api/v1/accounts/{id}/invoices", s.handleAccountInvoices)
	mux.HandleFunc("GET /api/v1/accounts/{id}/payments", s.handleAccountPayments)
	mux.HandleFunc("GET /api/v1/accounts/{id}/balances", s.handleAccountBalances)
	mux.HandleFunc("GET /api/v1/contracts/{id}", s.handleContractDetail)
	mux.HandleFunc("GET /api/v1/contracts/{id}/timeline", s.handleContractTimeline)
	mux.HandleFunc("GET /api/v1/contracts/{id}/invoices", s.handleContractInvoices)
	mux.HandleFunc("GET /api/v1/invoices", s.handleInvoicesByStatus)
	mux.HandleFunc("GET /api/v1/invoices/{id}", s.handleInvoiceDetail)
	mux.HandleFunc("GET /api/v1/invoices/{id}/payments", s.handleInvoicePayments)
	mux.HandleFunc("GET /api/v1/views/renewals", s.handleRenewalsView)
	mux.HandleFunc("GET /api/v1/views/trials-ending", s.handleTrialsEndingView)
	return mux
}

func (s *Server) handleMeta(w http.ResponseWriter, _ *http.Request) {
	currencies := make([]string, len(s.cfg.Currencies))
	for i, c := range s.cfg.Currencies {
		currencies[i] = string(c)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"features": map[string]bool{
			"customers": s.cfg.Customers != nil,
			"balances":  s.cfg.Balances != nil,
			"timeline":  s.cfg.Timeline,
			"identity":  s.cfg.Identity,
		},
		"currencies": currencies,
	})
}

func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	identity, ok := access.IdentityFrom(r.Context())
	if !ok {
		writeJSON(w, http.StatusOK, map[string]any{"identity": nil})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"identity": map[string]any{
		"user_id": identity.UserID,
		"name":    identity.Name,
		"email":   identity.Email,
		"roles":   identity.Roles,
	}})
}

func (s *Server) handleCustomerSearch(w http.ResponseWriter, r *http.Request) {
	if s.cfg.Customers == nil {
		writeError(w, http.StatusNotImplemented, "customer_directory_not_configured",
			"no CustomerDirectory was provided; navigate by account ID instead")
		return
	}
	pageReq, ok := pageRequest(w, r)
	if !ok {
		return
	}
	page, err := s.cfg.Customers.Search(r.Context(), r.URL.Query().Get("q"), pageReq)
	if err != nil {
		s.writeInternal(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toPage(page, toCustomer))
}

func (s *Server) handleAccountProfile(w http.ResponseWriter, r *http.Request) {
	accountID := shared.AccountID(r.PathValue("id"))
	profile := accountProfileDTO{AccountID: accountID.String()}
	if s.cfg.Customers != nil {
		customer, err := s.cfg.Customers.Get(r.Context(), accountID)
		if err != nil {
			s.writeInternal(w, r, err)
			return
		}
		if customer != nil {
			dto := toCustomer(*customer)
			profile.Customer = &dto
		}
	}
	writeJSON(w, http.StatusOK, profile)
}

func (s *Server) handleAccountContracts(w http.ResponseWriter, r *http.Request) {
	pageReq, ok := pageRequest(w, r)
	if !ok {
		return
	}
	page, err := s.cfg.Contracts.ListByAccount(r.Context(), shared.AccountID(r.PathValue("id")), pageReq)
	if err != nil {
		s.writeReaderError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toPage(page, toContractSummary))
}

func (s *Server) handleAccountInvoices(w http.ResponseWriter, r *http.Request) {
	pageReq, ok := pageRequest(w, r)
	if !ok {
		return
	}
	page, err := s.cfg.Invoices.ListByAccount(r.Context(), shared.AccountID(r.PathValue("id")), pageReq)
	if err != nil {
		s.writeReaderError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toPage(page, toInvoiceSummary))
}

func (s *Server) handleAccountPayments(w http.ResponseWriter, r *http.Request) {
	pageReq, ok := pageRequest(w, r)
	if !ok {
		return
	}
	page, err := s.cfg.Payments.ListByAccount(r.Context(), shared.AccountID(r.PathValue("id")), pageReq)
	if err != nil {
		s.writeReaderError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toPage(page, toPaymentSummary))
}

func (s *Server) handleAccountBalances(w http.ResponseWriter, r *http.Request) {
	if s.cfg.Balances == nil {
		writeError(w, http.StatusNotImplemented, "balances_not_configured",
			"no balance repository was provided")
		return
	}
	accountID := shared.AccountID(r.PathValue("id"))
	summaries := make([]*port.BalanceSummary, 0, len(s.cfg.Currencies))
	for _, currency := range s.cfg.Currencies {
		summary, err := s.cfg.Balances.Summary(r.Context(), accountID, currency)
		if err != nil {
			s.writeReaderError(w, r, err)
			return
		}
		if summary == nil {
			// A reader must not return (nil, nil) (see port.BalanceReader.Summary);
			// guard against it so a misbehaving reader yields 404, not a panic in toBalanceSummary.
			s.writeReaderError(w, r, port.ErrNotFound)
			return
		}
		summaries = append(summaries, summary)
	}
	writeJSON(w, http.StatusOK, toList(summaries, toBalanceSummary))
}

func (s *Server) handleContractDetail(w http.ResponseWriter, r *http.Request) {
	detail, err := s.cfg.Contracts.Get(r.Context(), shared.ContractID(r.PathValue("id")))
	if err != nil {
		s.writeReaderError(w, r, err)
		return
	}
	if detail == nil {
		// A reader must report not-found as ErrNotFound (see port.ContractReader.Get);
		// guard against a (nil, nil) return so a misbehaving reader yields 404, not a panic.
		s.writeReaderError(w, r, port.ErrNotFound)
		return
	}
	writeJSON(w, http.StatusOK, toContractDetail(detail))
}

func (s *Server) handleContractTimeline(w http.ResponseWriter, r *http.Request) {
	entries, err := s.cfg.Contracts.History(r.Context(), shared.ContractID(r.PathValue("id")))
	if err != nil {
		s.writeReaderError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toList(entries, toTimelineEntry))
}

func (s *Server) handleContractInvoices(w http.ResponseWriter, r *http.Request) {
	pageReq, ok := pageRequest(w, r)
	if !ok {
		return
	}
	page, err := s.cfg.Invoices.ListByContract(r.Context(), shared.ContractID(r.PathValue("id")), pageReq)
	if err != nil {
		s.writeReaderError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toPage(page, toInvoiceSummary))
}

func (s *Server) handleInvoicesByStatus(w http.ResponseWriter, r *http.Request) {
	status := r.URL.Query().Get("status")
	if status == "" {
		writeError(w, http.StatusBadRequest, "missing_status", "the status query parameter is required")
		return
	}
	if !isKnownInvoiceStatus(invoice.InvoiceStatus(status)) {
		// Reject typos with 400 rather than passing an unknown value to the
		// repository, which would silently return 200 + an empty list.
		writeError(w, http.StatusBadRequest, "invalid_status",
			"unknown invoice status: "+status)
		return
	}
	pageReq, ok := pageRequest(w, r)
	if !ok {
		return
	}
	var page port.Page[port.InvoiceSummary]
	var err error
	if status == statusOverdue {
		page, err = s.cfg.Invoices.ListOverdue(r.Context(), pageReq)
	} else {
		page, err = s.cfg.Invoices.ListByStatus(r.Context(), invoice.InvoiceStatus(status), pageReq)
	}
	if err != nil {
		s.writeReaderError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toPage(page, toInvoiceSummary))
}

func (s *Server) handleInvoiceDetail(w http.ResponseWriter, r *http.Request) {
	detail, err := s.cfg.Invoices.Get(r.Context(), shared.InvoiceID(r.PathValue("id")))
	if err != nil {
		s.writeReaderError(w, r, err)
		return
	}
	if detail == nil {
		// A reader must report not-found as ErrNotFound (see port.InvoiceReader.Get);
		// guard against a (nil, nil) return so a misbehaving reader yields 404, not a panic.
		s.writeReaderError(w, r, port.ErrNotFound)
		return
	}
	writeJSON(w, http.StatusOK, toInvoiceDetail(detail))
}

func (s *Server) handleInvoicePayments(w http.ResponseWriter, r *http.Request) {
	payments, err := s.cfg.Payments.ListByInvoice(r.Context(), shared.InvoiceID(r.PathValue("id")))
	if err != nil {
		s.writeReaderError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toList(payments, toPaymentSummary))
}

func (s *Server) handleRenewalsView(w http.ResponseWriter, r *http.Request) {
	asOf, ok := s.timeParam(w, r, "as_of", s.cfg.Clock.Now())
	if !ok {
		return
	}
	contracts, err := s.cfg.Contracts.ListDueForRenewal(r.Context(), asOf)
	if err != nil {
		s.writeReaderError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toList(contracts, toContractSummary))
}

func (s *Server) handleTrialsEndingView(w http.ResponseWriter, r *http.Request) {
	before, ok := s.timeParam(w, r, "before", s.cfg.Clock.Now().Add(defaultTrialHorizon))
	if !ok {
		return
	}
	contracts, err := s.cfg.Contracts.ListTrialsEndingSoon(r.Context(), before)
	if err != nil {
		s.writeReaderError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toList(contracts, toContractSummary))
}

// timeParam parses an RFC3339 query parameter, falling back to def when
// absent. On a malformed value it writes a 400 and returns ok=false.
func (s *Server) timeParam(w http.ResponseWriter, r *http.Request, name string, def time.Time) (time.Time, bool) {
	raw := r.URL.Query().Get(name)
	if raw == "" {
		return def, true
	}
	t, err := time.Parse(time.RFC3339, raw)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_time",
			name+" must be an RFC3339 timestamp")
		return time.Time{}, false
	}
	return t, true
}

// pageRequest parses the cursor/limit query parameters. An absent limit falls
// back to the reader's default page size; a non-integer limit (e.g. ?limit=abc)
// is rejected with 400 rather than silently ignored — matching the ?status=
// strictness so a typo'd parameter surfaces instead of quietly returning the
// default page. On a malformed value it writes the error and returns ok=false.
func pageRequest(w http.ResponseWriter, r *http.Request) (port.PageRequest, bool) {
	req := port.PageRequest{Cursor: r.URL.Query().Get("cursor")}
	if raw := r.URL.Query().Get("limit"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid_limit",
				"limit must be an integer")
			return port.PageRequest{}, false
		}
		req.Limit = n
	}
	return req, true
}

func (s *Server) writeReaderError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, port.ErrNotFound):
		writeError(w, http.StatusNotFound, "not_found", err.Error())
	case errors.Is(err, port.ErrTimelineUnavailable):
		writeError(w, http.StatusNotImplemented, "timeline_not_configured", err.Error())
	default:
		s.writeInternal(w, r, err)
	}
}

func (s *Server) writeInternal(w http.ResponseWriter, r *http.Request, err error) {
	s.logger.Error("console api error", "path", r.URL.Path, "error", err)
	writeError(w, http.StatusInternalServerError, "internal_error", "internal error")
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, map[string]any{
		"error": map[string]string{"code": code, "message": message},
	})
}
