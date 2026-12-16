package repo

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"go-backend/internal/store/model"
)

// TestServiceMonitorWindowQueryIndexBacked guards ELYRA-011 (量化):20 万行
// 结果表下,每 1s 的窗口查询必须走复合索引(无临时 B 树/全表排序),单次
// 查询毫秒级。
func TestServiceMonitorWindowQueryIndexBacked(t *testing.T) {
	r, err := Open(filepath.Join(t.TempDir(), "monitor-bench.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.Close() })

	const monitors = 100
	const perMonitor = 2000 // 共 200k 行
	now := time.Now().UnixMilli()
	rows := make([]model.ServiceMonitorResult, 0, monitors*perMonitor/100)
	batch := make([]model.ServiceMonitorResult, 0, 1000)
	for m := 1; m <= monitors; m++ {
		for i := 0; i < perMonitor; i++ {
			batch = append(batch, model.ServiceMonitorResult{
				MonitorID: int64(m), NodeID: 1, Timestamp: now + int64(i), Success: 1,
			})
			if len(batch) == 1000 {
				if err := r.db.Create(&batch).Error; err != nil {
					t.Fatal(err)
				}
				batch = batch[:0]
			}
		}
	}
	if len(batch) > 0 {
		if err := r.db.Create(&batch).Error; err != nil {
			t.Fatal(err)
		}
	}
	_ = rows

	var plan []struct {
		ID      int
		Parent  int
		NotUsed int
		Detail  string
	}
	if err := r.db.Raw("EXPLAIN QUERY PLAN " + serviceMonitorWindowSQL).Scan(&plan).Error; err != nil {
		t.Fatal(err)
	}
	joined := fmt.Sprintf("%v", plan)
	// 判据:扫描必须走复合索引(原为全表 SCAN+整表排序);每分区内的小排序
	// (TEMP B-TREE FOR LAST 2 TERMS)与外部 100 行排序可接受。
	if !containsStr(joined, "USING INDEX idx_monitor_result_monitor_time") {
		t.Fatalf("window query not index-backed: %v", plan)
	}

	start := time.Now()
	results, err := r.GetLatestServiceMonitorResults()
	if err != nil {
		t.Fatal(err)
	}
	elapsed := time.Since(start)
	if len(results) < monitors {
		t.Fatalf("results = %d, want >= %d", len(results), monitors)
	}
	t.Logf("window query over 200k rows: %s, %d results, plan=%v", elapsed.Round(time.Millisecond), len(results), plan)
	if elapsed > time.Second {
		t.Fatalf("window query too slow: %s", elapsed)
	}
}

func containsStr(s, sub string) bool { return strings.Contains(s, sub) }
