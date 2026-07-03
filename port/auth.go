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

// AuditEntry records one console access: who viewed which resource, when,
// from where. Entries are written before the data is served.
type AuditEntry struct {
	Time         time.Time
	User         Identity // zero-valued when no IdentityResolver is configured
	Action       string   // e.g. "view_account", "search_customers"
	ResourceType string   // e.g. "account", "contract", "invoice"
	ResourceID   string   // empty for searches and cross-resource lists
	Query        string   // raw query string (search terms, filters, cursors)
	RemoteAddr   string
	UserAgent    string
}

// AuditLog persists console access records. The console is fail-closed: if
// Record returns an error the request is rejected with 500 rather than
// served unaudited. Implementations that prefer availability over audit
// completeness can log the failure internally and return nil.
type AuditLog interface {
	Record(ctx context.Context, entry AuditEntry) error
}
