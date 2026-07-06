package readmodel

import (
	"context"
	"errors"
	"testing"

	"github.com/contract-to-cash/console/port"
	"github.com/contract-to-cash/core/domain/contract"
	"github.com/contract-to-cash/core/domain/pricing"
	"github.com/contract-to-cash/core/domain/shared"
)

func TestContractsListByAccount(t *testing.T) {
	store, repo, clock := newContractStack(t)
	accountID := shared.NewAccountID()
	otherID := shared.NewAccountID()
	agg := newContractFixture(t, repo, clock, accountID)
	newContractFixture(t, repo, clock, otherID)

	r := NewContracts(repo, store, clock)
	page, err := r.ListByAccount(context.Background(), accountID, port.PageRequest{})
	if err != nil {
		t.Fatalf("ListByAccount: %v", err)
	}
	if len(page.Items) != 1 {
		t.Fatalf("expected 1 contract, got %d", len(page.Items))
	}
	got := page.Items[0]
	if got.ID != agg.ContractID() {
		t.Errorf("ID = %s, want %s", got.ID, agg.ContractID())
	}
	if got.AccountID != accountID {
		t.Errorf("AccountID = %s, want %s", got.AccountID, accountID)
	}
	if got.Status != contract.ContractStatusActive {
		t.Errorf("Status = %s, want active", got.Status)
	}
	if got.ContractType != contract.ContractTypeSubscription {
		t.Errorf("ContractType = %s, want subscription", got.ContractType)
	}
	if !got.Price.GreaterThan(shared.Zero(shared.CurrencyJPY)) {
		t.Errorf("Price should be positive, got %v", got.Price)
	}
	if got.Interval != pricing.Monthly().String() {
		t.Errorf("Interval = %q, want %q", got.Interval, pricing.Monthly().String())
	}
	if !got.AutoRenew {
		t.Error("AutoRenew should be true")
	}
}

func TestContractsListByAccountPaginates(t *testing.T) {
	store, repo, clock := newContractStack(t)
	accountID := shared.NewAccountID()
	for range 3 {
		newContractFixture(t, repo, clock, accountID)
	}

	r := NewContracts(repo, store, clock)
	first, err := r.ListByAccount(context.Background(), accountID, port.PageRequest{Limit: 2})
	if err != nil {
		t.Fatalf("first page: %v", err)
	}
	if len(first.Items) != 2 || first.NextCursor == "" {
		t.Fatalf("expected 2 items + cursor, got %d items cursor %q", len(first.Items), first.NextCursor)
	}
	second, err := r.ListByAccount(context.Background(), accountID, port.PageRequest{Limit: 2, Cursor: first.NextCursor})
	if err != nil {
		t.Fatalf("second page: %v", err)
	}
	if len(second.Items) != 1 || second.NextCursor != "" {
		t.Fatalf("expected 1 item + no cursor, got %d items cursor %q", len(second.Items), second.NextCursor)
	}
	seen := map[shared.ContractID]bool{}
	for _, it := range append(first.Items, second.Items...) {
		if seen[it.ID] {
			t.Fatalf("duplicate contract %s across pages", it.ID)
		}
		seen[it.ID] = true
	}
}

func TestContractsGet(t *testing.T) {
	store, repo, clock := newContractStack(t)
	accountID := shared.NewAccountID()
	agg := newContractFixture(t, repo, clock, accountID)

	r := NewContracts(repo, store, clock)
	detail, err := r.Get(context.Background(), agg.ContractID())
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if detail.ID != agg.ContractID() || detail.Status != contract.ContractStatusActive {
		t.Errorf("unexpected detail: %+v", detail.ContractSummary)
	}
	if detail.Version == 0 {
		t.Error("Version should be > 0 after create+activate")
	}
	if detail.TrialEndDate != nil {
		t.Error("TrialEndDate should be nil for non-trial contract")
	}
}

func TestContractsGetNotFound(t *testing.T) {
	store, repo, clock := newContractStack(t)
	r := NewContracts(repo, store, clock)
	_, err := r.Get(context.Background(), shared.NewContractID())
	if !errors.Is(err, port.ErrNotFound) {
		t.Fatalf("expected port.ErrNotFound, got %v", err)
	}
}

func TestContractsHistory(t *testing.T) {
	store, repo, clock := newContractStack(t)
	accountID := shared.NewAccountID()
	agg := newContractFixture(t, repo, clock, accountID)

	r := NewContracts(repo, store, clock)
	entries, err := r.History(context.Background(), agg.ContractID())
	if err != nil {
		t.Fatalf("History: %v", err)
	}
	if len(entries) != 2 {
		t.Fatalf("expected 2 timeline entries (created, activated), got %d", len(entries))
	}
	if entries[0].EventType != "contract.created" {
		t.Errorf("first event = %q, want contract.created", entries[0].EventType)
	}
	if entries[1].EventType != "contract.activated" {
		t.Errorf("second event = %q, want contract.activated", entries[1].EventType)
	}
	if entries[0].UserID != "tester" {
		t.Errorf("UserID = %q, want tester", entries[0].UserID)
	}
}

func TestContractsHistoryUnavailableWithoutEventStore(t *testing.T) {
	_, repo, clock := newContractStack(t)
	r := NewContracts(repo, nil, clock)
	_, err := r.History(context.Background(), shared.NewContractID())
	if !errors.Is(err, port.ErrTimelineUnavailable) {
		t.Fatalf("expected ErrTimelineUnavailable, got %v", err)
	}
}

// TestContractsHistoryNotFound verifies that requesting the timeline of an
// unknown contract reports ErrNotFound rather than an empty timeline, so
// /timeline and /contracts/{id} agree (issue #12 item 1). The temporal query
// returns an empty slice for an unknown stream; History must map that to 404.
func TestContractsHistoryNotFound(t *testing.T) {
	store, repo, clock := newContractStack(t)
	r := NewContracts(repo, store, clock)
	_, err := r.History(context.Background(), shared.NewContractID())
	if !errors.Is(err, port.ErrNotFound) {
		t.Fatalf("expected port.ErrNotFound for unknown contract timeline, got %v", err)
	}
}

func TestContractsListDueForRenewal(t *testing.T) {
	store, repo, clock := newContractStack(t)
	accountID := shared.NewAccountID()
	agg := newContractFixture(t, repo, clock, accountID)

	r := NewContracts(repo, store, clock)
	// Far-future asOf: the active auto-renew contract's current period has
	// certainly ended by then.
	due, err := r.ListDueForRenewal(context.Background(), fixedNow.AddDate(1, 0, 0))
	if err != nil {
		t.Fatalf("ListDueForRenewal: %v", err)
	}
	found := false
	for _, c := range due {
		if c.ID == agg.ContractID() {
			found = true
		}
	}
	if !found {
		t.Errorf("expected contract %s in due-for-renewal list", agg.ContractID())
	}
}
