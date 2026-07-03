package readmodel

import (
	"context"
	"sort"

	"github.com/contract-to-cash/console/port"
	"github.com/contract-to-cash/core/domain/invoice"
	"github.com/contract-to-cash/core/domain/shared"
)

// Invoices is the core-repository-backed port.InvoiceReader.
type Invoices struct {
	repo invoice.Repository
}

var _ port.InvoiceReader = (*Invoices)(nil)

func NewInvoices(repo invoice.Repository) *Invoices {
	return &Invoices{repo: repo}
}

func (r *Invoices) ListByAccount(ctx context.Context, id shared.AccountID, page port.PageRequest) (port.Page[port.InvoiceSummary], error) {
	invs, err := r.repo.FindByAccountID(ctx, id)
	if err != nil {
		return port.Page[port.InvoiceSummary]{}, err
	}
	return paginate(sortedInvoiceSummaries(invs), invoiceSummaryID, page), nil
}

func (r *Invoices) ListByContract(ctx context.Context, id shared.ContractID, page port.PageRequest) (port.Page[port.InvoiceSummary], error) {
	invs, err := r.repo.FindByContractID(ctx, id)
	if err != nil {
		return port.Page[port.InvoiceSummary]{}, err
	}
	return paginate(sortedInvoiceSummaries(invs), invoiceSummaryID, page), nil
}

func (r *Invoices) ListByStatus(ctx context.Context, status invoice.InvoiceStatus, page port.PageRequest) (port.Page[port.InvoiceSummary], error) {
	invs, err := r.repo.FindByStatus(ctx, status)
	if err != nil {
		return port.Page[port.InvoiceSummary]{}, err
	}
	return paginate(sortedInvoiceSummaries(invs), invoiceSummaryID, page), nil
}

func (r *Invoices) ListOverdue(ctx context.Context, page port.PageRequest) (port.Page[port.InvoiceSummary], error) {
	invs, err := r.repo.FindOverdue(ctx)
	if err != nil {
		return port.Page[port.InvoiceSummary]{}, err
	}
	return paginate(sortedInvoiceSummaries(invs), invoiceSummaryID, page), nil
}

func (r *Invoices) Get(ctx context.Context, id shared.InvoiceID) (*port.InvoiceDetail, error) {
	inv, err := r.repo.FindByID(ctx, id)
	if err != nil {
		return nil, notFound(err)
	}
	items := inv.LineItems()
	lineItems := make([]port.InvoiceLineItem, len(items))
	for i, li := range items {
		lineItems[i] = port.InvoiceLineItem{
			ID:          li.ID(),
			Description: li.Description(),
			Quantity:    li.Quantity(),
			UnitPrice:   li.UnitPrice(),
			Amount:      li.Amount(),
		}
	}
	return &port.InvoiceDetail{
		InvoiceSummary:    summarizeInvoice(inv),
		Subtotal:          inv.Subtotal(),
		DiscountAmount:    inv.DiscountAmount(),
		TaxAmount:         inv.TaxAmount(),
		AppliedBalance:    inv.AppliedBalance(),
		Balance:           inv.Balance(),
		PaidAt:            inv.PaidAt(),
		OriginalInvoiceID: inv.OriginalInvoiceID(),
		RevisionOf:        inv.RevisionOf(),
		VoidReason:        inv.VoidReason(),
		LineItems:         lineItems,
	}, nil
}

func summarizeInvoice(inv *invoice.Invoice) port.InvoiceSummary {
	return port.InvoiceSummary{
		ID:            inv.ID(),
		InvoiceNumber: inv.InvoiceNumber(),
		AccountID:     inv.AccountID(),
		ContractID:    inv.ContractID(),
		Status:        inv.Status(),
		Total:         inv.Total(),
		AmountDue:     inv.AmountDue(),
		PaidAmount:    inv.PaidAmount(),
		IssueDate:     inv.IssueDate(),
		DueDate:       inv.DueDate(),
		BillingPeriod: inv.BillingPeriod(),
	}
}

// sortedInvoiceSummaries orders newest issue date first, ID as tiebreaker.
func sortedInvoiceSummaries(invs []*invoice.Invoice) []port.InvoiceSummary {
	summaries := make([]port.InvoiceSummary, len(invs))
	for i, inv := range invs {
		summaries[i] = summarizeInvoice(inv)
	}
	sort.Slice(summaries, func(i, j int) bool {
		if !summaries[i].IssueDate.Equal(summaries[j].IssueDate) {
			return summaries[i].IssueDate.After(summaries[j].IssueDate)
		}
		return summaries[i].ID < summaries[j].ID
	})
	return summaries
}

func invoiceSummaryID(s port.InvoiceSummary) string { return s.ID.String() }
