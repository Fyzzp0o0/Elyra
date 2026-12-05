package httpserver

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestStaticHandlerServesSPAAndCachePolicy(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte("<html>app</html>"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "assets"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "assets", "app-a1b2.js"), []byte("js"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "sw.js"), []byte("sw"), 0o644); err != nil {
		t.Fatal(err)
	}

	h := staticHandler(dir)

	// 未知路由回退到 index.html
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/nodes", nil))
	if rec.Code != 200 || rec.Body.String() != "<html>app</html>" {
		t.Fatalf("spa fallback: %d %q", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("Cache-Control"); got == "" {
		t.Fatalf("index.html must be no-cache, got %q", got)
	}

	// 静态资源 immutable 30 天
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/assets/app-a1b2.js", nil))
	if rec.Code != 200 || rec.Header().Get("Cache-Control") != "public, max-age=2592000, immutable" {
		t.Fatalf("asset cache: %d %q", rec.Code, rec.Header().Get("Cache-Control"))
	}

	// sw.js 永不缓存
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/sw.js", nil))
	if rec.Code != 200 || rec.Header().Get("Cache-Control") != "no-cache, no-store, must-revalidate" {
		t.Fatalf("sw cache: %d %q", rec.Code, rec.Header().Get("Cache-Control"))
	}

	// 编码点路径不得逃逸出 web 根(回退到 index,不泄露文件)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/%2e%2e/etc/passwd", nil))
	if rec.Code != 200 || rec.Body.String() != "<html>app</html>" {
		t.Fatalf("traversal: %d %q", rec.Code, rec.Body.String())
	}

	// 不存在的 web 目录 → 未注册,不 panic(注册侧已保证)
	_ = staticHandler(filepath.Join(dir, "missing"))
}

func TestStaticHandlerNotFoundWithoutIndex(t *testing.T) {
	dir := t.TempDir()
	h := staticHandler(dir)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/whatever", nil))
	if rec.Code != 404 {
		t.Fatalf("want 404, got %d", rec.Code)
	}
}
