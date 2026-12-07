package handler

import (
	"fmt"
	"net/http"

	"go-backend/internal/http/response"
)

// Topology node: one canvas node per panel server. Latency fields come from
// the node's latest measurements against the configured reference points
// (node_latency.go); they stay zero while no round has completed.
type topologyNode struct {
	ID        int64   `json:"id"`
	Name      string  `json:"name"`
	Status    int     `json:"status"`
	Region    string  `json:"region"`
	ServerIP  string  `json:"serverIp"`
	LatencyMs int64   `json:"latencyMs,omitempty"`
	LatencyOK bool    `json:"latencyOk"`
	LossPct   float64 `json:"lossPct,omitempty"`
}

// Topology edge: a directed hop. Source 0 is the canvas' "用户" pseudo node
// (the tunnel's entry); real hops point from one panel node to the next in
// a tunnel chain.
type topologyEdge struct {
	Source     int64  `json:"source"`
	Target     int64  `json:"target"`
	TunnelID   int64  `json:"tunnelId"`
	TunnelName string `json:"tunnelName"`
	Protocol   string `json:"protocol,omitempty"`
	ChainType  int    `json:"chainType,omitempty"`
}

// buildTopologyNodes maps repository node rows to canvas nodes, attaching
// the latest latency measurement when the store has one.
func buildTopologyNodes(items []map[string]interface{}, latency func(int64) (reachProbe, bool)) []topologyNode {
	nodes := make([]topologyNode, 0, len(items))
	for _, item := range items {
		id := asInt64(item["id"], 0)
		if id <= 0 {
			continue
		}
		n := topologyNode{
			ID:       id,
			Name:     asString(item["name"]),
			Status:   asInt(item["status"], 0),
			Region:   asString(item["region"]),
			ServerIP: asString(item["serverIp"]),
		}
		if probe, ok := latency(id); ok {
			var sum int64
			var count int
			var loss float64
			for _, p := range probe.Points {
				if p.OK {
					sum += p.LatencyMs
					count++
				}
				if p.LossPct > loss {
					loss = p.LossPct
				}
			}
			if count > 0 {
				n.LatencyOK = true
				n.LatencyMs = sum / int64(count)
			}
			n.LossPct = loss
		}
		nodes = append(nodes, n)
	}
	return nodes
}

// buildTopologyEdges turns every tunnel chain into canvas edges: one edge
// from the 用户 pseudo node (0) to each chain's first hop, and one edge per
// consecutive hop pair. Hops referencing unknown nodes are dropped so the
// canvas never draws an edge to nothing.
func buildTopologyEdges(tunnels []map[string]interface{}, nodeIDs map[int64]bool) []topologyEdge {
	seen := map[string]bool{}
	edges := make([]topologyEdge, 0)
	add := func(e topologyEdge) {
		key := fmt.Sprintf("%d|%d|%d", e.Source, e.Target, e.TunnelID)
		if seen[key] {
			return
		}
		seen[key] = true
		edges = append(edges, e)
	}

	for _, t := range tunnels {
		tunnelID := asInt64(t["id"], 0)
		if tunnelID <= 0 {
			continue
		}
		tunnelName := asString(t["name"])
		chains := tunnelChains(t["chainNodes"])
		for _, chain := range chains {
			entryID := asInt64(t["entryNodeId"], 0)
			if len(chain) == 0 {
				if entryID > 0 && nodeIDs[entryID] {
					add(topologyEdge{Source: 0, Target: entryID, TunnelID: tunnelID, TunnelName: tunnelName})
				}
				continue
			}
			firstID := asInt64(chain[0]["nodeId"], 0)
			if firstID > 0 && nodeIDs[firstID] {
				add(topologyEdge{Source: 0, Target: firstID, TunnelID: tunnelID, TunnelName: tunnelName,
					Protocol: asString(chain[0]["protocol"]), ChainType: asInt(chain[0]["chainType"], 0)})
			}
			for i := 0; i+1 < len(chain); i++ {
				from := asInt64(chain[i]["nodeId"], 0)
				to := asInt64(chain[i+1]["nodeId"], 0)
				if from <= 0 || to <= 0 || !nodeIDs[from] || !nodeIDs[to] {
					continue
				}
				add(topologyEdge{Source: from, Target: to, TunnelID: tunnelID, TunnelName: tunnelName,
					Protocol: asString(chain[i+1]["protocol"])})
			}
		}
	}
	return edges
}

// tunnelChains normalizes the chainNodes field into [][]map, accepting both
// the in-process repository shape and the JSON-decoded []interface{} shape.
func tunnelChains(raw interface{}) [][]map[string]interface{} {
	switch v := raw.(type) {
	case [][]map[string]interface{}:
		return v
	case []interface{}:
		out := make([][]map[string]interface{}, 0, len(v))
		for _, item := range v {
			switch c := item.(type) {
			case []map[string]interface{}:
				out = append(out, c)
			case []interface{}:
				chain := make([]map[string]interface{}, 0, len(c))
				for _, hop := range c {
					if m, ok := hop.(map[string]interface{}); ok {
						chain = append(chain, m)
					}
				}
				out = append(out, chain)
			}
		}
		return out
	default:
		return nil
	}
}

// topologyOverview serves the data behind the /topology canvas page.
func (h *Handler) topologyOverview(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		response.WriteJSON(w, response.ErrDefault("请求失败"))
		return
	}
	if h == nil || h.repo == nil {
		response.WriteJSON(w, response.Err(-2, "database unavailable"))
		return
	}

	nodeRows, err := h.repo.ListNodes()
	if err != nil {
		response.WriteJSON(w, response.Err(-2, err.Error()))
		return
	}
	tunnels, err := h.repo.ListTunnels()
	if err != nil {
		response.WriteJSON(w, response.Err(-2, err.Error()))
		return
	}

	nodeIDs := make(map[int64]bool, len(nodeRows))
	for _, item := range nodeRows {
		if id := asInt64(item["id"], 0); id > 0 {
			nodeIDs[id] = true
		}
	}
	latency := func(id int64) (reachProbe, bool) {
		if h.nodeLatency == nil {
			return reachProbe{}, false
		}
		return h.nodeLatency.get(id)
	}

	response.WriteJSON(w, response.OK(map[string]interface{}{
		"nodes": buildTopologyNodes(nodeRows, latency),
		"edges": buildTopologyEdges(tunnels, nodeIDs),
	}))
}
