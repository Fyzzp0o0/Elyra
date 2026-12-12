package contract_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"go-backend/internal/auth"
	"go-backend/internal/http/response"
)

// TestTunnelPoolCfgContract verifies the poolCfg API roundtrip and the
// backend normalization matrix (kcp / shape force it off).
func TestTunnelPoolCfgContract(t *testing.T) {
	secret := "contract-jwt-secret"
	router, repo := setupContractRouter(t, secret)
	now := time.Now().UnixMilli()

	adminToken, err := auth.GenerateTokenAt(1, "admin_user", 0, secret, time.Now())
	if err != nil {
		t.Fatalf("generate admin token: %v", err)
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
	entryID := insertNode("pool-entry", "10.21.0.1", "33000-33010")
	chainID := insertNode("pool-chain", "10.21.0.2", "34000-34010")
	exitID := insertNode("pool-exit", "10.21.0.3", "35000-35010")

	createTunnel := func(name, transport string, shape bool, poolCfg string) int64 {
		payload := `{"name":"` + name + `","type":2,"flow":2,"status":1,"transport":"` + transport + `","shape":` + boolStr(shape) + `,"inNodeId":[{"nodeId":` + jsonInt(entryID) + `,"protocol":"elyrax"}],"chainNodes":[[{"nodeId":` + jsonInt(chainID) + `,"protocol":"elyrax","strategy":"round"}]],"outNodeId":[{"nodeId":` + jsonInt(exitID) + `,"protocol":"elyrax"}]` + poolCfg + `}`
		req := httptest.NewRequest(http.MethodPost, "/api/v1/tunnel/create", bytes.NewBufferString(payload))
		req.Header.Set("Authorization", adminToken)
		req.Header.Set("Content-Type", "application/json")
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)
		var out response.R
		if err := json.NewDecoder(res.Body).Decode(&out); err != nil {
			t.Fatalf("decode: %v", err)
		}
		if out.Code != 0 {
			t.Fatalf("create %s failed: %d %q", name, out.Code, out.Msg)
		}
		return int64(mustQueryInt(t, repo, `SELECT id FROM tunnel WHERE name = ?`, name))
	}

	enabled := `,"poolCfg":{"enabled":true,"size":8}`
	oversized := `,"poolCfg":{"enabled":true,"size":64}`

	idTcp := createTunnel("pool-tcp", "tcp", false, enabled)
	idKcp := createTunnel("pool-kcp", "kcp", false, enabled) // kcp 已移除 → 回落 tcp,池保留
	idShape := createTunnel("pool-shape", "tcp", true, enabled)
	idBig := createTunnel("pool-big", "tcp", false, oversized)
	idAdaptive := createTunnel("pool-adaptive", "adaptive", false, enabled)
	idWS := createTunnel("pool-ws", "ws", false, enabled)
	idWSS := createTunnel("pool-wss", "wss", false, enabled)
	idQUIC := createTunnel("pool-quic", "quic", false, enabled)

	cases := []struct {
		id      int64
		wantCfg string // 数据库 pool_cfg 原文;"" = off
	}{
		{idTcp, `{"enabled":true,"size":8}`},
		{idKcp, `{"enabled":true,"size":8}`},
		{idShape, ""},
		{idBig, `{"enabled":true,"size":16}`},
		{idAdaptive, `{"enabled":true,"size":8}`},
		{idWS, `{"enabled":true,"size":8}`},
		{idWSS, `{"enabled":true,"size":8}`},
		{idQUIC, `{"enabled":true,"size":8}`},
	}
	for _, tc := range cases {
		got := mustQueryString(t, repo, `SELECT pool_cfg FROM tunnel WHERE id = ?`, tc.id)
		if got != tc.wantCfg {
			t.Fatalf("tunnel %d pool_cfg = %q, want %q", tc.id, got, tc.wantCfg)
		}
	}

	// 列表 API 附带 poolCfg 供前端回显
	req := httptest.NewRequest(http.MethodPost, "/api/v1/tunnel/list", bytes.NewBufferString("{}"))
	req.Header.Set("Authorization", adminToken)
	res := httptest.NewRecorder()
	router.ServeHTTP(res, req)
	var out response.R
	if err := json.NewDecoder(res.Body).Decode(&out); err != nil {
		t.Fatalf("decode list: %v", err)
	}
	items, _ := out.Data.([]interface{})
	found := map[string]map[string]interface{}{}
	for _, it := range items {
		m, _ := it.(map[string]interface{})
		name, _ := m["name"].(string)
		found[name] = m
	}
	if pc, ok := found["pool-tcp"]["poolCfg"].(map[string]interface{}); !ok || pc["enabled"] != true || int(pc["size"].(float64)) != 8 {
		t.Fatalf("list pool-tcp poolCfg = %v", found["pool-tcp"]["poolCfg"])
	}
	// kcp 已移除并回落 tcp:池照常暴露
	if pc, ok := found["pool-kcp"]["poolCfg"].(map[string]interface{}); !ok || pc["enabled"] != true {
		t.Fatalf("kcp(tcp-fallback) tunnel must expose poolCfg: %v", found["pool-kcp"]["poolCfg"])
	}

	// 更新持久化:transport 改 tcp + 开池,必须写入数据库并在列表回显
	payload := `{"id":` + jsonInt(idKcp) + `,"name":"pool-kcp","type":2,"flow":2,"status":1,"transport":"tcp","shape":false,"inNodeId":[{"nodeId":` + jsonInt(entryID) + `,"protocol":"elyrax"}],"chainNodes":[[{"nodeId":` + jsonInt(chainID) + `,"protocol":"elyrax","strategy":"round"}]],"outNodeId":[{"nodeId":` + jsonInt(exitID) + `,"protocol":"elyrax"}],"poolCfg":{"enabled":true,"size":8}}`
	req = httptest.NewRequest(http.MethodPost, "/api/v1/tunnel/update", bytes.NewBufferString(payload))
	req.Header.Set("Authorization", adminToken)
	res = httptest.NewRecorder()
	router.ServeHTTP(res, req)
	if err := json.NewDecoder(res.Body).Decode(&out); err != nil {
		t.Fatalf("decode update: %v", err)
	}
	if out.Code != 0 {
		t.Fatalf("update failed: %d %q", out.Code, out.Msg)
	}
	if got := mustQueryString(t, repo, `SELECT transport FROM tunnel WHERE id = ?`, idKcp); got != "tcp" {
		t.Fatalf("transport after update = %q, want tcp", got)
	}
	if got := mustQueryString(t, repo, `SELECT pool_cfg FROM tunnel WHERE id = ?`, idKcp); got != `{"enabled":true,"size":8}` {
		t.Fatalf("pool_cfg after update = %q", got)
	}
}

func boolStr(b bool) string {
	if b {
		return "true"
	}
	return "false"
}
