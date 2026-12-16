package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// TestRecoverWritesHTTP500 guards ELYRA-006: a panicking handler must produce
// HTTP 500, not a 200 that monitoring would misread as success.
func TestRecoverWritesHTTP500(t *testing.T) {
	handler := Recover(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		panic("boom")
	}))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest("GET", "/", nil))
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", rec.Code)
	}
	if rec.Body.Len() == 0 {
		t.Fatal("error envelope must still be written")
	}
}
