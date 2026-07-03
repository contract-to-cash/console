package readmodel

import (
	"context"
	"math/big"
	"testing"
	"time"

	"github.com/contract-to-cash/core/domain/contract"
	"github.com/contract-to-cash/core/domain/invoice"
	"github.com/contract-to-cash/core/domain/pricing"
	"github.com/contract-to-cash/core/domain/shared"
	"github.com/contract-to-cash/core/eventstore"
	"github.com/contract-to-cash/core/infrastructure/inmemory"
)

var fixedNow = time.Date(2026, 7, 1, 12, 0, 0, 0, time.UTC)

func testClock() shared.FixedClock {
	return shared.FixedClock{FixedTime: fixedNow}
}

func yen(n int64) shared.Money {
	return shared.NewMoney(big.NewRat(n, 1), shared.CurrencyJPY)
}

func meta() eventstore.EventMetadata {
	return eventstore.EventMetadata{UserID: "tester"}
}

// newContractFixture creates an active subscription contract for accountID
// and saves it through the repository (which appends its events to the
// shared event store).
func newContractFixture(t *testing.T, repo contract.Repository, clock shared.Clock, accountID shared.AccountID) *contract.ContractAggregate {
	t.Helper()
	agg := contract.NewContractAggregate(shared.NewContractID(), clock)
	cmd := contract.CreateContractCommand{
		IdempotencyKey: "idem-" + agg.ContractID().String(),
		AccountID:      accountID,
		PriceID:        shared.NewPriceID(),
		ContractType:   contract.ContractTypeSubscription,
		Interval:       pricing.Monthly(),
		Price:          yen(1000),
		BasePrice:      shared.Zero(shared.CurrencyJPY),
		AutoRenew:      true,
	}
	if err := agg.Create(cmd, meta()); err != nil {
		t.Fatalf("Create: %v", err)
	}
	if err := agg.Activate(meta()); err != nil {
		t.Fatalf("Activate: %v", err)
	}
	if err := repo.Save(context.Background(), agg); err != nil {
		t.Fatalf("Save: %v", err)
	}
	return agg
}

// newInvoiceFixture creates and saves a draft invoice of 1000 JPY subtotal,
// 100 discount, 90 tax (total 990) with the given issue date.
func newInvoiceFixture(t *testing.T, repo invoice.Repository, accountID shared.AccountID, contractID shared.ContractID, issuedAt time.Time, opts ...invoice.InvoiceOption) *invoice.Invoice {
	t.Helper()
	allOpts := append([]invoice.InvoiceOption{invoice.WithIssueDate(issuedAt), invoice.WithDueDate(issuedAt.AddDate(0, 0, 30))}, opts...)
	inv, err := invoice.NewInvoice(
		shared.NewInvoiceID(), accountID, contractID,
		yen(1000), yen(100), yen(90),
		allOpts...,
	)
	if err != nil {
		t.Fatalf("NewInvoice: %v", err)
	}
	if err := repo.Save(context.Background(), inv); err != nil {
		t.Fatalf("Save invoice: %v", err)
	}
	return inv
}

func newContractStack(t *testing.T) (*inmemory.InMemoryEventStore, *inmemory.InMemoryContractRepository, shared.FixedClock) {
	t.Helper()
	clock := testClock()
	store := inmemory.NewInMemoryEventStore(clock)
	return store, inmemory.NewInMemoryContractRepository(store, clock), clock
}
