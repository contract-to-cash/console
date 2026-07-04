// Command embed-demo runs the console against core's in-memory
// infrastructure with a little seeded data — the same wiring pattern as
// core's examples, plus the two console-specific lines at the bottom of
// main. Run it and open http://localhost:8686 (search for "alice").
package main

import (
	"context"
	"fmt"
	"log"
	"log/slog"
	"math/big"
	"net/http"
	"os"
	"strings"

	"github.com/contract-to-cash/console"
	"github.com/contract-to-cash/console/port"
	"github.com/contract-to-cash/core/domain/balance"
	"github.com/contract-to-cash/core/domain/contract"
	"github.com/contract-to-cash/core/domain/invoice"
	"github.com/contract-to-cash/core/domain/payment"
	"github.com/contract-to-cash/core/domain/pricing"
	"github.com/contract-to-cash/core/domain/shared"
	"github.com/contract-to-cash/core/eventstore"
	"github.com/contract-to-cash/core/infrastructure/inmemory"
)

// envResolver is a stand-in for a real IdentityResolver: it trusts the
// DEMO_USER env var (default "demo-admin@example.com"). In production the
// resolver reads your SSO session or the headers set by an OIDC proxy — see
// docs/guides/authentication.md.
type envResolver struct{}

func (envResolver) Resolve(*http.Request) (*port.Identity, error) {
	user := os.Getenv("DEMO_USER")
	if user == "" {
		user = "demo-admin@example.com"
	}
	return &port.Identity{UserID: user, Name: user, Email: user}, nil
}

// sliceDirectory is a minimal port.CustomerDirectory over a fixed slice —
// in a real service this would query your user database.
type sliceDirectory struct {
	customers []port.Customer
}

func (d *sliceDirectory) Search(_ context.Context, query string, _ port.PageRequest) (port.Page[port.Customer], error) {
	q := strings.ToLower(query)
	var hits []port.Customer
	for _, c := range d.customers {
		if strings.Contains(strings.ToLower(c.Name), q) ||
			strings.Contains(strings.ToLower(c.Email), q) ||
			strings.Contains(strings.ToLower(c.AccountID.String()), q) {
			hits = append(hits, c)
		}
	}
	return port.Page[port.Customer]{Items: hits}, nil
}

func (d *sliceDirectory) Get(_ context.Context, id shared.AccountID) (*port.Customer, error) {
	for _, c := range d.customers {
		if c.AccountID == id {
			return &c, nil
		}
	}
	return nil, nil
}

func yen(n int64) shared.Money {
	return shared.NewMoney(big.NewRat(n, 1), shared.CurrencyJPY)
}

// demoCommands is a reference host implementation of the console command
// ports. A real service would run these inside its own application services
// (transactions, plugin-hook firing, business checks); the essentials shown
// here are: load → state transition with the operator in the event metadata
// → save.
type demoCommands struct {
	contracts *inmemory.InMemoryContractRepository
	invoices  *inmemory.InMemoryInvoiceRepository
	balances  *inmemory.InMemoryBalanceRepository
	clock     shared.Clock
}

func (d *demoCommands) metaFor(operator port.Identity) eventstore.EventMetadata {
	return eventstore.EventMetadata{UserID: operator.UserID}
}

func (d *demoCommands) Suspend(ctx context.Context, operator port.Identity, id shared.ContractID, in port.SuspendContractInput) error {
	agg, err := d.contracts.FindByID(ctx, id)
	if err != nil {
		return err
	}
	behavior := in.BillingBehavior
	if behavior == "" {
		behavior = contract.SuspensionBillingSkip
	}
	if err := agg.Suspend(contract.SuspensionConfiguration{
		SuspendedAt:     d.clock.Now(),
		ResumeDate:      in.ResumeDate,
		BillingBehavior: behavior,
		ExtendContract:  in.ExtendContract,
		Reason:          in.Reason,
	}, d.metaFor(operator)); err != nil {
		return err
	}
	// A real host fires registry.GetOnContractSuspendHooks() here.
	return d.contracts.Save(ctx, agg)
}

func (d *demoCommands) Resume(ctx context.Context, operator port.Identity, id shared.ContractID) error {
	agg, err := d.contracts.FindByID(ctx, id)
	if err != nil {
		return err
	}
	if err := agg.Resume(d.metaFor(operator)); err != nil {
		return err
	}
	return d.contracts.Save(ctx, agg)
}

func (d *demoCommands) Cancel(ctx context.Context, operator port.Identity, id shared.ContractID, reason string) error {
	agg, err := d.contracts.FindByID(ctx, id)
	if err != nil {
		return err
	}
	if err := agg.Cancel(reason, d.metaFor(operator)); err != nil {
		return err
	}
	return d.contracts.Save(ctx, agg)
}

func (d *demoCommands) Finalize(ctx context.Context, _ port.Identity, id shared.InvoiceID) error {
	inv, err := d.invoices.FindByID(ctx, id)
	if err != nil {
		return err
	}
	if err := inv.Finalize(); err != nil {
		return err
	}
	return d.invoices.Save(ctx, inv)
}

func (d *demoCommands) Void(ctx context.Context, _ port.Identity, id shared.InvoiceID, reason string) error {
	inv, err := d.invoices.FindByID(ctx, id)
	if err != nil {
		return err
	}
	if err := inv.VoidWithReason(reason); err != nil {
		return err
	}
	return d.invoices.Save(ctx, inv)
}

func (d *demoCommands) GrantCredit(ctx context.Context, _ port.Identity, id shared.AccountID, in port.GrantCreditInput) error {
	entry := balance.NewBalanceEntry(id, in.Amount, balance.BalanceReasonManualAdjustment, d.clock.Now())
	entry.SetSourceType(balance.BalanceSourceTypeManual)
	if in.ExpiresAt != nil {
		entry.SetExpiresAt(in.ExpiresAt)
	}
	return d.balances.Save(ctx, entry)
}

