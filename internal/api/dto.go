package api

import (
	"encoding/json"
	"time"

	"github.com/contract-to-cash/console/port"
	"github.com/contract-to-cash/core/domain/shared"
)

type dateRangeDTO struct {
	Start time.Time `json:"start"`
	End   time.Time `json:"end"`
}

func toDateRange(r shared.DateRange) *dateRangeDTO {
	if r.IsZero() {
		return nil
	}
	return &dateRangeDTO{Start: r.Start(), End: r.End()}
}

type pageDTO[T any] struct {
	Items      []T    `json:"items"`
	NextCursor string `json:"next_cursor,omitempty"`
}

func toPage[In, Out any](p port.Page[In], conv func(In) Out) pageDTO[Out] {
	out := pageDTO[Out]{Items: make([]Out, len(p.Items)), NextCursor: p.NextCursor}
	for i, it := range p.Items {
		out.Items[i] = conv(it)
	}
	return out
}

func toList[In, Out any](items []In, conv func(In) Out) pageDTO[Out] {
	out := pageDTO[Out]{Items: make([]Out, len(items))}
	for i, it := range items {
		out.Items[i] = conv(it)
	}
	return out
}

type customerDTO struct {
	AccountID  string            `json:"account_id"`
	Name       string            `json:"name"`
	Email      string            `json:"email"`
	Attributes map[string]string `json:"attributes,omitempty"`
}

func toCustomer(c port.Customer) customerDTO {
	return customerDTO{
		AccountID:  c.AccountID.String(),
		Name:       c.Name,
		Email:      c.Email,
		Attributes: c.Attributes,
	}
}

type accountProfileDTO struct {
	AccountID string       `json:"account_id"`
	Customer  *customerDTO `json:"customer,omitempty"`
}

type contractSummaryDTO struct {
	ID            string        `json:"id"`
	AccountID     string        `json:"account_id"`
	Status        string        `json:"status"`
	ContractType  string        `json:"contract_type"`
	Price         moneyDTO      `json:"price"`
	PriceID       string        `json:"price_id"`
	Interval      string        `json:"interval"`
	CurrentPeriod *dateRangeDTO `json:"current_period,omitempty"`
	AutoRenew     bool          `json:"auto_renew"`
	CreatedAt     time.Time     `json:"created_at"`
	UpdatedAt     time.Time     `json:"updated_at"`
}

func toContractSummary(s port.ContractSummary) contractSummaryDTO {
	return contractSummaryDTO{
		ID:            s.ID.String(),
		AccountID:     s.AccountID.String(),
		Status:        string(s.Status),
		ContractType:  string(s.ContractType),
		Price:         toMoney(s.Price),
		PriceID:       s.PriceID.String(),
		Interval:      s.Interval,
		CurrentPeriod: toDateRange(s.CurrentPeriod),
		AutoRenew:     s.AutoRenew,
		CreatedAt:     s.CreatedAt,
		UpdatedAt:     s.UpdatedAt,
	}
}

type contractDetailDTO struct {
	contractSummaryDTO
	BasePrice         moneyDTO   `json:"base_price"`
	TrialEndDate      *time.Time `json:"trial_end_date,omitempty"`
	CancelAtPeriodEnd bool       `json:"cancel_at_period_end"`
	PendingPriceID    *string    `json:"pending_price_id,omitempty"`
	PaymentMethodID   *string    `json:"payment_method_id,omitempty"`
	SuspendedAt       *time.Time `json:"suspended_at,omitempty"`
	SuspensionReason  string     `json:"suspension_reason,omitempty"`
	Version           int        `json:"version"`
}

func toContractDetail(d *port.ContractDetail) contractDetailDTO {
	dto := contractDetailDTO{
		contractSummaryDTO: toContractSummary(d.ContractSummary),
		BasePrice:          toMoney(d.BasePrice),
		TrialEndDate:       d.TrialEndDate,
		CancelAtPeriodEnd:  d.CancelAtPeriodEnd,
		PaymentMethodID:    d.PaymentMethodID,
		SuspendedAt:        d.SuspendedAt,
		SuspensionReason:   d.SuspensionReason,
		Version:            d.Version,
	}
	if d.PendingPriceID != nil {
		s := d.PendingPriceID.String()
		dto.PendingPriceID = &s
	}
	return dto
}

type timelineEntryDTO struct {
	EventType  string          `json:"event_type"`
	OccurredAt time.Time       `json:"occurred_at"`
	UserID     string          `json:"user_id"`
	Data       json.RawMessage `json:"data"`
}

func toTimelineEntry(e port.TimelineEntry) timelineEntryDTO {
	return timelineEntryDTO{
		EventType:  e.EventType,
		OccurredAt: e.OccurredAt,
		UserID:     e.UserID,
		Data:       e.Data,
	}
}

type invoiceSummaryDTO struct {
	ID            string        `json:"id"`
	InvoiceNumber string        `json:"invoice_number,omitempty"`
	AccountID     string        `json:"account_id"`
	ContractID    string        `json:"contract_id"`
	Status        string        `json:"status"`
	Total         moneyDTO      `json:"total"`
	AmountDue     moneyDTO      `json:"amount_due"`
	PaidAmount    moneyDTO      `json:"paid_amount"`
	IssueDate     time.Time     `json:"issue_date"`
	DueDate       time.Time     `json:"due_date"`
	BillingPeriod *dateRangeDTO `json:"billing_period,omitempty"`
}

