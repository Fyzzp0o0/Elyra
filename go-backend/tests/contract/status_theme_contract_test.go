package contract_test

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// 状态页主题系统已删除;/status 系列永久重定向到首页。
func TestStatusRoutesRedirectHome(t *testing.T) {
	router, _ := setupContractRouter(t, "status-redirect-contract-secret")

	// 5.1 起首页即状态页:/status 系列永久重定向到 /。
	for _, path := range []string{"/status", "/status/", "/status/node/1"} {
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != http.StatusMovedPermanently && rec.Code != http.StatusFound {
			t.Fatalf("%s: status %d", path, rec.Code)
		}
		if got := rec.Header().Get("Location"); got != "/" {
			t.Fatalf("%s: location %q", path, got)
		}
	}

}
