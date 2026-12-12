package handler

import (
	"encoding/hex"
	"strings"
	"testing"
)

func TestValidateTunnelProtocol(t *testing.T) {
	// 产品策略:写入路径仅接受 elyrax;历史拼写只经 normalize 映射。
	for _, p := range []string{"elyrax", "ELYRAX", " Elyrax "} {
		if err := validateTunnelProtocol(p); err != nil {
			t.Fatalf("validateTunnelProtocol(%q) = %v, want nil", p, err)
		}
	}
	for _, p := range []string{"secure", "securex", "tls", "mtls", "ws", "wss", "kcp", "invalid"} {
		if err := validateTunnelProtocol(p); err == nil {
			t.Fatalf("validateTunnelProtocol(%q) = nil, want error", p)
		}
	}
	if err := validateTunnelProtocol(""); err != nil {
		t.Fatalf("validateTunnelProtocol(\"\") = %v, want nil", err)
	}
	for legacy, want := range map[string]string{"secure": "elyrax", "securex": "elyrax", "tls": "elyrax", "": "elyrax"} {
		if got := normalizeTunnelProtocol(legacy); got != want {
			t.Fatalf("normalizeTunnelProtocol(%q) = %q, want %q", legacy, got, want)
		}
	}
}

func TestNormalizeTunnelProtocol(t *testing.T) {
	if got := normalizeTunnelProtocol(""); got != TunnelProtocolElyraX {
		t.Fatalf("normalizeTunnelProtocol(\"\") = %q, want elyrax", got)
	}
	if got := normalizeTunnelProtocol(" SECUREX "); got != "elyrax" {
		t.Fatalf("normalizeTunnelProtocol(\" SECUREX \") = %q, want elyrax", got)
	}
}

func TestNewTunnelSecret(t *testing.T) {
	a, b := newTunnelSecret(), newTunnelSecret()
	if a == b {
		t.Fatal("newTunnelSecret should be unique per call")
	}
	if len(a) != 64 {
		t.Fatalf("newTunnelSecret length = %d, want 64", len(a))
	}
	raw, err := hex.DecodeString(a)
	if err != nil || len(raw) != 32 {
		t.Fatalf("newTunnelSecret is not 32-byte hex: %v", err)
	}
}

func TestTunnelRuleID(t *testing.T) {
	if got := tunnelRuleID(7); got != "rule-7" {
		t.Fatalf("tunnelRuleID(7) = %q, want rule-7", got)
	}
}

// TestSecureChainConfigMetadata verifies the secure/securex metadata keys
// reach both the chain connector/dialer and the service handler/listener.
func TestSecureChainConfigMetadata(t *testing.T) {
	nodes := map[int64]*nodeRecord{
		1: {ID: 1, Name: "entry", ServerIP: "10.0.0.1", ServerIPv4: "10.0.0.1", TCPListenAddr: "[::]"},
		2: {ID: 2, Name: "exit", ServerIP: "10.0.0.2", ServerIPv4: "10.0.0.2", TCPListenAddr: "[::]"},
	}
	targets := []tunnelRuntimeNode{
		{NodeID: 2, Protocol: "elyrax", Port: 10001},
	}
	chain, err := buildTunnelChainConfig(7, 1, targets, nodes, "", "secret-hex", "tcp", false, false, TunnelPoolCfg{})
	if err != nil {
		t.Fatal(err)
	}
	hops := chain["hops"].([]map[string]interface{})
	nodeItems := hops[0]["nodes"].([]map[string]interface{})
	item := nodeItems[0]
	connector := item["connector"].(map[string]interface{})
	if connector["metadata"].(map[string]interface{})["elyrax.secret"] != "secret-hex" {
		t.Fatalf("connector missing elyrax.secret: %+v", connector)
	}
	if connector["metadata"].(map[string]interface{})["elyrax.route"] != "rule-7" {
		t.Fatalf("connector missing elyrax.route: %+v", connector)
	}
	dialer := item["dialer"].(map[string]interface{})
	if dialer["metadata"].(map[string]interface{})["elyrax.secret"] != "secret-hex" {
		t.Fatalf("dialer missing elyrax.secret: %+v", dialer)
	}
	if dialer["metadata"].(map[string]interface{})["elyrax.route"] != "rule-7" {
		t.Fatalf("dialer missing elyrax.route: %+v", dialer)
	}

	services := buildTunnelChainServiceConfig(7, targets[0], nodes[2], 1, "secret-hex", "tcp", false, false)
	svc := services[0]
	handlerCfg := svc["handler"].(map[string]interface{})
	if handlerCfg["metadata"].(map[string]interface{})["elyrax.secret"] != "secret-hex" {
		t.Fatalf("handler missing elyrax.secret: %+v", handlerCfg)
	}
	listener := svc["listener"].(map[string]interface{})
	if listener["metadata"].(map[string]interface{})["elyrax.secret"] != "secret-hex" {
		t.Fatalf("listener missing %s: %+v", elyraxMetadataSecretKey, listener)
	}
	if listener["metadata"].(map[string]interface{})["elyrax.route"] != "rule-7" {
		t.Fatalf("listener missing elyrax.route: %+v", listener)
	}
}

