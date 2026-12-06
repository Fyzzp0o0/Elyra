package handler

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
)

// Tunnel protocol names. ElyraX 是唯一主协议。
const (
	TunnelProtocolElyraX = "elyrax"
)

// Metadata keys the panel pushes to agents so the tunnel codec can
// establish the tunnel.
const (
	elyraxMetadataSecretKey = "elyrax.secret"
	elyraxMetadataRouteKey  = "elyrax.route"
)

// legacyTunnelProtocols maps pre-ElyraX protocol spellings (also produced by
// old frontend builds) to ElyraX. Reading legacy backups migrates them; the
// write path rejects everything except elyrax (see validateTunnelProtocol).
var legacyTunnelProtocols = map[string]bool{
	"secure":  true,
	"securex": true,
	"tls":     true,
}

// supportedTunnelProtocols is the set of tunnel protocols the agent can
// render. ElyraX 是唯一协议;历史协议已全部剥离。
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
	if strings.TrimSpace(state.Secret) == "" {
		return errors.New("隧道缺少密钥: 请重新保存隧道以生成 Secret")
	}
	return nil
}
