package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/contract-to-cash/console/internal/access"
	"github.com/contract-to-cash/console/port"
)

func decode(t *testing.T, rec *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("invalid JSON: %v\n%s", err, rec.Body.String())
	}
	return body
}

func TestMeWithoutIdentity(t *testing.T) {
	f := newFixture(t, false)
	code, body := get(t, f.handler, "/api/v1/me")
	if code != http.StatusOK {
		t.Fatalf("status = %d", code)
	}
	if body["identity"] != nil {
		t.Errorf("identity = %v, want null", body["identity"])
	}
}

func TestMeWithIdentityInContext(t *testing.T) {
	f := newFixture(t, false)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/me", nil)
	req = req.WithContext(access.WithIdentity(req.Context(), port.Identity{
		UserID: "alice@example.com",
		Name:   "Alice",
		Email:  "alice@example.com",
		Roles:  []string{"support"},
	}))
	rec := httptest.NewRecorder()
	f.handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	body := decode(t, rec)
	identity := asMap(t, body["identity"])
	if identity["user_id"] != "alice@example.com" || identity["name"] != "Alice" {
		t.Errorf("unexpected identity: %v", identity)
	}
}

func TestMetaIdentityFeatureFlag(t *testing.T) {
	f := newFixture(t, false) // fixture sets Config.Identity = false
	_, body := get(t, f.handler, "/api/v1/meta")
	features := asMap(t, body["features"])
	if features["identity"] != false {
		t.Errorf("identity feature = %v, want false", features["identity"])
	}
}
