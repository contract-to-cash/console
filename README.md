# Contract-to-Cash Console

Embeddable customer-management web UI for services built on
[`contract-to-cash/core`](https://github.com/contract-to-cash/core).

If your service already wires core's repository interfaces, you can mount a
read-only admin UI in a few lines:

```go
import "github.com/contract-to-cash/console"

h, err := console.New(console.Deps{
    Contracts:  contractRepo, // your existing core repository implementations
    Invoices:   invoiceRepo,
    Payments:   paymentRepo,
    Balances:   balanceRepo,
    EventStore: eventStore,          // optional: enables the contract timeline
    Customers:  myCustomerDirectory, // optional: enables name/email search
    Clock:      clock,
})
mux.Handle("/admin/", http.StripPrefix("/admin", h))
```

## What you get

- **Customer search** — by name/email via your `CustomerDirectory`
  implementation, or direct AccountID lookup
- **Customer detail** — contracts, invoices, payments and credit balance for
  an account
- **Contract detail** — status, period, price and the full event timeline
  (who did what, when — backed by core's event store)
- **Invoice detail** — amount breakdown (subtotal / discount / tax / credit),
  payment history
- **Operational views** — overdue invoices, invoices by status

## Design

- **Read-only.** The console never writes through core. Write operations are
  planned as opt-in command ports delegated to the host (Phase 3).
- **BYO customer directory.** Core has no customer entity; you bring your own
  via the small `port.CustomerDirectory` interface. Without it, the UI still
  works with direct AccountID input.
- **No extra datastore.** The default readers are backed by the core
  repository interfaces you already have. They paginate in memory, which is
  fine for small/medium datasets; SQL-backed readers over the official
  adapters' read-model tables are planned for larger installations.
- **No Node.js required.** The web UI is a dependency-free static SPA served
  via `go:embed`.

⚠️ The console performs **no authentication**. Never mount it on a publicly
reachable path without wrapping it in your own auth middleware.

See `docs/plans/2026-07-03-customer-management-console.md` in the core
repository for the full design plan.

## Development

```bash
make check   # build + lint + test
```

## License

MIT
