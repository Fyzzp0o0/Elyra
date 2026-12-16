package repo

import (
	"path/filepath"
	"testing"
)

// TestServiceMonitorResultCompositeIndex guards ELYRA-011: the composite
// index (monitor_id, timestamp, id) backing the 1s window query must exist
// after Open (AutoMigrate creates it additively).
func TestServiceMonitorResultCompositeIndex(t *testing.T) {
	r, err := Open(filepath.Join(t.TempDir(), "monitor-idx.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.Close() })
	var cnt int64
	err = r.db.Raw(`SELECT COUNT(*) FROM sqlite_master WHERE type='index' AND name='idx_monitor_result_monitor_time'`).Scan(&cnt).Error
	if err != nil || cnt == 0 {
		t.Fatalf("composite index missing: %v count=%d", err, cnt)
	}
}
