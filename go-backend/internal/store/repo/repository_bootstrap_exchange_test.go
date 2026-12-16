package repo

import (
	"path/filepath"
	"testing"
	"time"

	"go-backend/internal/store/model"
)

func seedBootstrapNode(t *testing.T, r *Repository, secret, token string) *model.Node {
	t.Helper()
	if err := r.db.Create(&model.Node{ID: 1, Name: "n1", Secret: secret, ServerIP: "127.0.0.1", Port: "30000", Status: 1, BootstrapToken: sqlNullString(token)}).Error; err != nil {
		t.Fatal(err)
	}
	node, err := r.GetNodeByID(1)
	if err != nil || node == nil {
		t.Fatal(err)
	}
	return node
}

// TestBootstrapExchangeReplayWindow guards CROSS-003 方案 A:换密后的
// 5 分钟窗口内,同 token 重放得到同一新 secret(不再轮换),旧 secret
// 仍可认证;窗口过期后 token 视为已消费、旧 secret 失效。
func TestBootstrapExchangeReplayWindow(t *testing.T) {
	r, err := Open(filepath.Join(t.TempDir(), "bootstrap-window.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.Close() })
	old := bootstrapExchangeWindow
	bootstrapExchangeWindow = 200 * time.Millisecond
	t.Cleanup(func() { bootstrapExchangeWindow = old })

	node := seedBootstrapNode(t, r, "old-secret", "tok-1")

	ex1, err := r.RedeemNodeBootstrapToken(node, "tok-1", "new-secret-1")
	if err != nil || ex1 == nil || ex1.NewSecret != "new-secret-1" {
		t.Fatalf("first redeem = %+v err=%v", ex1, err)
	}
	// 旧 secret 窗口内可认证
	if n, err := r.GetNodeBySecret("old-secret"); err != nil || n == nil || n.ID != 1 {
		t.Fatalf("old secret must authenticate in window: %+v %v", n, err)
	}
	// 窗口内幂等重放:同一 token 返回同一新 secret,不再生成第三个
	node2, _ := r.GetNodeByID(1)
	ex2, err := r.RedeemNodeBootstrapToken(node2, "tok-1", "should-not-be-used")
	if err != nil || ex2 == nil || ex2.NewSecret != "new-secret-1" {
		t.Fatalf("replay = %+v err=%v, want same newSecret", ex2, err)
	}
	stored, _ := r.GetNodeByID(1)
	if stored.Secret != "new-secret-1" {
		t.Fatalf("secret rotated again: %q", stored.Secret)
	}

	// 窗口过期:token 已消费、旧 secret 失效
	time.Sleep(250 * time.Millisecond)
	node3, _ := r.GetNodeByID(1)
	if _, err := r.RedeemNodeBootstrapToken(node3, "tok-1", "another"); err == nil {
		t.Fatal("expired window must reject the consumed token")
	}
	if n, _ := r.GetNodeBySecret("old-secret"); n != nil {
		t.Fatal("old secret must stop authenticating after window expiry")
	}
	if n, err := r.GetNodeBySecret("new-secret-1"); err != nil || n == nil {
		t.Fatalf("new secret must still authenticate: %+v %v", n, err)
	}
}
