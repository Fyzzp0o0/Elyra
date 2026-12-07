package handler

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"go-backend/internal/http/response"
	"go-backend/internal/ws"
)

// topologyLink is one canvas drag link: a continuous probe task the panel
// owns and pushes to the owning node. The task set and the results live in
// memory; the task set persists under the "topology_links" config key so it
// survives panel restarts.
type topologyLink struct {
	ID         string `json:"id"`
	FromNodeID int64  `json:"fromNodeId"`
	Mode       string `json:"mode"` // tcp | icmp | both
	Host       string `json:"host"`
	Port       int    `json:"port"`
	Interval   int    `json:"interval,omitempty"`

	// 手动告警阈值(毫秒);0 = 自适应基线
	WarnMs int64 `json:"warnMs,omitempty"`
	BadMs  int64 `json:"badMs,omitempty"`

	Latest *ws.ProbeReportItem `json:"latest,omitempty"`

	// 派生状态(非持久化):自适应基线告警输出
	Status     string  `json:"status,omitempty"` // waiting | learning | ok | warn | bad
	BaselineMs float64 `json:"baselineMs,omitempty"`

	// 环形样本(非持久化,~6 小时 @10s)
	history []probeSample
}

// probeSample is one completed probe round kept in the ring buffer.
type probeSample struct {
	OK        bool    `json:"ok"`
	LatencyMs float64 `json:"latencyMs"`
	LossPct   float64 `json:"lossPct"`
	At        int64   `json:"at"`
}

const (
	probeHistoryCap     = 2160 // ~6 小时 @10s
	probeLearningWindow = 5 * 60 * 1000
	probeBaselineWindow = 6 * 60 * 60 * 1000
	probeHardFailMs     = 1000.0
	probeStatsWindow    = 10 * 60 * 1000 // 失败率/丢包率统计窗口
	probeAvgWindow      = 60 * 1000      // 60 秒均值窗口
)

// probeLinkStore owns the topology probe links and their latest results.
type probeLinkStore struct {
	mu     sync.Mutex
	links  map[string]*topologyLink
	loaded bool
}

const probeLinksConfigKey = "topology_links"

func newProbeLinkStore() *probeLinkStore {
	return &probeLinkStore{links: make(map[string]*topologyLink)}
}

// normalizeTopologyLink validates and fills defaults; returns an error
// message when the link is unusable.
func normalizeTopologyLink(in *topologyLink) string {
	in.ID = strings.TrimSpace(in.ID)
	in.Mode = strings.ToLower(strings.TrimSpace(in.Mode))
	in.Host = strings.TrimSpace(in.Host)
	switch in.Mode {
	case "tcp", "icmp", "both":
	default:
		return "探测模式仅支持 tcp / icmp / both"
	}
	if in.ID == "" {
		return "链路ID不能为空"
	}
	if in.FromNodeID <= 0 {
		return "起点节点不能为空"
	}
	if in.Host == "" {
		return "目标地址不能为空"
	}
	if in.Mode != "icmp" && in.Port <= 0 {
		return "TCP 探测需要端口"
	}
	if in.Interval <= 0 {
		in.Interval = 10
	}
	return ""
}

// load pulls the persisted task set; a missing or invalid config yields an
// empty set.
func (s *probeLinkStore) load(h *Handler) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loaded = true
	if h == nil || h.repo == nil {
		return
	}
	cfg, err := h.repo.GetConfigByName(probeLinksConfigKey)
	if err != nil || cfg == nil || strings.TrimSpace(cfg.Value) == "" {
		return
	}
	var raw []*topologyLink
	if err := json.Unmarshal([]byte(cfg.Value), &raw); err != nil {
		return
	}
	for _, l := range raw {
		if normalizeTopologyLink(l) == "" {
			s.links[l.ID] = l
		}
	}
}

