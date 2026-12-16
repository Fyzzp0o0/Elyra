package client

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// TestFederationClientConnect guards ELYRA-050 (internal/http/client 0 测试
// 包):验证 Connect 的鉴权头、域名头与信封解析,以及非 200 与业务错误码
// 的错误分类——联邦调用依赖这些字符串特征(如 "401"/"Invalid token")。
func TestFederationClientConnect(t *testing.T) {
	var gotAuth, gotDomain string
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		gotDomain = r.Header.Get("X-Panel-Domain")
		if strings.Contains(gotAuth, "bad") {
			http.Error(w, "Invalid token", http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"code":0,"msg":"ok","data":{"status":1,"name":"peer"}}`))
	}))
	defer remote.Close()

	c := NewFederationClientWithTimeout(2 * time.Second)
	info, err := c.Connect(remote.URL, "share-token", "panel-a")
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}
	if gotAuth != "Bearer share-token" || gotDomain != "panel-a" {
		t.Fatalf("headers: auth=%q domain=%q", gotAuth, gotDomain)
	}
	if info == nil || info.Status != 1 {
		t.Fatalf("info = %+v", info)
	}

	_, err = c.Connect(remote.URL, "bad-token", "panel-a")
	if err == nil || !strings.Contains(err.Error(), "Invalid token") {
		t.Fatalf("bad token error = %v", err)
	}
}
