// Package console provides an embeddable, read-only customer-management web
// UI for services built on contract-to-cash/core. Construct a handler with
// New and mount it on your mux:
//
//	h, err := console.New(console.Deps{
//	    Contracts: contractRepo,
//	    Invoices:  invoiceRepo,
//	    Payments:  paymentRepo,
//	})
//	mux.Handle("/admin/", http.StripPrefix("/admin", h))
//
// The console never authenticates operators itself — your SSO/OIDC layer
// does — but it enforces access once identity is handed to it: set
// Deps.Identity (required identity resolution, 401 otherwise), Deps.Authorize
// (operator allowlisting, 403 otherwise) and Deps.Audit (access recording;
// fail-closed on allowed accesses, best-effort on 401/403 attempts).
//
// New is secure-by-default: without Deps.Identity it returns an error rather
// than a completely unprotected handler. Set Deps.AllowUnauthenticated to true
// to opt out explicitly (local development, or auth enforced fully in front of
// the console). See docs/guides/authentication.md.
package console

import (
	"fmt"
	"log/slog"
	"net/http"

	"github.com/contract-to-cash/console/internal/access"
	"github.com/contract-to-cash/console/internal/api"
	"github.com/contract-to-cash/console/internal/readmodel"
	"github.com/contract-to-cash/console/internal/webui"
	"github.com/contract-to-cash/console/port"
	"github.com/contract-to-cash/core/domain/balance"
	"github.com/contract-to-cash/core/domain/contract"
	"github.com/contract-to-cash/core/domain/invoice"
	"github.com/contract-to-cash/core/domain/payment"
	"github.com/contract-to-cash/core/domain/shared"
	"github.com/contract-to-cash/core/eventstore"
)

// Deps carries everything the console reads from. Contracts, Invoices and
// Payments are required; all other fields are optional and enable extra
// features when provided.
type Deps struct {
	// Core repository implementations the host already wires for its own
	// services. Required unless the corresponding Readers override is set.
	Contracts contract.Repository
	Invoices  invoice.Repository
	Payments  payment.Repository

	// Balances enables the credit-balance view.
	Balances balance.Repository

	// EventStore enables the contract event timeline. Pass the same store
	// your contract repository appends to.
	EventStore eventstore.Store

	// Customers enables free-text customer search. Without it the UI falls
	// back to direct account-ID navigation.
	Customers port.CustomerDirectory

	// Identity, when set, requires every request (UI and API alike) to
	// resolve to an operator identity; unresolved requests get 401. The host
	// implements the resolver against its own authentication layer (SSO
	// session, OIDC-proxy headers, ...) — see docs/guides/authentication.md.
	Identity port.IdentityResolver

	// Authorize further restricts which resolved operators may use the
	// console (allowlist, role check, ...). Denied requests get 403.
	// Requires Identity.
	Authorize port.Authorizer

	// AllowUnauthenticated must be set explicitly to run the console without
	// an Identity resolver. Because the console exposes customer billing data,
	// New is secure-by-default: with Identity unset and this false it returns
	// an error rather than handing back a completely unprotected handler. Only
	// opt in for local development, or when authentication is fully enforced in
	// front of the console (e.g. an OIDC proxy that also blocks direct access).
	AllowUnauthenticated bool

	// Audit records every data-serving API access (who viewed which
	// account/contract/invoice). Fail-closed: if a write fails the request
	// is rejected. NewSlogAuditLog provides a structured-log implementation.
	Audit port.AuditLog

	// Currencies drives the balance view (core balance queries are
	// per-currency). Defaults to JPY, USD and EUR.
	Currencies []shared.Currency

	// Clock defaults to shared.SystemClock.
	Clock shared.Clock

	// Logger defaults to slog.Default().
	Logger *slog.Logger

	// Readers replaces individual default readers with custom
	// implementations (e.g. SQL-backed readers over projection tables).
	// A set override makes the corresponding repository field optional.
	Readers ReaderOverrides
}

