package handler

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"go-backend/internal/kernel"
	"go-backend/internal/store/model"
)

var subscriptionCheckInterval = time.Minute

// subSyncMu keeps the loop and the traffic-triggered syncs from pushing the
// same kernels at once.
var subSyncMu sync.Mutex

// subPipeline is the JSON form of kernel.SubOptions stored per subscription.
type subPipeline struct {
	Lines        string   `json:"lines"`
	Regions      []string `json:"regions"`
	Protocols    []string `json:"protocols"`
	Include      string   `json:"include"`
	Exclude      string   `json:"exclude"`
	Rename       string   `json:"rename"`
	AddFlag      bool     `json:"addFlag"`
	Prefix       string   `json:"prefix"`
	Dedupe       bool     `json:"dedupe"`
	Sort         string   `json:"sort"`
	NodeOrder    []string `json:"nodeOrder,omitempty"`
	RegionGroups bool     `json:"regionGroups"`
	ChainLanding string   `json:"chainLanding"`
	ChainRelay   string   `json:"chainRelay"`
	Rules        bool     `json:"rules"`
	RuleGroups   []string `json:"ruleGroups"`
	// ChainLandingNames / ChainRelayNames are the nodes picked for the
	// chain, by their name before the pipeline.
	ChainLandingNames []string `json:"chainLandingNames"`
	ChainRelayNames   []string `json:"chainRelayNames"`
	// ChainLandingSources / ChainRelaySources take whole remote sources
	// (their nodes join the subscription), ChainLandingOwn the panel's own
	// nodes; ChainNoneNames are nodes set to 不用 that those would take.
	ChainLandingSources []int64  `json:"chainLandingSources"`
	ChainRelaySources   []int64  `json:"chainRelaySources"`
	ChainLandingOwn     bool     `json:"chainLandingOwn"`
	ChainNoneNames      []string `json:"chainNoneNames"`
	ChainHideRelays     bool     `json:"chainHideRelays"`
	ChainRelayAuto      bool     `json:"chainRelayAuto"`
	// ChainSourceFilters narrows a chain source to the nodes whose name
	// matches; ChainDropUnused leaves the rest of its nodes out.
	ChainSourceFilters map[int64]string `json:"chainSourceFilters,omitempty"`
	ChainDropUnused    bool             `json:"chainDropUnused"`
	Script             string           `json:"script"`
	// Templates picks a subscription template per kind (kernel.TemplateClash,
	// ...): template ids; a kind without one renders the built-in profile.
	Templates map[string]int64 `json:"templates,omitempty"`
	// InfoNodes puts the expiry and traffic first in the node list, as
	// placeholder nodes (kernel.InfoNotices), for clients that do not show
	// the Subscription-Userinfo header.
	InfoNodes bool `json:"infoNodes"`
}

// options are the subscription's own steps: the chain, region groups and
// rules. Its nodes come processed from its node groups; the node fields
// here (Lines ... Script) are what older versions stored and are ignored.
func (p subPipeline) options() kernel.SubOptions {
	return kernel.SubOptions{
		NodeOrder:    p.NodeOrder,
		RegionGroups: p.RegionGroups, ChainLanding: p.ChainLanding, ChainRelay: p.ChainRelay,
		Rules: p.Rules, RuleGroups: p.RuleGroups,
		ChainLandingNames: p.ChainLandingNames, ChainRelayNames: p.ChainRelayNames,
		ChainLandingSources: p.ChainLandingSources, ChainRelaySources: p.ChainRelaySources,
		ChainLandingOwn: p.ChainLandingOwn, ChainNoneNames: p.ChainNoneNames, ChainHideRelays: p.ChainHideRelays, ChainRelayAuto: p.ChainRelayAuto,
		ChainSourceFilters: p.ChainSourceFilters, ChainDropUnused: p.ChainDropUnused,
	}
}