func main() {
	ctx := context.Background()
	clock := shared.SystemClock{}

	// The host service's usual core wiring.
	store := inmemory.NewInMemoryEventStore(clock)
	contractRepo := inmemory.NewInMemoryContractRepository(store, clock)
	invoiceRepo := inmemory.NewInMemoryInvoiceRepository(clock)
	paymentRepo := inmemory.NewInMemoryPaymentRepository()
	balanceRepo := inmemory.NewInMemoryBalanceRepository(clock)

	alice := shared.NewAccountID()
	bob := shared.NewAccountID()
	seed(ctx, clock, contractRepo, invoiceRepo, paymentRepo, balanceRepo, alice, bob)

	directory := &sliceDirectory{customers: []port.Customer{
		{AccountID: alice, Name: "Alice Yamada", Email: "alice@example.com"},
		{AccountID: bob, Name: "Bob Suzuki", Email: "bob@example.com"},
	}}

	// The console-specific part of the wiring. Identity + Audit make every
	// request attributable: watch stdout for "console.audit" lines as you
	// browse. Commands are the host's own application logic — the console
	// never touches core aggregates itself.
	cmds := &demoCommands{contracts: contractRepo, invoices: invoiceRepo, balances: balanceRepo, clock: clock}
	h, err := console.New(console.Deps{
		Contracts:  contractRepo,
		Invoices:   invoiceRepo,
		Payments:   paymentRepo,
		Balances:   balanceRepo,
		EventStore: store,
		Customers:  directory,
		Identity:   envResolver{},
		Audit:      console.NewSlogAuditLog(slog.Default()),
		Commands:   port.Commands{Contracts: cmds, Invoices: cmds, Balances: cmds},
		Currencies: []shared.Currency{shared.CurrencyJPY},
		Clock:      clock,
	})
	if err != nil {
		log.Fatal(err)
	}

	fmt.Println("console demo listening on http://localhost:8686 (try searching \"alice\")")
	log.Fatal(http.ListenAndServe("localhost:8686", h)) //nolint:gosec // demo server, no timeouts needed
}

func seed(
	ctx context.Context,
	clock shared.Clock,
	contracts *inmemory.InMemoryContractRepository,
	invoices *inmemory.InMemoryInvoiceRepository,
	payments *inmemory.InMemoryPaymentRepository,
	balances *inmemory.InMemoryBalanceRepository,
	alice, bob shared.AccountID,
) {
	now := clock.Now()
	meta := eventstore.EventMetadata{UserID: "demo-admin"}
	must := func(err error) {
		if err != nil {
			log.Fatal(err)
		}
	}

	// Alice: an active monthly subscription with an invoice, a payment and
	// some credit balance.
	sub := contract.NewContractAggregate(shared.NewContractID(), clock)
	must(sub.Create(contract.CreateContractCommand{
		IdempotencyKey: "demo-alice-sub",
		AccountID:      alice,
		PriceID:        shared.NewPriceID(),
		ContractType:   contract.ContractTypeSubscription,
		Interval:       pricing.Monthly(),
		Price:          yen(5000),
		BasePrice:      shared.Zero(shared.CurrencyJPY),
		AutoRenew:      true,
	}, meta))
	must(sub.Activate(meta))
	must(contracts.Save(ctx, sub))

	inv, err := invoice.NewInvoice(shared.NewInvoiceID(), alice, sub.ContractID(),
		yen(5000), yen(500), yen(450),
		invoice.WithStatus(invoice.InvoiceStatusFinalized),
		invoice.WithIssueDate(now.AddDate(0, 0, -10)),
		invoice.WithDueDate(now.AddDate(0, 0, 20)),
	)
	must(err)
	must(invoices.Save(ctx, inv))

	pay := payment.NewPayment(shared.NewPaymentID(), inv.ID(), yen(4950),
		payment.PaymentMethodCreditCard, "demo-gw-tx-1", now.AddDate(0, 0, -9))
	must(pay.Complete())
	must(payments.Save(ctx, pay))

	overdue, err := invoice.NewInvoice(shared.NewInvoiceID(), alice, sub.ContractID(),
		yen(5000), shared.Zero(shared.CurrencyJPY), yen(500),
		invoice.WithStatus(invoice.InvoiceStatusFinalized),
		invoice.WithIssueDate(now.AddDate(0, -2, 0)),
		invoice.WithDueDate(now.AddDate(0, -1, 0)),
	)
	must(err)
	must(invoices.Save(ctx, overdue))

	credit := balance.NewBalanceEntry(alice, yen(1200), balance.BalanceReasonProration, now.AddDate(0, 0, -5))
	must(balances.Save(ctx, credit))

	// Bob: a trialing contract, so the "trials ending" view has content.
	trial := contract.NewContractAggregate(shared.NewContractID(), clock)
	must(trial.Create(contract.CreateContractCommand{
		IdempotencyKey: "demo-bob-trial",
		AccountID:      bob,
		PriceID:        shared.NewPriceID(),
		ContractType:   contract.ContractTypeSubscription,
		Interval:       pricing.Yearly(),
		Price:          yen(50000),
		BasePrice:      shared.Zero(shared.CurrencyJPY),
		AutoRenew:      false,
	}, meta))
	must(trial.StartTrial(contract.TrialConfiguration{
		TrialEndDate: now.AddDate(0, 0, 7),
		AutoConvert:  true,
	}, meta))
	must(contracts.Save(ctx, trial))
}
