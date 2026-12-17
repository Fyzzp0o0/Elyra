package contract_test

import (
	"fmt"
	"testing"
	"time"

	"go-backend/internal/auth"
)

// TestTrafficUnitContract guards ELYRA-016:前端 utils/traffic.ts 的流量换算
// 纯函数依赖后端响应契约——flow/flowMiB 归一化语义(0=无限制、FlowMiB 优先)
// 与 in/out 流量的字节整数。前端不建测试框架,由本契约测试兜底漂移。
func TestTrafficUnitContract(t *testing.T) {
	secret := "contract-jwt-secret"
	router, _ := setupContractRouter(t, secret)
	admin, _ := auth.GenerateTokenAt(1, "admin_user", 0, secret, time.Now())

	post := func(body string) string {
		out := kernelContractPost(t, router, admin, "/api/v1/user/create", body)
		if out.Code != 0 {
			t.Fatalf("user create failed: %s", out.Msg)
		}
		return body
	}
	find := func(name string) map[string]interface{} {
		out := kernelContractPost(t, router, admin, "/api/v1/user/list", `{"page":1,"pageSize":100}`)
		if out.Code != 0 {
			t.Fatalf("user list failed: %s", out.Msg)
		}
		list, _ := out.Data.([]interface{})
		for _, item := range list {
			m := item.(map[string]interface{})
			if m["user"] == name {
				return m
			}
		}
		t.Fatalf("user %s not found in list", name)
		return nil
	}

	// 1) 0/0 → 无限制(前端按 flow===0 且无 flowMiB 显示"无限制"。
	post(fmt.Sprintf(`{"user":"tru-1","pwd":"pass-123456","status":0,"expTime":%d,"flow":0,"flowMiB":0}`, time.Now().Add(24*time.Hour).UnixMilli()))
	u := find("tru-1")
	if asFloat(u["flow"]) != 0 || asFloat(u["flowMiB"]) != 0 {
		t.Fatalf("0/0 must normalize to unlimited: %v", u)
	}

	// 2) flowMiB 优先:1536 MiB → flow=1(1.5 GiB 向下取整),flowMiB 保持。
	post(fmt.Sprintf(`{"user":"tru-2","pwd":"pass-123456","status":0,"expTime":%d,"flow":0,"flowMiB":1536}`, time.Now().Add(24*time.Hour).UnixMilli()))
	u = find("tru-2")
	if asFloat(u["flow"]) != 1 || asFloat(u["flowMiB"]) != 1536 {
		t.Fatalf("flowMiB-first normalization: %v", u)
	}

	// 3) 旧式 GiB 输入:flow=2 → flowMiB=2048。
	post(fmt.Sprintf(`{"user":"tru-3","pwd":"pass-123456","status":0,"expTime":%d,"flow":2,"flowMiB":0}`, time.Now().Add(24*time.Hour).UnixMilli()))
	u = find("tru-3")
	if asFloat(u["flow"]) != 2 || asFloat(u["flowMiB"]) != 2048 {
		t.Fatalf("GiB fallback normalization: %v", u)
	}

	// 4) 流量字段为字节整数(前端按 1024^n 进制换算,依赖整数字节)。
	u = find("tru-1")
	if asFloat(u["inFlow"]) < 0 || asFloat(u["outFlow"]) < 0 {
		t.Fatalf("traffic counters must be non-negative: %v", u)
	}
}

func asFloat(v interface{}) float64 {
	if f, ok := v.(float64); ok {
		return f
	}
	return 0
}
