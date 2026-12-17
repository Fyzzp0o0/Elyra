package handler

import (
	"go-backend/internal/http/response"
	"go-backend/internal/kernel"
	"go-backend/internal/store/model"
	"go-backend/internal/store/repo"
	"net/http"
	"time"
)

type subPreviewItem struct {
	OrderKey string `json:"orderKey,omitempty"`
	Name     string `json:"name"`
	Original string `json:"original"`
	Region   string `json:"region"`
	Protocol string `json:"protocol"`
	Line     string `json:"line"` // "direct" or "relay"
	// Chain is "landing" or "relay" when the subscription chains proxies.
	Chain string `json:"chain,omitempty"`
	// SourceID is the remote source of an imported node; Own marks the
	// panel's own nodes.
	SourceID int64 `json:"sourceId,omitempty"`
	Own      bool  `json:"own,omitempty"`
}

// subscriptionPreview runs an (unsaved) subscription's pipeline and lists
// the resulting nodes, plus how many the filters dropped.

// subscriptionPreview runs an (unsaved) subscription's pipeline and lists
// the resulting nodes, plus how many the filters dropped.
func (h *Handler) subscriptionPreview(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		response.WriteJSON(w, response.ErrDefault("请求失败"))
		return
	}
	var req subscriptionRequest
	if err := decodeJSON(r.Body, &req); err != nil {
		response.WriteJSON(w, response.ErrDefault("请求参数错误"))
		return
	}
	if req.Name == "" {
		req.Name = "preview"
	}
	c, err := h.loadSubContext()
	if err != nil {
		response.WriteJSON(w, response.Err(-2, err.Error()))
		return
	}
	if err := req.validate(c); err != nil {
		response.WriteJSON(w, response.ErrDefault(err.Error()))
		return
	}
	draft := &model.Subscription{GroupIDs: repo.FormatGroupIDs(req.GroupIDs)}
	source := h.subNodes(c, draft)
	result := kernel.ApplySubOptions(source, req.Options.options())
	items := previewItems(result)
	// The picked templates' groups with these nodes.
	names := make([]string, len(result))
	for i, e := range result {
		names[i] = e.Name
	}
	templates := map[string]interface{}{}
	for kind, id := range req.Options.Templates {
		t, err := h.repo.GetSubscriptionTemplate(id)
		if err != nil || t == nil {
			continue
		}
		view := map[string]interface{}{"id": t.ID, "name": t.Name}
		content, _ := effectiveTemplate(t)
		if summary, err := kernel.CheckTemplate(t.Kind, content, names); err != nil {
			view["error"] = err.Error()
		} else {
			view["groups"], view["warnings"] = summary.Groups, summary.Warnings
		}
		templates[kind] = view
	}
	response.WriteJSON(w, response.OK(map[string]interface{}{
		"items":          items,
		"total":          len(source),
		"dropped":        len(source) - len(items),
		"templates":      templates,
		"inactiveRelays": h.inactiveRelays(c, c.inboundIDs(draft)),
	}))
}

type inactiveRelay struct {
	Name   string `json:"name"`
	Reason string `json:"reason"`
}

// inactiveRelays are the relays of these (enabled) inbounds that the
// subscription leaves out because their forward is paused or deleted; the
// preview lists them so a relay does not vanish without a word.

// inactiveRelays are the relays of these (enabled) inbounds that the
// subscription leaves out because their forward is paused or deleted; the
// preview lists them so a relay does not vanish without a word.
func (h *Handler) inactiveRelays(c *subContext, inboundIDs []int64) []inactiveRelay {
	enabled := map[int64]bool{}
	for _, row := range c.rows {
		enabled[row.ID] = row.Enabled == 1
	}
	want := map[int64]bool{}
	for _, id := range inboundIDs {
		if enabled[id] {
			want[id] = true
		}
	}
	out := []inactiveRelay{}
	if len(want) == 0 {
		return out
	}
	relays, err := h.relayViews(0)
	if err != nil {
		return out
	}
	for _, rel := range relays {
		if !want[rel.InboundID] {
			continue
		}
		switch {
		case !rel.ForwardExists:
			out = append(out, inactiveRelay{Name: rel.Name, Reason: "转发已删除"})
		case rel.ForwardStatus != 1:
			out = append(out, inactiveRelay{Name: rel.Name, Reason: "转发已暂停"})
		}
	}
	return out
}

