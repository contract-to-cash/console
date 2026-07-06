package access

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// routePattern captures the method and path from each
// `mux.HandleFunc("GET <path>", ...)` registration in the API server. The api
// package owns the routing table; this test reads it from source so that adding
// a route there is automatically covered here without a second hand-maintained
// list.
var routePattern = regexp.MustCompile(`HandleFunc\("(GET|POST|PUT|PATCH|DELETE) (/api/v1/[^"]*)"`)

// TestAuditActionMapHasNoDrift guards against the audit action map
// (actionFor) silently falling behind the API's route table. Every route
// the server registers must either be intentionally excluded from auditing
// (shouldAudit == false, i.e. the meta/me bootstrap endpoints) or map to a
// concrete audit action — never degrade to the catch-all "api_request", which
// records an access with no resource information.
//
// When a new endpoint is added to internal/api/server.go, this test fails until
// actionForPath (or shouldAudit) is updated to account for it.
func TestAuditActionMapHasNoDrift(t *testing.T) {
	const serverSrc = "../api/server.go"
	src, err := os.ReadFile(serverSrc)
	if err != nil {
		t.Fatalf("read %s: %v", serverSrc, err)
	}

	matches := routePattern.FindAllStringSubmatch(string(src), -1)
	if len(matches) == 0 {
		t.Fatalf("no API routes found in %s; has the route registration format changed?", serverSrc)
	}

	audited := 0
	for _, m := range matches {
		method := m[1]
		pattern := m[2]
		path := concretizeRoute(pattern)

		if !shouldAudit(path) {
			// Intentionally not audited (meta/me page-load noise).
			continue
		}
		audited++

		action, resourceType, _ := actionFor(method, path)
		if action == "api_request" || resourceType == "" {
			t.Errorf("route %q %q degrades to the catch-all audit action (action=%q, resourceType=%q); "+
				"add it to actionFor in internal/access/access.go", method, pattern, action, resourceType)
		}
	}

	if audited == 0 {
		t.Fatal("expected at least one audited route; the drift check would be vacuous otherwise")
	}
}

// concretizeRoute turns a Go 1.22 ServeMux path pattern into a concrete path by
// replacing each {placeholder} segment with a sample id, so it can be fed to
// actionForPath/shouldAudit exactly as a real request path would be.
func concretizeRoute(pattern string) string {
	segments := strings.Split(pattern, "/")
	for i, seg := range segments {
		if strings.HasPrefix(seg, "{") && strings.HasSuffix(seg, "}") {
			segments[i] = "sample-id"
		}
	}
	return strings.Join(segments, "/")
}
