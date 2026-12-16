// Package e2e_test exercises the full panel chain against a running panel:
// login (with the forced admin password change) → node create → mock agent
// WebSocket connect (backup-address route) → online status and metrics →
// cleanup. Set ELYRA_E2E_BASE=http://127.0.0.1:6365 to run (CI does).
package e2e_test

import (
	"bytes"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"go-backend/internal/security"
)

const e2eEnvBase = "ELYRA_E2E_BASE"

func post(t *testing.T, base, path, token string, body map[string]interface{}) map[string]interface{} {
	t.Helper()
	data, _ := json.Marshal(body)
	req, err := http.NewRequest(http.MethodPost, base+path, bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", token)
	}
	client := http.DefaultClient
	if strings.HasPrefix(base, "https://") {
		client = &http.Client{Transport: &http.Transport{
			TLSClientConfig: &tls.Config{InsecureSkipVerify: true}, // #nosec G402 仅 CI 自签面板
		}}
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	defer resp.Body.Close()
	var out map[string]interface{}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatalf("%s: decode: %v", path, err)
	}
	return out
}

func asMap(v interface{}) map[string]interface{} {
	m, _ := v.(map[string]interface{})
	return m
}

func TestPanelE2EChain(t *testing.T) {
	base := strings.TrimRight(os.Getenv(e2eEnvBase), "/")
	if base == "" {
		t.Skipf("set %s to run the E2E chain", e2eEnvBase)
	}

	// 1. 默认账号登录(要求强制改密)
	out := post(t, base, "/api/v1/user/login", "", map[string]interface{}{
		"username": "admin_user", "password": "admin_user",
	})
	if code := asFloat(out["code"]); code != 0 {
		t.Fatalf("login: %v", out)
	}
	data := asMap(out["data"])
	if data["requirePasswordChange"] != true {
		t.Fatalf("requirePasswordChange = %v", data["requirePasswordChange"])
	}
	token, _ := data["token"].(string)
	if token == "" {
		t.Fatal("no token")
	}

	// 2. 修改密码(当前密码 admin_user → e2e 密码)
	newPass := fmt.Sprintf("e2e-pass-%d", time.Now().UnixNano()%1000000)
	// 默认用户名也会持续触发强制改密,一并改成 e2e 用户名。
	newUser := "e2e_admin"
	out = post(t, base, "/api/v1/user/updatePassword", token, map[string]interface{}{
		"newUsername": newUser, "currentPassword": "admin_user",
		"newPassword": newPass, "confirmPassword": newPass,
	})
	if code := asFloat(out["code"]); code != 0 {
		t.Fatalf("updatePassword: %v", out)
	}

	// 3. 新用户名+新密码重新登录
	out = post(t, base, "/api/v1/user/login", "", map[string]interface{}{
		"username": newUser, "password": newPass,
	})
	if code := asFloat(out["code"]); code != 0 {
		t.Fatalf("relogin: %v", out)
	}
	data = asMap(out["data"])
	if data["requirePasswordChange"] == true {
		t.Fatal("requirePasswordChange still true after change")
	}
	token, _ = data["token"].(string)

	// 4. 建节点(nftables 模式,创建即"在线待配置")
	out = post(t, base, "/api/v1/node/create", token, map[string]interface{}{
		"name": "e2e-node", "serverIp": "198.51.100.10",
	})
	if code := asFloat(out["code"]); code != 0 {
		t.Fatalf("node create: %v", out)
	}
	// 5. 从节点列表取 id(create 的响应不含节点数据)
	var nodeID int64
	out = post(t, base, "/api/v1/node/list", token, nil)
	if code := asFloat(out["code"]); code != 0 {
		t.Fatalf("node list: %v", out)
	}
	for _, item := range out["data"].([]interface{}) {
		m := asMap(item)
		if m["name"] == "e2e-node" {
			nodeID = int64(asFloat(m["id"]))
		}
	}
	if nodeID <= 0 {
		t.Fatal("node not found in list")
	}
	defer func() {
		post(t, base, "/api/v1/node/delete", token, map[string]interface{}{"id": nodeID})
	}()

	// 5b. 先填面板地址(安装命令需要),再生成安装命令提取引导 Token
	out = post(t, base, "/api/v1/config/update-single", token, map[string]interface{}{
		"name": "ip", "value": strings.TrimPrefix(base, "http://"),
	})
	if code := asFloat(out["code"]); code != 0 {
		t.Fatalf("set panel ip: %v", out)
	}
	out = post(t, base, "/api/v1/node/install", token, map[string]interface{}{"id": nodeID})
	if code := asFloat(out["code"]); code != 0 {
		t.Fatalf("node install: %v", out)
	}
	script, _ := asMap(out["data"])["script"].(string)
	bootstrap := lastArgOfScript(script)
	if bootstrap == "" {
		t.Fatalf("no bootstrap token in script: %q", script)
	}

	// 6. 模拟 agent:经备用地址(via=2)连接并上报指标
	wsURL := "ws" + strings.TrimPrefix(base, "http") + "/system-info?type=1&version=e2e-1.0&http=0&tls=0&socks=0&via=2"
	header := http.Header{}
	header.Set("X-Elyra-Bootstrap", bootstrap)
	dialer := *websocket.DefaultDialer
	if strings.HasPrefix(base, "https://") {
		dialer.TLSClientConfig = &tls.Config{InsecureSkipVerify: true} // #nosec G402 仅 CI 自签面板
	}
	conn, resp, err := dialer.Dial(wsURL, header)
	if err != nil {
		t.Fatalf("agent dial: %v (resp=%v)", err, resp)
	}
	defer conn.Close()
	if err := conn.WriteMessage(websocket.TextMessage, []byte(`{"type":"metric","data":{"uptime":123}}`)); err != nil {
		t.Fatal(err)
	}
	time.Sleep(1500 * time.Millisecond)

	// 7. 在线状态 + 备用连接字段
	out = post(t, base, "/api/v1/node/list", token, nil)
	if code := asFloat(out["code"]); code != 0 {
		t.Fatalf("node list after connect: %v", out)
	}
	found := false
	for _, item := range out["data"].([]interface{}) {
		m := asMap(item)
		if int64(asFloat(m["id"])) != nodeID {
			continue
		}
		found = true
		if asFloat(m["status"]) != 1 {
			t.Fatalf("node not online: %v", m)
		}
		if m["version"] != "e2e-1.0" {
			t.Fatalf("version = %v", m["version"])
		}
		if asFloat(m["fallbackVia"]) != 2 {
			t.Fatalf("fallbackVia = %v, want 2", m["fallbackVia"])
		}
		if asFloat(m["fallbackSince"]) <= 0 {
			t.Fatalf("fallbackSince = %v", m["fallbackSince"])
		}
	}
	if !found {
		t.Fatal("node disappeared from list")
	}

	// 8. 流量上报 v2 闭环(ELYRA-052 扩充):用 bootstrap 换回的节点
	// secret 走 X-Elyra-Secret 头(无 query,验证 CROSS-006),AES 信封
	// 加密 → /flow/upload/v2 → ack 确认 stream/sequence。
	nodeSecret := resp.Header.Get("X-Elyra-Secret")
	if nodeSecret == "" {
		t.Fatal("bootstrap response missing X-Elyra-Secret header")
	}
	streamHex := "0123456789abcdef0123456789abcdef" // 16B → 32 hex
	env, _ := json.Marshal(map[string]interface{}{
		"stream": streamHex, "sequence": 1, "items": []interface{}{},
	})
	crypto, err := security.NewAESCrypto(nodeSecret)
	if err != nil {
		t.Fatal(err)
	}
	cipher, err := crypto.Encrypt(env)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := json.Marshal(map[string]interface{}{
		"encrypted": true, "data": cipher, "timestamp": time.Now().Unix(),
	})
	req, err := http.NewRequest(http.MethodPost, base+"/flow/upload/v2", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Elyra-Secret", nodeSecret)
	client := http.DefaultClient
	if strings.HasPrefix(base, "https://") {
		client = &http.Client{Transport: &http.Transport{
			TLSClientConfig: &tls.Config{InsecureSkipVerify: true}, // #nosec G402 仅 CI 自签面板
		}}
	}
	upResp, err := client.Do(req)
	if err != nil {
		t.Fatalf("flow upload v2: %v", err)
	}
	defer upResp.Body.Close()
	var ack struct {
		Stream   string `json:"stream"`
		Sequence int64  `json:"sequence"`
		Error    string `json:"error"`
	}
	_ = json.NewDecoder(upResp.Body).Decode(&ack)
	if upResp.StatusCode != http.StatusOK || ack.Stream != streamHex || ack.Sequence != 1 || ack.Error != "" {
		t.Fatalf("flow upload v2 ack = %d %+v", upResp.StatusCode, ack)
	}
}

// lastArgOfScript returns the final argument of an install command line
// (the bootstrap token in buildNodeInstallCommand's output).
func lastArgOfScript(script string) string {
	fields := strings.Fields(script)
	if len(fields) == 0 {
		return ""
	}
	return fields[len(fields)-1]
}

func asFloat(v interface{}) float64 {
	switch n := v.(type) {
	case float64:
		return n
	case json.Number:
		f, _ := n.Float64()
		return f
	default:
		return 0
	}
}
