// 隧道遥测:agent 通过 flow/upload/v2 的 telemetry 字段上报
// elyrax 连接级遥测(QUIC 掉包窗口探测结果 + 带内逐跳状态)。
// 面板按 route(rule-N = 隧道 N)归并到内存环形缓冲,实时展示;
// 内存态设计(实时状态而非账本),面板重启即清空。
package handler

import (
	"net/http"
	"strconv"
	"sync"
	"time"

	"go-backend/internal/http/response"
)

const tunnelTelemetryMaxPerTunnel = 40

// TunnelTelemetryItem 是隧道遥测条目(API 输出)。
type TunnelTelemetryItem struct {
	Kind string `json:"kind"` // drop-window | hop-status
	Msg  string `json:"msg"`
	Time int64  `json:"time"`
}

var (
	tunnelTelemetryMu      sync.Mutex
	tunnelTelemetryByRoute = map[string][]TunnelTelemetryItem{}
)

// ingestTunnelTelemetry 归并一批遥测(按 route 去重相同内容)。
func (h *Handler) ingestTunnelTelemetry(items []flowUploadTelemetry) {
	if len(items) == 0 {
		return
	}
	tunnelTelemetryMu.Lock()
	defer tunnelTelemetryMu.Unlock()
	for _, it := range items {
		if it.Route == "" {
			continue
		}
		ring := tunnelTelemetryByRoute[it.Route]
		dup := false
		for _, existing := range ring {
			if existing.Kind == it.Kind && existing.Msg == it.Msg {
				dup = true
				break
			}
		}
		if dup {
			continue
		}
		ring = append(ring, TunnelTelemetryItem{Kind: it.Kind, Msg: it.Msg, Time: it.Time})
		if len(ring) > tunnelTelemetryMaxPerTunnel {
			ring = ring[len(ring)-tunnelTelemetryMaxPerTunnel:]
		}
		tunnelTelemetryByRoute[it.Route] = ring
	}
}

// tunnelTelemetry 返回某隧道的遥测(最新在前)。
func (h *Handler) tunnelTelemetry(route string) []TunnelTelemetryItem {
	tunnelTelemetryMu.Lock()
	defer tunnelTelemetryMu.Unlock()
	ring := tunnelTelemetryByRoute[route]
	out := make([]TunnelTelemetryItem, 0, len(ring))
	for i := len(ring) - 1; i >= 0; i-- {
		out = append(out, ring[i])
	}
	return out
}

// 让遥测的 Time 字段可测试(时钟未回拨时用真实时间)。
var telemetryNow = func() int64 { return time.Now().UnixMilli() }

// tunnelTelemetryAPI 返回隧道的实时遥测(掉包窗口/逐跳状态)。
func (h *Handler) tunnelTelemetryAPI(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		response.WriteJSON(w, response.ErrDefault("请求失败"))
		return
	}
	id, err := strconv.ParseInt(r.URL.Query().Get("id"), 10, 64)
	if err != nil || id <= 0 {
		response.WriteJSON(w, response.ErrDefault("隧道ID无效"))
		return
	}
	response.WriteJSON(w, response.OK(h.tunnelTelemetry(tunnelRuleID(id))))
}
