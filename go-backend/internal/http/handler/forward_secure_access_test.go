package handler

import (
	"testing"
)

func TestBuildForwardServiceConfigsSecureAccess(t *testing.T) {
	forward := &forwardRecord{
		ID:           1,
		UserID:       2,
		TunnelID:     3,
		RemoteAddr:   "1.1.1.1:443",
		Strategy:     "fifo",
		SecureAccess: 1,
	}
	tunnel := &tunnelRecord{ID: 3, Type: 2, Protocol: TunnelProtocolSecure, Secret: "abc123"}
	node := &nodeRecord{TCPListenAddr: "0.0.0.0", UDPListenAddr: "0.0.0.0"}

	services := buildForwardServiceConfigs("1_2_3", forward, tunnel, node, 4001, "")
	if len(services) != 2 {
		t.Fatalf("expected 2 services, got %d", len(services))
	}
	for _, service := range services {
		listener := service["listener"].(map[string]interface{})
		name := service["name"].(string)
		if name == "1_2_3_tcp" {
			if listener["type"] != TunnelProtocolSecure {
				t.Fatalf("tcp listener type = %v, want secure", listener["type"])
			}
			md := listener["metadata"].(map[string]interface{})
			if md[tunnelMetadataSecretKey] != "abc123" {
				t.Fatalf("listener missing %s: %+v", tunnelMetadataSecretKey, md)
			}
			if md[tunnelMetadataRuleIDKey] != "rule-3" {
				t.Fatalf("listener missing %s: %+v", tunnelMetadataRuleIDKey, md)
			}
		} else {
			if listener["type"] != "udp" {
				t.Fatalf("udp listener type = %v, want udp", listener["type"])
			}
		}
	}
}

func TestBuildForwardServiceConfigsSecureAccessIgnoredWhenDisabled(t *testing.T) {
	forward := &forwardRecord{ID: 1, UserID: 2, TunnelID: 3, RemoteAddr: "1.1.1.1:443", Strategy: "fifo"}
	tunnel := &tunnelRecord{ID: 3, Type: 2, Protocol: TunnelProtocolSecure, Secret: "abc123"}
	node := &nodeRecord{TCPListenAddr: "0.0.0.0", UDPListenAddr: "0.0.0.0"}

	services := buildForwardServiceConfigs("1_2_3", forward, tunnel, node, 4001, "")
	for _, service := range services {
		listener := service["listener"].(map[string]interface{})
		if service["name"] == "1_2_3_tcp" && listener["type"] != "tcp" {
			t.Fatalf("tcp listener type = %v, want tcp when disabled", listener["type"])
		}
	}
}

func TestBuildForwardServiceConfigsSecureAccessRequiresSecureTunnel(t *testing.T) {
	forward := &forwardRecord{ID: 1, UserID: 2, TunnelID: 3, RemoteAddr: "1.1.1.1:443", Strategy: "fifo", SecureAccess: 1}
	tunnel := &tunnelRecord{Type: 2, Protocol: "tls", Secret: "abc123"}
	node := &nodeRecord{TCPListenAddr: "0.0.0.0", UDPListenAddr: "0.0.0.0"}

	services := buildForwardServiceConfigs("1_2_3", forward, tunnel, node, 4001, "")
	for _, service := range services {
		listener := service["listener"].(map[string]interface{})
		if service["name"] == "1_2_3_tcp" && listener["type"] != "tcp" {
			t.Fatalf("tls tunnel must keep plain tcp listener, got %v", listener["type"])
		}
	}
}

func TestValidateForwardSecureAccess(t *testing.T) {
	if err := validateForwardSecureAccess(nil, 0); err != nil {
		t.Fatalf("disabled access must pass: %v", err)
	}
	if err := validateForwardSecureAccess(nil, 1); err == nil {
		t.Fatal("enabled without tunnel must fail")
	}
	if err := validateForwardSecureAccess(&tunnelRecord{Protocol: "tls"}, 1); err == nil {
		t.Fatal("tls tunnel must fail")
	}
	for _, p := range []string{TunnelProtocolSecure, TunnelProtocolSecureX} {
		if err := validateForwardSecureAccess(&tunnelRecord{Protocol: p}, 1); err != nil {
			t.Fatalf("%s tunnel must pass: %v", p, err)
		}
	}
}
