package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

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

// TestLoginRateLimit guards ELYRA-027: password login is rate limited per
// IP by default, and the limit can be disabled via config.
func TestLoginRateLimit(t *testing.T) {
	// 隔离:重置全局限流状态,并使用专用 IP,避免污染包内其它
	// 使用默认 RemoteAddr 的登录类测试。
	loginLimiter.mu.Lock()
	loginLimiter.hits = make(map[string][]time.Time)
	loginLimiter.mu.Unlock()
	newReq := func() *http.Request {
		req := httptest.NewRequest("POST", "/api/v1/user/login", strings.NewReader(`{"username":"a","password":"b"}`))
		req.RemoteAddr = "203.0.113.9:1234"
		return req
	}
	h := &Handler{}
	for i := 0; i < defaultLoginRatePerMin; i++ {
		rec := httptest.NewRecorder()
		h.login(rec, newReq())
		if envelopeCode(rec) == 429 {
			t.Fatalf("request %d must be allowed, got 429", i+1)
		}
	}
	rec := httptest.NewRecorder()
	h.login(rec, newReq())
	if envelopeCode(rec) != 429 {
		t.Fatalf("request %d must be rate limited, got %d", defaultLoginRatePerMin+1, envelopeCode(rec))
	}
}
