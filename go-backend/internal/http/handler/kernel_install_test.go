package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"go-backend/internal/kernel"
	"go-backend/internal/store/model"
)

func TestSingboxLatestInstallUsesReleaseVersion(t *testing.T) {
	t.Setenv("GITHUB_TOKEN", "")
	var releaseLookups atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/repos/SagerNet/sing-box/releases/latest" {
			t.Errorf("unexpected release lookup: %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
			return
		}
		switch releaseLookups.Add(1) {
		case 1:
			_, _ = w.Write([]byte(`{"tag_name":"v1.14.6"}`))
		case 2:
			_, _ = w.Write([]byte(`{"tag_name":"v1.14.7"}`))
		default:
			w.WriteHeader(http.StatusBadGateway)
		}
	}))
	t.Cleanup(upstream.Close)
	previousAPI := ghMirrorBases.api
	ghMirrorBases.api = upstream.URL
	t.Cleanup(func() { ghMirrorBases.api = previousAPI })

	agent := newCleanupAgent(t)
	h := agent.h
	previous := &model.NodeKernel{
		NodeID: 1, KernelType: kernel.TypeSingbox, Version: "latest",
		InstalledVersion: "sing-box version 1.14.4", Enabled: 1,
	}
	if err := h.repo.CreateNodeKernel(previous); err != nil {
		t.Fatal(err)
	}
	install := func(version string) (int, string) {
		t.Helper()
		body := strings.NewReader(`{"nodeId":1,"kernelType":"singbox","version":"` + version + `"}`)
		req := httptest.NewRequest(http.MethodPost, "/api/v1/kernel/install", body)
		rec := httptest.NewRecorder()
		h.kernelInstall(rec, req)
		var result struct {
			Code int    `json:"code"`
			Msg  string `json:"msg"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		return result.Code, result.Msg
	}
	for i, want := range []string{"1.14.6", "1.14.7"} {
		if code, msg := install("latest"); code != 0 {
			t.Fatalf("install %d (latest): %d %s", i, code, msg)
		}
		installed, err := h.repo.GetNodeKernelByType(1, kernel.TypeSingbox)
		if err != nil || installed == nil || installed.Version != want {
			t.Fatalf("install %d: got %+v, %v; want version %s", i, installed, err, want)
		}
	}
	if code, msg := install("1.14.6"); code != 0 || releaseLookups.Load() != 2 {
		t.Fatalf("explicit version must work without latest lookup: %d %s", code, msg)
	}
}
