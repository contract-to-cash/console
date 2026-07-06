// Package access enforces the console's operator-facing access policy:
// identity resolution (401), authorization (403) and fail-closed audit
// logging. It wraps the whole console handler — UI assets included — so an
// unauthenticated request never sees anything.
package access

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"

	"github.com/contract-to-cash/console/port"
	"github.com/contract-to-cash/core/domain/shared"
)

type contextKey struct{}

// IdentityFrom returns the operator identity the middleware attached to the
// request context, if any.
func IdentityFrom(ctx context.Context) (port.Identity, bool) {
	id, ok := ctx.Value(contextKey{}).(port.Identity)
	return id, ok
}

// WithIdentity attaches an operator identity to ctx. Exposed for handlers
// and tests; the middleware uses it internally.
func WithIdentity(ctx context.Context, id port.Identity) context.Context {
	return context.WithValue(ctx, contextKey{}, id)
}

// Options configures the middleware. All fields are optional; a zero Options
// yields a transparent passthrough.
type Options struct {
	Resolver   port.IdentityResolver
	Authorizer port.Authorizer
	Audit      port.AuditLog
	Clock      shared.Clock
	Logger     *slog.Logger
}

// Middleware wraps next with identity resolution, authorization and audit
// recording, in that order. The audit write happens before next runs and is
// fail-closed: a failed write rejects the request.
func Middleware(opts Options, next http.Handler) http.Handler {
	clock := opts.Clock
	if clock == nil {
		clock = shared.SystemClock{}
	}
	logger := opts.Logger
	if logger == nil {
		logger = slog.Default()
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		var identity port.Identity

		if opts.Resolver != nil {
			resolved, err := opts.Resolver.Resolve(r)
			if err != nil || resolved == nil || resolved.UserID == "" {
				// Record the rejected attempt so probing leaves a trace, then
				// reject. best-effort: see recordRejection.
				recordRejection(ctx, opts, clock, logger, port.OutcomeUnauthenticated, identity, r)
				writeError(w, http.StatusUnauthorized, "unauthenticated",
					"could not resolve an operator identity for this request")
				return
			}
			identity = *resolved
			ctx = WithIdentity(ctx, identity)
			r = r.WithContext(ctx)
		}

		if opts.Authorizer != nil {
			if err := opts.Authorizer.Authorize(ctx, identity, r); err != nil {
				recordRejection(ctx, opts, clock, logger, port.OutcomeDenied, identity, r)
				writeError(w, http.StatusForbidden, "forbidden",
					"this operator is not allowed to use the console")
				return
			}
		}

		if opts.Audit != nil && shouldAudit(r.URL.Path) {
			entry := auditEntry(clock, port.OutcomeAllowed, identity, r)
			if err := opts.Audit.Record(ctx, entry); err != nil {
				// Fail closed: never serve data that was not audited.
				logger.Error("console audit write failed", "action", entry.Action, "error", err)
				writeError(w, http.StatusInternalServerError, "audit_failed",
					"the audit log rejected this access record")
				return
			}
		}

		next.ServeHTTP(w, r)
	})
}

// auditEntry builds an AuditEntry for the request with the given outcome.
func auditEntry(clock shared.Clock, outcome port.Outcome, identity port.Identity, r *http.Request) port.AuditEntry {
	action, resourceType, resourceID := actionFor(r.Method, r.URL.Path)
	return port.AuditEntry{
		Time:         clock.Now(),
		User:         identity,
		Method:       r.Method,
		Action:       action,
		ResourceType: resourceType,
		ResourceID:   resourceID,
		Query:        r.URL.RawQuery,
		RemoteAddr:   r.RemoteAddr,
		UserAgent:    r.UserAgent(),
		Outcome:      outcome,
	}
}

