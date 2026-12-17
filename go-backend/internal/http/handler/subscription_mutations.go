package handler

import (
	"encoding/json"
	"fmt"
	"go-backend/internal/http/response"
	"go-backend/internal/store/model"
	"go-backend/internal/store/repo"
	"net/http"
	"strings"
	"time"
)

type subscriptionRequest struct {
	ID         int64       `json:"id"`
	Name       string      `json:"name"`
	Kind       string      `json:"kind"`
	GroupIDs   []int64     `json:"groupIds"`
	Options    subPipeline `json:"options"`
	ExpireTime int64       `json:"expireTime"`
	Enabled    *bool       `json:"enabled"`
	Remark     string      `json:"remark"`
	Pinned     *bool       `json:"pinned"`
	Group      *string     `json:"group"`
	Tags       *[]string   `json:"tags"`
	// TrafficLimit is in bytes (0 = unlimited); ResetDay 1-28 (0 = never).
	TrafficLimit int64 `json:"trafficLimit"`
	ResetDay     int   `json:"resetDay"`
	// Online IP protection & 24h pull IP cap.
	MaxOnlineIPs     *int    `json:"maxOnlineIps"`
	IPAction         *string `json:"ipAction"`
	IPSuspendMinutes *int    `json:"ipSuspendMinutes"`
	MaxPullIPs       *int    `json:"maxPullIps"`
	UserID           *int64  `json:"userId"`
}

// validate checks the request and keeps the node groups that exist.

func (h *Handler) subscriptionSave(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		response.WriteJSON(w, response.ErrDefault("请求失败"))
		return
	}
	var req subscriptionRequest
	if err := decodeJSON(r.Body, &req); err != nil {
		response.WriteJSON(w, response.ErrDefault("请求参数错误"))
		return
	}
	c, err := h.loadSubContext()
	if err != nil {
		response.WriteJSON(w, response.Err(-2, err.Error()))
		return
	}
	err = req.validate(c)
	if err == nil {
		err = h.checkPipelineTemplates(req.Options)
	}
	if err != nil {
		response.WriteJSON(w, response.ErrDefault(err.Error()))
		return
	}
	now := time.Now()
	var s *model.Subscription
	var before []int64
	if req.ID > 0 {
		if s, err = h.repo.GetSubscription(req.ID); err != nil || s == nil {
			response.WriteJSON(w, response.ErrDefault("订阅不存在"))
			return
		}
		if isShare(s) {
			before = c.inboundIDs(s)
		}
	} else {
		s = &model.Subscription{Token: randomHex(16), Enabled: 1, CreatedTime: now.UnixMilli(), TrafficSince: now.UnixMilli()}
		if s.Inx, err = h.repo.NextSubscriptionInx(); err != nil {
			response.WriteJSON(w, response.Err(-2, err.Error()))
			return
		}
	}
	s.Name = req.Name
	s.Kind = req.Kind
	if isShare(s) && (s.UUID == "" || s.Password == "") {
		s.UUID, s.Password = newUUID(), randomHex(16)
	}
	s.GroupIDs = repo.FormatGroupIDs(req.GroupIDs)
	opts, _ := json.Marshal(req.Options)
	s.Options = string(opts)
	s.ExpireTime = req.ExpireTime
	s.Remark = strings.TrimSpace(req.Remark)
	if req.Pinned != nil {
		s.Pinned = boolToInt(*req.Pinned)
	}
	if req.Group != nil {
		s.GroupName = *req.Group
	}
	if req.Tags != nil {
		s.Tags = formatSubscriptionTags(*req.Tags)
	}
	s.TrafficLimit = req.TrafficLimit
	if req.ResetDay != s.ResetDay && req.ResetDay > 0 {
		// Count from now: a newly set reset day must not wipe this month.
		s.TrafficResetTime = now.UnixMilli()
		_ = h.repo.MarkSubscriptionResetTime(s.ID, s.TrafficResetTime)
	}
	s.ResetDay = req.ResetDay
	if req.MaxOnlineIPs != nil {
		s.MaxOnlineIPs = *req.MaxOnlineIPs
		if s.MaxOnlineIPs == 0 {
			s.IPSuspendedUntil = 0
			h.onlineIPStore().clearBreach(s.ID)
		}
	}
	if req.IPAction != nil {
		s.IPAction = *req.IPAction
	}
	if req.IPSuspendMinutes != nil {
		s.IPSuspendMinutes = *req.IPSuspendMinutes
	}
	if req.MaxPullIPs != nil {
		s.MaxPullIPs = *req.MaxPullIPs
	}
	if req.Enabled != nil {
		s.Enabled = boolToInt(*req.Enabled)
		if *req.Enabled {
			s.IPSuspendedUntil = 0
			h.onlineIPStore().clearBreach(s.ID)
		}
	}
	if req.UserID != nil {
		if *req.UserID > 0 {
			s.UserID = *req.UserID
		} else {
			s.UserID = 0
		}
	}
	s.UpdatedTime = now.UnixMilli()
	s.AppliedActive = boolToInt(isShare(s) && subActive(s, now))
	if err := h.repo.SaveSubscription(s); err != nil {
		response.WriteJSON(w, response.Err(-2, err.Error()))
		return
	}
	push := before
	if isShare(s) {
		push = append(push, c.inboundIDs(s)...)
	}
	var names map[int64]string
	if s.UserID > 0 {
		names, _ = h.repo.UserNames()
	}
	h.respondAfterSubPush(w, push, h.withUserName(h.subscriptionView(s, c, now), names))
}

