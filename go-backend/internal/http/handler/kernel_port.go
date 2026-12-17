package handler

import (
	"errors"
	"fmt"
	"go-backend/internal/kernel"
	"math/rand"
	"strings"
)

func (h *Handler) pickFreeInboundPort(nodeID, excludeInboundID int64) (int, error) {
	for i := 0; i < 64; i++ {
		port := 20000 + rand.Intn(40000)
		// Leave Protocol empty so random port picking avoids both TCP and UDP occupants.
		msg, err := h.inboundPortConflict(nodeID, "", kernel.Inbound{Port: port}, excludeInboundID)
		if err != nil {
			return 0, err
		}
		if msg == "" {
			return port, nil
		}
	}
	return 0, errors.New("未找到可用端口，请手动指定")
}

// portSpan is a port range an inbound occupies on its node.

// portSpan is a port range an inbound occupies on its node.
type portSpan struct {
	lo, hi int
	net    string // "tcp", "udp", or "tcp,udp" (empty treated as both)
	what   string
	isMain bool
}

// networksOverlap reports whether two L4 protocol lists ("tcp", "udp",
// "tcp,udp") share at least one protocol. Empty is treated as both.
func networksOverlap(a, b string) bool {
	aTCP, aUDP := networkFlags(a)
	bTCP, bUDP := networkFlags(b)
	return (aTCP && bTCP) || (aUDP && bUDP)
}

func networkFlags(net string) (tcp, udp bool) {
	if strings.TrimSpace(net) == "" {
		return true, true
	}
	for _, part := range strings.Split(net, ",") {
		switch strings.ToLower(strings.TrimSpace(part)) {
		case "tcp":
			tcp = true
		case "udp":
			udp = true
		}
	}
	if !tcp && !udp {
		return true, true
	}
	return tcp, udp
}

// inboundSpans lists the ports an inbound needs: its listen port, the
// loopback backend of a ShadowTLS front, and the UDP port-hopping range.

// inboundSpans lists the ports an inbound needs: its listen port, the
// loopback backend of a ShadowTLS front, and the UDP port-hopping range.
func inboundSpans(kernelType string, in kernel.Inbound) []portSpan {
	netSpec := "tcp,udp"
	if in.Protocol != "" {
		netSpec = in.NetworkOn(kernelType)
	}
	spans := []portSpan{{lo: in.Port, hi: in.Port, net: netSpec, what: "端口", isMain: true}}
	if bp := in.Settings.BackendPort; bp > 0 {
		spans = append(spans, portSpan{lo: bp, hi: bp, net: "tcp,udp", what: "后端端口"})
	}
	if lo, hi := in.HopRange(); lo > 0 {
		spans = append(spans, portSpan{lo: lo, hi: hi, net: "udp", what: "端口跳跃范围"})
	}
	return spans
}

// inboundPortConflict describes the first clash between the ports an
// inbound needs and what already runs on the node ("" when there is none).
// TCP-only and UDP-only inbounds may share a port number on the same node,
// and multiple SNI-bearing TCP inbounds may share the node's configured
// NodePortMux port when their SNIs are distinct.

