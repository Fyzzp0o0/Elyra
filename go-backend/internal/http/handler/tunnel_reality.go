package handler

import (
	"fmt"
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

// realityShellExtras builds the sing-box extra pieces for every Reality
// tunnel hop hosted on the node (inbound → loopback ElyraX;loopback
// mixed inbound → Reality outbound → next hop).
func (h *Handler) realityShellExtras(nodeID int64) (inbounds, outbounds, routes []interface{}, err error) {
	hops, err := h.repo.ListRealityTunnelHops(nodeID)
	if err != nil {
		return nil, nil, nil, err
	}
	for _, hop := range hops {
		if hop.Port <= 0 || hop.PrivateKey == "" || hop.ServerName == "" {
			continue
		}
		// 响应侧:Reality 入站(公开端口 → 127.0.0.1:port+20000)
		destPort := hop.Port + 20000
		key := hop.PrivateKey
		pub, perr := kernel.PublicKeyOf(key)
		if perr != nil {
			return nil, nil, nil, perr
		}
		inbound := kernel.RealityInboundWithMaterial(hop.Port, destPort, hop.ServerName, key, hop.ShortID)
		targetOut, targetRoute := kernel.RealityTargetOutbound(destPort)
		inbounds = append(inbounds, inbound)
		outbounds = append(outbounds, targetOut)
		routes = append(routes, targetRoute)

		// 拨号侧:本机回环 mixed 入站 → Reality 出站 → 下一跳
		if hop.NextHost != "" && hop.NextPort > 0 {
			tag := fmt.Sprintf("tunnel-reality-out-%d", hop.TunnelID)
			loopPort := hop.Port + 10000
			mixedIn := kernel.RealityLoopbackInbound(loopPort, tag)
			out := kernel.RealityOutboundWithMaterial(tag, hop.NextHost, hop.NextPort, hop.ServerName, pub, hop.ShortID)
			route := kernel.RealityLoopbackRoute(tag)
			inbounds = append(inbounds, mixedIn)
			outbounds = append(outbounds, out)
			routes = append(routes, route)
		}
	}
	return
}

// reapplyNodeKernelsBestEffort re-renders and re-applies the node's
// sing-box kernels so Reality shell pieces enter the config.
func (h *Handler) reapplyNodeKernelsBestEffort(nodeID int64) {
	kernels, err := h.repo.ListNodeKernels(nodeID)
	if err != nil {
		return
	}
	for _, k := range kernels {
		if k.Enabled != 1 {
			continue
		}
		payload, _, perr := h.buildKernelApplyPayloadWith(&k, nil)
		if perr != nil {
			continue
		}
		_, _ = h.sendNodeCommandWithTimeout(k.NodeID, "KernelApply", payload, kernelApplyTimeout, false, false)
	}
}
