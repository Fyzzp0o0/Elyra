package handler

import (
	"encoding/json"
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

	Latest *ws.ProbeReportItem `json:"latest,omitempty"`
}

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
	s.persist(h)
	return s.snapshot(), ""
}

func (s *probeLinkStore) persist(h *Handler) {
	if h == nil || h.repo == nil {
		return
	}
	list := make([]*topologyLink, 0, len(s.links))
	for _, l := range s.links {
		list = append(list, l)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].ID < list[j].ID })
	b, err := json.Marshal(list)
	if err != nil {
		return
	}
	_ = h.repo.UpsertConfig(probeLinksConfigKey, string(b), time.Now().UnixMilli())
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
		}
	}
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
