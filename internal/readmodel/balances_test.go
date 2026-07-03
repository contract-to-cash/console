package readmodel

import (
	"context"
	"testing"

	"github.com/contract-to-cash/core/domain/balance"
	"github.com/contract-to-cash/core/domain/shared"
	"github.com/contract-to-cash/core/infrastructure/inmemory"
)

func TestBalancesSummary(t *testing.T) {
	clock := testClock()
	repo := inmemory.NewInMemoryBalanceRepository(clock)
	accountID := shared.NewAccountID()

	entry := balance.NewBalanceEntry(accountID, yen(500), balance.BalanceReasonProration, fixedNow)
	if err := repo.Save(context.Background(), entry); err != nil {
		t.Fatalf("save entry: %v", err)
	}
	expiresAt := fixedNow.AddDate(0, 0, -1) // already expired
	expired := balance.NewBalanceEntry(accountID, yen(300), balance.BalanceReasonGoodwill, fixedNow.AddDate(0, -1, 0))
	expired.SetExpiresAt(&expiresAt)
	if err := repo.Save(context.Background(), expired); err != nil {
		t.Fatalf("save expired entry: %v", err)
	}

	r := NewBalances(repo, clock)
	sum, err := r.Summary(context.Background(), accountID, shared.CurrencyJPY)
	if err != nil {
		t.Fatalf("Summary: %v", err)
	}
	if sum.AccountID != accountID || sum.Currency != shared.CurrencyJPY {
		t.Errorf("unexpected scope: %+v", sum)
	}
	if len(sum.Entries) != 2 {
		t.Fatalf("expected 2 entries, got %d", len(sum.Entries))
	}
	var expiredSeen bool
	for _, e := range sum.Entries {
		if e.ID == expired.ID() {
			expiredSeen = true
			if !e.Expired {
				t.Error("entry past its ExpiresAt should be marked Expired")
			}
		}
	}
	if !expiredSeen {
		t.Error("expired entry missing from summary")
	}
	// Available balance comes from the repository's GetBalance.
	if sum.Available.Currency() != shared.CurrencyJPY {
		t.Errorf("Available currency = %s, want JPY", sum.Available.Currency())
	}
}

func TestBalancesSummaryEmptyAccount(t *testing.T) {
	clock := testClock()
	repo := inmemory.NewInMemoryBalanceRepository(clock)
	r := NewBalances(repo, clock)
	sum, err := r.Summary(context.Background(), shared.NewAccountID(), shared.CurrencyJPY)
	if err != nil {
		t.Fatalf("Summary on empty account: %v", err)
	}
	if len(sum.Entries) != 0 {
		t.Fatalf("expected no entries, got %d", len(sum.Entries))
	}
	if !sum.Available.IsZero() {
		t.Errorf("Available = %v, want zero", sum.Available)
	}
}
