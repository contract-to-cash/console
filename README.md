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

    Identity:   myResolver,          // wire access control (see below) — New
                                     // is secure-by-default and errors without it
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

## Access control & audit

The console does not authenticate operators itself — your SSO/OIDC layer
does — but it enforces access once identity is handed over:

```go
h, err := console.New(console.Deps{
    // ...repositories...
    Identity:  myResolver,                       // required for any protection: 401 without an operator
    Authorize: requireRole("billing-support"),   // optional: restrict which operators get in (403)
    Audit:     console.NewSlogAuditLog(logger),  // access log: who viewed what (and who was rejected)
})
```

**Secure-by-default.** `console.New` **returns an error** if `Deps.Identity`
is unset, rather than handing back a completely unprotected handler. For local
development, or when authentication is enforced entirely in front of the
console (an OIDC proxy that also blocks direct access), opt out explicitly with
`Deps.AllowUnauthenticated: true`.

The audit log records both **allowed** accesses (fail-closed: a failed write
rejects the request with 500) and **rejected** attempts — 401 (unauthenticated)
and 403 (denied) — via an `Outcome` field, so brute-force and probing leave a
trace. Rejection audit is best-effort: a failed write never upgrades a 401/403
into a 500.

See [docs/guides/authentication.md](docs/guides/authentication.md) for wiring
OneLogin / Google / any OIDC provider (oauth2-proxy, IAP, ALB or in-app
go-oidc), authorizer examples and audit-log persistence.

> **Breaking change (v0.x):** `console.New` now errors when `Deps.Identity` is
> nil. Callers that intentionally run without an identity resolver must set
> `Deps.AllowUnauthenticated: true`. `port.AuditEntry` gained an `Outcome`
> field (additive; existing `AuditLog` implementations keep compiling).

See `docs/plans/2026-07-03-customer-management-console.md` in the core
repository for the full design plan.

## Development

```bash
make check   # build + lint + test
```

## License

MIT
