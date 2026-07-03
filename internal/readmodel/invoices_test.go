package readmodel

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/contract-to-cash/console/port"
	"github.com/contract-to-cash/core/domain/invoice"
	"github.com/contract-to-cash/core/domain/shared"
	"github.com/contract-to-cash/core/infrastructure/inmemory"
)

func TestInvoicesListByAccount(t *testing.T) {
	clock := testClock()
	repo := inmemory.NewInMemoryInvoiceRepository(clock)
	accountID := shared.NewAccountID()
	contractID := shared.NewContractID()

	older := newInvoiceFixture(t, repo, accountID, contractID, fixedNow.AddDate(0, -1, 0))
	newer := newInvoiceFixture(t, repo, accountID, contractID, fixedNow)
	newInvoiceFixture(t, repo, shared.NewAccountID(), shared.NewContractID(), fixedNow) // other account

	r := NewInvoices(repo)
	page, err := r.ListByAccount(context.Background(), accountID, port.PageRequest{})
	if err != nil {
		t.Fatalf("ListByAccount: %v", err)
	}
	if len(page.Items) != 2 {
		t.Fatalf("expected 2 invoices, got %d", len(page.Items))
	}
	// Newest first.
	if page.Items[0].ID != newer.ID() || page.Items[1].ID != older.ID() {
		t.Errorf("expected newest-first order, got %s then %s", page.Items[0].ID, page.Items[1].ID)
	}
	got := page.Items[0]
	if got.AccountID != accountID || got.ContractID != contractID {
		t.Errorf("unexpected ids: %+v", got)
	}
	if got.Status != invoice.InvoiceStatusDraft {
		t.Errorf("Status = %s, want draft", got.Status)
	}
	// subtotal 1000 - discount 100 + tax 90 = 990
	if !got.Total.GreaterThan(yen(989)) || got.Total.GreaterThan(yen(990)) {
		t.Errorf("Total = %v, want 990 JPY", got.Total)
	}
}

func TestInvoicesListByStatusAndOverdue(t *testing.T) {
	clock := testClock()
	repo := inmemory.NewInMemoryInvoiceRepository(clock)
	accountID := shared.NewAccountID()
	contractID := shared.NewContractID()

	newInvoiceFixture(t, repo, accountID, contractID, fixedNow) // draft
	finalized := newInvoiceFixture(t, repo, accountID, contractID, fixedNow,
		invoice.WithStatus(invoice.InvoiceStatusFinalized))

	r := NewInvoices(repo)
	page, err := r.ListByStatus(context.Background(), invoice.InvoiceStatusFinalized, port.PageRequest{})
	if err != nil {
		t.Fatalf("ListByStatus: %v", err)
	}
	if len(page.Items) != 1 || page.Items[0].ID != finalized.ID() {
		t.Fatalf("expected only the finalized invoice, got %d items", len(page.Items))
	}

	// ListOverdue delegates to the repository; must not error on empty result.
	if _, err := r.ListOverdue(context.Background(), port.PageRequest{}); err != nil {
		t.Fatalf("ListOverdue: %v", err)
	}
}

func TestInvoicesGetDetail(t *testing.T) {
	clock := testClock()
	repo := inmemory.NewInMemoryInvoiceRepository(clock)
	accountID := shared.NewAccountID()
	contractID := shared.NewContractID()
	revisionOf := shared.NewInvoiceID()

	inv := newInvoiceFixture(t, repo, accountID, contractID, fixedNow,
		invoice.WithRevisionOf(revisionOf))

	r := NewInvoices(repo)
	detail, err := r.Get(context.Background(), inv.ID())
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if detail.Subtotal.IsZero() || detail.DiscountAmount.IsZero() || detail.TaxAmount.IsZero() {
		t.Errorf("amount breakdown should be populated: %+v", detail)
	}
	if detail.RevisionOf == nil || *detail.RevisionOf != revisionOf {
		t.Errorf("RevisionOf = %v, want %s", detail.RevisionOf, revisionOf)
	}
	if detail.PaidAt != nil {
		t.Error("PaidAt should be nil for unpaid invoice")
	}
}

func TestInvoicesGetNotFound(t *testing.T) {
	repo := inmemory.NewInMemoryInvoiceRepository(testClock())
	r := NewInvoices(repo)
	_, err := r.Get(context.Background(), shared.NewInvoiceID())
	if !errors.Is(err, port.ErrNotFound) {
		t.Fatalf("expected port.ErrNotFound, got %v", err)
	}
}

func TestInvoicesListByContractPaginates(t *testing.T) {
	clock := testClock()
	repo := inmemory.NewInMemoryInvoiceRepository(clock)
	accountID := shared.NewAccountID()
	contractID := shared.NewContractID()
	for i := range 3 {
		newInvoiceFixture(t, repo, accountID, contractID, fixedNow.Add(time.Duration(i)*time.Hour))
	}

	r := NewInvoices(repo)
	first, err := r.ListByContract(context.Background(), contractID, port.PageRequest{Limit: 2})
	if err != nil {
		t.Fatalf("ListByContract: %v", err)
	}
	if len(first.Items) != 2 || first.NextCursor == "" {
		t.Fatalf("expected 2 items + cursor, got %d, %q", len(first.Items), first.NextCursor)
	}
	second, err := r.ListByContract(context.Background(), contractID, port.PageRequest{Limit: 2, Cursor: first.NextCursor})
	if err != nil {
		t.Fatalf("second page: %v", err)
	}
	if len(second.Items) != 1 || second.NextCursor != "" {
		t.Fatalf("expected final page of 1, got %d, %q", len(second.Items), second.NextCursor)
	}
}
