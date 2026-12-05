package handler

import (
	"strings"

	"go-backend/internal/kernel"
)

// realityServerNamePool is the borrowed-server pool for the Reality shell.
// 这些域名应保持面板可控;生产环境可在设置里配置真实站点池。
var realityServerNamePool = []string{
	"www.microsoft.com",
	"www.apple.com",
	"www.cloudflare.com",
}

// RealityMaterial carries the per-tunnel Reality key material.
type RealityMaterial struct {
	PrivateKey string
	PublicKey  string
	ShortID    string
	ServerName string
}

// generateRealityMaterial builds a fresh keypair + shortId + borrows a
// server name from the pool (rotating by tunnel id).
func generateRealityMaterial(tunnelID int64) (*RealityMaterial, error) {
	serverName := realityServerNamePool[tunnelID%int64(len(realityServerNamePool))]
	spec, err := kernel.NewRealityShellSpec(0, 0, serverName, "tunnel-reality-out")
	if err != nil {
		return nil, err
	}
	return &RealityMaterial{
		PrivateKey: spec.PrivateKey,
		PublicKey:  spec.PublicKey,
		ShortID:    spec.ShortID,
		ServerName: serverName,
	}, nil
}

// ensureRealityMaterial loads existing material or generates it when the
// tunnel switches to the Reality shell.
func (h *Handler) ensureRealityMaterial(tunnelID int64, shell string, existing *RealityMaterial) (*RealityMaterial, error) {
	if shell != "reality" {
		return nil, nil
	}
	if existing != nil && strings.TrimSpace(existing.PrivateKey) != "" {
		return existing, nil
	}
	return generateRealityMaterial(tunnelID)
}

func realityKeyOf(st *tunnelCreateState) string {
	if st.RealityMaterial == nil {
		return ""
	}
	return st.RealityMaterial.PrivateKey
}

func realityShortIDOf(st *tunnelCreateState) string {
	if st.RealityMaterial == nil {
		return ""
	}
	return st.RealityMaterial.ShortID
}

func realityServerNameOf(st *tunnelCreateState) string {
	if st.RealityMaterial == nil {
		return ""
	}
	return st.RealityMaterial.ServerName
}
