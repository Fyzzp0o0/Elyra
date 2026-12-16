package handler

import (
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	"go-backend/internal/store/repo"
)

func readUpgradeResult(t *testing.T, h *Handler, nodeID int64) map[string]interface{} {
	t.Helper()
	cfg, err := h.repo.GetConfigByName(upgradeResultConfigKey(nodeID))
	if err != nil || cfg == nil || cfg.Value == "" {
		t.Fatalf("upgrade result missing: %+v %v", cfg, err)
	}
	var out map[string]interface{}
	if err := json.Unmarshal([]byte(cfg.Value), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

// TestUpgradeVerificationAcceptsReportedTarget guards CROSS-004: the upgrade
// is only accepted when the agent's handshake reports the target version,
// not when the command ACK returns.
func TestUpgradeVerificationAcceptsReportedTarget(t *testing.T) {
	r, err := repo.Open(filepath.Join(t.TempDir(), "upv.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.Close() })
	h := &Handler{repo: r, testUpgradeBudget: 5 * time.Second}
	h.setNodeUpgradeExpectation(7, "5.17.1")
	h.reportNodeVersion(7, "5.17.1")
	res := readUpgradeResult(t, h, 7)
	if res["status"] != "ok" || res["actual"] != "5.17.1" {
		t.Fatalf("result = %+v, want ok", res)
	}
}

// TestUpgradeVerificationDetectsRollback guards CROSS-004: reporting an old
// version inside the window (rollback + restart) is surfaced, not hidden.
func TestUpgradeVerificationDetectsRollback(t *testing.T) {
	r, err := repo.Open(filepath.Join(t.TempDir(), "upr.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.Close() })
	h := &Handler{repo: r, testUpgradeBudget: 80 * time.Millisecond}
	h.setNodeUpgradeExpectation(7, "5.17.1")
	h.reportNodeVersion(7, "5.17.0") // 回滚重启后回报旧版本
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if cfg, err := h.repo.GetConfigByName(upgradeResultConfigKey(7)); err == nil && cfg != nil && cfg.Value != "" {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	res := readUpgradeResult(t, h, 7)
	if res["status"] != "rolled_back" || res["actual"] != "5.17.0" {
		t.Fatalf("result = %+v, want rolled_back", res)
	}
}

// TestUpgradeVerificationTimesOut guards CROSS-004: no version report at all
// within the total deadline is a failure, not silent success.
func TestUpgradeVerificationTimesOut(t *testing.T) {
	r, err := repo.Open(filepath.Join(t.TempDir(), "upt.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.Close() })
	h := &Handler{repo: r, testUpgradeBudget: 60 * time.Millisecond}
	h.setNodeUpgradeExpectation(7, "5.17.1")
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if cfg, err := h.repo.GetConfigByName(upgradeResultConfigKey(7)); err == nil && cfg != nil && cfg.Value != "" {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	res := readUpgradeResult(t, h, 7)
	if res["status"] != "timeout" {
		t.Fatalf("result = %+v, want timeout", res)
	}
}
