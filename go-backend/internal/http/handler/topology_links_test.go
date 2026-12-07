package handler

import (
	"path/filepath"
	"testing"

	"go-backend/internal/store/repo"
	"go-backend/internal/ws"
)

func TestNormalizeTopologyLink(t *testing.T) {
	cases := []struct {
		name    string
		in      topologyLink
		wantErr bool
	}{
		{"ok tcp", topologyLink{ID: " l1 ", FromNodeID: 1, Mode: "TCP", Host: "1.2.3.4", Port: 443}, false},
		{"ok icmp no port", topologyLink{ID: "l2", FromNodeID: 2, Mode: "icmp", Host: "example.com"}, false},
		{"bad mode", topologyLink{ID: "l3", FromNodeID: 1, Mode: "udp", Host: "x", Port: 1}, true},
		{"empty id", topologyLink{ID: "", FromNodeID: 1, Mode: "tcp", Host: "x", Port: 1}, true},
		{"bad node", topologyLink{ID: "l4", FromNodeID: 0, Mode: "tcp", Host: "x", Port: 1}, true},
		{"tcp needs port", topologyLink{ID: "l5", FromNodeID: 1, Mode: "tcp", Host: "x"}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			msg := normalizeTopologyLink(&tc.in)
			if (msg != "") != tc.wantErr {
				t.Fatalf("normalizeTopologyLink(%+v) = %q, wantErr=%v", tc.in, msg, tc.wantErr)
			}
			if !tc.wantErr && tc.in.Interval <= 0 {
				t.Fatalf("interval default not applied: %+v", tc.in)
			}
		})
	}
}

func TestProbeLinkStorePersistAndLoad(t *testing.T) {
	r, err := repo.Open(filepath.Join(t.TempDir(), "links.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()

	h := &Handler{repo: r, probeLinks: newProbeLinkStore()}
	in := []*topologyLink{
		{ID: "a", FromNodeID: 1, Mode: "tcp", Host: "1.2.3.4", Port: 443},
		{ID: "b", FromNodeID: 2, Mode: "icmp", Host: "example.com"},
	}
	links, msg := h.probeLinks.replace(h, in)
	if msg != "" || len(links) != 2 {
		t.Fatalf("replace = %v, %q", links, msg)
	}

	reloaded := &Handler{repo: r, probeLinks: newProbeLinkStore()}
	reloaded.probeLinks.load(reloaded)
	if got := reloaded.probeLinks.snapshot(); len(got) != 2 || got[0].ID != "a" || got[1].ID != "b" {
		t.Fatalf("reloaded links = %+v", got)
	}

	reloaded.probeLinks.applyResult(1, []ws.ProbeReportItem{
		{ID: "a", OK: true, LatencyMs: 12.5, At: 1000},
		{ID: "b", OK: false, At: 1000}, // 别的节点,不落
	})
	got := reloaded.probeLinks.snapshot()
	if got[0].Latest == nil || !got[0].Latest.OK || got[0].Latest.LatencyMs != 12.5 {
		t.Fatalf("latest = %+v", got[0].Latest)
	}
	if got[1].Latest != nil {
		t.Fatalf("foreign node result leaked: %+v", got[1].Latest)
	}

	tasks := reloaded.probeLinks.tasksForNode(1)
	if len(tasks) != 1 || tasks[0]["id"] != "a" {
		t.Fatalf("tasks = %+v", tasks)
	}
}
