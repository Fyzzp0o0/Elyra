package metrics

import (
	"testing"

	"go-backend/internal/store/model"
)

func systemInfoSample() SystemInfo {
	return SystemInfo{Uptime: 1, CPUUsage: 0.5}
}

// TestIngestionBufferCap guards ELYRA-010: when flushes stall, the in-memory
// node buffer and pending backlog stay bounded and drop the oldest rows.
func TestIngestionBufferCap(t *testing.T) {
	s := &IngestionService{nodeBuffer: make([]*model.NodeMetric, 0, 500)}
	for i := 0; i < maxBufferedNodeMetrics+100; i++ {
		s.RecordNodeMetric(1, systemInfoSample())
	}
	if len(s.nodeBuffer) > maxBufferedNodeMetrics {
		t.Fatalf("nodeBuffer = %d, want <= %d", len(s.nodeBuffer), maxBufferedNodeMetrics)
	}
	if s.droppedCnt == 0 {
		t.Fatal("overflow must be counted as dropped")
	}
}

// TestPendingBacklogCap guards the flush-side bound: a persistently failing
// DB must not grow pending without limit.
func TestPendingBacklogCap(t *testing.T) {
	s := &IngestionService{repo: nil, nodeBuffer: make([]*model.NodeMetric, 0, 500)}
	for i := 0; i < maxBufferedNodeMetrics+300; i++ {
		s.RecordNodeMetric(1, systemInfoSample())
	}
	s.flushNodeMetrics() // repo nil → pending 全量积压
	if len(s.pending) > maxBufferedNodeMetrics {
		t.Fatalf("pending = %d, want <= %d", len(s.pending), maxBufferedNodeMetrics)
	}
}
