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

func TestPercentile(t *testing.T) {
	vals := []float64{10, 20, 30, 40, 50, 60, 70, 80, 90, 100}
	if got := percentile(vals, 0.2); got != 28 {
		t.Fatalf("p20 = %v, want 28", got)
	}
	if got := percentile(vals, 0.75); got != 77.5 {
		t.Fatalf("p75 = %v, want 77.5", got)
	}
}

func TestRecomputeLinkStatusAdaptiveBaseline(t *testing.T) {
	now := int64(1_000_000_000)
	mk := func(hist []probeSample, latest float64, warnMs, badMs int64) *topologyLink {
		l := &topologyLink{ID: "x", FromNodeID: 1, WarnMs: warnMs, BadMs: badMs,
			history: hist, Latest: &ws.ProbeReportItem{ID: "x", OK: true, LatencyMs: latest, At: now}}
		return l
	}

	// 自学习:首个样本距今不足 5 分钟
	l := mk([]probeSample{{OK: true, LatencyMs: 2000, At: now - 1000}}, 2000, 0, 0)
	recomputeLinkStatus(l, now)
	if l.Status != "learning" {
		t.Fatalf("learning status = %s", l.Status)
	}

	// 稳态低延迟基线:均匀 10ms → baseline 10,latest=10 → ok
	hist := []probeSample{}
	for i := 0; i < 200; i++ {
		hist = append(hist, probeSample{OK: true, LatencyMs: 10, At: now - int64((200-i))*10_000})
	}
	l = mk(hist, 10, 0, 0)
	recomputeLinkStatus(l, now)
	if l.Status != "ok" {
		t.Fatalf("steady status = %s (baseline %v)", l.Status, l.BaselineMs)
	}

	// 高于基线 → warn;超过基线两倍 → bad
	l = mk(hist, 15, 0, 0)
	recomputeLinkStatus(l, now)
	if l.Status != "warn" {
		t.Fatalf("warm status = %s (baseline %v)", l.Status, l.BaselineMs)
	}
	l = mk(hist, 25, 0, 0)
	recomputeLinkStatus(l, now)
	if l.Status != "bad" {
		t.Fatalf("spike status = %s (baseline %v)", l.Status, l.BaselineMs)
	}

	// 硬熔断 1000ms
	l = mk(hist, 1001, 0, 0)
	recomputeLinkStatus(l, now)
	if l.Status != "bad" {
		t.Fatalf("hard trip status = %s", l.Status)
	}

	// 手动阈值优先
	l = mk(hist, 50, 40, 80)
	recomputeLinkStatus(l, now)
	if l.Status != "warn" {
		t.Fatalf("manual warn status = %s", l.Status)
	}
	l = mk(hist, 90, 40, 80)
	recomputeLinkStatus(l, now)
	if l.Status != "bad" {
		t.Fatalf("manual bad status = %s", l.Status)
	}
}