// ReaderOverrides swaps out the default core-repository-backed readers.
type ReaderOverrides struct {
	Contracts port.ContractReader
	Invoices  port.InvoiceReader
	Payments  port.PaymentReader
	Balances  port.BalanceReader
}

// New validates deps and returns the console as an http.Handler serving the
// web UI at "/" and its JSON API under "/api/v1/".
func New(deps Deps) (http.Handler, error) {
	if deps.Clock == nil {
		deps.Clock = shared.SystemClock{}
	}
	if deps.Logger == nil {
		deps.Logger = slog.Default()
	}
	if deps.Identity == nil && !deps.AllowUnauthenticated {
		return nil, fmt.Errorf("console: Deps.Identity is required (the console serves customer billing data and would otherwise be completely unprotected); set Deps.AllowUnauthenticated to true to opt out explicitly")
	}
	if deps.Identity == nil && deps.AllowUnauthenticated {
		// A dev-config copy-paste can silently disable all authentication in
		// production. Make the opt-out audible so it shows up in logs.
		deps.Logger.Warn("console: running without an identity resolver (Deps.AllowUnauthenticated=true); all authentication is disabled — ensure auth is enforced in front of the console (SSO/OIDC proxy)")
	}
	if deps.Authorize != nil && deps.Identity == nil {
		return nil, fmt.Errorf("console: Deps.Authorize requires Deps.Identity (an authorizer cannot act on an unknown operator)")
	}
	if len(deps.Currencies) == 0 {
		deps.Currencies = []shared.Currency{shared.CurrencyJPY, shared.CurrencyUSD, shared.CurrencyEUR}
	}

	contracts := deps.Readers.Contracts
	if contracts == nil {
		if deps.Contracts == nil {
			return nil, fmt.Errorf("console: Deps.Contracts is required (or provide Readers.Contracts)")
		}
		contracts = readmodel.NewContracts(deps.Contracts, deps.EventStore, deps.Clock)
	}

	invoices := deps.Readers.Invoices
	if invoices == nil {
		if deps.Invoices == nil {
			return nil, fmt.Errorf("console: Deps.Invoices is required (or provide Readers.Invoices)")
		}
		invoices = readmodel.NewInvoices(deps.Invoices)
	}

	payments := deps.Readers.Payments
	if payments == nil {
		if deps.Payments == nil {
			return nil, fmt.Errorf("console: Deps.Payments is required (or provide Readers.Payments)")
		}
		if deps.Invoices == nil {
			return nil, fmt.Errorf("console: Deps.Invoices is required to list payments by account (or provide Readers.Payments)")
		}
		payments = readmodel.NewPayments(deps.Payments, deps.Invoices)
	}

	balances := deps.Readers.Balances
	if balances == nil && deps.Balances != nil {
		balances = readmodel.NewBalances(deps.Balances, deps.Clock)
	}

	server := api.NewServer(api.Config{
		Customers:  deps.Customers,
		Contracts:  contracts,
		Invoices:   invoices,
		Payments:   payments,
		Balances:   balances,
		Currencies: deps.Currencies,
		Clock:      deps.Clock,
		Timeline:   deps.EventStore != nil || deps.Readers.Contracts != nil,
		Identity:   deps.Identity != nil,
		Logger:     deps.Logger,
	})

	mux := http.NewServeMux()
	mux.Handle("/api/v1/", server.Handler())
	mux.Handle("/", webui.Handler())

	guarded := access.Middleware(access.Options{
		Resolver:   deps.Identity,
		Authorizer: deps.Authorize,
		Audit:      deps.Audit,
		Clock:      deps.Clock,
		Logger:     deps.Logger,
	}, mux)

	// SecurityHeaders sits outermost so every response — including 401/403
	// from the access middleware and the UI shell — carries the baseline
	// security headers (CSP, nosniff, frame denial).
	return access.SecurityHeaders(guarded), nil
}
