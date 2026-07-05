package access

import "net/http"

// contentSecurityPolicy is the console's Content-Security-Policy.
//
// The embedded UI (internal/webui) is a dependency-free static SPA: index.html
// pulls in exactly one same-origin stylesheet and one same-origin script, both
// under assets/, with no inline <script>/<style>, no inline event handlers and
// no external resources. app.js only ever fetch()es its own /api/v1 endpoints.
// That lets us ship a strict, allowlist-free policy — everything is 'self',
// nothing inline is permitted — which is the whole point of keeping the UI
// dependency-free. base-uri/object-src are locked down and framing is denied
// outright so the console cannot be embedded for clickjacking.
const contentSecurityPolicy = "default-src 'self'; " +
	"script-src 'self'; " +
	"style-src 'self'; " +
	"img-src 'self'; " +
	"font-src 'self'; " +
	"connect-src 'self'; " +
	"base-uri 'none'; " +
	"form-action 'self'; " +
	"frame-ancestors 'none'; " +
	"object-src 'none'"

// SecurityHeaders wraps next and adds the console's baseline security response
// headers to every response — data, UI assets and error pages alike. It is
// meant to sit outermost, so 401/403/500 responses carry the headers too.
//
// It sets:
//   - Content-Security-Policy: the strict policy above (see contentSecurityPolicy)
//   - X-Content-Type-Options: nosniff — no MIME sniffing
//   - X-Frame-Options: DENY — clickjacking defense for legacy browsers that
//     predate CSP frame-ancestors
//
// Headers are written before next runs so they are present regardless of the
// status code the wrapped handler produces.
func SecurityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", contentSecurityPolicy)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		next.ServeHTTP(w, r)
	})
}
