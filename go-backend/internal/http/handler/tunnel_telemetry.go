// 隧道遥测:agent 通过 flow/upload/v2 的 telemetry 字段上报
// elyrax 连接级遥测(QUIC 掉包窗口探测结果 + 带内逐跳状态)。
// 面板按 route(rule-N = 隧道 N)归并到内存环形缓冲,实时展示;
// 内存态设计(实时状态而非账本),面板重启即清空。
package handler

import (
	"net"
	"net/http"
	"sort"
	"strconv"
	"strings"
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
	Hop  int    `json:"hop,omitempty"`
	CID  uint32 `json:"cid,omitempty"`
	Sent uint64 `json:"sent,omitempty"`
	Recv uint64 `json:"recv,omitempty"`
	RTT  uint64 `json:"rtt,omitempty"`
	// NodeID 是上报该遥测的节点(面板按上传来源节点注入)。
	NodeID int64 `json:"nodeId,omitempty"`
	// OriginAddr 是状态来源机器的地址(agent 上报)。
	OriginAddr string `json:"originAddr,omitempty"`
}

// TunnelHopSummary 是一台机器的聚合视图(近 60s)。
type TunnelHopSummary struct {
	Hop      int    `json:"hop"`
	NodeID   int64  `json:"nodeId"` // 上报节点(同跳多机负载时区分)
	Conns    int    `json:"conns"`  // 活跃连接数(近 60s 去重 cid)
	Sent     uint64 `json:"sent"`   // 最新一次状态的本跳累计发送
	Recv     uint64 `json:"recv"`
	RTTMs    uint64 `json:"rttMs"`
	LatestMs int64  `json:"latestMs"` // 最新状态时间(0=无)
}

// TunnelTelemetryView 是 API 输出。
type TunnelTelemetryView struct {
	Hops    []TunnelHopSummary    `json:"hops"`
	Windows []TunnelTelemetryItem `json:"windows"`
	Items   []TunnelTelemetryItem `json:"items"`
}

// 活跃判定窗口:状态超过该时长视为静默。
const telemetryAliveWindowMs = 60_000

var (
	tunnelTelemetryMu      sync.Mutex
	tunnelTelemetryByRoute = map[string][]TunnelTelemetryItem{}
	// stickyWindows:每路由最近一条掉包窗口告警,独立于环形缓冲
	// (状态洪泛不会把它挤出)。
	stickyWindows = map[string]TunnelTelemetryItem{}
)

// ingestTunnelTelemetry 归并一批遥测(按 route 去重相同内容)。
func (h *Handler) ingestTunnelTelemetry(nodeID int64, items []flowUploadTelemetry) {
	if len(items) == 0 {
		return
	}
	tunnelTelemetryMu.Lock()
	defer tunnelTelemetryMu.Unlock()
	for _, it := range items {
		if it.Route == "" {
			continue
		}
		if it.Kind == "drop-window" {
			stickyWindows[it.Route] = TunnelTelemetryItem{
				Kind: it.Kind, Msg: it.Msg, Time: it.Time,
			}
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
		ring = append(ring, TunnelTelemetryItem{
			Kind: it.Kind, Msg: it.Msg, Time: it.Time,
			Hop: it.Hop, CID: it.CID, Sent: it.Sent, Recv: it.Recv, RTT: it.RTT,
			NodeID: nodeID, OriginAddr: it.OriginAddr,
		})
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
	response.WriteJSON(w, response.OK(h.tunnelTelemetryView(tunnelRuleID(id))))
}

// tunnelTelemetryView 聚合遥测:近 60s 内每跳的活跃连接数与最新
// 计数、掉包窗口告警、以及原始明细(最新在前)。
func (h *Handler) tunnelTelemetryView(route string) TunnelTelemetryView {
	items := h.tunnelTelemetry(route)
	view := TunnelTelemetryView{Items: items, Hops: []TunnelHopSummary{}, Windows: []TunnelTelemetryItem{}}
	if w, ok := stickyWindows[route]; ok {
		view.Windows = append(view.Windows, w)
	}
	nowMs := telemetryNow()

	// 来源地址 → 节点 id(按节点公网 IP 匹配)。
	addrToNode := map[string]int64{}
	if nodes, err := h.repo.ListNodes(); err == nil {
		for _, n := range nodes {
			var id int64
			if v, ok := n["id"]; ok {
				id, _ = v.(int64)
			}
			if id == 0 {
				continue
			}
			for _, key := range []string{"serverIp", "serverIpV4", "serverIpV6"} {
				if v, ok := n[key]; ok {
					if ip, ok := v.(string); ok && strings.TrimSpace(ip) != "" {
						addrToNode[strings.TrimSpace(ip)] = id
					}
				}
			}
		}
	}
	resolveOrigin := func(addr string) int64 {
		if addr == "" {
			return 0
		}
		if host, _, err := net.SplitHostPort(addr); err == nil {
			addr = host
		}
		if id, ok := addrToNode[addr]; ok {
			return id
		}
		return 0
	}

	type hopKey struct {
		hop  int
		node int64
	}
	hops := map[hopKey]*TunnelHopSummary{}
	connSets := map[hopKey]map[uint32]bool{}
	for _, it := range items {
		switch it.Kind {
		case "drop-window":
			view.Windows = append(view.Windows, it)
		case "hop-status":
			if nowMs-it.Time > telemetryAliveWindowMs {
				continue // 静默:不计入活跃
			}
			originNode := resolveOrigin(it.OriginAddr)
			if originNode == 0 {
				originNode = it.NodeID // 旧 agent 无地址:回退上传节点
			}
			k := hopKey{it.Hop, originNode}
			s := hops[k]
			if s == nil {
				s = &TunnelHopSummary{Hop: it.Hop, NodeID: originNode, Sent: it.Sent, Recv: it.Recv, RTTMs: it.RTT, LatestMs: it.Time}
				hops[k] = s
				connSets[k] = map[uint32]bool{}
			}
			if it.CID != 0 {
				connSets[k][it.CID] = true
			}
			if it.Time >= s.LatestMs {
				s.Sent, s.Recv, s.RTTMs, s.LatestMs = it.Sent, it.Recv, it.RTT, it.Time
			}
		}
	}
	for k, s := range hops {
		s.Conns = len(connSets[k])
		if s.Conns == 0 {
			s.Conns = 1
		}
		view.Hops = append(view.Hops, *s)
	}
	sort.Slice(view.Hops, func(i, j int) bool {
		if view.Hops[i].Hop != view.Hops[j].Hop {
			return view.Hops[i].Hop < view.Hops[j].Hop
		}
		return view.Hops[i].NodeID < view.Hops[j].NodeID
	})
	return view
}