// snapshot returns the links sorted by ID.
func (s *probeLinkStore) snapshot() []*topologyLink {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]*topologyLink, 0, len(s.links))
	for _, l := range s.links {
		out = append(out, l)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// replace validates and swaps the whole set, persisting it.
func (s *probeLinkStore) replace(h *Handler, incoming []*topologyLink) ([]*topologyLink, string) {
	normalized := make(map[string]*topologyLink, len(incoming))
	for _, l := range incoming {
		if msg := normalizeTopologyLink(l); msg != "" {
			return nil, msg
		}
		normalized[l.ID] = l
	}
	s.mu.Lock()
	s.links = normalized
	s.loaded = true
	s.mu.Unlock()
	if err := s.persist(h); err != nil {
		log.Printf("topology links persist failed: %v", err)
		return nil, "保存探测链路失败,请查看面板日志"
	}
	return s.snapshot(), ""
}

func (s *probeLinkStore) persist(h *Handler) error {
	if h == nil || h.repo == nil {
		return errors.New("repository not initialized")
	}
	list := make([]*topologyLink, 0, len(s.links))
	for _, l := range s.links {
		list = append(list, l)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].ID < list[j].ID })
	b, err := json.Marshal(list)
	if err != nil {
		return err
	}
	return h.repo.UpsertConfig(probeLinksConfigKey, string(b), time.Now().UnixMilli())
}

// applyResult stores the latest result for a link owned by nodeID.
func (s *probeLinkStore) applyResult(nodeID int64, results []ws.ProbeReportItem) {
	if len(results) == 0 {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, r := range results {
		if l, ok := s.links[r.ID]; ok && l.FromNodeID == nodeID {
			item := r
			l.Latest = &item
			l.history = append(l.history, probeSample{
				OK: r.OK, LatencyMs: r.LatencyMs, LossPct: r.LossPct, At: r.At,
			})
			if len(l.history) > probeHistoryCap {
				l.history = l.history[len(l.history)-probeHistoryCap:]
			}
			recomputeLinkStatus(l, time.Now().UnixMilli())
		}
	}
}

// recomputeLinkStatus derives ok/warn/bad from the link's history using the
// adaptive baseline: the 6-hour P20 floor plus IQR jitter, with manual
// warnMs/badMs overrides and a 1000ms hard trip. New links learn for 5
// minutes before any alert (netdata-topo-ping 的自学习设计, MIT).
func recomputeLinkStatus(l *topologyLink, now int64) {
	if l.Latest == nil {
		l.Status = "waiting"
		return
	}
	if len(l.history) == 0 {
		l.Status = "waiting"
		return
	}
	if now-l.history[0].At < probeLearningWindow {
		l.Status = "learning"
		return
	}

	cutoff := now - probeBaselineWindow
	var lat []float64
	for _, s := range l.history {
		if s.At >= cutoff && s.OK {
			lat = append(lat, s.LatencyMs)
		}
	}
	l.BaselineMs = 0
	if len(lat) >= 3 {
		p20 := percentile(lat, 0.2)
		iqr := percentile(lat, 0.75) - percentile(lat, 0.25)
		l.BaselineMs = p20 + iqr
	}

	latest := l.Latest.LatencyMs
	// 硬熔断:任何最新样本超过 1000ms 直接 bad。
	if latest >= probeHardFailMs {
		l.Status = "bad"
		return
	}
	switch {
	case l.BadMs > 0 && latest >= float64(l.BadMs):
		l.Status = "bad"
	case l.WarnMs > 0 && latest >= float64(l.WarnMs):
		l.Status = "warn"
	case l.BaselineMs > 0 && latest > l.BaselineMs*2:
		l.Status = "bad"
	case l.BaselineMs > 0 && latest > l.BaselineMs:
		l.Status = "warn"
	default:
		l.Status = "ok"
	}
}

// percentile returns the p-th percentile (linear interpolation between the
// closest ranks) of the sorted slice.
func percentile(sorted []float64, p float64) float64 {
	if len(sorted) == 0 {
		return 0
	}
	sort.Float64s(sorted)
	pos := p * float64(len(sorted)-1)
	lo := int(pos)
	hi := lo + 1
	if hi >= len(sorted) {
		return sorted[len(sorted)-1]
	}
	frac := pos - float64(lo)
	return sorted[lo]*(1-frac) + sorted[hi]*frac
}

// tasksForNode builds the UpdateProbeTasks payload for one node.
func (s *probeLinkStore) tasksForNode(nodeID int64) []map[string]interface{} {
	s.mu.Lock()
	defer s.mu.Unlock()
	tasks := make([]map[string]interface{}, 0)
	for _, l := range s.links {
		if l.FromNodeID != nodeID {
			continue
		}
		tasks = append(tasks, map[string]interface{}{
			"id": l.ID, "mode": l.Mode, "host": l.Host, "port": l.Port, "interval": l.Interval,
		})
	}
	return tasks
}

// pushToNode sends the current task set to one node; no-op without a live
// WebSocket server.
func (h *Handler) pushProbeTasksToNode(nodeID int64) {
	if h == nil || h.probeLinks == nil || h.wsServer == nil {
		return
	}
	if !h.probeLinks.loaded {
		h.probeLinks.load(h)
	}
	tasks := h.probeLinks.tasksForNode(nodeID)
	if len(tasks) == 0 {
		// An empty set must still reach the agent, or stale tasks survive
		// there after the panel cleared them.
		tasks = []map[string]interface{}{}
	}
	_, _ = h.wsServer.SendCommand(nodeID, "UpdateProbeTasks", map[string]interface{}{"tasks": tasks}, 10*time.Second)
}

// topologyLinksList serves the canvas link list with latest results.
func (h *Handler) topologyLinksList(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		response.WriteJSON(w, response.ErrDefault("请求失败"))
		return
	}
	if h == nil || h.repo == nil {
		response.WriteJSON(w, response.Err(-2, "database unavailable"))
		return
	}
	if !h.probeLinks.loaded {
		h.probeLinks.load(h)
	}
	response.WriteJSON(w, response.OK(h.probeLinks.snapshot()))
}