func (h *Handler) respondAfterSubPush(w http.ResponseWriter, inboundIDs []int64, data interface{}) {
	msg := "操作成功"
	if err := h.applyKernelsForInbounds(inboundIDs); err != nil {
		msg = "已保存，但下发到服务器失败: " + err.Error()
	}
	response.WriteJSON(w, response.R{Code: 0, Msg: msg, Data: data, TS: time.Now().UnixMilli()})
}

func (h *Handler) subscriptionDelete(w http.ResponseWriter, r *http.Request) {
	id := idFromBody(r, w)
	if id <= 0 {
		return
	}
	s, err := h.repo.GetSubscription(id)
	if err != nil || s == nil {
		response.WriteJSON(w, response.ErrDefault("订阅不存在"))
		return
	}
	var push []int64
	if isShare(s) {
		if c, err := h.loadSubContext(); err == nil {
			push = c.inboundIDs(s)
		}
	}
	if err := h.repo.DeleteSubscription(id); err != nil {
		response.WriteJSON(w, response.Err(-2, err.Error()))
		return
	}
	h.respondAfterSubPush(w, push, nil)
}

// subscriptionReset issues a new link; a share subscription also gets new
// credentials, so a leaked link or imported config stops working.

// subscriptionReset issues a new link; a share subscription also gets new
// credentials, so a leaked link or imported config stops working.
func (h *Handler) subscriptionReset(w http.ResponseWriter, r *http.Request) {
	id := idFromBody(r, w)
	if id <= 0 {
		return
	}
	s, err := h.repo.GetSubscription(id)
	if err != nil || s == nil {
		response.WriteJSON(w, response.ErrDefault("订阅不存在"))
		return
	}
	c, push, err := h.resetSubscriptionLink(s)
	if err != nil {
		response.WriteJSON(w, response.Err(-2, err.Error()))
		return
	}
	h.respondAfterSubPush(w, push, h.withUserName(h.subscriptionView(s, c, time.Now()), nil))
}

// resetSubscriptionLink gives a subscription a new token and credentials,
// returning the inbounds whose kernels must drop the old ones.

// resetSubscriptionLink gives a subscription a new token and credentials,
// returning the inbounds whose kernels must drop the old ones.
func (h *Handler) resetSubscriptionLink(s *model.Subscription) (*subContext, []int64, error) {
	s.Token = randomHex(16)
	if isShare(s) {
		s.UUID, s.Password = newUUID(), randomHex(16)
	}
	s.UpdatedTime = time.Now().UnixMilli()
	if err := h.repo.SaveSubscription(s); err != nil {
		return nil, nil, err
	}
	c, err := h.loadSubContext()
	if err != nil {
		return nil, nil, err
	}
	var push []int64
	if isShare(s) {
		push = c.inboundIDs(s)
	}
	return c, push, nil
}

// subscriptionResetTraffic zeroes a share subscription's traffic and puts
// it back on the nodes if the limit had cut it off.

// subscriptionResetTraffic zeroes a share subscription's traffic and puts
// it back on the nodes if the limit had cut it off.
func (h *Handler) subscriptionResetTraffic(w http.ResponseWriter, r *http.Request) {
	id := idFromBody(r, w)
	if id <= 0 {
		return
	}
	s, err := h.repo.GetSubscription(id)
	if err != nil || s == nil {
		response.WriteJSON(w, response.ErrDefault("订阅不存在"))
		return
	}
	now := time.Now()
	if err := h.repo.ResetSubscriptionTraffic(id, now.UnixMilli()); err != nil {
		response.WriteJSON(w, response.Err(-2, err.Error()))
		return
	}
	if h.notifier != nil {
		h.notifier.clearAlerts(fmt.Sprintf("subflow:%d:", id))
	}
	h.syncSubscriptions(now)
	s, _ = h.repo.GetSubscription(id)
	c, err := h.loadSubContext()
	if err != nil {
		response.WriteJSON(w, response.Err(-2, err.Error()))
		return
	}
	response.WriteJSON(w, response.OK(h.subscriptionView(s, c, now)))
}
