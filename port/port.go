// Package port defines the interfaces and read-model types through which the
// console talks to the host service. Hosts supply implementations (or use the
// defaults in internal/readmodel backed by core repository interfaces).
//
// These types are the console's public, semver-governed API surface. The JSON
// API served to the embedded web UI is internal and may change freely.
package port

import (
	"context"
	"encoding/json"
	"time"

	"github.com/contract-to-cash/core/domain/balance"
	"github.com/contract-to-cash/core/domain/contract"
	"github.com/contract-to-cash/core/domain/invoice"
	"github.com/contract-to-cash/core/domain/payment"
	"github.com/contract-to-cash/core/domain/shared"
)

// DefaultPageLimit is applied when PageRequest.Limit is zero or negative.
const DefaultPageLimit = 50

// MaxPageLimit caps PageRequest.Limit.
const MaxPageLimit = 200

// PageRequest is a cursor-based pagination request. Cursor is opaque: pass
// back the NextCursor of the previous page, or empty for the first page.
//
// A cursor that no longer resolves — for example the item it pointed at was
// removed between requests — yields an empty page (empty Items, empty
// NextCursor) rather than restarting from the first page. This keeps clients
// from silently re-seeing earlier rows; a reader treating a page with no
// NextCursor as the end will simply stop. Implementations of the *Reader
// interfaces are expected to follow this convention (the default
// internal/readmodel readers do).
type PageRequest struct {
	Cursor string
	Limit  int
}

// Normalize returns a copy with Limit clamped to (0, MaxPageLimit].
func (p PageRequest) Normalize() PageRequest {
	if p.Limit <= 0 {
		p.Limit = DefaultPageLimit
	}
	if p.Limit > MaxPageLimit {
		p.Limit = MaxPageLimit
	}
	return p
}

// Page is one page of results. NextCursor is empty on the last page.
type Page[T any] struct {
	Items      []T
	NextCursor string
}

// Customer is the console's view of a customer. Core has no customer entity;
// hosts map their own user records onto this struct.
type Customer struct {
	AccountID  shared.AccountID
	Name       string
	Email      string
	Attributes map[string]string
}

// CustomerDirectory is implemented by the host to enable customer search.
// It is optional: without it the console falls back to direct AccountID
// navigation.
type CustomerDirectory interface {
	// Search matches customers by free text (name, email, ID — implementation's
	// choice) and returns them in a stable order.
	Search(ctx context.Context, query string, page PageRequest) (Page[Customer], error)
	// Get returns the customer for an account, or a nil customer with a nil
	// error when the account is unknown to the directory.
	Get(ctx context.Context, id shared.AccountID) (*Customer, error)
}

