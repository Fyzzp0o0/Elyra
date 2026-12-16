package repo

import (
	"path/filepath"
	"testing"
	"time"

	"go-backend/internal/store/model"
)

// TestListStaleNodeUninstalls guards CROSS-013: pending rows older than the
// threshold are surfaced for the watchdog, fresh rows are not.
func TestListStaleNodeUninstalls(t *testing.T) {
	r, err := Open(filepath.Join(t.TempDir(), "uninstall-watchdog.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.Close() })
	now := time.Now()
	if err := r.AddNodeUninstall("old-secret", "old-node", now.Add(-48*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := r.AddNodeUninstall("fresh-secret", "fresh-node", now); err != nil {
		t.Fatal(err)
	}
	rows, err := r.ListStaleNodeUninstalls(now.Add(-24 * time.Hour).UnixMilli())
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].NodeName != "old-node" {
		t.Fatalf("stale rows = %+v", rows)
	}
	_ = model.NodeUninstall{} // model 引用保持编译
}
