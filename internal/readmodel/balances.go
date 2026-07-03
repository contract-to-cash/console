package readmodel

import (
	"context"
	"sort"

	"github.com/contract-to-cash/console/port"
	"github.com/contract-to-cash/core/domain/balance"
	"github.com/contract-to-cash/core/domain/shared"
)

// Balances is the core-repository-backed port.BalanceReader.
type Balances struct {
	repo  balance.Repository
	clock shared.Clock
}

var _ port.BalanceReader = (*Balances)(nil)

func NewBalances(repo balance.Repository, clock shared.Clock) *Balances {
	return &Balances{repo: repo, clock: clock}
}

func (r *Balances) Summary(ctx context.Context, id shared.AccountID, currency shared.Currency) (*port.BalanceSummary, error) {
	available, err := r.repo.GetBalance(ctx, id, currency)
	if err != nil {
		return nil, err
	}
	entries, err := r.repo.FindByAccountID(ctx, id, currency)
	if err != nil {
		return nil, err
	}
	now := r.clock.Now()
	summaries := make([]port.BalanceEntrySummary, len(entries))
	for i, e := range entries {
		summaries[i] = port.BalanceEntrySummary{
			ID:              e.ID(),
			OriginalAmount:  e.OriginalAmount(),
			RemainingAmount: e.RemainingAmount(),
			Reason:          e.Reason(),
			ExpiresAt:       e.ExpiresAt(),
			CreatedAt:       e.CreatedAt(),
			Expired:         e.IsExpired(now),
			FullyConsumed:   e.IsFullyConsumed(),
		}
	}
	// Oldest first: mirrors FIFO consumption order.
	sort.Slice(summaries, func(i, j int) bool {
		if !summaries[i].CreatedAt.Equal(summaries[j].CreatedAt) {
			return summaries[i].CreatedAt.Before(summaries[j].CreatedAt)
		}
		return summaries[i].ID < summaries[j].ID
	})
	return &port.BalanceSummary{
		AccountID: id,
		Currency:  currency,
		Available: available,
		Entries:   summaries,
	}, nil
}
