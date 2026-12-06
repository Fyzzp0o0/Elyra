package handler

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
)

// Tunnel protocol names. ElyraX 为唯一主协议;secure/securex 仅作旧数据
// 迁移窗口期的过渡保留。
const (
	TunnelProtocolElyraX  = "elyrax"
	TunnelProtocolSecure  = "secure"
	TunnelProtocolSecureX = "securex"
)

// Metadata keys the panel pushes to agents so the tunnel codec can
// establish the tunnel. ElyraX uses elyrax.secret/elyrax.route;the legacy
// Secure/SecureX codec uses secure.secret/secure.ruleId (go-gost/x/internal/secure).
const (
	tunnelMetadataSecretKey = "secure.secret"
	tunnelMetadataRuleIDKey = "secure.ruleId"

	elyraxMetadataSecretKey = "elyrax.secret"
	elyraxMetadataRouteKey  = "elyrax.route"
)

// legacyTunnelProtocols maps pre-ElyraX protocol spellings (also produced by
// old frontend builds) to ElyraX. Reading legacy backups migrates them; the
// write path rejects everything except elyrax (see validateTunnelProtocol).
var legacyTunnelProtocols = map[string]bool{
	TunnelProtocolSecure:  true,
	TunnelProtocolSecureX: true,
	"tls":                 true,
}

// supportedTunnelProtocols is the set of tunnel protocols the agent can
// render. "secure"/"securex" are the bare-metal Secure/SecureX protocols.
// 产品策略:链路协议只保留 Secure/SecureX(PFG 完全体),其余历史协议
// (TLS/WSS/TCP/MTLS/MWSS/MTCP/KCP)已全部剥离。
var supportedTunnelProtocols = map[string]bool{
	TunnelProtocolElyraX: true,
}

// normalizeTunnelProtocol lowercases and trims a protocol name, falling
// back to "secure" when empty.
func normalizeTunnelProtocol(protocol string) string {
	p := strings.ToLower(strings.TrimSpace(protocol))
	if p == "" || legacyTunnelProtocols[p] {
		return TunnelProtocolElyraX
	}
	return p
}

// validateTunnelProtocol rejects protocol names the agent cannot render.
func validateTunnelProtocol(protocol string) error {
	p := strings.ToLower(strings.TrimSpace(protocol))
	if p == "" {
		return nil // empty falls back to elyrax
	}
	if !supportedTunnelProtocols[p] {
		return fmt.Errorf("不支持的隧道协议: %s（仅支持 elyrax）", protocol)
	}
	return nil
}

// isSecureTunnelProtocol reports whether the protocol uses the
// Secure/SecureX codec (legacy).
func isSecureTunnelProtocol(protocol string) bool {
	p := strings.ToLower(strings.TrimSpace(protocol))
	return p == TunnelProtocolSecure || p == TunnelProtocolSecureX
}

// isElyraXTunnelProtocol reports whether the protocol is ElyraX.
func isElyraXTunnelProtocol(protocol string) bool {
	return strings.ToLower(strings.TrimSpace(protocol)) == TunnelProtocolElyraX
}

// tunnelCodecMetadata returns the metadata keys for a tunnel protocol.
// ElyraX → elyrax.secret/elyrax.route;legacy → secure.secret/secure.ruleId.
func tunnelCodecMetadata(protocol string) (secretKey, routeKey string, ok bool) {
	p := strings.ToLower(strings.TrimSpace(protocol))
	switch p {
	case TunnelProtocolElyraX:
		return elyraxMetadataSecretKey, elyraxMetadataRouteKey, true
	case TunnelProtocolSecure, TunnelProtocolSecureX:
		return tunnelMetadataSecretKey, tunnelMetadataRuleIDKey, true
	}
	return "", "", false
}

// newTunnelSecret returns the hex encoding of 32 random bytes, matching
// the verified key material requirements (SecureX needs exactly 32 bytes).
func newTunnelSecret() string {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		panic(fmt.Sprintf("secure: entropy source failed: %v", err))
	}
	return hex.EncodeToString(buf)
}

// tunnelRuleID is the rule identifier carried in the Secure handshake
// (verified format: "rule-<id>").
func tunnelRuleID(tunnelID int64) string {
	return fmt.Sprintf("rule-%d", tunnelID)
}

// validateTunnelSecretForRuntime rejects secure/securex tunnel runtimes
// whose key material is missing: a redeploy with an empty secret would be
// rejected by the agent after wiping the previous runtime.
func validateTunnelSecretForRuntime(state *tunnelCreateState) error {
	if state == nil {
		return nil
	}
	needsSecret := false
	for _, n := range append(append([]tunnelRuntimeNode(nil), state.InNodes...), state.OutNodes...) {
		if isSecureTunnelProtocol(n.Protocol) {
			needsSecret = true
			break
		}
	}
	if !needsSecret {
		for _, hop := range state.ChainHops {
			for _, n := range hop {
				if isSecureTunnelProtocol(n.Protocol) {
					needsSecret = true
					break
				}
			}
			if needsSecret {
				break
			}
		}
	}
	if needsSecret && strings.TrimSpace(state.Secret) == "" {
		return errors.New("secure/securex 隧道缺少密钥: 请重新保存隧道以生成 Secret")
	}
	return nil
}

// validateForwardSecureAccess rejects Secure client access on tunnels whose
// protocol cannot terminate a Secure/SecureX listener.
func validateForwardSecureAccess(tunnel *tunnelRecord, secureAccess int) error {
	if secureAccess == 0 {
		return nil
	}
	if tunnel == nil {
		return errors.New("Secure 接入需要指定隧道")
	}
	if !isSecureTunnelProtocol(tunnel.Protocol) {
		return errors.New("该隧道协议不支持 Secure 接入(仅 secure/securex 隧道可用)")
	}
	return nil
}

// normalizeTunnelShell restricts the shell field to known values.
func normalizeTunnelShell(shell string) string {
	if strings.ToLower(strings.TrimSpace(shell)) == "reality" {
		return "reality"
	}
	return "off"
}
