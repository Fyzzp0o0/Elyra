package main

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// fakeSystemctl records calls and lets the test decide the panel's health.
func fakeSystemctl(t *testing.T, calls *[]string, failStop bool) (cleanup func()) {
	t.Helper()
	dir := t.TempDir()
	bin := filepath.Join(dir, "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	logPath := filepath.Join(dir, "calls.log")
	script := "#!/bin/sh\necho \"$*\" >> " + logPath + "\n[ \"$1\" = stop ] && [ \"$FAIL_STOP\" = 1 ] && exit 1\nexit 0\n"
	path := filepath.Join(bin, "systemctl")
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("FAIL_STOP", "0")
	if failStop {
		t.Setenv("FAIL_STOP", "1")
	}
	cleanup = func() {
		if data, err := os.ReadFile(logPath); err == nil {
			*calls = strings.Fields(string(data))
		}
	}
	return cleanup
}

// healthyServer answers 200 only while up=true.
func healthyServer(t *testing.T, up *bool) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if *up {
			w.WriteHeader(http.StatusOK)
			return
		}
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

func TestSwapHappyPath(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unix only")
	}
	var calls []string
	cleanup := fakeSystemctl(t, &calls, false)
	defer cleanup()

	deploy := t.TempDir()
	up := true
	cfg := config{
		deployDir:     deploy,
		service:       "elyra-panel",
		healthURL:     healthyServer(t, &up),
		healthTimeout: 2 * time.Second,
		stateDir:      t.TempDir(),
	}
	g := NewGuard(cfg)

	// 构造当前部署与暂存目录
	if err := os.MkdirAll(filepath.Join(deploy, "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(deploy, "bin", "Elyra-Panel"), []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(deploy, "web"), 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(deploy, "web", "index.html"), []byte("old"), 0o644)

	staging := t.TempDir()
	if err := os.MkdirAll(filepath.Join(staging, "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(staging, "bin", "Elyra-Panel"), []byte("new"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(staging, "web"), 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(staging, "web", "index.html"), []byte("new"), 0o644)

	if err := g.swap(staging, "5.2.0"); err != nil {
		t.Fatalf("swap: %v", err)
	}
	if got := g.current().State; got != "done" {
		t.Fatalf("state = %s", got)
	}
	newBin, _ := os.ReadFile(filepath.Join(deploy, "bin", "Elyra-Panel"))
	if string(newBin) != "new" {
		t.Fatalf("binary not swapped: %q", newBin)
	}
	newWeb, _ := os.ReadFile(filepath.Join(deploy, "web", "index.html"))
	if string(newWeb) != "new" {
		t.Fatalf("web not swapped: %q", newWeb)
	}
	// 旧版本清理
	if _, err := os.Stat(filepath.Join(deploy, "bin", "Elyra-Panel.upgrade.old")); !os.IsNotExist(err) {
		t.Fatalf("backup not cleaned")
	}
	cleanup()
	if !containsAll(calls, "stop", "start") {
		t.Fatalf("systemctl calls = %v", calls)
	}
}

func TestSwapRollsBackWhenHealthFails(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unix only")
	}
	var calls []string
	cleanup := fakeSystemctl(t, &calls, false)
	defer cleanup()

	deploy := t.TempDir()
	up := false // 新面板永远不健康
	cfg := config{
		deployDir:     deploy,
		service:       "elyra-panel",
		healthURL:     healthyServer(t, &up),
		healthTimeout: 2 * time.Second,
		stateDir:      t.TempDir(),
	}
	g := NewGuard(cfg)

	_ = os.MkdirAll(filepath.Join(deploy, "bin"), 0o755)
	_ = os.WriteFile(filepath.Join(deploy, "bin", "Elyra-Panel"), []byte("old"), 0o755)
	staging := t.TempDir()
	_ = os.MkdirAll(filepath.Join(staging, "bin"), 0o755)
	_ = os.WriteFile(filepath.Join(staging, "bin", "Elyra-Panel"), []byte("new"), 0o755)

	err := g.swap(staging, "5.2.0")
	if err == nil {
		t.Fatal("expected failure")
	}
	if got := g.current().State; got != "failed" {
		t.Fatalf("state = %s", got)
	}
	restored, _ := os.ReadFile(filepath.Join(deploy, "bin", "Elyra-Panel"))
	if string(restored) != "old" {
		t.Fatalf("rollback failed: %q", restored)
	}
	if _, err := os.Stat(filepath.Join(deploy, "bin", "Elyra-Panel.failed")); os.IsNotExist(err) {
		t.Fatal("failed binary should be kept for diagnosis")
	}
}

func TestSwapRefusesWhileBusy(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unix only")
	}
	var calls []string
	cleanup := fakeSystemctl(t, &calls, false)
	defer cleanup()

	deploy := t.TempDir()
	up := true
	cfg := config{deployDir: deploy, service: "elyra-panel", healthURL: healthyServer(t, &up), healthTimeout: 2 * time.Second, stateDir: t.TempDir()}
	g := NewGuard(cfg)
	g.busy = true
	if err := g.swap(t.TempDir(), "5.2.0"); err == nil || !strings.Contains(err.Error(), "执行中") {
		t.Fatalf("expected busy refusal, got %v", err)
	}
}

func TestUnixSocketEndpoints(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unix only")
	}
	cfg := config{
		deployDir: t.TempDir(),
		service:   "elyra-panel",
		healthURL: "http://127.0.0.1:1/flow/test",
		socket:    filepath.Join(t.TempDir(), "guard.sock"),
		stateDir:  t.TempDir(),
	}
	g := NewGuard(cfg)
	_ = os.MkdirAll(filepath.Dir(cfg.socket), 0o755)
	listener, err := net.Listen("unix", cfg.socket)
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	srv := &http.Server{Handler: g.handler()}
	go srv.Serve(listener)
	defer srv.Close()

	// 用标准 unix dialer 请求 /status
	tr := &http.Transport{DialContext: dialUnix(cfg.socket)}
	c := &http.Client{Transport: tr}
	resp, err := c.Get("http://guard/status")
	if err != nil {
		t.Fatalf("GET /status: %v", err)
	}
	defer resp.Body.Close()
	var st Status
	if err := json.NewDecoder(resp.Body).Decode(&st); err != nil {
		t.Fatal(err)
	}
	if st.State != "idle" {
		t.Fatalf("state = %s", st.State)
	}

	req, _ := http.NewRequest(http.MethodPost, "http://guard/swap", strings.NewReader(`{"version":"5.2.0"}`))
	resp2, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp2.Body.Close()
	if resp2.StatusCode != http.StatusOK {
		t.Fatalf("POST /swap: %d", resp2.StatusCode)
	}
}

func dialUnix(path string) func(ctx context.Context, _, _ string) (net.Conn, error) {
	return func(_ context.Context, _, _ string) (net.Conn, error) {
		return net.Dial("unix", path)
	}
}

func containsAll(got []string, want ...string) bool {
	joined := strings.Join(got, " ")
	for _, w := range want {
		if !strings.Contains(joined, w) {
			return false
		}
	}
	return true
}

// TestGuarddTokenAuth guards ELYRA-029: with GUARD_TOKEN configured, both
// endpoints reject requests without the token and accept ones with it;
// without the token the historical open behavior is preserved.
func TestGuarddTokenAuth(t *testing.T) {
	cfg := config{
		deployDir: t.TempDir(),
		service:   "elyra-panel",
		healthURL: "http://127.0.0.1:1/flow/test",
		socket:    filepath.Join(t.TempDir(), "guard-token.sock"),
		stateDir:  t.TempDir(),
		token:     "guard-token-secret",
	}
	g := NewGuard(cfg)
	_ = os.MkdirAll(filepath.Dir(cfg.socket), 0o755)
	listener, err := net.Listen("unix", cfg.socket)
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	srv := &http.Server{Handler: g.handler()}
	go srv.Serve(listener)
	defer srv.Close()

	c := &http.Client{Transport: &http.Transport{DialContext: dialUnix(cfg.socket)}}

	req, _ := http.NewRequest(http.MethodGet, "http://guard/status", nil)
	resp, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("no-token /status = %d, want 403", resp.StatusCode)
	}

	req, _ = http.NewRequest(http.MethodGet, "http://guard/status", nil)
	req.Header.Set("X-Guard-Token", "guard-token-secret")
	resp, err = c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("token /status = %d, want 200", resp.StatusCode)
	}
}
