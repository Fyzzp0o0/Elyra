package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// TestCORSWithAllowlist guards ELYRA-007: with an allowlist configured, only
// whitelisted origins get CORS headers; without one the historical wildcard
// behavior is preserved.
func TestCORSWithAllowlist(t *testing.T) {
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {})
	handler := CORSWithAllowlist(next, func() []string { return []string{"https://panel.example.com"} })

	req := httptest.NewRequest("GET", "/api/v1/config/get", nil)
	req.Header.Set("Origin", "https://panel.example.com")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "https://panel.example.com" {
		t.Fatalf("allowed origin header = %q", got)
	}

	req = httptest.NewRequest("GET", "/api/v1/config/get", nil)
	req.Header.Set("Origin", "https://evil.example.net")
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "" {
		t.Fatalf("disallowed origin must get no CORS headers, got %q", got)
	}
}

func TestCORSWithoutAllowlistKeepsWildcard(t *testing.T) {
	handler := CORSWithAllowlist(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}), nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest("GET", "/", nil))
	if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "*" {
		t.Fatalf("default must stay wildcard, got %q", got)
	}
}