// inboundSubInfo is the pre-3.1 single-subscription API: the default
// subscription's link; reset rotates it.

// inboundSubInfo is the pre-3.1 single-subscription API: the default
// subscription's link; reset rotates it.
func (h *Handler) inboundSubInfo(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		response.WriteJSON(w, response.ErrDefault("请求失败"))
		return
	}
	var req struct {
		Reset bool `json:"reset"`
	}
	_ = decodeJSON(r.Body, &req)
	s, err := h.repo.DefaultSubscription(time.Now().UnixMilli())
	if err != nil {
		response.WriteJSON(w, response.Err(-2, err.Error()))
		return
	}
	if req.Reset {
		s.Token = randomHex(16)
		s.UpdatedTime = time.Now().UnixMilli()
		if err := h.repo.SaveSubscription(s); err != nil {
			response.WriteJSON(w, response.Err(-2, err.Error()))
			return
		}
	}
	response.WriteJSON(w, response.OK(map[string]interface{}{
		"token": s.Token,
		"path":  "/api/v1/open_api/sub/" + s.Token,
	}))
}

// subscriptionOrder sets the order the subscriptions are listed in.

// subscriptionOrder sets the order the subscriptions are listed in.
func (h *Handler) subscriptionOrder(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		response.WriteJSON(w, response.ErrDefault("请求失败"))
		return
	}
	var req struct {
		IDs []int64 `json:"ids"`
	}
	if err := decodeJSON(r.Body, &req); err != nil {
		response.WriteJSON(w, response.ErrDefault("请求参数错误"))
		return
	}
	if err := h.repo.UpdateSubscriptionOrder(req.IDs); err != nil {
		response.WriteJSON(w, response.Err(-2, err.Error()))
		return
	}
	response.WriteJSON(w, response.OKEmpty())
}

type subscriptionBatchRequest struct {
	IDs    []int64  `json:"ids"`
	Action string   `json:"action"`
	Days   int      `json:"days,omitempty"`
	Group  string   `json:"group,omitempty"`
	Tags   []string `json:"tags,omitempty"`
}

// subscriptionBatch applies one operation across multiple subscriptions and
// pushes kernel updates once when active state changes.

