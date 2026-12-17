package handler

import (
	"go-backend/internal/http/response"
	"go-backend/internal/kernel"
	"go-backend/internal/store/model"
	"net/http"
	"strings"
	"time"
)

type subscriptionView struct {
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	Kind  string `json:"kind"`
	Token string `json:"token"`
	Path  string `json:"path"`
	// GroupIDs are the node groups it lists, in order.
	GroupIDs []int64 `json:"groupIds"`
	// SharedIDs are its groups' inbounds that can't carry per-user
	// credentials (Snell, Shadowsocks, imported nodes).
	SharedIDs  []int64     `json:"sharedIds"`
	Options    subPipeline `json:"options"`
	ExpireTime int64       `json:"expireTime"`
	Enabled    bool        `json:"enabled"`
	Active     bool        `json:"active"`
	Remark     string      `json:"remark"`
	Pinned     bool        `json:"pinned"`
	Group      string      `json:"group"`
	Tags       []string    `json:"tags"`
	NodeCount  int         `json:"nodeCount"`
	// Traffic (share subscriptions; bytes).
	UploadBytes   int64 `json:"uploadBytes"`
	DownloadBytes int64 `json:"downloadBytes"`
	TrafficLimit  int64 `json:"trafficLimit"`
	ResetDay      int   `json:"resetDay"`
	OverQuota     bool  `json:"overQuota"`
	// TrafficSince is when the traffic above started counting (unix ms).
	TrafficSince int64 `json:"trafficSince"`
	// Online IP protection & 24h pull audit.
	MaxOnlineIPs     int    `json:"maxOnlineIps"`
	IPAction         string `json:"ipAction"`
	IPSuspendMinutes int    `json:"ipSuspendMinutes"`
	IPSuspendedUntil int64  `json:"ipSuspendedUntil"`
	MaxPullIPs       int    `json:"maxPullIps"`
	OnlineIPCount    int    `json:"onlineIpCount"`
	PullIPCount24h   int    `json:"pullIpCount24h"`
	// UserID / UserName: the panel user it is assigned to (0 = none).
	UserID   int64  `json:"userId"`
	UserName string `json:"userName,omitempty"`
}

func normalizeSubscriptionGroup(raw string) (string, error) {
	g := strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(raw, "\n", ""), "\r", ""))
	if len([]rune(g)) > 50 {
		return "", errText("分组名称最多 50 个字")
	}
	return g, nil
}

func parseSubscriptionTags(raw string) []string {
	out := []string{}
	seen := map[string]bool{}
	for _, part := range strings.Split(raw, ",") {
		tag := strings.TrimSpace(part)
		if tag == "" || seen[tag] {
			continue
		}
		seen[tag] = true
		out = append(out, tag)
	}
	return out
}

func formatSubscriptionTags(tags []string) string {
	return strings.Join(tags, ",")
}

// withUserName fills in the assigned user's name.

// withUserName fills in the assigned user's name.
func (h *Handler) withUserName(v subscriptionView, names map[int64]string) subscriptionView {
	if v.UserID == 0 {
		return v
	}
	if names == nil {
		names, _ = h.repo.UserNames()
	}
	v.UserName = names[v.UserID]
	return v
}

func (h *Handler) subscriptionView(s *model.Subscription, c *subContext, now time.Time) subscriptionView {
	onlineCount := 0
	if store := h.onlineIPStore(); store != nil {
		onlineCount = len(store.onlineIPsForSub(s.ID, now))
	}
	pullCount := 0
	if h.repo != nil && s.ID > 0 {
		if recentIPs, err := h.repo.ListRecentSubscriptionPullIPs(s.ID, now.Add(-subPullWindow).UnixMilli()); err == nil {
			pullCount = countDistinctSubscriptionIPs(recentIPs)
		}
	}
	return h.subscriptionViewWithIPStats(s, c, now, onlineCount, pullCount)
}

func (h *Handler) subscriptionList(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		response.WriteJSON(w, response.ErrDefault("请求失败"))
		return
	}
	subs, err := h.repo.ListSubscriptions()
	if err != nil {
		response.WriteJSON(w, response.Err(-2, err.Error()))
		return
	}
	if len(subs) == 0 {
		// Start everyone off with one; deleting it later is the user's call.
		def, err := h.repo.DefaultSubscription(time.Now().UnixMilli())
		if err != nil {
			response.WriteJSON(w, response.Err(-2, err.Error()))
			return
		}
		subs = append(subs, *def)
	}
	c, err := h.loadSubContext()
	if err != nil {
		response.WriteJSON(w, response.Err(-2, err.Error()))
		return
	}
	now := time.Now()
	names, _ := h.repo.UserNames()
	onlineCounts := h.onlineIPStore().onlineIPCounts(now)
	recentPullBySub, _ := h.repo.ListAllRecentSubscriptionPullIPs(now.Add(-subPullWindow).UnixMilli())
	items := make([]subscriptionView, 0, len(subs))
	for i := range subs {
		s := &subs[i]
		pullCount := countDistinctSubscriptionIPs(recentPullBySub[s.ID])
		items = append(items, h.withUserName(h.subscriptionViewWithIPStats(s, c, now, onlineCounts[s.ID], pullCount), names))
	}
	response.WriteJSON(w, response.OK(map[string]interface{}{
		"items":      items,
		"regions":    append(kernel.RegionNames(), kernel.RegionOther),
		"ruleGroups": kernel.RuleGroups(),
	}))
}
