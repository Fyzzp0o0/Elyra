package kernel

import (
	"crypto/rand"
	"encoding/base64"
	"fmt"

	"golang.org/x/crypto/curve25519"
)

// RealityShellSpec carries the per-tunnel Reality material.
type RealityShellSpec struct {
	Port        int    // 监听端口(跳端口)
	DestPort    int    // 回环 ElyraX 监听端口
	ServerName  string // 借壳域名
	PrivateKey  string // x25519 私钥(base64)
	PublicKey   string // x25519 公钥(base64,拨号侧使用)
	ShortID     string // hex shortId
	OutboundTag string // 出站 tag
}

// NewRealityShellSpec generates the x25519 keypair and a random shortId.
func NewRealityShellSpec(port, destPort int, serverName, outboundTag string) (*RealityShellSpec, error) {
	priv := make([]byte, 32)
	if _, err := rand.Read(priv); err != nil {
		return nil, err
	}
	pub, err := curve25519.X25519(priv, curve25519.Basepoint)
	if err != nil {
		return nil, err
	}
	short := make([]byte, 8)
	if _, err := rand.Read(short); err != nil {
		return nil, err
	}
	return &RealityShellSpec{
		Port:        port,
		DestPort:    destPort,
		ServerName:  serverName,
		PrivateKey:  base64.RawURLEncoding.EncodeToString(priv),
		PublicKey:   base64.RawURLEncoding.EncodeToString(pub),
		ShortID:     fmt.Sprintf("%x", short),
		OutboundTag: outboundTag,
	}, nil
}

// Inbound builds the sing-box VLESS+Reality inbound that terminates the
// shell and forwards to the loopback ElyraX listener.
func (s *RealityShellSpec) Inbound() obj {
	return obj{
		"type":        "vless",
		"tag":         "tunnel-reality-in",
		"listen":      "0.0.0.0",
		"listen_port": s.Port,
		"users": []interface{}{obj{
			"uuid": "00000000-0000-0000-0000-000000000000",
			"flow": "xtls-rprx-vision",
		}},
		"tls": obj{
			"enabled":     true,
			"server_name": s.ServerName,
			"reality": obj{
				"enabled": true,
				"handshake": obj{
					"server": s.ServerName,
					"port":   443,
				},
				"private_key": s.PrivateKey,
				"short_id":    []interface{}{s.ShortID},
			},
		},
	}
}

// InboundRoute routes the shell inbound's traffic into the loopback
// ElyraX listener.
func (s *RealityShellSpec) InboundRoute() obj {
	return obj{
		"inbound":  []string{"tunnel-reality-in"},
		"outbound": s.directTargetTag(),
	}
}

func (s *RealityShellSpec) directTargetTag() string {
	return "tunnel-reality-target"
}

// TargetOutbound is the direct outbound hitting the loopback ElyraX
// listener, plus the rule that binds the shell inbound to it.
func (s *RealityShellSpec) TargetOutbound() (obj, obj) {
	o := obj{
		"type":             "direct",
		"tag":              s.directTargetTag(),
		"override_address": "127.0.0.1",
		"override_port":    s.DestPort,
	}
	return o, s.InboundRoute()
}

// Outbound builds the dialing side: a VLESS+Reality outbound toward the
// next hop (server = hop node host:port via dial_addr_override at render
// time).
func (s *RealityShellSpec) Outbound(serverHost string) obj {
	return obj{
		"type":        "vless",
		"tag":         s.OutboundTag,
		"server":      serverHost,
		"server_port": s.Port,
		"uuid":        "00000000-0000-0000-0000-000000000000",
		"flow":        "xtls-rprx-vision",
		"tls": obj{
			"enabled":     true,
			"server_name": s.ServerName,
			"reality": obj{
				"enabled":    true,
				"public_key": s.PublicKey,
				"short_id":   s.ShortID,
			},
			"utls": obj{
				"enabled":     true,
				"fingerprint": "chrome",
			},
		},
	}
}
