package handler

import (
	"testing"
	"time"
)

func TestIngestTunnelTelemetryDedupAndCap(t *testing.T) {
	h := &Handler{}
	telemetryNow = func() int64 { return 0 } // 冻结时间,全部视为活跃
	defer func() { telemetryNow = func() int64 { return time.Now().UnixMilli() } }()
	h.ingestTunnelTelemetry(4, []flowUploadTelemetry{
		{Route: "rule-6", Kind: "drop-window", Msg: "detected window [320,560]"},
		{Route: "rule-6", Kind: "hop-status", Msg: "hop=0 sent=1 recv=2", Hop: 0, CID: 1, Sent: 1, Recv: 2},
		{Route: "rule-6", Kind: "drop-window", Msg: "detected window [320,560]"}, // 重复
		{Route: "rule-6", Kind: "hop-status", Msg: "hop=1 sent=3 recv=4", Hop: 1, CID: 2, Sent: 3, Recv: 4},
		{Route: "rule-9", Kind: "drop-window", Msg: "clean"},
	})
	got := h.tunnelTelemetry("rule-6")
	// 掉包窗口走粘性槽,环形缓冲只剩逐跳状态(重复已去重)
	if len(got) != 2 {
		t.Fatalf("rule-6 telemetry = %d entries, want 2(窗口入粘性槽)", len(got))
	}
	if w, ok := stickyWindows["rule-6"]; !ok || w.Kind != "drop-window" {
		t.Fatal("掉包窗口应进入粘性槽")
	}
	// 最新在前
	if got[0].Msg != "hop=1 sent=3 recv=4" {
		t.Fatalf("latest first = %q", got[0].Msg)
	}
	if w, ok := stickyWindows["rule-9"]; !ok || w.Kind != "drop-window" {
		t.Fatal("rule-9 掉包窗口应进入粘性槽")
	}
	// 聚合视图:按 (hop,node) 分组
	view := h.tunnelTelemetryView("rule-6")
	if len(view.Hops) != 2 {
		t.Fatalf("hops = %d, want 2", len(view.Hops))
	}
	if view.Hops[0].NodeID != 4 || view.Hops[0].Conns != 1 {
		t.Fatalf("hop0 = %+v, want nodeID=4 conns=1", view.Hops[0])
	}
	if len(h.tunnelTelemetry("rule-7")) != 0 {
		t.Fatal("rule-7 should be empty")
	}
}
