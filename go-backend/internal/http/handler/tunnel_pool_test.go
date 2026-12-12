package handler

import (
	"testing"
)

func TestTunnelPoolDialerMetadata(t *testing.T) {
	cases := []struct {
		name      string
		pool      TunnelPoolCfg
		transport string
		shape     bool
		wantPool  bool
		wantSize  int
	}{
		{"tcp 无整形开池", TunnelPoolCfg{Enabled: true, Size: 8}, "tcp", false, true, 8},
		{"adaptive 不再下发池(状态层先归一化 tcp)", TunnelPoolCfg{Enabled: true, Size: 8}, "adaptive", false, false, 0},
		{"kcp 忽略池", TunnelPoolCfg{Enabled: true, Size: 8}, "kcp", false, false, 0},
		{"整形忽略池", TunnelPoolCfg{Enabled: true, Size: 8}, "tcp", true, false, 0},
		{"关闭", TunnelPoolCfg{}, "tcp", false, false, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			d := buildTunnelDialerConfigWithTransport("elyrax", "deadbeef", "rule-1", tc.transport, tc.shape, false, tc.pool)
			md, _ := d["metadata"].(map[string]interface{})
			if tc.wantPool {
				if md["elyrax.pool"] != "on" {
					t.Fatalf("elyrax.pool missing: %v", md)
				}
				if md["elyrax.pool.size"] != tc.wantSize {
					t.Fatalf("elyrax.pool.size = %v, want %d", md["elyrax.pool.size"], tc.wantSize)
				}
			} else if md != nil && md["elyrax.pool"] == "on" {
				t.Fatalf("pool metadata must not be delivered: %v", md)
			}
		})
	}
}

func TestRequestPoolCfgNormalization(t *testing.T) {
	req := map[string]interface{}{
		"poolCfg": map[string]interface{}{"enabled": true, "size": 64},
	}
	cfg := requestPoolCfg(req, "tcp", false)
	if !cfg.Enabled {
		t.Fatal("expected enabled")
	}
	if cfg.Size > poolMaxSize {
		t.Fatalf("size must clamp, got %d", cfg.Size)
	}
	if got := tunnelPoolCfgJSON(cfg); got == "" {
		t.Fatal("json must not be empty")
	}

	// kcp/shape 一律关闭;adaptive 允许
	if cfg := requestPoolCfg(req, "kcp", false); cfg.Enabled {
		t.Fatal("kcp must disable pool")
	}
	// adaptive 已剥离:请求归一化层会先把 adaptive 回落 tcp;
	// requestPoolCfg 防御性只认 tcp
	if cfg := requestPoolCfg(req, "adaptive", false); cfg.Enabled {
		t.Fatal("adaptive must not enable pool at this layer")
	}
	if cfg := requestPoolCfg(req, "tcp", true); cfg.Enabled {
		t.Fatal("shape must disable pool")
	}
	if got := tunnelPoolCfgJSON(TunnelPoolCfg{}); got != "" {
		t.Fatalf("disabled must encode as empty, got %q", got)
	}
}
