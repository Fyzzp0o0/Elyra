package model

import "testing"

// TestTableNameContract guards ELYRA-050 (store/model 0 测试包):表名是
// 迁移/查询的公共契约,任何 TableName 漂移都会破坏既有部署的兼容性。
func TestTableNameContract(t *testing.T) {
	cases := []struct {
		model interface{ TableName() string }
		want  string
	}{
		{Node{}, "node"},
		{Tunnel{}, "tunnel"},
		{ChainTunnel{}, "chain_tunnel"},
		{Forward{}, "forward"},
		{ForwardPort{}, "forward_port"},
		{User{}, "user"},
		{UserQuota{}, "user_quota"},
		{MonitorPermission{}, "monitor_permission"},
		{ViteConfig{}, "vite_config"},
		{NodeTraffic{}, "node_traffic"},
	}
	for _, c := range cases {
		if got := c.model.TableName(); got != c.want {
			t.Fatalf("TableName() = %q, want %q", got, c.want)
		}
	}
}
