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
				writeError(w, http.StatusForbidden, "forbidden",
					"this operator is not allowed to use the console")
				return
			}
		}

		if opts.Audit != nil && shouldAudit(r.URL.Path) {
			action, resourceType, resourceID := actionForPath(r.URL.Path)
			entry := port.AuditEntry{
				Time:         clock.Now(),
				User:         identity,
				Action:       action,
				ResourceType: resourceType,
				ResourceID:   resourceID,
				Query:        r.URL.RawQuery,
				RemoteAddr:   r.RemoteAddr,
				UserAgent:    r.UserAgent(),
			}
			if err := opts.Audit.Record(ctx, entry); err != nil {
				// Fail closed: never serve data that was not audited.
				logger.Error("console audit write failed", "action", action, "error", err)
				writeError(w, http.StatusInternalServerError, "audit_failed",
					"the audit log rejected this access record")
				return
			}
		}

		next.ServeHTTP(w, r)
	})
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

// actionForPath maps an API path to an audit action and its subject
// resource. Unknown paths are still recorded, as "api_request".
func actionForPath(path string) (action, resourceType, resourceID string) {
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
			case "credits":
				return "grant_credit", "account", id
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
			case "suspend":
				return "suspend_contract", "contract", id
			case "resume":
				return "resume_contract", "contract", id
			case "cancel":
				return "cancel_contract", "contract", id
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
		switch segments[2] {
		case "payments":
			return "list_invoice_payments", "invoice", id
		case "finalize":
			return "finalize_invoice", "invoice", id
		case "void":
			return "void_invoice", "invoice", id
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
