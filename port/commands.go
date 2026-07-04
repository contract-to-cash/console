package port

import (
	"context"
	"time"

	"github.com/contract-to-cash/core/domain/contract"
	"github.com/contract-to-cash/core/domain/shared"
)

// Command ports let operators change state from the console — implemented by
// the HOST, never by the console itself. Core assigns hook-firing
// responsibility for contract lifecycle transitions to the integrator, so
// the console calling aggregate methods directly would bypass the host's
// plugins, transactions and business checks. Instead the host passes its own
// application services here; each interface is opt-in, and the UI only shows
// actions whose interface was provided.
//
// Every method receives the operator identity resolved by the access layer;
// hosts should propagate it into core's eventstore.EventMetadata.UserID so
// the event-sourced audit trail names the operator. Console-side audit
// records the action as well (fail-closed) before it executes.

// SuspendContractInput carries the operator's suspension choices. Zero-value
// BillingBehavior is left for the host to default (core offers skip / defer
// / continue).
type SuspendContractInput struct {
	Reason          string
	ResumeDate      *time.Time
	BillingBehavior contract.SuspensionBillingBehavior
	ExtendContract  bool
}

// ContractCommands exposes contract lifecycle operations.
type ContractCommands interface {
	Suspend(ctx context.Context, operator Identity, id shared.ContractID, in SuspendContractInput) error
	Resume(ctx context.Context, operator Identity, id shared.ContractID) error
	Cancel(ctx context.Context, operator Identity, id shared.ContractID, reason string) error
}

// InvoiceCommands exposes invoice state operations.
type InvoiceCommands interface {
	Finalize(ctx context.Context, operator Identity, id shared.InvoiceID) error
	Void(ctx context.Context, operator Identity, id shared.InvoiceID, reason string) error
}

// GrantCreditInput describes a manual credit grant. Amount must be positive.
type GrantCreditInput struct {
	Amount      shared.Money
	Description string
	ExpiresAt   *time.Time
}

// BalanceCommands exposes manual credit-ledger adjustments.
type BalanceCommands interface {
	GrantCredit(ctx context.Context, operator Identity, id shared.AccountID, in GrantCreditInput) error
}

// Commands groups the host-implemented command ports handed to console.New.
// Any subset may be provided.
type Commands struct {
	Contracts ContractCommands
	Invoices  InvoiceCommands
	Balances  BalanceCommands
}

// Empty reports whether no command port was provided.
func (c Commands) Empty() bool {
	return c.Contracts == nil && c.Invoices == nil && c.Balances == nil
}
