package handler

import (
	"encoding/json"
	"net/http/httptest"
	"testing"

	"go-backend/internal/http/response"
)

func envelopeCode(rec *httptest.ResponseRecorder) int {
	var out response.R
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return out.Code
}

// TestSubStoreRateLimit guards ELYRA-008: the plaintext-password sub_store
// endpoint is rate limited per IP, so online password enumeration is slowed
// to a crawl while normal subscription polling stays unaffected.
func TestSubStoreRateLimit(t *testing.T) {
	h := &Handler{} // nil repo: reaches the limiter before any repo access
	for i := 0; i < subStoreRateMax; i++ {
		rec := httptest.NewRecorder()
		h.openAPISubStore(rec, httptest.NewRequest("GET", "/api/v1/open_api/sub_store?user=a&pwd=b&tunnel=-1", nil))
		if envelopeCode(rec) == 429 {
			t.Fatalf("request %d must be allowed, got 429", i+1)
		}
	}
	rec := httptest.NewRecorder()
	h.openAPISubStore(rec, httptest.NewRequest("GET", "/api/v1/open_api/sub_store?user=a&pwd=b&tunnel=-1", nil))
	if envelopeCode(rec) != 429 {
		t.Fatalf("request %d must be rate limited, got code %d", subStoreRateMax+1, envelopeCode(rec))
	}
}

func TestSubStoreClientIP(t *testing.T) {
	req := httptest.NewRequest("GET", "/", nil)
	req.RemoteAddr = "192.0.2.1:1234"
	if got := subStoreClientIP(req); got != "192.0.2.1" {
		t.Fatalf("client IP = %q, want 192.0.2.1", got)
	}
	req.RemoteAddr = "[2001:db8::1]:9999"
	if got := subStoreClientIP(req); got != "2001:db8::1" {
		t.Fatalf("client IP = %q, want 2001:db8::1", got)
	}
}
