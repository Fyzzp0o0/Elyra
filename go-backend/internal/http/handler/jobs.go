package handler

import (
	"context"
	"log"
	"time"
)

func (h *Handler) StartBackgroundJobs() {
	if h == nil || h.repo == nil {
		return
	}

	h.jobsMu.Lock()
	if h.jobsStarted {
		h.jobsMu.Unlock()
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	queue := newNodeReconnectProbeQueue()
	h.reconnectProbes = queue
	h.jobsWG.Add(1)
	h.jobsCancel = cancel
	h.jobsCtx = ctx
	h.jobsStarted = true
	h.jobsWG.Add(17)
	h.jobsMu.Unlock()

	go h.runDailyMaintenanceLoop(ctx)
	go h.runNodeRenewalCycleLoop(ctx)
	go h.runMetricsIngestion(ctx)
	go h.runHealthChecks(ctx)
	go h.runTunnelQualityProber(ctx)
	go h.runFederationCleanupRetryLoop(ctx)
	go h.runKernelStatusLoop(ctx)
	go h.runReachProbeLoop(ctx)
	go h.runNotifyLoop(ctx)
	go h.runSubscriptionLoop(ctx)
	go h.runSubscriptionTrafficRetentionLoop(ctx)
	go h.runRemoteSourceLoop(ctx)
	go h.runGistBackupLoop(ctx)
	go h.runNodeUptimeLoop(ctx)
	go h.runNodeRegionLoop(ctx)
	go h.runNodeUninstallWatchdog(ctx)
	go func() {
		defer h.jobsWG.Done()
		h.runNodeReconnectProbes(ctx, queue, 5*time.Second)
	}()
}

func (h *Handler) runFederationCleanupRetryLoop(ctx context.Context) {
	defer h.jobsWG.Done()
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		default:
		}
		if err := h.retryPendingFederationRuntimeCleanup(); err != nil {
			log.Printf("federation cleanup remains pending: %v", err)
		}
		h.retryPendingPeerShareOperations()
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (h *Handler) retryPendingPeerShareOperations() {
	nodeIDs, err := h.repo.ListPendingPeerShareNodeIDs()
	if err != nil {
		log.Printf("peer share pending operation lookup failed: %v", err)
		return
	}
	for _, nodeID := range nodeIDs {
		node, err := h.repo.GetNodeByID(nodeID)
		if err != nil || node == nil || node.Status != 1 {
			continue
		}
		if err := h.retryPendingPeerShareResourcesOnNode(nodeID); err != nil {
			log.Printf("peer share resource retry failed node_id=%d err=%v", nodeID, err)
		}
		if err := h.retryPendingPeerShareRoleRuntimesOnNode(nodeID); err != nil {
			log.Printf("peer share role retry failed node_id=%d err=%v", nodeID, err)
		}
	}
}

func (h *Handler) StopBackgroundJobs() {
	if h == nil {
		return
	}

	h.jobsMu.Lock()
	if !h.jobsStarted {
		h.jobsMu.Unlock()
		return
	}
	cancel := h.jobsCancel
	h.jobsCancel = nil
	h.jobsStarted = false
	h.jobsMu.Unlock()

	if cancel != nil {
		cancel()
	}
	// 修复(ELYRA-031):停机不再被慢后台任务无限期阻塞——等待 30s 截止,
	// 超时后记录仍未退出的任务名(经 jobsWG 无法枚举,仅告警)并放弃等待。
	done := make(chan struct{})
	go func() {
		h.jobsWG.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(30 * time.Second):
		log.Printf("⚠️ 停机等待后台任务超过 30s,放弃等待(可能存在未退出的后台任务)")
	}
}

func (h *Handler) runMetricsIngestion(ctx context.Context) {
	defer h.jobsWG.Done()
	if h.metrics != nil {
		h.metrics.Start(ctx)
	}
}

func (h *Handler) runHealthChecks(ctx context.Context) {
	defer h.jobsWG.Done()
	if h.healthCheck != nil {
		h.healthCheck.Start(ctx)
	}
}

func (h *Handler) runTunnelQualityProber(ctx context.Context) {
	defer h.jobsWG.Done()
	if h == nil || h.qualityProber == nil {
		return
	}

	h.qualityProber.Start(ctx)
}

func (h *Handler) runDailyMaintenanceLoop(ctx context.Context) {
	defer h.jobsWG.Done()

	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		default:
		}
		h.runResetAndExpiryJob(time.Now())
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (h *Handler) runResetAndExpiryJob(now time.Time) {
	if h == nil || h.repo == nil {
		return
	}

	h.resetMonthlyFlow(now)
	h.pauseExpiredUsersForwards(now.UnixMilli())
}

// subscriptionTrafficRetentionDays keeps a little over a year, for the
// monthly view (matches the original subTrafficRetention policy).
const subscriptionTrafficRetentionDays = 400

func (h *Handler) runSubscriptionTrafficRetentionLoop(ctx context.Context) {
	defer h.jobsWG.Done()

	for {
		wait := durationUntilNextSubscriptionTrafficRetention(time.Now())
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			if !timer.Stop() {
				<-timer.C
			}
			return
		case <-timer.C:
			h.runSubscriptionTrafficRetentionJob(time.Now())
		}
	}
}