func toInvoiceSummary(s port.InvoiceSummary) invoiceSummaryDTO {
	return invoiceSummaryDTO{
		ID:            s.ID.String(),
		InvoiceNumber: s.InvoiceNumber,
		AccountID:     s.AccountID.String(),
		ContractID:    s.ContractID.String(),
		Status:        string(s.Status),
		Total:         toMoney(s.Total),
		AmountDue:     toMoney(s.AmountDue),
		PaidAmount:    toMoney(s.PaidAmount),
		IssueDate:     s.IssueDate,
		DueDate:       s.DueDate,
		BillingPeriod: toDateRange(s.BillingPeriod),
	}
}

type invoiceLineItemDTO struct {
	ID          string   `json:"id"`
	Description string   `json:"description"`
	Quantity    int64    `json:"quantity"`
	UnitPrice   moneyDTO `json:"unit_price"`
	Amount      moneyDTO `json:"amount"`
}

type invoiceDetailDTO struct {
	invoiceSummaryDTO
	Subtotal          moneyDTO             `json:"subtotal"`
	DiscountAmount    moneyDTO             `json:"discount_amount"`
	TaxAmount         moneyDTO             `json:"tax_amount"`
	AppliedBalance    moneyDTO             `json:"applied_balance"`
	Balance           moneyDTO             `json:"balance"`
	PaidAt            *time.Time           `json:"paid_at,omitempty"`
	OriginalInvoiceID *string              `json:"original_invoice_id,omitempty"`
	RevisionOf        *string              `json:"revision_of,omitempty"`
	VoidReason        string               `json:"void_reason,omitempty"`
	LineItems         []invoiceLineItemDTO `json:"line_items"`
}

func toInvoiceDetail(d *port.InvoiceDetail) invoiceDetailDTO {
	lineItems := make([]invoiceLineItemDTO, len(d.LineItems))
	for i, li := range d.LineItems {
		lineItems[i] = invoiceLineItemDTO{
			ID:          li.ID,
			Description: li.Description,
			Quantity:    li.Quantity,
			UnitPrice:   toMoney(li.UnitPrice),
			Amount:      toMoney(li.Amount),
		}
	}
	dto := invoiceDetailDTO{
		invoiceSummaryDTO: toInvoiceSummary(d.InvoiceSummary),
		Subtotal:          toMoney(d.Subtotal),
		DiscountAmount:    toMoney(d.DiscountAmount),
		TaxAmount:         toMoney(d.TaxAmount),
		AppliedBalance:    toMoney(d.AppliedBalance),
		Balance:           toMoney(d.Balance),
		PaidAt:            d.PaidAt,
		VoidReason:        d.VoidReason,
		LineItems:         lineItems,
	}
	if d.OriginalInvoiceID != nil {
		s := d.OriginalInvoiceID.String()
		dto.OriginalInvoiceID = &s
	}
	if d.RevisionOf != nil {
		s := d.RevisionOf.String()
		dto.RevisionOf = &s
	}
	return dto
}

type paymentSummaryDTO struct {
	ID             string    `json:"id"`
	InvoiceID      string    `json:"invoice_id"`
	Amount         moneyDTO  `json:"amount"`
	Method         string    `json:"method"`
	Status         string    `json:"status"`
	RefundedAmount moneyDTO  `json:"refunded_amount"`
	FailureReason  *string   `json:"failure_reason,omitempty"`
	ProcessedAt    time.Time `json:"processed_at"`
}

func toPaymentSummary(s port.PaymentSummary) paymentSummaryDTO {
	return paymentSummaryDTO{
		ID:             s.ID.String(),
		InvoiceID:      s.InvoiceID.String(),
		Amount:         toMoney(s.Amount),
		Method:         string(s.Method),
		Status:         string(s.Status),
		RefundedAmount: toMoney(s.RefundedAmount),
		FailureReason:  s.FailureReason,
		ProcessedAt:    s.ProcessedAt,
	}
}

type balanceEntryDTO struct {
	ID              string     `json:"id"`
	OriginalAmount  moneyDTO   `json:"original_amount"`
	RemainingAmount moneyDTO   `json:"remaining_amount"`
	Reason          string     `json:"reason"`
	ExpiresAt       *time.Time `json:"expires_at,omitempty"`
	CreatedAt       time.Time  `json:"created_at"`
	Expired         bool       `json:"expired"`
	FullyConsumed   bool       `json:"fully_consumed"`
}

type balanceSummaryDTO struct {
	AccountID string            `json:"account_id"`
	Currency  string            `json:"currency"`
	Available moneyDTO          `json:"available"`
	Entries   []balanceEntryDTO `json:"entries"`
}

func toBalanceSummary(s *port.BalanceSummary) balanceSummaryDTO {
	entries := make([]balanceEntryDTO, len(s.Entries))
	for i, e := range s.Entries {
		entries[i] = balanceEntryDTO{
			ID:              e.ID.String(),
			OriginalAmount:  toMoney(e.OriginalAmount),
			RemainingAmount: toMoney(e.RemainingAmount),
			Reason:          string(e.Reason),
			ExpiresAt:       e.ExpiresAt,
			CreatedAt:       e.CreatedAt,
			Expired:         e.Expired,
			FullyConsumed:   e.FullyConsumed,
		}
	}
	return balanceSummaryDTO{
		AccountID: s.AccountID.String(),
		Currency:  string(s.Currency),
		Available: toMoney(s.Available),
		Entries:   entries,
	}
}