// inboundPortConflict describes the first clash between the ports an
// inbound needs and what already runs on the node ("" when there is none).
// TCP-only and UDP-only inbounds may share a port number on the same node,
// and multiple SNI-bearing TCP inbounds may share the node's configured
// NodePortMux port when their SNIs are distinct.
func (h *Handler) inboundPortConflict(nodeID int64, kernelType string, in kernel.Inbound, excludeInboundID int64) (string, error) {
	mainNet := "tcp,udp"
	if in.Protocol != "" {
		mainNet = in.NetworkOn(kernelType)
	}
	spans := inboundSpans(kernelType, in)
	for _, sp := range spans {
		occ, err := h.repo.NodeForwardOrTunnelPortRangeOccupant(nodeID, sp.lo, sp.hi)
		if err != nil {
			return "", err
		}
		if occ != "" {
			return fmt.Sprintf("%s 已被%s占用", sp, occ), nil
		}
	}
	for _, sp := range spans {
		if sp.lo == sp.hi {
			continue
		}
		// A hop range inside the node's forwarding range would capture the
		// UDP traffic of forwards created there later.
		spec, err := h.repo.GetNodePortRange(nodeID)
		if err != nil {
			return "", err
		}
		if lo, hi := parsePortRangeMinMax(spec); lo > 0 && sp.overlaps(portSpan{lo: lo, hi: hi}) {
			return fmt.Sprintf("%s 与服务器的转发端口段 %s 重叠", sp, spec), nil
		}
	}

	mux, err := h.repo.GetNodePortMux(nodeID)
	if err != nil {
		return "", err
	}
	muxEnabled := mux != nil && mux.Enabled == 1 && mux.Port > 0
	inMuxed := muxEnabled && in.Protocol != "" && in.Port == mux.Port && networkHasTCP(mainNet)

	if muxEnabled {
		// Auto-picked ports (Protocol == "") must not collide with the mux port.
		if in.Protocol == "" && in.Port == mux.Port {
			return fmt.Sprintf("端口 %d 已被端口复用占用", mux.Port), nil
		}
		for _, sp := range spans {
			if !sp.isMain && networkHasTCP(sp.net) && sp.overlaps(portSpan{lo: mux.Port, hi: mux.Port}) {
				return fmt.Sprintf("%s 与端口复用端口 %d 冲突", sp, mux.Port), nil
			}
		}
	}

	var inSNI string
	if inMuxed {
		if in.AcceptProxyProtocol {
			return "端口复用入站暂不支持开启「获取真实 IP (PROXY protocol)」", nil
		}
		inSNI = inboundMuxSNI(in)
		if inSNI == "" {
			return fmt.Sprintf("服务器已开启端口 %d 复用，TCP 入站需配置 TLS / Reality / ShadowTLS 的 SNI 域名", mux.Port), nil
		}
		for _, ext := range parseMuxRulesJSON(mux.Rules) {
			if normalizeMuxSNI(ext.SNI) == inSNI {
				return fmt.Sprintf("SNI「%s」与端口复用的外部规则冲突", inSNI), nil
			}
		}
	}

	others, err := h.repo.ListNodeInboundsByNode(nodeID)
	if err != nil {
		return "", err
	}
	kernelTypeByID := make(map[int64]string)
	if len(others) > 0 {
		kernels, err := h.repo.ListNodeKernels(nodeID)
		if err != nil {
			return "", err
		}
		for _, k := range kernels {
			kernelTypeByID[k.ID] = k.KernelType
		}
	}
	for _, row := range others {
		if row.ID == excludeInboundID {
			continue
		}
		otherKT := kernelTypeByID[row.KernelID]
		var otherSpans []portSpan
		var other kernel.Inbound
		var otherMuxed bool
		if parsed, err := inboundFromModel(row); err == nil {
			other = parsed
			otherNet := other.NetworkOn(otherKT)
			otherMuxed = muxEnabled && row.Port == mux.Port && networkHasTCP(otherNet)
			otherSpans = inboundSpans(otherKT, other)
		} else if row.Port > 0 {
			otherSpans = []portSpan{{lo: row.Port, hi: row.Port, net: "tcp,udp", what: "端口", isMain: true}}
		}
		if row.MuxPort > 0 {
			otherSpans = append(otherSpans, portSpan{lo: row.MuxPort, hi: row.MuxPort, net: "tcp", what: "复用内部端口"})
		}
		for _, os := range otherSpans {
			for _, sp := range spans {
				if !sp.overlaps(os) || !networksOverlap(sp.net, os.net) {
					continue
				}
				if os.isMain {
					if sp.isMain && inMuxed && otherMuxed {
						if inSNI == inboundMuxSNI(other) {
							return fmt.Sprintf("端口 %d 复用时，SNI「%s」与入站「%s」冲突", mux.Port, inSNI, row.Name), nil
						}
						continue
					}
					return fmt.Sprintf("%s 已被其他节点服务（%s）占用", sp, row.Name), nil
				}
				return fmt.Sprintf("%s 与入站「%s」的%s 冲突", sp, row.Name, os), nil
			}
		}
	}
	return "", nil
}