// topologyLinksSave replaces the whole link set, persists it and pushes the
// new task table to every owning node.
func (h *Handler) topologyLinksSave(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		response.WriteJSON(w, response.ErrDefault("请求失败"))
		return
	}
	if h == nil || h.repo == nil {
		response.WriteJSON(w, response.Err(-2, "database unavailable"))
		return
	}
	var req struct {
		Links []*topologyLink `json:"links"`
	}
	if err := decodeJSON(r.Body, &req); err != nil {
		response.WriteJSON(w, response.ErrDefault("请求参数错误"))
		return
	}
	links, msg := h.probeLinks.replace(h, req.Links)
	if msg != "" {
		response.WriteJSON(w, response.ErrDefault(msg))
		return
	}

	owners := map[int64]bool{}
	for _, l := range links {
		owners[l.FromNodeID] = true
	}
	for nodeID := range owners {
		h.pushProbeTasksToNode(nodeID)
	}
	response.WriteJSON(w, response.OK(links))
}

// probeLinkStats aggregates a link's ring buffer for the detail drawer.
type probeLinkStats struct {
	Avg60Ms  float64 `json:"avg60Ms"`
	FailRate float64 `json:"failRate"` // 最近 10 分钟失败占比 0-1
	LossRate float64 `json:"lossRate"` // 最近 10 分钟平均丢包率 0-100
}

func computeProbeLinkStats(l *topologyLink, now int64) probeLinkStats {
	var sum, count float64
	var failed, total float64
	var lossSum float64
	for _, s := range l.history {
		if s.At < now-probeAvgWindow {
			continue
		}
		if s.OK {
			sum += s.LatencyMs
			count++
		}
	}
	for _, s := range l.history {
		if s.At < now-probeStatsWindow {
			continue
		}
		total++
		if !s.OK {
			failed++
		}
		lossSum += s.LossPct
	}
	stats := probeLinkStats{LossRate: 0, FailRate: 0}
	if count > 0 {
		stats.Avg60Ms = sum / count
	}
	if total > 0 {
		stats.FailRate = failed / total
		stats.LossRate = lossSum / total
	}
	return stats
}

// topologyLinkHistory serves one link's ring-buffer samples plus short-window
// stats for the canvas detail drawer.
func (h *Handler) topologyLinkHistory(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		response.WriteJSON(w, response.ErrDefault("请求失败"))
		return
	}
	if h == nil || h.repo == nil || h.probeLinks == nil {
		response.WriteJSON(w, response.Err(-2, "database unavailable"))
		return
	}
	var req struct {
		ID string `json:"id"`
	}
	if err := decodeJSON(r.Body, &req); err != nil {
		response.WriteJSON(w, response.ErrDefault("请求参数错误"))
		return
	}
	if !h.probeLinks.loaded {
		h.probeLinks.load(h)
	}
	h.probeLinks.mu.Lock()
	link, ok := h.probeLinks.links[req.ID]
	var history []probeSample
	if ok {
		history = append([]probeSample(nil), link.history...)
	}
	h.probeLinks.mu.Unlock()
	if !ok {
		response.WriteJSON(w, response.ErrDefault("链路不存在"))
		return
	}
	now := time.Now().UnixMilli()
	response.WriteJSON(w, response.OK(map[string]interface{}{
		"link":    link,
		"history": history,
		"stats":   computeProbeLinkStats(link, now),
	}))
}
