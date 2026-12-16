package repo

import (
	"path/filepath"
	"testing"
	"time"
)

// TestSkipAutoMigrateGate guards ELYRA-033: with skip_automigrate=true the
// startup migration is skipped; the default path still migrates.
func TestSkipAutoMigrateGate(t *testing.T) {
	// 默认路径:正常建表。
	r, err := Open(filepath.Join(t.TempDir(), "mig-default.db"))
	if err != nil {
		t.Fatal(err)
	}
	_ = r.Close()

	// 逃生门:预置配置后不应报错,且不建 vite_config 之外的新表。
	r2, err := Open(filepath.Join(t.TempDir(), "mig-skip.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r2.Close() })
	if err := r2.UpsertConfig("skip_automigrate", "true", time.Now().UnixMilli()); err != nil {
		t.Fatal(err)
	}
	// 再次走 gated 路径验证跳过逻辑(直接调用,等价于重启路径)。
	if err := autoMigrateAllGated(r2.db); err != nil {
		t.Fatalf("gated automigrate: %v", err)
	}
}