// recordRejection records a 401/403 attempt on the data-serving paths we audit.
// It always emits a structured warning (the minimum trace of a rejected
// attempt) and, when an audit sink is configured, best-effort persists an entry.
//
// Unlike the allowed path this is deliberately NOT fail-closed: a failed audit
// write must not upgrade a 401/403 into a 500. Doing so would leak audit-store
// availability to unauthenticated callers and let a flood of rejected requests
// escalate into 500s. The request stays rejected; the write failure is logged.
func recordRejection(ctx context.Context, opts Options, clock shared.Clock, logger *slog.Logger, outcome port.Outcome, identity port.Identity, r *http.Request) {
	if !shouldAudit(r.URL.Path) {
		return
	}
	entry := auditEntry(clock, outcome, identity, r)
	logger.Warn("console access rejected",
		"outcome", string(outcome),
		"action", entry.Action,
		"user_id", identity.UserID,
		"remote_addr", r.RemoteAddr,
		"path", r.URL.Path)
	if opts.Audit != nil {
		if err := opts.Audit.Record(ctx, entry); err != nil {
			// best-effort: keep the original rejection, just note the failure.
			logger.Error("console rejection audit write failed", "outcome", string(outcome), "action", entry.Action, "error", err)
		}
	}
}

const apiPrefix = "/api/v1/"

// shouldAudit selects data-serving API calls. UI assets and the meta/me
// bootstrap endpoints (hit on every page load, no customer data) are noise.
func shouldAudit(path string) bool {
	if !strings.HasPrefix(path, apiPrefix) {
		return false
	}
	switch strings.TrimPrefix(path, apiPrefix) {
	case "meta", "me":
		return false
	}
	return true
}

// actionFor maps an HTTP method and API path to an audit action plus the
// subject resource it touches. The subject (resourceType/resourceID) is
// derived from the path; the action verb depends on the method.
//
// Every route today is GET, so GET (and HEAD) keep the resource-specific read
// actions ("view_account", "list_account_invoices", "search_customers", …).
// The write verbs are defined ahead of the Phase 3 command ports (see README)
// so that a future POST/PUT/PATCH/DELETE on a known path is recorded under a
// distinct "<verb>_<resource>" action (POST→create, PUT/PATCH→update,
// DELETE→delete; other methods fall back to their lowercased name) instead of
// silently reusing the GET read action. Unknown paths still degrade to the
// catch-all "api_request".
func actionFor(method, path string) (action, resourceType, resourceID string) {
	action, resourceType, resourceID = readActionForPath(path)
	if method == http.MethodGet || method == http.MethodHead || resourceType == "" {
		// Reads and unmapped paths (empty resourceType, i.e. "api_request")
		// keep the path-derived action unchanged.
		return action, resourceType, resourceID
	}
	return writeVerb(method) + "_" + resourceType, resourceType, resourceID
}

// writeVerb maps a mutating HTTP method to the verb used in audit action
// names. Unmapped methods fall back to the lowercased method so nothing is
// silently dropped.
func writeVerb(method string) string {
	switch method {
	case http.MethodPost:
		return "create"
	case http.MethodPut, http.MethodPatch:
		return "update"
	case http.MethodDelete:
		return "delete"
	default:
		return strings.ToLower(method)
	}
}

// readActionForPath maps an API path to the read action and its subject
// resource. Unknown paths are still recorded, as "api_request".
func readActionForPath(path string) (action, resourceType, resourceID string) {
	segments := strings.Split(strings.Trim(strings.TrimPrefix(path, apiPrefix), "/"), "/")
	switch segments[0] {
	case "customers":
		return "search_customers", "customer", ""
	case "accounts":
		if len(segments) >= 2 {
			id := segments[1]
			if len(segments) == 2 {
				return "view_account", "account", id
			}
			switch segments[2] {
			case "contracts":
				return "list_account_contracts", "account", id
			case "invoices":
				return "list_account_invoices", "account", id
			case "payments":
				return "list_account_payments", "account", id
			case "balances":
				return "view_account_balances", "account", id
			}
		}
	case "contracts":
		if len(segments) >= 2 {
			id := segments[1]
			if len(segments) == 2 {
				return "view_contract", "contract", id
			}
			switch segments[2] {
			case "timeline":
				return "view_contract_timeline", "contract", id
			case "invoices":
				return "list_contract_invoices", "contract", id
			}
		}
	case "invoices":
		if len(segments) == 1 {
			return "list_invoices", "invoice", ""
		}
		id := segments[1]
		if len(segments) == 2 {
			return "view_invoice", "invoice", id
		}
		if segments[2] == "payments" {
			return "list_invoice_payments", "invoice", id
		}
	case "views":
		if len(segments) >= 2 {
			switch segments[1] {
			case "renewals":
				return "view_renewals", "contract", ""
			case "trials-ending":
				return "view_trials_ending", "contract", ""
			}
		}
	}
	return "api_request", "", ""
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"error": map[string]string{"code": code, "message": message},
	})
}
