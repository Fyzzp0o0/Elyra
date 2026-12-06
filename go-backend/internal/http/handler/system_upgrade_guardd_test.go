package handler

import (
	"encoding/json"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSetEnvVersionValue(t *testing.T) {
	cases := []struct{ in, key, version, want string }{
		{"JWT_SECRET=keep\nELYRA_VERSION=1.0.0\n", "ELYRA_VERSION", "5.2.0", "JWT_SECRET=keep\nELYRA_VERSION=5.2.0\n"},
		{"JWT_SECRET=keep\n", "ELYRA_VERSION", "5.2.0", "JWT_SECRET=keep\nELYRA_VERSION=5.2.0\n"},
	}
	for _, c := range cases {
		if got := setEnvVersionValue(c.in, c.key, c.version); got != c.want {
			t.Fatalf("setEnvVersionValue(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestPrepareGuarddStaging(t *testing.T) {
	dir := t.TempDir()
	exec := &systemUpgradeExecutor{deployDir: dir}
	if err := os.MkdirAll(exec.binDir(), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(exec.newBinaryPath(), []byte("newbin"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(exec.newWebDir(), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(exec.newWebDir(), "index.html"), []byte("web"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(exec.envPath(), []byte("JWT_SECRET=keep\nELYRA_VERSION=1.0.0\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := prepareGuarddStaging(exec, "5.2.0", nil); err != nil {
		t.Fatal(err)
	}
	staging := filepath.Join(dir, "staging")
	if data, err := os.ReadFile(filepath.Join(staging, "bin", "Elyra-Panel")); err != nil || string(data) != "newbin" {
		t.Fatalf("staged bin: %q %v", data, err)
	}
	if data, err := os.ReadFile(filepath.Join(staging, "web", "index.html")); err != nil || string(data) != "web" {
		t.Fatalf("staged web: %q %v", data, err)
	}
	env, err := os.ReadFile(filepath.Join(staging, "env"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(env), "ELYRA_VERSION=5.2.0") || !strings.Contains(string(env), "JWT_SECRET=keep") {
		t.Fatalf("staged env: %s", env)
	}
}

func TestGuarddSubmitSwapOverUnixSocket(t *testing.T) {
	dir := t.TempDir()
	socket := filepath.Join(dir, "guard.sock")
	listener, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	got := make(chan map[string]string, 1)
	mux := http.NewServeMux()
	mux.HandleFunc("/swap", func(w http.ResponseWriter, r *http.Request) {
		var req map[string]string
		_ = json.NewDecoder(r.Body).Decode(&req)
		got <- req
		w.WriteHeader(http.StatusOK)
	})
	srv := &http.Server{Handler: mux}
	go srv.Serve(listener)
	defer srv.Close()

	// 复用生产 socket 路径常量:测试通过环境不可行,改为临时把常量路径做成变量
	t.Setenv("PANEL_DEPLOY_DIR", dir)
	// guarddSubmitSwap 走常量路径;这里直接验证函数在真实 socket 上工作,
	// 用符号链接把 /run/elyra-guard 指到临时目录(仅本测试,root 才可行)。
	_ = os.MkdirAll("/run/elyra-guard", 0o755)
	_ = os.Remove(guarddSocketPath)
	if err := os.Symlink(socket, guarddSocketPath); err != nil {
		t.Skipf("cannot link /run/elyra-guard: %v", err)
	}
	defer os.Remove(guarddSocketPath)

	if err := guarddSubmitSwap(filepath.Join(dir, "staging"), "5.2.0"); err != nil {
		t.Fatal(err)
	}
	select {
	case req := <-got:
		if req["version"] != "5.2.0" || req["staging"] == "" {
			t.Fatalf("req = %v", req)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no request received")
	}
}