// TestNonCodecChainConfigOmitsMetadata verifies protocols without a codec
// carry no tunnel metadata.
func TestNonCodecChainConfigOmitsMetadata(t *testing.T) {
	nodes := map[int64]*nodeRecord{
		1: {ID: 1, Name: "entry", ServerIP: "10.0.0.1", ServerIPv4: "10.0.0.1", TCPListenAddr: "[::]"},
		2: {ID: 2, Name: "exit", ServerIP: "10.0.0.2", ServerIPv4: "10.0.0.2", TCPListenAddr: "[::]"},
	}
	targets := []tunnelRuntimeNode{
		{NodeID: 2, Protocol: "udp", Port: 10001},
	}
	chain, err := buildTunnelChainConfig(7, 1, targets, nodes, "", "secret-hex", "tcp", false, false, TunnelPoolCfg{})
	if err != nil {
		t.Fatal(err)
	}
	hops := chain["hops"].([]map[string]interface{})
	nodeItems := hops[0]["nodes"].([]map[string]interface{})
	item := nodeItems[0]
	connector := item["connector"].(map[string]interface{})
	if connector["metadata"] != nil {
		if _, ok := connector["metadata"].(map[string]interface{})[elyraxMetadataSecretKey]; ok {
			t.Fatal("tls connector must not carry secure metadata")
		}
	}
	dialer := item["dialer"].(map[string]interface{})
	if dialer["metadata"] != nil {
		if _, ok := dialer["metadata"].(map[string]interface{})[elyraxMetadataSecretKey]; ok {
			t.Fatal("tls dialer must not carry secure metadata")
		}
	}
}

func TestElyraXMetadataKeysStable(t *testing.T) {
	// The agent (go-gost) reads these exact keys; keep them in sync.
	if elyraxMetadataSecretKey != "elyrax.secret" {
		t.Fatalf("elyraxMetadataSecretKey = %q", elyraxMetadataSecretKey)
	}
	if elyraxMetadataRouteKey != "elyrax.route" {
		t.Fatalf("elyraxMetadataRouteKey = %q", elyraxMetadataRouteKey)
	}
	if !strings.HasPrefix(tunnelRuleID(1), "rule-") {
		t.Fatal("rule id must use the verified rule-<id> format")
	}
}

// TestTunnelObfsMetadata 验证 obfs 开关同时下发到拨号器与监听器
// metadata(elyrax.obfs),且关闭时不携带。
func TestTunnelObfsMetadata(t *testing.T) {
	nodes := map[int64]*nodeRecord{
		1: {ID: 1, Name: "entry", ServerIP: "10.0.0.1", ServerIPv4: "10.0.0.1", TCPListenAddr: "[::]"},
		2: {ID: 2, Name: "exit", ServerIP: "10.0.0.2", ServerIPv4: "10.0.0.2", TCPListenAddr: "[::]"},
	}
	targets := []tunnelRuntimeNode{
		{NodeID: 2, Protocol: "elyrax", Port: 10001},
	}

	// 开启:链配置(dialer)+ 服务配置(listener)都应带 elyrax.obfs
	chain, err := buildTunnelChainConfig(8, 1, targets, nodes, "", "secret-hex", "tcp", false, true, TunnelPoolCfg{})
	if err != nil {
		t.Fatal(err)
	}
	item := chain["hops"].([]map[string]interface{})[0]["nodes"].([]map[string]interface{})[0]
	dialer := item["dialer"].(map[string]interface{})
	if got, _ := dialer["metadata"].(map[string]interface{})["elyrax.obfs"].(bool); !got {
		t.Fatalf("dialer metadata missing elyrax.obfs: %+v", dialer)
	}
	services := buildTunnelChainServiceConfig(8, targets[0], nodes[2], 1, "secret-hex", "tcp", false, true)
	listener := services[0]["listener"].(map[string]interface{})
	if got, _ := listener["metadata"].(map[string]interface{})["elyrax.obfs"].(bool); !got {
		t.Fatalf("listener metadata missing elyrax.obfs: %+v", listener)
	}

	// 关闭:不带
	chain, err = buildTunnelChainConfig(8, 1, targets, nodes, "", "secret-hex", "tcp", false, false, TunnelPoolCfg{})
	if err != nil {
		t.Fatal(err)
	}
	item = chain["hops"].([]map[string]interface{})[0]["nodes"].([]map[string]interface{})[0]
	dialer = item["dialer"].(map[string]interface{})
	if _, ok := dialer["metadata"].(map[string]interface{})["elyrax.obfs"]; ok {
		t.Fatalf("obfs 关闭时 dialer 不应携带 elyrax.obfs: %+v", dialer)
	}
}
