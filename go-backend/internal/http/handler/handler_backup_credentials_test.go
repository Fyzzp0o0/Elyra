package handler

import (
	"encoding/json"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"go-backend/internal/security"
	"go-backend/internal/store/model"
	"go-backend/internal/store/repo"
)

func seedBackupNode(t *testing.T, r *repo.Repository) {
	t.Helper()
	if err := r.DB().Create(&model.Node{ID: 1, Name: "n1", Secret: "node-secret-plain", ServerIP: "127.0.0.1", Port: "30000", Status: 1}).Error; err != nil {
		t.Fatal(err)
	}
}

// TestBackupExportScrubsSecretsByDefault guards ELYRA-054 step 1: default
// export strips node secrets; includeCredentials+password wraps the whole
// payload in an encrypted envelope.
func TestBackupExportScrubsSecretsByDefault(t *testing.T) {
	r, err := repo.Open(filepath.Join(t.TempDir(), "backup-cred.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.Close() })
	seedBackupNode(t, r)
	h := &Handler{repo: r}

	rec := httptest.NewRecorder()
	h.backupExport(rec, httptest.NewRequest("POST", "/api/v1/backup/export", strings.NewReader(`{"types":["nodes"]}`)))
	if rec.Code != 200 {
		t.Fatalf("export = %d", rec.Code)
	}
	if strings.Contains(rec.Body.String(), "node-secret-plain") {
		t.Fatal("default export must not contain node secrets")
	}

	rec2 := httptest.NewRecorder()
	h.backupExport(rec2, httptest.NewRequest("POST", "/api/v1/backup/export", strings.NewReader(`{"types":["nodes"],"includeCredentials":true,"password":"backup-pass-1"}`)))
	var env struct {
		Encrypted bool   `json:"encrypted"`
		Data      string `json:"data"`
	}
	if err := json.Unmarshal(rec2.Body.Bytes(), &env); err != nil || !env.Encrypted {
		t.Fatalf("credential export must be encrypted: %s err=%v", rec2.Body.String(), err)
	}
	crypto, _ := security.NewAESCrypto("backup-pass-1")
	plain, err := crypto.Decrypt(env.Data)
	if err != nil || !strings.Contains(string(plain), "node-secret-plain") {
		t.Fatalf("decrypted export missing secret: %v", err)
	}

	// 无密码的凭据导出必须拒绝。
	rec3 := httptest.NewRecorder()
	h.backupExport(rec3, httptest.NewRequest("POST", "/api/v1/backup/export", strings.NewReader(`{"types":["nodes"],"includeCredentials":true}`)))
	var out struct {
		Code int `json:"code"`
	}
	_ = json.Unmarshal(rec3.Body.Bytes(), &out)
	if out.Code != 400 {
		t.Fatalf("credential export without password must be rejected: %s", rec3.Body.String())
	}
}
