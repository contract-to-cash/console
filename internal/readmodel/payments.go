package readmodel

import (
	"context"
	"sort"

	"github.com/contract-to-cash/console/port"
	"github.com/contract-to-cash/core/domain/invoice"
	"github.com/contract-to-cash/core/domain/payment"
	"github.com/contract-to-cash/core/domain/shared"
)

// Payments is the core-repository-backed port.PaymentReader.
//
// Core's payment repository is keyed by invoice only, so account-scoped
// listing walks the account's invoices and collects their payments. This is
// O(invoices) repository calls per request — acceptable for strategy A's
// small/medium scale, and the reason SQL-backed readers exist for larger
// installations.
type Payments struct {
	payments payment.Repository
	invoices invoice.Repository
}

var _ port.PaymentReader = (*Payments)(nil)

func NewPayments(payments payment.Repository, invoices invoice.Repository) *Payments {
	return &Payments{payments: payments, invoices: invoices}
}

func (r *Payments) ListByAccount(ctx context.Context, id shared.AccountID, page port.PageRequest) (port.Page[port.PaymentSummary], error) {
	invs, err := r.invoices.FindByAccountID(ctx, id)
	if err != nil {
		return port.Page[port.PaymentSummary]{}, err
	}
	var all []port.PaymentSummary
	for _, inv := range invs {
		pays, err := r.payments.FindByInvoiceID(ctx, inv.ID())
		if err != nil {
			return port.Page[port.PaymentSummary]{}, err
		}
		for _, p := range pays {
			all = append(all, summarizePayment(p))
		}
	}
	sortPaymentSummaries(all)
	return paginate(all, paymentSummaryID, page), nil
}

func (r *Payments) ListByInvoice(ctx context.Context, id shared.InvoiceID) ([]port.PaymentSummary, error) {
	pays, err := r.payments.FindByInvoiceID(ctx, id)
	if err != nil {
		return nil, err
	}
	summaries := make([]port.PaymentSummary, len(pays))
	for i, p := range pays {
		summaries[i] = summarizePayment(p)
	}
	sortPaymentSummaries(summaries)
	return summaries, nil
}

func summarizePayment(p *payment.Payment) port.PaymentSummary {
	return port.PaymentSummary{
		ID:             p.ID(),
		InvoiceID:      p.InvoiceID(),
		Amount:         p.Amount(),
		Method:         p.Method(),
		Status:         p.Status(),
		RefundedAmount: p.RefundedAmount(),
		FailureReason:  p.FailureReason(),
		ProcessedAt:    p.ProcessedAt(),
	}
}

// sortPaymentSummaries orders newest first, ID as tiebreaker.
func sortPaymentSummaries(s []port.PaymentSummary) {
	sort.Slice(s, func(i, j int) bool {
		if !s[i].ProcessedAt.Equal(s[j].ProcessedAt) {
			return s[i].ProcessedAt.After(s[j].ProcessedAt)
		}
		return s[i].ID < s[j].ID
	})
}

func paymentSummaryID(s port.PaymentSummary) string { return s.ID.String() }