// subscriptionBatch applies one operation across multiple subscriptions and
// pushes kernel updates once when active state changes.
func (h *Handler) subscriptionBatch(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		response.WriteJSON(w, response.ErrDefault("请求失败"))
		return
	}
	var req subscriptionBatchRequest
	if err := decodeJSON(r.Body, &req); err != nil {
		response.WriteJSON(w, response.ErrDefault("请求参数错误"))
		return
	}
	ids := make([]int64, 0, len(req.IDs))
	seen := make(map[int64]bool, len(req.IDs))
	for _, id := range req.IDs {
		if id > 0 && !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		response.WriteJSON(w, response.ErrDefault("请先选择订阅"))
		return
	}

	var normTags []string
	var normGroup string
	var err error
	switch req.Action {
	case "enable", "disable", "unsuspend", "reset-traffic", "pin", "unpin":
	case "extend-days":
		if req.Days <= 0 || req.Days > 3650 {
			response.WriteJSON(w, response.ErrDefault("续期天数需在 1–3650 之间"))
			return
		}
	case "set-group":
		normGroup, err = normalizeSubscriptionGroup(req.Group)
		if err != nil {
			response.WriteJSON(w, response.ErrDefault(err.Error()))
			return
		}
	case "set-tags", "add-tag", "remove-tag":
		normTags, err = normalizeSubscriptionTags(req.Tags)
		if err != nil {
			response.WriteJSON(w, response.ErrDefault(err.Error()))
			return
		}
		if (req.Action == "add-tag" || req.Action == "remove-tag") && len(normTags) == 0 {
			response.WriteJSON(w, response.ErrDefault("请填写标签"))
			return
		}
	default:
		response.WriteJSON(w, response.ErrDefault("不支持的批量操作"))
		return
	}

	c, err := h.loadSubContext()
	if err != nil {
		response.WriteJSON(w, response.Err(-2, err.Error()))
		return
	}

	now := time.Now()
	nowMs := now.UnixMilli()
	var push []int64
	updated := 0
	needsPush := false

	for _, id := range ids {
		s, err := h.repo.GetSubscription(id)
		if err != nil || s == nil {
			continue
		}
		switch req.Action {
		case "enable":
			s.Enabled = 1
			s.IPSuspendedUntil = 0
			h.onlineIPStore().clearBreach(s.ID)
			s.AppliedActive = boolToInt(isShare(s) && subActive(s, now))
			needsPush = true
		case "disable":
			s.Enabled = 0
			s.IPSuspendedUntil = 0
			h.onlineIPStore().clearBreach(s.ID)
			s.AppliedActive = 0
			needsPush = true
		case "unsuspend":
			s.IPSuspendedUntil = 0
			h.onlineIPStore().clearBreach(s.ID)
			s.AppliedActive = boolToInt(isShare(s) && subActive(s, now))
			needsPush = true
		case "extend-days":
			if s.ExpireTime > nowMs {
				s.ExpireTime += int64(req.Days) * 86400 * 1000
			} else {
				endOfDay := time.Date(now.Year(), now.Month(), now.Day(), 23, 59, 59, 0, now.Location())
				s.ExpireTime = endOfDay.AddDate(0, 0, req.Days).UnixMilli()
			}
			s.AppliedActive = boolToInt(isShare(s) && subActive(s, now))
			needsPush = true
		case "reset-traffic":
			if err := h.repo.ResetSubscriptionTraffic(id, nowMs); err != nil {
				response.WriteJSON(w, response.Err(-2, err.Error()))
				return
			}
			updated++
			needsPush = true
			if isShare(s) {
				push = append(push, c.inboundIDs(s)...)
			}
			continue
		case "pin":
			s.Pinned = 1
		case "unpin":
			s.Pinned = 0
		case "set-group":
			s.GroupName = normGroup
		case "set-tags":
			s.Tags = formatSubscriptionTags(normTags)
		case "add-tag":
			merged, err := normalizeSubscriptionTags(append(parseSubscriptionTags(s.Tags), normTags...))
			if err != nil {
				response.WriteJSON(w, response.ErrDefault(err.Error()))
				return
			}
			s.Tags = formatSubscriptionTags(merged)
		case "remove-tag":
			drop := make(map[string]bool, len(normTags))
			for _, tg := range normTags {
				drop[tg] = true
			}
			kept := []string{}
			for _, tg := range parseSubscriptionTags(s.Tags) {
				if !drop[tg] {
					kept = append(kept, tg)
				}
			}
			s.Tags = formatSubscriptionTags(kept)
		}
		s.UpdatedTime = nowMs
		if err := h.repo.SaveSubscription(s); err != nil {
			response.WriteJSON(w, response.Err(-2, err.Error()))
			return
		}
		updated++
		if needsPush && isShare(s) {
			push = append(push, c.inboundIDs(s)...)
		}
	}

	if req.Action == "reset-traffic" {
		h.syncSubscriptions(now)
	}
	if needsPush && len(push) > 0 {
		h.respondAfterSubPush(w, push, map[string]interface{}{"updated": updated})
		return
	}
	response.WriteJSON(w, response.OK(map[string]interface{}{"updated": updated}))
}
