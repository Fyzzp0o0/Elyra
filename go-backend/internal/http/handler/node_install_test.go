package handler

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"go-backend/internal/http/response"
	"go-backend/internal/store/repo"
)

func TestNodeInstallPanelAddress(t *testing.T) {
	var limited atomic.Bool
	var calls atomic.Int32
	fakeGitHub(t, &limited, &calls)
	r, err := repo.Open(filepath.Join(t.TempDir(), "node-install.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.Close() })
	h := New(r, "unit-test-secret")
	nodeID := mustCreateLatencyNode(t, r, "install-node", 0, 0)

	for _, tc := range []struct {
		name    string
		address string
		missing bool
		valid   bool
	}{
		{name: "host-fallback", missing: true, valid: true},
		{name: "empty", valid: true},
		{name: "backend-url", address: " https://panel.example.com:6365/api/v1/ ", valid: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if !tc.missing {
				if err := r.UpsertConfig("panel_domain", tc.address, 0); err != nil {
					t.Fatal(err)
				}
			}
			// Bare-metal deployment has one install mode: the systemd script.
			// Every requested mode maps onto it.
			for _, mode := range []string{"script", "docker", "docker-compose", "all", ""} {
				req := httptest.NewRequest(http.MethodPost, "/api/v1/node/install",
					strings.NewReader(fmt.Sprintf(`{"id":%d,"mode":%q}`, nodeID, mode)))
				rec := httptest.NewRecorder()
				h.nodeInstall(rec, req)
				var out response.R
				if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
					t.Fatal(err)
				}
				if !tc.valid {
					if out.Code != -1 {
						t.Fatalf("%s: expected failure, got %+v", mode, out)
					}
					continue
				}
				if out.Code != 0 {
					t.Fatalf("%s: %s", mode, rec.Body.String())
				}
				if tc.name == "backend-url" && !strings.Contains(rec.Body.String(), "panel.example.com:6365") {
					t.Fatalf("%s: %s", mode, rec.Body.String())
				}
				if (tc.name == "host-fallback" || tc.name == "empty") && !strings.Contains(rec.Body.String(), "-a example.com:443 ") {
					t.Fatalf("%s did not fall back to request host: %s", mode, rec.Body.String())
				}
				if strings.Contains(rec.Body.String(), "https://panel.example.com:6365/api/v1/") {
					t.Fatalf("%s did not normalize backend URL: %s", mode, rec.Body.String())
				}
			}
		})
	}
}

// TestNodeInstallCommandIsSystemdOnly checks the generated command installs
// the agent as a native service and never references Docker images.
func TestNodeInstallCommandIsSystemdOnly(t *testing.T) {
	var limited atomic.Bool
	var calls atomic.Int32
	fakeGitHub(t, &limited, &calls)
	r, err := repo.Open(filepath.Join(t.TempDir(), "node-install.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.Close() })
	if err := r.UpsertConfig("ip", "panel.example.com:6365", 0); err != nil {
		t.Fatal(err)
	}
	// 代理默认关闭(可靠性优先);测试显式开启并指定 URL。
	if err := r.UpsertConfig("github_proxy_enabled", "true", 0); err != nil {
		t.Fatal(err)
	}
	if err := r.UpsertConfig("github_proxy_url", "https://mirror.example.com", 0); err != nil {
		t.Fatal(err)
	}
	h := New(r, "unit-test-secret")
	nodeID := mustCreateLatencyNode(t, r, "install-node", 0, 0)

	req := httptest.NewRequest(http.MethodPost, "/api/v1/node/install",
		strings.NewReader(fmt.Sprintf(`{"id":%d,"mode":"all"}`, nodeID)))
	rec := httptest.NewRecorder()
	h.nodeInstall(rec, req)

	var out struct {
		Code int                 `json:"code"`
		Data nodeInstallCommands `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if out.Code != 0 {
		t.Fatalf("code = %d, want 0: %s", out.Code, rec.Body.String())
	}
	if out.Data.Script == "" {
		t.Fatal("script install command is empty")
	}
	for _, want := range []string{
		"releases/download/agent-v1.0.0/install.sh",
		"example.com:443",
		"-t ",
	} {
		if !strings.Contains(out.Data.Script, want) {
			t.Fatalf("install command missing %q: %s", want, out.Data.Script)
		}
	}
	for _, forbidden := range []string{"docker", "ghcr.io", "compose"} {
		if strings.Contains(out.Data.Script, forbidden) {
			t.Fatalf("install command references %q: %s", forbidden, out.Data.Script)
		}
	}
}

// TestNodeInstallProxyCommandPrefersProxyURL checks the GitHub proxy path.
func TestNodeInstallProxyCommandPrefersProxyURL(t *testing.T) {
	var limited atomic.Bool
	var calls atomic.Int32
	fakeGitHub(t, &limited, &calls)
	r, err := repo.Open(filepath.Join(t.TempDir(), "node-install.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.Close() })
	if err := r.UpsertConfig("ip", "panel.example.com:6365", 0); err != nil {
		t.Fatal(err)
	}
	// 代理默认关闭(可靠性优先);测试显式开启并指定 URL。
	if err := r.UpsertConfig("github_proxy_enabled", "true", 0); err != nil {
		t.Fatal(err)
	}
	if err := r.UpsertConfig("github_proxy_url", "https://mirror.example.com", 0); err != nil {
		t.Fatal(err)
	}
	h := New(r, "unit-test-secret")
	nodeID := mustCreateLatencyNode(t, r, "install-node", 0, 0)

	req := httptest.NewRequest(http.MethodPost, "/api/v1/node/install",
		strings.NewReader(fmt.Sprintf(`{"id":%d,"mode":"script"}`, nodeID)))
	rec := httptest.NewRecorder()
	h.nodeInstall(rec, req)

	var out struct {
		Data nodeInstallCommands `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.Data.Script, "PROXY_ENABLED=true PROXY_URL=https://mirror.example.com") {
		t.Fatalf("install command missing proxy variables: %s", out.Data.Script)
	}
}
