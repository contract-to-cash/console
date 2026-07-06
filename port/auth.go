package port

import (
	"context"
	"net/http"
	"time"
)

// Identity describes the operator using the console. The console never
// authenticates anyone itself — the host's SSO/OIDC layer does — but once an
// IdentityResolver is configured, every request must resolve to an Identity
// or it is rejected with 401.
type Identity struct {
	// UserID uniquely identifies the operator (e-mail address, IdP subject,
	// employee ID — the host's choice). Required.
	UserID string
	Name   string
	Email  string
	Roles  []string
}

// IdentityResolver extracts the authenticated operator from a request. The
// host implements this against whatever its authentication layer provides —
// a session cookie, a JWT, or trusted headers set by an OIDC proxy
// (oauth2-proxy, IAP, ALB). See docs/guides/authentication.md.
//
// Returning a nil Identity or an error means the request is unauthenticated
// and is rejected with 401.
type IdentityResolver interface {
	Resolve(r *http.Request) (*Identity, error)
}

// Authorizer decides whether an authenticated operator may use the console
// (e.g. an allowlist, a role or an e-mail-domain check). A non-nil error
// rejects the request with 403.
type Authorizer interface {
	Authorize(ctx context.Context, id Identity, r *http.Request) error
}

// Outcome is the access-control decision recorded on an AuditEntry. Allowed
// entries are written before the data is served (fail-closed); Denied and
// Unauthenticated entries record rejected attempts (best-effort — a failed
// write never turns a 401/403 into a 500).
type Outcome string

const (
	// OutcomeAllowed marks an access that passed identity resolution and
	// authorization; the data was (about to be) served.
	OutcomeAllowed Outcome = "allowed"
	// OutcomeDenied marks an authenticated operator rejected by the
	// Authorizer (403).
	OutcomeDenied Outcome = "denied"
	// OutcomeUnauthenticated marks a request whose identity could not be
	// resolved (401).
	OutcomeUnauthenticated Outcome = "unauthenticated"
)

// AuditEntry records one console access attempt: who tried to view which
// resource, when, from where, and whether it was allowed. Allowed entries are
// written before the data is served; denied/unauthenticated entries record
// rejected attempts so that probing leaves a trace.
type AuditEntry struct {
	Time time.Time
	User Identity // zero-valued when unauthenticated or no IdentityResolver is configured
	// Method is the request's HTTP method (e.g. "GET", "POST"). Every route is
	// GET today, but the action is keyed on (Method, path) so a future write
	// port is not recorded under a read action. Added ahead of the Phase 3
	// command ports; implementations that ignore it keep compiling.
	Method       string
	Action       string // e.g. "view_account", "search_customers"
	ResourceType string // e.g. "account", "contract", "invoice"
	ResourceID   string   // empty for searches and cross-resource lists
	Query        string   // raw query string (search terms, filters, cursors)
	RemoteAddr   string
	UserAgent    string
	// Outcome is the access decision: OutcomeAllowed, OutcomeDenied or
	// OutcomeUnauthenticated. Added for security auditing; existing
	// implementations that ignore it keep compiling.
	Outcome Outcome
}

// AuditLog persists console access records. For OutcomeAllowed entries the
// console is fail-closed: if Record returns an error the request is rejected
// with 500 rather than served unaudited. For OutcomeDenied/OutcomeUnauthenticated
// entries the write is best-effort: a failure is logged but the request is still
// rejected with its 401/403 (a rejected attempt must not be upgraded to a 500).
// Implementations that prefer availability over audit completeness can log the
// failure internally and return nil.
type AuditLog interface {
	Record(ctx context.Context, entry AuditEntry) error
}