// durationUntilNextSubscriptionTrafficRetention returns the time until the
// next daily 00:05 local retention run.
func durationUntilNextSubscriptionTrafficRetention(now time.Time) time.Duration {
	next := time.Date(now.Year(), now.Month(), now.Day(), 0, 5, 0, 0, now.Location())
	if !next.After(now) {
		next = next.Add(24 * time.Hour)
	}
	return next.Sub(now)
}

func (h *Handler) runSubscriptionTrafficRetentionJob(now time.Time) {
	if h == nil || h.repo == nil {
		return
	}
	cutoff := now.AddDate(0, 0, -subscriptionTrafficRetentionDays).UnixMilli()
	deleted, err := h.repo.PurgeSubscriptionTrafficBefore(cutoff)
	if err != nil {
		log.Printf("subscription traffic retention failed: %v", err)
		return
	}
	if deleted > 0 {
		log.Printf("subscription traffic retention: purged %d rows older than %d days", deleted, subscriptionTrafficRetentionDays)
	}
}

func (h *Handler) resetMonthlyFlow(now time.Time) {
	resetUsers, err := h.repo.RollMonthlyFlowsWithResetUsers(now)
	if err != nil {
		log.Printf("monthly flow reset failed: %v", err)
		return
	}
	for _, uid := range resetUsers {
		h.quotaControlMu.Lock()
		h.resumeUserPausedForwards(uid)
		h.quotaControlMu.Unlock()
	}
}

func (h *Handler) runNodeRenewalCycleLoop(ctx context.Context) {
	defer h.jobsWG.Done()

	for {
		wait := durationUntilNextNodeRenewalCycle(time.Now())
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			if !timer.Stop() {
				<-timer.C
			}
			return
		case <-timer.C:
			h.runNodeRenewalCycleJob(time.Now())
		}
	}
}

func durationUntilNextNodeRenewalCycle(now time.Time) time.Duration {
	next := now.Truncate(6 * time.Hour).Add(6 * time.Hour)
	return next.Sub(now)
}

func (h *Handler) runNodeRenewalCycleJob(now time.Time) {
	if h == nil || h.repo == nil {
		return
	}

	advanced, err := h.repo.AdvanceNodeRenewalCycles(now.UnixMilli())
	if err != nil {
		return
	}

	_ = advanced
}

// runNodeUninstallWatchdog 每小时检查滞留的卸载待办(CROSS-013):agent
// 超过 24h 未重连的 pending 记录此前完全不可见,现在周期性告警提示
// 管理员核对(重连补卸机制不变)。
func (h *Handler) runNodeUninstallWatchdog(ctx context.Context) {
	defer h.jobsWG.Done()
	ticker := time.NewTicker(time.Hour)
	defer ticker.Stop()
	check := func() {
		if h == nil || h.repo == nil {
			return
		}
		stale, err := h.repo.ListStaleNodeUninstalls(time.Now().Add(-24 * time.Hour).UnixMilli())
		if err != nil {
			return
		}
		for _, row := range stale {
			log.Printf("⚠️ 节点 %s 卸载待办滞留超过 24h(secret 尾号 %s),请核对节点是否已永久下线",
				row.NodeName, tailSecret(row.Secret))
		}
	}
	check()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			check()
		}
	}
}

func tailSecret(secret string) string {
	if len(secret) <= 6 {
		return "***"
	}
	return secret[len(secret)-6:]
}