func (p *subPipeline) normalize() error {
	// Node processing is the node groups' (see groupPipeline).
	p.Lines, p.Include, p.Exclude, p.Rename, p.Prefix, p.Sort, p.Script = "", "", "", "", "", "", ""
	p.Regions, p.Protocols, p.AddFlag, p.Dedupe = []string{}, []string{}, false, false
	if len(p.NodeOrder) > 10000 {
		return errText("手动排序的节点过多")
	}
	seenOrderKeys := make(map[string]bool, len(p.NodeOrder))
	ordered := p.NodeOrder[:0]
	for _, key := range p.NodeOrder {
		if len(key) > 512 {
			return errText("节点排序标识无效")
		}
		if key != "" && !seenOrderKeys[key] {
			seenOrderKeys[key] = true
			ordered = append(ordered, key)
		}
	}
	p.NodeOrder = ordered
	p.ChainLanding = strings.TrimSpace(p.ChainLanding)
	p.ChainRelay = strings.TrimSpace(p.ChainRelay)
	if len(p.ChainLanding) > 1000 || len(p.ChainRelay) > 1000 {
		return errText("规则太长")
	}
	p.RuleGroups = kernel.NormalizeRuleGroups(p.RuleGroups)
	var err error
	if p.ChainLandingNames, err = normalizeNames(p.ChainLandingNames); err != nil {
		return err
	}
	if p.ChainRelayNames, err = normalizeNames(p.ChainRelayNames); err != nil {
		return err
	}
	if p.ChainNoneNames, err = normalizeNames(p.ChainNoneNames); err != nil {
		return err
	}
	if p.ChainLandingSources, err = normalizeIDs(p.ChainLandingSources); err != nil {
		return err
	}
	if p.ChainRelaySources, err = normalizeIDs(p.ChainRelaySources); err != nil {
		return err
	}
	// Filters are kept for the sources in the chain only.
	inChain := map[int64]bool{}
	for _, id := range append(append([]int64{}, p.ChainLandingSources...), p.ChainRelaySources...) {
		inChain[id] = true
	}
	filters := map[int64]string{}
	for id, expr := range p.ChainSourceFilters {
		if expr = strings.TrimSpace(expr); expr != "" && inChain[id] {
			if len(expr) > 1000 {
				return errText("规则太长")
			}
			filters[id] = expr
		}
	}
	p.ChainSourceFilters = filters
	templates := map[string]int64{}
	for _, kind := range kernel.TemplateSlots {
		if id := p.Templates[kind]; id > 0 {
			templates[kind] = id
		}
	}
	p.Templates = templates
	return p.options().Validate()
}

func parsePipeline(raw string) subPipeline {
	var p subPipeline
	_ = json.Unmarshal([]byte(raw), &p)
	if p.Regions == nil {
		p.Regions = []string{}
	}
	if p.Protocols == nil {
		p.Protocols = []string{}
	}
	if p.RuleGroups == nil {
		p.RuleGroups = []string{}
	}
	if p.ChainLandingNames == nil {
		p.ChainLandingNames = []string{}
	}
	if p.ChainRelayNames == nil {
		p.ChainRelayNames = []string{}
	}
	if p.ChainNoneNames == nil {
		p.ChainNoneNames = []string{}
	}
	if p.ChainLandingSources == nil {
		p.ChainLandingSources = []int64{}
	}
	if p.ChainRelaySources == nil {
		p.ChainRelaySources = []int64{}
	}
	return p
}

// normalizeIDs drops zero and repeated ids.
func normalizeIDs(ids []int64) ([]int64, error) {
	if len(ids) > 100 {
		return nil, errText("选的订阅源太多")
	}
	out := []int64{}
	seen := map[int64]bool{}
	for _, id := range ids {
		if id > 0 && !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out, nil
}

// normalizeNames trims and dedupes picked node names; a node picked as
// both landing and relay counts as landing (see markChain).
func normalizeNames(names []string) ([]string, error) {
	if len(names) > 1000 {
		return nil, errText("选的节点太多")
	}
	out := []string{}
	seen := map[string]bool{}
	for _, n := range names {
		n = strings.TrimSpace(n)
		if n == "" || seen[n] {
			continue
		}
		if len([]rune(n)) > 200 {
			return nil, errText("节点名称太长")
		}
		seen[n] = true
		out = append(out, n)
	}
	return out, nil
}

type errText string

func (e errText) Error() string { return string(e) }

func parseIDList(s string) []int64 {
	var out []int64
	seen := map[int64]bool{}
	for _, part := range strings.Split(s, ",") {
		id, err := strconv.ParseInt(strings.TrimSpace(part), 10, 64)
		if err == nil && id > 0 && !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out
}

func formatIDList(ids []int64) string {
	sorted := append([]int64(nil), ids...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i] < sorted[j] })
	parts := make([]string, len(sorted))
	for i, id := range sorted {
		parts[i] = strconv.FormatInt(id, 10)
	}
	return strings.Join(parts, ",")
}

func randomHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func newUUID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	h := hex.EncodeToString(b)
	return h[0:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:32]
}

// subActive reports whether the link works (and, for share subscriptions,
// whether its credentials must be on the kernels).
func subActive(s *model.Subscription, now time.Time) bool {
	return s.Enabled == 1 && (s.ExpireTime == 0 || s.ExpireTime > now.UnixMilli()) && !subOverQuota(s) && !subIPSuspended(s, now)
}

// subInactiveReason is why the link no longer works, as the name of the
// placeholder node it serves instead (see openSubscription); "" while it
// is active.
func subInactiveReason(s *model.Subscription, now time.Time) string {
	switch {
	case subActive(s, now):
		return ""
	case s.Enabled != 1:
		return "⚠️ 订阅已停用，请联系管理员"
	case subIPSuspended(s, now):
		return fmt.Sprintf("⚠️ 在线 IP 超限，暂停至 %s", time.UnixMilli(s.IPSuspendedUntil).Format("15:04"))
	case subOverQuota(s):
		return "⚠️ 流量已用完，请联系管理员"
	}
	return "⚠️ 订阅已过期，请联系管理员"
}

func subUsed(s *model.Subscription) int64 { return s.UploadBytes + s.DownloadBytes }

func subOverQuota(s *model.Subscription) bool {
	return s.TrafficLimit > 0 && subUsed(s) >= s.TrafficLimit
}

// lastResetAt is the most recent monthly reset moment at or before now for
// reset day d (local time), clamped to the month's length.
func lastResetAt(d int, now time.Time) time.Time {
	at := func(y int, m time.Month) time.Time {
		last := time.Date(y, m+1, 0, 0, 0, 0, 0, now.Location()).Day()
		day := d
		if day > last {
			day = last
		}
		return time.Date(y, m, day, 0, 0, 0, 0, now.Location())
	}
	t := at(now.Year(), now.Month())
	if t.After(now) {
		t = at(now.Year(), now.Month()-1)
	}
	return t
}

// subTrafficSince is when the subscription's current traffic started
// counting. Older subscriptions did not keep it: their last reset (or a
// reset day being set) stands in, else their creation.
func subTrafficSince(s *model.Subscription) int64 {
	switch {
	case s.TrafficSince > 0:
		return s.TrafficSince
	case s.TrafficResetTime > 0:
		return s.TrafficResetTime
	}
	return s.CreatedTime
}

// subDueReset reports whether the monthly reset is due.
func subDueReset(s *model.Subscription, now time.Time) bool {
	if s.ResetDay <= 0 || !isShare(s) {
		return false
	}
	return s.TrafficResetTime < lastResetAt(s.ResetDay, now).UnixMilli()
}

func isShare(s *model.Subscription) bool { return s.Kind == model.SubscriptionShare }

func kernelUser(s *model.Subscription) kernel.User {
	return kernel.User{ID: s.ID, UUID: s.UUID, Password: s.Password}
}

// activeUsersByInboundWithTracking also reports which inbounds serve at least
// one active share subscription with MaxOnlineIPs > 0 so sing-box kernels can
// enable info-level connection logging only where needed.
func (h *Handler) activeUsersByInboundWithTracking(now time.Time) (map[int64][]kernel.User, map[int64]bool) {
	subs, err := h.repo.ListSubscriptions()
	if err != nil {
		log.Printf("subscription lookup failed: %v", err)
		return nil, nil
	}
	var c *subContext
	out := map[int64][]kernel.User{}
	tracked := map[int64]bool{}
	for i := range subs {
		s := &subs[i]
		if !isShare(s) || !subActive(s, now) {
			continue
		}
		if c == nil {
			if c, err = h.loadSubContext(); err != nil {
				return nil, nil
			}
		}
		for _, id := range c.inboundIDs(s) {
			out[id] = append(out[id], kernelUser(s))
			if s.MaxOnlineIPs > 0 {
				tracked[id] = true
			}
		}
	}
	return out, tracked
}

