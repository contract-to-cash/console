# Authentication, Authorization & Audit Logging

The console is an internal tool that displays customer contracts, invoices
and payments. Restricting **who** can open it and recording **what they
looked at** is not optional. This guide shows how to wire both.

## The model: your IdP authenticates, the console enforces

The console never talks to an identity provider itself. Instead it splits
responsibility:

```
Browser ──> ① Your OIDC/SSO layer ──> ② console.Deps.Identity ──> ③ Deps.Authorize ──> ④ Deps.Audit ──> data
             (OneLogin, Google,        who is this request?        may this operator     record who viewed
              Entra ID, ...)           unresolved → 401            use the console?      what, fail-closed
              forces login                                         denied → 403
```

| Step | Owner | Mechanism |
|------|-------|-----------|
| ① Authentication (login) | **You** (host / proxy) | OIDC against your IdP |
| ② Identity hand-off | You implement, console enforces | `port.IdentityResolver` |
| ③ Authorization | You implement, console enforces | `port.Authorizer` |
| ④ Audit trail | Console records, you store | `port.AuditLog` |

Once `Deps.Identity` is set, **every request — UI assets included — must
resolve to an operator or is rejected with 401**.

**Secure-by-default:** `console.New` **returns an error** if `Deps.Identity`
is nil, rather than handing back a completely open handler. If you deliberately
run without an identity resolver — local development, or authentication fully
enforced by a proxy in front of the console — opt out explicitly:

```go
h, err := console.New(console.Deps{ /* repos... */
    AllowUnauthenticated: true, // I accept an unprotected console
})
```

Only do this when something else guarantees the console is unreachable by
unauthenticated users; otherwise you are exposing customer billing data.

```go
h, err := console.New(console.Deps{
    Contracts: contractRepo,
    Invoices:  invoiceRepo,
    Payments:  paymentRepo,

    Identity:  myResolver,                        // ② required (New errors without it, unless AllowUnauthenticated)
    Authorize: myAuthorizer,                      // ③ optional but recommended
    Audit:     console.NewSlogAuditLog(logger),   // ④ strongly recommended
})
mux.Handle("/admin/", http.StripPrefix("/admin", h))
```

## Step ①+②: getting an authenticated identity

### Pattern A — OIDC proxy in front (recommended)

Put an OIDC-aware reverse proxy in front of your service (or just in front
of the `/admin/` path). Unauthenticated users are redirected to your IdP;
authenticated requests reach your app with trusted headers.

Options:

- [oauth2-proxy](https://oauth2-proxy.github.io/oauth2-proxy/) — works with
  OneLogin, Google, Entra ID and any OIDC provider
- GCP [Identity-Aware Proxy](https://cloud.google.com/iap) — sets
  `X-Goog-Authenticated-User-Email`
- AWS ALB [OIDC authentication](https://docs.aws.amazon.com/elasticloadbalancing/latest/application/listener-authenticate-users.html)
  — sets `X-Amzn-Oidc-*`

oauth2-proxy with **Google**:

```sh
oauth2-proxy \
  --provider=google \
  --client-id=$GOOGLE_CLIENT_ID \
  --client-secret=$GOOGLE_CLIENT_SECRET \
  --email-domain=yourcompany.com \
  --upstream=http://127.0.0.1:8080 \
  --set-xauthrequest=true          # pass X-Auth-Request-Email upstream
```

oauth2-proxy with **OneLogin** (generic OIDC):

```sh
oauth2-proxy \
  --provider=oidc \
  --provider-display-name=OneLogin \
  --oidc-issuer-url=https://YOUR_SUBDOMAIN.onelogin.com/oidc/2 \
  --client-id=$ONELOGIN_CLIENT_ID \
  --client-secret=$ONELOGIN_CLIENT_SECRET \
  --upstream=http://127.0.0.1:8080 \
  --set-xauthrequest=true
```

Your resolver then just reads the trusted header:

```go
type proxyHeaderResolver struct{}

func (proxyHeaderResolver) Resolve(r *http.Request) (*port.Identity, error) {
    email := r.Header.Get("X-Auth-Request-Email") // oauth2-proxy
    if email == "" {
        return nil, errors.New("no authenticated user header")
    }
    return &port.Identity{UserID: email, Email: email}, nil
}
```

> ⚠️ **Header trust.** This only works when the proxy is the *only* way to
> reach your service (network policy / mTLS / localhost upstream). If a
> client can reach the app directly, it can forge the header. Strip these
> headers at the proxy from incoming requests (oauth2-proxy does) and block
> direct access to the upstream port.

### Pattern B — OIDC inside your app

If you cannot add a proxy, run the OIDC code flow in the host app with
[`github.com/coreos/go-oidc`](https://github.com/coreos/go-oidc) +
`golang.org/x/oauth2`, store the verified claims in a session cookie, and
resolve from that session:

```go
type sessionResolver struct{ sessions *SessionStore }

func (s *sessionResolver) Resolve(r *http.Request) (*port.Identity, error) {
    sess, err := s.sessions.FromRequest(r) // your session mechanism
    if err != nil {
        return nil, err // → 401; your app's middleware redirects to login
    }
    return &port.Identity{
        UserID: sess.Subject,
        Name:   sess.Name,
        Email:  sess.Email,
        Roles:  sess.Roles,
    }, nil
}
```

More code to own (state/nonce, token verification, session lifetime), but no
extra infrastructure.

## Step ③: restricting which operators get in

Authentication proves who someone is; it does not mean every employee should
see billing data. Implement `port.Authorizer`:

```go
// Simplest: an explicit allowlist.
type allowlist map[string]bool

func (a allowlist) Authorize(_ context.Context, id port.Identity, _ *http.Request) error {
    if !a[id.UserID] {
        return fmt.Errorf("%s is not allowed", id.UserID)
    }
    return nil
}

// Or role-based, if your IdP puts groups/roles in the token:
type requireRole string

func (role requireRole) Authorize(_ context.Context, id port.Identity, _ *http.Request) error {
    if slices.Contains(id.Roles, string(role)) {
        return nil
    }
    return fmt.Errorf("missing role %q", role)
}
```

```go
Authorize: requireRole("billing-support"),
```

A denied operator gets 403 on everything, including the UI shell.
`Deps.Authorize` requires `Deps.Identity` — `console.New` rejects the
combination without it.

## Step ④: the audit trail

With `Deps.Audit` set, the console records every data-serving API request:
operator, action (`view_account`, `view_invoice`, `search_customers`, ...),
resource type/ID, query string, remote address, user agent and an **`Outcome`**.
Page-load noise (`/api/v1/meta`, `/api/v1/me`, static assets) is skipped.

`Outcome` distinguishes three cases so that rejected attempts — not just
successful views — leave a trace:

| `Outcome` | Meaning | HTTP |
|-----------|---------|------|
| `allowed` | identity resolved, authorization passed; data served | 200 |
| `denied` | authenticated operator rejected by the `Authorizer` | 403 |
| `unauthenticated` | identity could not be resolved | 401 |

Recording 401/403 means brute-force and probing against the data API are
visible to the audit trail — "who *tried* and was blocked", not only "who
viewed". Rejected attempts are also logged at `WARN` via `Deps.Logger` even
without an audit sink.

**Fail-closed on allowed access:** if the audit write for an `allowed` access
fails, the request is rejected with 500 rather than served unrecorded. If you
prefer availability over audit completeness, catch errors inside your
implementation and return nil.

**Best-effort on rejections:** for `denied`/`unauthenticated` outcomes a failed
audit write is logged but does **not** turn the 401/403 into a 500 — a rejected
attempt must not be upgradeable to a server error (that would leak audit-store
availability and let a flood of rejects escalate into 500s).

Built-in structured-log implementation:

```go
Audit: console.NewSlogAuditLog(slog.Default()),
```

emits records like:

```json
{"level":"INFO","msg":"console.audit","outcome":"allowed",
 "user_id":"alice@yourcompany.com","action":"view_invoice",
 "resource_type":"invoice","resource_id":"01J...",
 "remote_addr":"10.0.3.7:52114","user_agent":"Mozilla/5.0 ..."}
```

To persist to a database instead, implement the one-method interface:

```go
type dbAudit struct{ db *sql.DB }

func (a *dbAudit) Record(ctx context.Context, e port.AuditEntry) error {
    _, err := a.db.ExecContext(ctx, `
        INSERT INTO console_audit_log
            (occurred_at, outcome, user_id, action, resource_type, resource_id, query, remote_addr, user_agent)
        VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)`,
        e.Time, string(e.Outcome), e.User.UserID, e.Action, e.ResourceType, e.ResourceID,
        e.Query, e.RemoteAddr, e.UserAgent)
    return err
}
```

> For `unauthenticated` outcomes `e.User` is zero-valued (there is no resolved
> operator); filter or index on `outcome` to review rejected attempts. Bear in
> mind rejection audit is best-effort, so treat its absence as inconclusive.

Note on `RemoteAddr`: behind a proxy it is the proxy's address. If you need
the original client IP, have your `IdentityResolver` (or a wrapper handler)
read your proxy's `X-Forwarded-For` — the console deliberately does not
trust that header on its own.

### PII and retention

Audit entries are personal data. Every entry carries the operator's
`user_id` and `email`, their IP address and user agent, and the **raw request
query string** (`AuditEntry.Query`) — which for customer search
(`/api/v1/customers?q=…`) contains whatever the operator typed to find a
customer, often a customer name or email. `NewSlogAuditLog` writes all of
this, including `user_email` and `query`, on every record. Treat the audit
log as a sensitive store:

- **Store it somewhere access-controlled**, separate from application logs if
  those have a wider audience. It records who looked at whose billing data,
  which is exactly the trail an attacker or a curious insider would want.
- **Set a retention period** and delete or anonymize older entries. The
  console never expires audit data — retention is entirely the host's
  responsibility. Pick a window that satisfies your compliance obligations
  (SOC 2, ISO 27001, local privacy law) without hoarding PII indefinitely,
  and enforce it in your store (e.g. a TTL index or a scheduled purge).
- **Mind data-subject requests.** Because operator email and free-text
  queries are recorded, an access/erasure request may reach into this log.
  Know how to query and redact it before you need to.
- If your policy is stricter, implement `port.AuditLog` yourself and drop or
  hash the fields you do not want to persist (e.g. store a redacted `Query`)
  — the fail-closed contract only requires that `Record` succeed, not that it
  keep every field verbatim.

## Checklist before going live

- [ ] `Deps.Identity` is set (the console 401s without an operator; `New`
      errors outright unless you opt out with `Deps.AllowUnauthenticated`)
- [ ] You did **not** set `Deps.AllowUnauthenticated` in production unless a
      proxy in front fully enforces authentication and blocks direct access
- [ ] Login is enforced *in front* (OIDC proxy or in-app flow) — the
      resolver only *reads* the result, it cannot force a login redirect
- [ ] Trusted headers cannot be forged (upstream unreachable except via proxy)
- [ ] `Deps.Authorize` limits access to the people who need it, not the
      whole IdP directory
- [ ] `Deps.Audit` writes somewhere durable; you have decided fail-closed
      vs fail-open
- [ ] The mount path is not reachable from the public internet unless the
      proxy in front of it enforces authentication
