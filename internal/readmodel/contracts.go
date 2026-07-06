package readmodel

import (
	"context"
	"sort"
	"time"

	"github.com/contract-to-cash/console/port"
	"github.com/contract-to-cash/core/application/query"
	"github.com/contract-to-cash/core/domain/contract"
	"github.com/contract-to-cash/core/domain/shared"
	"github.com/contract-to-cash/core/eventstore"
)

// Contracts is the core-repository-backed port.ContractReader.
type Contracts struct {
	repo     contract.Repository
	temporal *query.TemporalQueryService // nil when no event store was provided
}

var _ port.ContractReader = (*Contracts)(nil)

// NewContracts builds a ContractReader. events may be nil, in which case
// History returns port.ErrTimelineUnavailable.
func NewContracts(repo contract.Repository, events eventstore.Store, clock shared.Clock) *Contracts {
	c := &Contracts{repo: repo}
	if events != nil {
		c.temporal = query.NewTemporalQueryService(events, clock)
	}
	return c
}

func (c *Contracts) ListByAccount(ctx context.Context, id shared.AccountID, page port.PageRequest) (port.Page[port.ContractSummary], error) {
	aggs, err := c.repo.FindByAccountID(ctx, id)
	if err != nil {
		return port.Page[port.ContractSummary]{}, err
	}
	return paginate(sortedSummaries(aggs), contractSummaryID, page), nil
}

func (c *Contracts) Get(ctx context.Context, id shared.ContractID) (*port.ContractDetail, error) {
	agg, err := c.repo.FindByID(ctx, id)
	if err != nil {
		return nil, notFound(err)
	}
	detail := &port.ContractDetail{
		ContractSummary:   summarize(agg),
		BasePrice:         agg.BasePrice(),
		CancelAtPeriodEnd: agg.CancelAtPeriodEnd(),
		PendingPriceID:    agg.PendingPriceID(),
		PaymentMethodID:   agg.PaymentMethodID(),
		Version:           agg.Version(),
	}
	if trial := agg.TrialConfig(); trial != nil {
		end := trial.TrialEndDate
		detail.TrialEndDate = &end
	}
	if susp := agg.SuspensionConfig(); susp != nil {
		at := susp.SuspendedAt
		detail.SuspendedAt = &at
		detail.SuspensionReason = susp.Reason
	}
	return detail, nil
}

func (c *Contracts) History(ctx context.Context, id shared.ContractID) ([]port.TimelineEntry, error) {
	if c.temporal == nil {
		return nil, port.ErrTimelineUnavailable
	}
	history, err := c.temporal.GetContractHistory(ctx, id)
	if err != nil {
		return nil, notFound(err)
	}
	if len(history) == 0 {
		// The temporal query returns an empty slice (not an error) for an
		// unknown stream, which would make /timeline answer 200 [] for a bogus
		// contract ID while /contracts/{id} answers 404. An event-sourced
		// contract always has at least a created event, so an empty history
		// means no such contract; confirm via the repository and surface the
		// not-found so both endpoints agree.
		if _, ferr := c.repo.FindByID(ctx, id); ferr != nil {
			return nil, notFound(ferr)
		}
	}
	entries := make([]port.TimelineEntry, len(history))
	for i, h := range history {
		entries[i] = port.TimelineEntry{
			EventType:  h.EventType,
			OccurredAt: h.OccurredAt,
			UserID:     h.UserID,
			Data:       h.Data,
		}
	}
	return entries, nil
}

func (c *Contracts) ListDueForRenewal(ctx context.Context, asOf time.Time) ([]port.ContractSummary, error) {
	aggs, err := c.repo.FindDueForRenewal(ctx, asOf)
	if err != nil {
		return nil, err
	}
	return sortedSummaries(aggs), nil
}

func (c *Contracts) ListTrialsEndingSoon(ctx context.Context, before time.Time) ([]port.ContractSummary, error) {
	aggs, err := c.repo.FindTrialsEndingSoon(ctx, before)
	if err != nil {
		return nil, err
	}
	return sortedSummaries(aggs), nil
}

func summarize(a *contract.ContractAggregate) port.ContractSummary {
	return port.ContractSummary{
		ID:            a.ContractID(),
		AccountID:     a.AccountID(),
		Status:        a.Status(),
		ContractType:  a.GetContractType(),
		Price:         a.Price(),
		PriceID:       a.PriceID(),
		Interval:      a.GetInterval().String(),
		CurrentPeriod: a.CurrentPeriod(),
		AutoRenew:     a.AutoRenew(),
		CreatedAt:     a.CreatedAt(),
		UpdatedAt:     a.UpdatedAt(),
	}
}

// sortedSummaries maps aggregates to summaries ordered newest-created first
// (ID as tiebreaker for a stable pagination order under equal timestamps).
func sortedSummaries(aggs []*contract.ContractAggregate) []port.ContractSummary {
	summaries := make([]port.ContractSummary, len(aggs))
	for i, a := range aggs {
		summaries[i] = summarize(a)
	}
	sort.Slice(summaries, func(i, j int) bool {
		if !summaries[i].CreatedAt.Equal(summaries[j].CreatedAt) {
			return summaries[i].CreatedAt.After(summaries[j].CreatedAt)
		}
		return summaries[i].ID < summaries[j].ID
	})
	return summaries
}

func contractSummaryID(s port.ContractSummary) string { return s.ID.String() }