// applyKernelsForInbounds pushes the kernels serving the given inbounds,
// once each. Imported nodes have no kernel and are skipped.
func (h *Handler) applyKernelsForInbounds(ids []int64) error {
	seen := map[int64]bool{}
	var firstErr error
	for _, id := range ids {
		row, err := h.repo.GetNodeInbound(id)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		if row == nil || isExternalInbound(row) || seen[row.KernelID] {
			continue
		}
		seen[row.KernelID] = true
		if err := h.applyKernel(row.KernelID, false); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

// syncSubscriptions pushes credential changes for share subscriptions
// whose active state differs from what the kernels last received.
func (h *Handler) syncSubscriptions(now time.Time) {
	subSyncMu.Lock()
	defer subSyncMu.Unlock()
	subs, err := h.repo.ListSubscriptions()
	if err != nil {
		return
	}
	var c *subContext
	for i := range subs {
		s := &subs[i]
		if subDueReset(s, now) {
			if err := h.repo.ResetSubscriptionTraffic(s.ID, now.UnixMilli()); err == nil {
				s.UploadBytes, s.DownloadBytes = 0, 0
				if h.notifier != nil {
					h.notifier.clearAlerts(fmt.Sprintf("subflow:%d:", s.ID))
				}
			}
		}
		if s.IPSuspendedUntil > 0 && !subIPSuspended(s, now) {
			if err := h.repo.SetSubscriptionIPSuspendedUntil(s.ID, 0, now.UnixMilli()); err == nil {
				s.IPSuspendedUntil = 0
			}
		}
		active := boolToInt(isShare(s) && subActive(s, now))
		if active == s.AppliedActive {
			continue
		}
		if c == nil {
			if c, err = h.loadSubContext(); err != nil {
				return
			}
		}
		if err := h.applyKernelsForInbounds(c.inboundIDs(s)); err != nil {
			log.Printf("subscription %d kernel push failed: %v", s.ID, err)
			// Keep the last acknowledged state so the next sync retries every
			// affected kernel, including a partially successful multi-node apply.
			continue
		}
		_ = h.repo.UpdateSubscriptionApplied(s.ID, active)
	}
}

func (h *Handler) runSubscriptionLoop(ctx context.Context) {
	defer h.jobsWG.Done()
	ticker := time.NewTicker(subscriptionCheckInterval)
	defer ticker.Stop()
	for {
		h.syncSubscriptions(time.Now())
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// ---- API ----

func normalizeSubscriptionTags(tags []string) ([]string, error) {
	out := []string{}
	seen := map[string]bool{}
	for _, raw := range tags {
		// Split on English/Chinese commas so pasted comma lists work seamlessly.
		raw = strings.ReplaceAll(raw, "，", ",")
		for _, part := range strings.Split(raw, ",") {
			tag := strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(part, "\n", ""), "\r", ""))
			if tag == "" || seen[tag] {
				continue
			}
			if len([]rune(tag)) > 30 {
				return nil, errText("单个标签最多 30 个字")
			}
			seen[tag] = true
			out = append(out, tag)
			if len(out) > 10 {
				return nil, errText("每个订阅最多 10 个标签")
			}
		}
	}
	return out, nil
}

func (h *Handler) subscriptionViewWithIPStats(s *model.Subscription, c *subContext, now time.Time, onlineCount, pullCount int) subscriptionView {
	ids := c.inboundIDs(s)
	byID := make(map[int64]model.NodeInbound, len(c.rows))
	for _, r := range c.rows {
		byID[r.ID] = r
	}
	shared := []int64{}
	if isShare(s) {
		for _, id := range ids {
			row := byID[id]
			if isExternalInbound(&row) {
				shared = append(shared, id)
			} else if in, err := inboundFromModel(row); err == nil && !in.SupportsUsers() {
				shared = append(shared, id)
			}
		}
	}
	groupIDs := []int64{}
	for _, g := range c.subGroups(s) {
		groupIDs = append(groupIDs, g.ID)
	}
	pipe := parsePipeline(s.Options)
	suspendedUntil := int64(0)
	if subIPSuspended(s, now) {
		suspendedUntil = s.IPSuspendedUntil
	}
	return subscriptionView{
		ID: s.ID, Name: s.Name, Kind: s.Kind, Token: s.Token, Path: "/api/v1/open_api/sub/" + s.Token,
		GroupIDs: groupIDs, SharedIDs: shared, Options: pipe,
		ExpireTime: s.ExpireTime, Enabled: s.Enabled == 1, Active: subActive(s, now), Remark: s.Remark,
		Pinned: s.Pinned == 1, Group: s.GroupName, Tags: parseSubscriptionTags(s.Tags),
		NodeCount:   len(kernel.ApplySubOptions(h.subNodes(c, s), pipe.options())),
		UploadBytes: s.UploadBytes, DownloadBytes: s.DownloadBytes, TrafficLimit: s.TrafficLimit,
		ResetDay: s.ResetDay, OverQuota: subOverQuota(s), UserID: s.UserID, TrafficSince: subTrafficSince(s),
		MaxOnlineIPs: s.MaxOnlineIPs, IPAction: effectiveIPAction(s.IPAction),
		IPSuspendMinutes: effectiveIPSuspendMinutes(s.IPSuspendMinutes), IPSuspendedUntil: suspendedUntil,
		MaxPullIPs: s.MaxPullIPs, OnlineIPCount: onlineCount, PullIPCount24h: pullCount,
	}
}

func (req *subscriptionRequest) validate(c *subContext) error {
	req.Name = strings.TrimSpace(req.Name)
	if req.Name == "" || len([]rune(req.Name)) > 100 {
		return errText("请填写名称（最多 100 个字）")
	}
	// Every subscription has its own credentials.
	req.Kind = model.SubscriptionShare
	if req.ExpireTime < 0 {
		req.ExpireTime = 0
	}
	if req.TrafficLimit < 0 {
		req.TrafficLimit = 0
	}
	if req.ResetDay < 0 || req.ResetDay > 28 {
		return errText("每月重置日只能是 1–28 号")
	}
	if req.MaxOnlineIPs != nil {
		if *req.MaxOnlineIPs < 0 || *req.MaxOnlineIPs > maxOnlineIPsLimit {
			return errText("在线 IP 上限需在 0–1000 之间")
		}
	}
	if req.IPAction != nil {
		norm, err := normalizeIPAction(*req.IPAction)
		if err != nil {
			return err
		}
		req.IPAction = &norm
	}
	if req.IPSuspendMinutes != nil {
		if *req.IPSuspendMinutes < 0 || *req.IPSuspendMinutes > maxIPSuspendMinutes {
			return errText("暂停时长需在 0–10080 分钟之间")
		}
	}
	if req.MaxPullIPs != nil {
		if *req.MaxPullIPs < 0 || *req.MaxPullIPs > maxPullIPsLimit {
			return errText("24 小时拉取 IP 上限需在 0–1000 之间")
		}
	}
	if req.Group != nil {
		norm, err := normalizeSubscriptionGroup(*req.Group)
		if err != nil {
			return err
		}
		req.Group = &norm
	}
	if req.Tags != nil {
		norm, err := normalizeSubscriptionTags(*req.Tags)
		if err != nil {
			return err
		}
		req.Tags = &norm
	}
	if err := req.Options.normalize(); err != nil {
		return err
	}
	var ids []int64
	seen := map[int64]bool{}
	for _, id := range req.GroupIDs {
		if c.groups[id] != nil && !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	req.GroupIDs = ids
	if len(ids) == 0 {
		return errText("请至少选择一个节点组")
	}
	return nil
}
