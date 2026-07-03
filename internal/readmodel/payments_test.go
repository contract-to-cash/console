package readmodel

import (
	"context"
	"testing"

	"github.com/contract-to-cash/console/port"
	"github.com/contract-to-cash/core/domain/payment"
	"github.com/contract-to-cash/core/domain/shared"
	"github.com/contract-to-cash/core/infrastructure/inmemory"
)

func TestPaymentsListByInvoice(t *testing.T) {
	clock := testClock()
	invRepo := inmemory.NewInMemoryInvoiceRepository(clock)
	payRepo := inmemory.NewInMemoryPaymentRepository()
	accountID := shared.NewAccountID()
	inv := newInvoiceFixture(t, invRepo, accountID, shared.NewContractID(), fixedNow)

	p := payment.NewPayment(shared.NewPaymentID(), inv.ID(), yen(990), payment.PaymentMethodCreditCard, "gw-tx-1", fixedNow)
	if err := payRepo.Save(context.Background(), p); err != nil {
		t.Fatalf("save payment: %v", err)
	}

	r := NewPayments(payRepo, invRepo)
	got, err := r.ListByInvoice(context.Background(), inv.ID())
	if err != nil {
		t.Fatalf("ListByInvoice: %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("expected 1 payment, got %d", len(got))
	}
	if got[0].ID != p.ID() || got[0].InvoiceID != inv.ID() {
		t.Errorf("unexpected payment: %+v", got[0])
	}
	if got[0].Status != payment.PaymentStatusPending {
		t.Errorf("Status = %s, want pending", got[0].Status)
	}
	if got[0].Method != payment.PaymentMethodCreditCard {
		t.Errorf("Method = %s, want credit card", got[0].Method)
	}
}

// ListByAccount is composed: account -> invoices -> payments per invoice,
// because core's payment repository has no account-scoped lookup.
func TestPaymentsListByAccountComposesAcrossInvoices(t *testing.T) {
	clock := testClock()
	invRepo := inmemory.NewInMemoryInvoiceRepository(clock)
	payRepo := inmemory.NewInMemoryPaymentRepository()
	accountID := shared.NewAccountID()
	contractID := shared.NewContractID()

	inv1 := newInvoiceFixture(t, invRepo, accountID, contractID, fixedNow.AddDate(0, -1, 0))
	inv2 := newInvoiceFixture(t, invRepo, accountID, contractID, fixedNow)
	otherInv := newInvoiceFixture(t, invRepo, shared.NewAccountID(), shared.NewContractID(), fixedNow)

	older := payment.NewPayment(shared.NewPaymentID(), inv1.ID(), yen(990), payment.PaymentMethodCreditCard, "gw-1", fixedNow.AddDate(0, -1, 0))
	newer := payment.NewPayment(shared.NewPaymentID(), inv2.ID(), yen(990), payment.PaymentMethodBankTransfer, "gw-2", fixedNow)
	foreign := payment.NewPayment(shared.NewPaymentID(), otherInv.ID(), yen(990), payment.PaymentMethodCreditCard, "gw-3", fixedNow)
	for _, p := range []*payment.Payment{older, newer, foreign} {
		if err := payRepo.Save(context.Background(), p); err != nil {
			t.Fatalf("save payment: %v", err)
		}
	}

	r := NewPayments(payRepo, invRepo)
	page, err := r.ListByAccount(context.Background(), accountID, port.PageRequest{})
	if err != nil {
		t.Fatalf("ListByAccount: %v", err)
	}
	if len(page.Items) != 2 {
		t.Fatalf("expected 2 payments for account, got %d", len(page.Items))
	}
	// Newest first.
	if page.Items[0].ID != newer.ID() || page.Items[1].ID != older.ID() {
		t.Errorf("expected newest-first, got %s then %s", page.Items[0].ID, page.Items[1].ID)
	}
}
