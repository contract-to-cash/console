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
// The console performs no authentication or tenant filtering: wrap the
// handler in your own middleware before exposing it anywhere.
package console

import (
	"fmt"
	"log/slog"
	"net/http"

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
		Logger:     deps.Logger,
	})

	mux := http.NewServeMux()
	mux.Handle("/api/v1/", server.Handler())
	mux.Handle("/", webui.Handler())
	return mux, nil
}