// ContractSummary is the list-view projection of a contract.
type ContractSummary struct {
	ID            shared.ContractID
	AccountID     shared.AccountID
	Status        contract.ContractStatus
	ContractType  contract.ContractType
	Price         shared.Money
	PriceID       shared.PriceID
	Interval      string
	CurrentPeriod shared.DateRange
	AutoRenew     bool
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

// ContractDetail is the detail-view projection of a contract.
type ContractDetail struct {
	ContractSummary
	BasePrice         shared.Money
	TrialEndDate      *time.Time
	CancelAtPeriodEnd bool
	PendingPriceID    *shared.PriceID
	PaymentMethodID   *string
	SuspendedAt       *time.Time
	SuspensionReason  string
	Version           int
}

// TimelineEntry is one event in a contract's audit timeline.
type TimelineEntry struct {
	EventType  string
	OccurredAt time.Time
	UserID     string
	Data       json.RawMessage
}

// ContractReader serves contract views. The core contract repository has no
// status-scoped or unscoped listing, so all list entry points are scoped by
// account or by a date window.
type ContractReader interface {
	ListByAccount(ctx context.Context, id shared.AccountID, page PageRequest) (Page[ContractSummary], error)
	// Get returns the contract detail for id. When the contract does not exist
	// it must report not-found as ErrNotFound (a wrapped or bare
	// port.ErrNotFound); returning (nil, nil) is invalid. Unlike
	// CustomerDirectory.Get — where a nil customer signals an unmapped account —
	// a nil ContractDetail is never a valid success value here.
	Get(ctx context.Context, id shared.ContractID) (*ContractDetail, error)
	// History returns the contract's event timeline, oldest first. Readers
	// without event-store access return ErrTimelineUnavailable.
	History(ctx context.Context, id shared.ContractID) ([]TimelineEntry, error)
	// ListDueForRenewal and ListTrialsEndingSoon back the operational views.
	// They are bounded by their date window rather than paginated.
	ListDueForRenewal(ctx context.Context, asOf time.Time) ([]ContractSummary, error)
	ListTrialsEndingSoon(ctx context.Context, before time.Time) ([]ContractSummary, error)
}

// InvoiceLineItem is the read projection of an invoice line item.
type InvoiceLineItem struct {
	ID          string
	Description string
	Quantity    int64
	UnitPrice   shared.Money
	Amount      shared.Money
}

// InvoiceSummary is the list-view projection of an invoice.
type InvoiceSummary struct {
	ID            shared.InvoiceID
	InvoiceNumber string
	AccountID     shared.AccountID
	ContractID    shared.ContractID
	Status        invoice.InvoiceStatus
	Total         shared.Money
	AmountDue     shared.Money
	PaidAmount    shared.Money
	IssueDate     time.Time
	DueDate       time.Time
	BillingPeriod shared.DateRange
}

// InvoiceDetail is the detail-view projection of an invoice, including the
// full amount breakdown and revision links.
type InvoiceDetail struct {
	InvoiceSummary
	Subtotal          shared.Money
	DiscountAmount    shared.Money
	TaxAmount         shared.Money
	AppliedBalance    shared.Money
	Balance           shared.Money
	PaidAt            *time.Time
	OriginalInvoiceID *shared.InvoiceID
	RevisionOf        *shared.InvoiceID
	VoidReason        string
	LineItems         []InvoiceLineItem
}

// InvoiceReader serves invoice views.
type InvoiceReader interface {
	ListByAccount(ctx context.Context, id shared.AccountID, page PageRequest) (Page[InvoiceSummary], error)
	ListByContract(ctx context.Context, id shared.ContractID, page PageRequest) (Page[InvoiceSummary], error)
	ListByStatus(ctx context.Context, status invoice.InvoiceStatus, page PageRequest) (Page[InvoiceSummary], error)
	ListOverdue(ctx context.Context, page PageRequest) (Page[InvoiceSummary], error)
	// Get returns the invoice detail for id. When the invoice does not exist it
	// must report not-found as ErrNotFound (a wrapped or bare port.ErrNotFound);
	// returning (nil, nil) is invalid.
	Get(ctx context.Context, id shared.InvoiceID) (*InvoiceDetail, error)
}

// PaymentSummary is the read projection of a payment.
type PaymentSummary struct {
	ID             shared.PaymentID
	InvoiceID      shared.InvoiceID
	Amount         shared.Money
	Method         payment.PaymentMethod
	Status         payment.PaymentStatus
	RefundedAmount shared.Money
	FailureReason  *string
	ProcessedAt    time.Time
}

// PaymentReader serves payment views. Core's payment repository has no
// account-scoped lookup, so ListByAccount is composed from the account's
// invoices by the default implementation.
type PaymentReader interface {
	ListByAccount(ctx context.Context, id shared.AccountID, page PageRequest) (Page[PaymentSummary], error)
	ListByInvoice(ctx context.Context, id shared.InvoiceID) ([]PaymentSummary, error)
}

// BalanceEntrySummary is the read projection of a credit-ledger entry.
type BalanceEntrySummary struct {
	ID              shared.BalanceEntryID
	OriginalAmount  shared.Money
	RemainingAmount shared.Money
	Reason          balance.BalanceReason
	ExpiresAt       *time.Time
	CreatedAt       time.Time
	Expired         bool
	FullyConsumed   bool
}

// BalanceSummary is an account's credit balance in one currency.
type BalanceSummary struct {
	AccountID shared.AccountID
	Currency  shared.Currency
	Available shared.Money
	Entries   []BalanceEntrySummary
}

// BalanceReader serves credit-ledger views. Core's balance queries are
// per-currency, so the summary is scoped to a single currency.
type BalanceReader interface {
	// Summary returns the account's credit balance in the given currency. When
	// the account has no balance it must return an empty BalanceSummary (or
	// report ErrNotFound), not (nil, nil): a nil summary with a nil error is
	// invalid.
	Summary(ctx context.Context, id shared.AccountID, currency shared.Currency) (*BalanceSummary, error)
}
