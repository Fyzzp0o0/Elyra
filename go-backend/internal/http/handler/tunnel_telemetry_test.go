package handler

import "testing"

func TestIngestTunnelTelemetryDedupAndCap(t *testing.T) {
	h := &Handler{}
	h.ingestTunnelTelemetry([]flowUploadTelemetry{
		{Route: "rule-6", Kind: "drop-window", Msg: "detected window [320,560]"},
		{Route: "rule-6", Kind: "hop-status", Msg: "hop=0 sent=1 recv=2"},
		{Route: "rule-6", Kind: "drop-window", Msg: "detected window [320,560]"}, // 重复
		{Route: "rule-6", Kind: "hop-status", Msg: "hop=1 sent=3 recv=4"},
		{Route: "rule-9", Kind: "drop-window", Msg: "clean"},
	})
	got := h.tunnelTelemetry("rule-6")
	if len(got) != 3 {
		t.Fatalf("rule-6 telemetry = %d entries, want 3 (重复已去重)", len(got))
	}
	// 最新在前
	if got[0].Msg != "hop=1 sent=3 recv=4" {
		t.Fatalf("latest first = %q", got[0].Msg)
	}
	if len(h.tunnelTelemetry("rule-9")) != 1 {
		t.Fatal("rule-9 telemetry missing")
	}
	if len(h.tunnelTelemetry("rule-7")) != 0 {
		t.Fatal("rule-7 should be empty")
	}
}
