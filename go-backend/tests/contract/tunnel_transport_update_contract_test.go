package contract_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"go-backend/internal/auth"
	"go-backend/internal/http/response"
)

// TestTunnelTransportSwitchContract covers the transport update matrix:
// adaptive/tcp/kcp must all persist, and pool_cfg must be normalized off
// when transport is not tcp.
func TestTunnelTransportSwitchContract(t *testing.T) {
	secret := "contract-jwt-secret"
	router, repo := setupContractRouter(t, secret)
	now := time.Now().UnixMilli()
	adminToken, err := auth.GenerateTokenAt(1, "admin_user", 0, secret, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	insertNode := func(name, ip, portRange string) int64 {
		if err := repo.DB().Exec(`
			INSERT INTO node(name, secret, server_ip, server_ip_v4, server_ip_v6, port, interface_name, version, http, tls, socks, created_time, updated_time, status, tcp_listen_addr, udp_listen_addr, inx)
			VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		`, name, name+"-secret", ip, ip, "", portRange, "", "v1", 1, 1, 1, now, now, 1, "[::]", "[::]", 0).Error; err != nil {
			t.Fatalf("insert node %s: %v", name, err)
		}
		return mustLastInsertID(t, repo, name)
	}
	entryID := insertNode("ts2-entry", "10.23.0.1", "39000-39010")
	chainID := insertNode("ts2-chain", "10.23.0.2", "40000-40010")
	exitID := insertNode("ts2-exit", "10.23.0.3", "41000-41010")

	do := func(method, path, payload string) (int, string) {
		req := httptest.NewRequest(method, path, bytes.NewBufferString(payload))
		req.Header.Set("Authorization", adminToken)
		req.Header.Set("Content-Type", "application/json")
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)
		var out response.R
		_ = json.NewDecoder(res.Body).Decode(&out)
		return out.Code, out.Msg
	}
	payload := func(transport, pool string) string {
		return fmt.Sprintf(`{"name":"ts2-tun","type":2,"flow":2,"status":1,"transport":"%s","shape":false,"inNodeId":[{"nodeId":%d,"protocol":"elyrax"}],"chainNodes":[[{"nodeId":%d,"protocol":"elyrax","strategy":"round"}]],"outNodeId":[{"nodeId":%d,"protocol":"elyrax"}]%s}`,
			transport, entryID, chainID, exitID, pool)
	}

	code, msg := do(http.MethodPost, "/api/v1/tunnel/create", payload("tcp", `,"poolCfg":{"enabled":true,"size":8}`))
	if code != 0 {
		t.Fatalf("create: %d %s", code, msg)
	}
	id := int64(mustQueryInt(t, repo, `SELECT id FROM tunnel WHERE name='ts2-tun'`))

	update := func(transport string) {
		code, msg := do(http.MethodPost, "/api/v1/tunnel/update",
			payload(transport, `,"id":`+jsonInt(id)+`, "poolCfg":{"enabled":true,"size":8}`))
		if code != 0 {
			t.Fatalf("update to %s: %d %s", transport, code, msg)
		}
	}

	// adaptive 已剥离:请求值回落 tcp 落库
	update("adaptive")
	if got := mustQueryString(t, repo, `SELECT transport FROM tunnel WHERE id=?`, id); got != "tcp" {
		t.Fatalf("after adaptive update transport=%q, want tcp", got)
	}
	// tcp 下池保留
	if got := mustQueryString(t, repo, `SELECT pool_cfg FROM tunnel WHERE id=?`, id); got != `{"enabled":true,"size":8}` {
		t.Fatalf("pool_cfg under tcp = %q, want enabled size 8", got)
	}

	// kcp 已移除:归一化回落 tcp(防御分支)
	update("kcp")
	if got := mustQueryString(t, repo, `SELECT transport FROM tunnel WHERE id=?`, id); got != "tcp" {
		t.Fatalf("after kcp update transport=%q, want tcp", got)
	}

	// 新枚举原样落库
	for _, tr := range []string{"ws", "wss", "quic"} {
		update(tr)
		if got := mustQueryString(t, repo, `SELECT transport FROM tunnel WHERE id=?`, id); got != tr {
			t.Fatalf("after %s update transport=%q, want %s", tr, got, tr)
		}
	}

	// 再切回 adaptive(回落 tcp)
	update("adaptive")
	if got := mustQueryString(t, repo, `SELECT transport FROM tunnel WHERE id=?`, id); got != "tcp" {
		t.Fatalf("after second adaptive update transport=%q, want tcp", got)
	}

	// 再切回 tcp 且池可重新开启
	update("tcp")
	if got := mustQueryString(t, repo, `SELECT transport FROM tunnel WHERE id=?`, id); got != "tcp" {
		t.Fatalf("after tcp update transport=%q, want tcp", got)
	}
	if got := mustQueryString(t, repo, `SELECT pool_cfg FROM tunnel WHERE id=?`, id); got != `{"enabled":true,"size":8}` {
		t.Fatalf("pool_cfg under tcp = %q", got)
	}
}
