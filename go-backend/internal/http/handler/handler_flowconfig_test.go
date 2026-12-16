package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"go-backend/internal/security"
	"go-backend/internal/store/model"
	"go-backend/internal/store/repo"
)

// TestFlowConfigDecryptFailureIsVisible guards CROSS-012: a /flow/config
// body whose ciphertext cannot be decrypted must produce a 400 instead of a
// silent "ok", so the agent can detect that orphan cleanup did not run.
func TestFlowConfigDecryptFailureIsVisible(t *testing.T) {
	// 与 handler 使用同一加密器但用不同 secret 加密:解密必然失败。
	crypto, err := security.NewAESCrypto("other-secret")
	if err != nil {
		t.Fatal(err)
	}
	cipher, err := crypto.Encrypt([]byte(`{"services":[]}`))
	if err != nil {
		t.Fatal(err)
	}
	wrap, err := json.Marshal(map[string]interface{}{
		"encrypted": true,
		"data":      cipher,
		"timestamp": int64(0),
	})
	if err != nil {
		t.Fatal(err)
	}

	r, err := repo.Open(t.TempDir() + "/flowcfg.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.Close() })
	if err := r.DB().Create(&model.Node{ID: 1, Name: "n1", Secret: "unit-test", Status: 1}).Error; err != nil {
		t.Fatal(err)
	}
	h := &Handler{repo: r}
	req := httptest.NewRequest("POST", "/flow/config?secret=unit-test", strings.NewReader(string(wrap)))
	res := httptest.NewRecorder()
	h.flowConfig(res, req)

	if res.Code != 400 {
		t.Fatalf("status = %d, want 400", res.Code)
	}
	if !strings.Contains(res.Body.String(), "decrypt_failed") {
		t.Fatalf("body = %q, want decrypt_failed", res.Body.String())
	}
}

// TestFlowConfigRejectsOversizeBody guards ELYRA-013: bodies above
// maxFlowBodyBytes are rejected with 413 instead of being read unbounded.
func TestFlowConfigRejectsOversizeBody(t *testing.T) {
	r, err := repo.Open(t.TempDir() + "/flowbig.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.Close() })
	if err := r.DB().Create(&model.Node{ID: 1, Name: "n1", Secret: "unit-test", Status: 1}).Error; err != nil {
		t.Fatal(err)
	}
	h := &Handler{repo: r}
	big := strings.Repeat("x", maxFlowBodyBytes+1)
	req := httptest.NewRequest("POST", "/flow/config?secret=unit-test", strings.NewReader(big))
	res := httptest.NewRecorder()
	h.flowConfig(res, req)
	if res.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("status = %d, want 413", res.Code)
	}
}
