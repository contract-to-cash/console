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
- **Write operations (opt-in)** — suspend/resume/cancel contracts,
  finalize/void invoices, grant credit — but only through command ports the
  host implements (see below)

## Design

- **Read-only by default.** The console never mutates core state itself.
  Write operations exist only as opt-in command ports (`Deps.Commands`)
  implemented by the host, so your plugin hooks, transactions and business
  rules stay in the loop. The UI only shows actions whose port you provided,
  and every operation requires an attributable operator (`Deps.Identity`).
- **BYO customer directory.** Core has no customer entity; you bring your own
  via the small `port.CustomerDirectory` interface. Without it, the UI still
  works with direct AccountID input.
- **No extra datastore.** The default readers are backed by the core
  repository interfaces you already have. They paginate in memory, which is
  fine for small/medium datasets; SQL-backed readers over the official
  adapters' read-model tables are planned for larger installations.
- **No Node.js required.** The web UI is a dependency-free static SPA served
  via `go:embed`.

## Access control & audit

The console does not authenticate operators itself — your SSO/OIDC layer
does — but it enforces access once identity is handed over:

```go
h, err := console.New(console.Deps{
    // ...repositories...
    Identity:  myResolver,                       // required for any protection: 401 without an operator
    Authorize: requireRole("billing-support"),   // optional: restrict which operators get in (403)
    Audit:     console.NewSlogAuditLog(logger),  // fail-closed access log: who viewed/did what
    Commands: port.Commands{                     // optional: enable write operations
        Contracts: myContractCommands,           // your application service, not core directly
    },
})
```

Command executions are audited like reads (`suspend_contract`,
`void_invoice`, `grant_credit`, ...) and the operator identity should flow
into core's `EventMetadata.UserID`, so the event-sourced history names the
person who clicked the button.

⚠️ Without `Deps.Identity` the handler is **completely unprotected** —
never expose it that way. See
[docs/guides/authentication.md](docs/guides/authentication.md) for wiring
OneLogin / Google / any OIDC provider (oauth2-proxy, IAP, ALB or in-app
go-oidc), authorizer examples and audit-log persistence.

See `docs/plans/2026-07-03-customer-management-console.md` in the core
repository for the full design plan.

## Development

```bash
make check   # build + lint + test
```

## License

MIT
