package handler

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"

	"go-backend/internal/http/response"
)

// Upgrade progress phases reported to the settings UI.
const (
	// guarddStatePath is the guardian's status file, mirrored by the panel
	// after a restart to rebuild the upgrade progress.
	guarddStatePath      = "/run/Elyra-Guard/status.json"
	upgradePhaseIdle     = ""
	upgradePhaseDownload = "downloading"
	upgradePhaseVerify   = "verifying"
	upgradePhaseWriting  = "writing"
	upgradePhaseSwapping = "swapping"
	upgradePhaseDone     = "done"
	upgradePhaseFailed   = "failed"
)

// upgradeProgress tracks the running system upgrade in memory and mirrors it
// to <deployDir>/data/upgrade-status.json so the helper unit (a separate
// process) can keep appending transitions while the panel is stopped.
type upgradeProgress struct {
	mu            sync.Mutex
	phase         string
	asset         string
	message       string
	percent       int
	assetBase     int
	assetScale    float64
	targetVersion string
	file          string
}

var systemUpgradeProgress = &upgradeProgress{}

func (p *upgradeProgress) begin(targetVersion, file string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.phase = upgradePhaseDownload
	p.asset = ""
	p.message = ""
	p.percent = 0
	p.targetVersion = targetVersion
	p.file = file
	_ = os.MkdirAll(filepath.Dir(file), 0o755)
	p.saveLocked()
}

func (p *upgradeProgress) set(phase, asset, message string, percent int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.phase = phase
	p.asset = asset
	p.message = message
	if percent >= 0 {
		p.percent = percent
	}
	p.saveLocked()
}

func (p *upgradeProgress) fail(message string) {
	p.set(upgradePhaseFailed, p.asset, message, -1)
}

func (p *upgradeProgress) saveLocked() {
	if p.file == "" {
		return
	}
	data, err := json.Marshal(map[string]interface{}{
		"phase":         p.phase,
		"asset":         p.asset,
		"message":       p.message,
		"percent":       p.percent,
		"targetVersion": p.targetVersion,
		"updatedAt":     time.Now().UnixMilli(),
	})
	if err != nil {
		return
	}
	_ = os.WriteFile(p.file, data, 0o600)
}

func (p *upgradeProgress) snapshot() map[string]interface{} {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := map[string]interface{}{
		"phase":          p.phase,
		"asset":          p.asset,
		"message":        p.message,
		"percent":        p.percent,
		"targetVersion":  p.targetVersion,
		"currentVersion": currentPanelVersion(),
	}
	if p.file != "" {
		if raw, err := os.ReadFile(p.file); err == nil {
			var persisted map[string]interface{}
			if json.Unmarshal(raw, &persisted) == nil {
				// The helper process may have advanced the state past what
				// this (restarted) panel remembers.
				for k, v := range persisted {
					if k == "updatedAt" {
						continue
					}
					out[k] = v
				}
			}
		}
	}
	// guardd 升级:面板重启后从守护状态文件重建进度(state→phase)。
	if raw, err := os.ReadFile(guarddStatePath); err == nil {
		var gs struct {
			State     string `json:"state"`
			Message   string `json:"message"`
			Percent   int    `json:"percent"`
			Version   string `json:"version"`
			UpdatedAt int64  `json:"updatedAt"`
		}
		if json.Unmarshal(raw, &gs) == nil && gs.State != "" && gs.State != "idle" {
			out["phase"] = gs.State
			out["message"] = gs.Message
			out["percent"] = gs.Percent
			if gs.Version != "" {
				out["targetVersion"] = gs.Version
			}
			out["updatedAt"] = gs.UpdatedAt
		}
	}
	return out
}

// systemUpgradeProgressHandler serves the current upgrade progress; the
// settings UI polls it while an upgrade runs.
func (h *Handler) systemUpgradeProgressHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		response.WriteJSON(w, response.ErrDefault("请求失败"))
		return
	}
	response.WriteJSON(w, response.OK(systemUpgradeProgress.snapshot()))
}

// countingWriter returns a writer that feeds the current asset's byte
// progress into the global progress tracker.
func (p *upgradeProgress) countingWriter(total int64) *upgradeProgressCounter {
	return &upgradeProgressCounter{p: p, total: total}
}

type upgradeProgressCounter struct {
	p     *upgradeProgress
	total int64
	n     int64
	last  int64
}

func (c *upgradeProgressCounter) Write(b []byte) (int, error) {
	n := len(b)
	c.n += int64(n)
	if c.n-c.last >= 256*1024 || (c.total > 0 && c.n >= c.total) {
		c.last = c.n
		c.p.tickBytes(c.n, c.total)
	}
	return n, nil
}

// beginAsset starts progress reporting for one asset; index/count give the
// asset's share of the overall bar.
func (p *upgradeProgress) beginAsset(asset string, index, count int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.phase = upgradePhaseDownload
	p.asset = asset
	p.assetBase = index * 100 / count
	p.assetScale = 100.0 / float64(count)
	p.saveLocked()
}

// tickBytes advances the overall percent for the current asset.
func (p *upgradeProgress) tickBytes(n, total int64) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if total <= 0 {
		return
	}
	p.percent = p.assetBase + int(float64(n)/float64(total)*p.assetScale)
	if p.percent > p.assetBase+int(p.assetScale) {
		p.percent = p.assetBase + int(p.assetScale)
	}
	p.saveLocked()
}
