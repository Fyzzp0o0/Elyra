package handler

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestBuildTopologyNodesAttachesLatency(t *testing.T) {
	rows := []map[string]interface{}{
		{"id": int64(1), "name": "入口", "status": 1, "region": "hk", "serverIp": "1.2.3.4"},
		{"id": int64(2), "name": "落地", "status": 0, "region": "us"},
		{"id": int64(0), "name": "无效"},
	}
	probes := map[int64]reachProbe{
		1: {Points: []latencyPoint{
			{Name: "电信", OK: true, LatencyMs: 100},
			{Name: "联通", OK: true, LatencyMs: 60},
			{Name: "移动", OK: false, LossPct: 20},
		}},
	}
	nodes := buildTopologyNodes(rows, func(id int64) (reachProbe, bool) {
		p, ok := probes[id]
		return p, ok
	})
	if len(nodes) != 2 {
		t.Fatalf("nodes = %d, want 2", len(nodes))
	}
	if nodes[0].LatencyMs != 80 || !nodes[0].LatencyOK || nodes[0].LossPct != 20 {
		t.Fatalf("node 1 latency = %+v", nodes[0])
	}
	if nodes[1].LatencyOK {
		t.Fatalf("node 2 should have no latency yet")
	}
}

func TestBuildTopologyEdgesFromChains(t *testing.T) {
	tunnels := []map[string]interface{}{
		{
			"id": int64(7), "name": "hk-us", "entryNodeId": int64(1),
			"chainNodes": [][]map[string]interface{}{
				{
					{"nodeId": int64(1), "protocol": "elyrax", "chainType": 0},
					{"nodeId": int64(2), "protocol": "elyrax"},
				},
			},
		},
		{
			"id": int64(8), "name": "单跳", "entryNodeId": int64(3),
			"chainNodes": [][]map[string]interface{}{
				{{"nodeId": int64(3), "protocol": "elyrax"}},
			},
		},
		{
			"id": int64(9), "name": "悬空", "entryNodeId": int64(99),
			"chainNodes": [][]map[string]interface{}{
				{{"nodeId": int64(99), "protocol": "elyrax"}},
			},
		},
	}
	edges := buildTopologyEdges(tunnels, map[int64]bool{1: true, 2: true, 3: true})
	want := map[string]bool{
		"0|1|7": true, "1|2|7": true,
		"0|3|8": true,
	}
	if len(edges) != len(want) {
		t.Fatalf("edges = %+v", edges)
	}
	for _, e := range edges {
		key := fmt.Sprintf("%d|%d|%d", e.Source, e.Target, e.TunnelID)
		if !want[key] {
			t.Fatalf("unexpected edge %s in %+v", key, edges)
		}
		if e.Protocol != "elyrax" {
			t.Fatalf("edge %s protocol = %q", key, e.Protocol)
		}
	}
}

func TestBuildTopologyEdgesJSONShape(t *testing.T) {
	// The repository result is [][]map; a JSON round-trip yields
	// []interface{} of []interface{} of maps. tunnelChains must handle both.
	raw := `{"chainNodes":[[{"nodeId":1,"protocol":"elyrax"},{"nodeId":2,"protocol":"elyrax"}]]}`
	var decoded map[string]interface{}
	if err := json.Unmarshal([]byte(raw), &decoded); err != nil {
		t.Fatal(err)
	}
	tunnels := []map[string]interface{}{
		{"id": int64(7), "name": "hk-us", "entryNodeId": int64(1), "chainNodes": decoded["chainNodes"]},
	}
	edges := buildTopologyEdges(tunnels, map[int64]bool{1: true, 2: true})
	if len(edges) != 2 {
		t.Fatalf("edges = %+v", edges)
	}
}

func TestTopologyOverviewRequiresRepo(t *testing.T) {
	h := &Handler{nodeLatency: newNodeLatencyStore()}
	req := httptest.NewRequest(http.MethodPost, "/api/v1/topology/overview", nil)
	rec := httptest.NewRecorder()
	h.topologyOverview(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"code":-2`) {
		t.Fatalf("nil repo: %d %s", rec.Code, rec.Body.String())
	}
}
