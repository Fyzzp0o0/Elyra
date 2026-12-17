package handler

import (
	"context"
	"fmt"
	"go-backend/internal/store/model"
	"go-backend/internal/store/repo"
	"log"
	"strings"
	"time"
)

// kernelStatusOnNode is the status to show for a kernel: what the agent
// last reported, unless the node is offline and the report is out of date.
func kernelStatusOnNode(status string, node *model.Node) string {
	// Imported nodes have no kernel (and no status) to override.
	if status == "" || status == kernelStatusPending {
		return status
	}
	if node == nil || node.Status != 1 {
		return kernelStatusOffline
	}
	return status
}

var kernelStatusInterval = 60 * time.Second

// kernelApplyLocks serializes renders and dispatches per kernel so two edits
// in quick succession cannot reach the agent out of order.

type agentKernelState struct {
	Type       string   `json:"type"`
	Running    bool     `json:"running"`
	Enabled    bool     `json:"enabled"`
	Pid        int      `json:"pid"`
	Version    string   `json:"version"`
	ConfigHash string   `json:"configHash"`
	Error      string   `json:"error"`
	Restarts   int      `json:"restarts"`
	StartedAt  int64    `json:"startedAt"`
	Logs       []string `json:"logs,omitempty"`
}

type agentKernelCounter struct {
	InboundID int64  `json:"inboundId"`
	Proto     string `json:"proto"`
	Dir       string `json:"dir"`
	Bytes     int64  `json:"bytes"`
}

type agentUserCounter struct {
	ID    int64  `json:"id"`
	Dir   string `json:"dir"`
	Bytes int64  `json:"bytes"`
}

type agentKernelStatus struct {
	Kernels      []agentKernelState   `json:"kernels"`
	Counters     []agentKernelCounter `json:"counters"`
	Users        []agentUserCounter   `json:"users"`
	UserIPs      []agentUserOnlineIP  `json:"userIps"`
	Epoch        string               `json:"epoch"`
	NftAvailable bool                 `json:"nftAvailable"`
	NftError     string               `json:"nftError"`
	Mux          *agentMuxState       `json:"mux,omitempty"`
}

func kernelStateStatus(state agentKernelState, enabled bool) string {
	switch {
	case state.Running:
		return kernelStatusRunning
	case !enabled:
		return kernelStatusStopped
	case state.Error != "":
		return kernelStatusError
	default:
		return kernelStatusStopped
	}
}

// refreshNodeKernelStatus polls one node for kernel state and traffic.
func (h *Handler) refreshNodeKernelStatus(nodeID int64) {
	h.pollNodeKernels(nodeID, false)
}

func (h *Handler) pollNodeKernels(nodeID int64, evenIfNone bool) {
	kernels, err := h.repo.ListNodeKernels(nodeID)
	if err != nil {
		return
	}
	mux, _ := h.repo.GetNodePortMux(nodeID)
	hasMux := mux != nil && mux.Enabled == 1
	if len(kernels) == 0 && !hasMux && !evenIfNone {
		return
	}
	sequence, err := h.repo.NextCounterSnapshot(nodeID, "kernel")
	if err != nil {
		log.Printf("counter sequence failed: %v", err)
		return
	}

	res, err := h.sendNodeCommandWithTimeout(nodeID, "KernelStatus", map[string]interface{}{}, kernelCommandTimeout, false, false)
	if err != nil {
		return // offline, or an agent without kernel support
	}
	var status agentKernelStatus
	if err := remarshal(res.Data, &status); err != nil {
		log.Printf("kernel status decode failed node_id=%d err=%v", nodeID, err)
		return
	}
	nftErr := strings.TrimSpace(status.NftError)
	if status.NftAvailable {
		nftErr = ""
	}
	nftChanged, err := h.repo.SetNodeNftError(nodeID, truncate(nftErr, 500))
	if err != nil {
		log.Printf("nft status save failed node_id=%d err=%v", nodeID, err)
	}
	// Whether users get marked outbounds depends on the node's nftables
	// permission (nftCannotMark). Re-render when that may have changed the
	// config, including the first poll after a panel upgrade.
	reapplied := map[int64]bool{}
	if nftChanged || nftCannotMark(nftErr) {
		for _, k := range kernels {
			if k.AppliedHash != k.ConfigHash || k.ConfigHash == "" {
				continue // never applied, or a failed apply left for the user
			}
			if _, hash, err := h.buildKernelApplyPayload(&k); err == nil && hash != k.ConfigHash {
				reapplied[k.ID] = true
				go func(id int64) {
					if err := h.applyKernel(id, false); err != nil {
						log.Printf("kernel re-apply after nft change failed kernel_id=%d err=%v", id, err)
					}
				}(k.ID)
			}
		}
	}

	now := time.Now().UnixMilli()
	h.reconcilePolledNodePortMux(nodeID, mux, status.Mux, now)
	byType := make(map[string]agentKernelState, len(status.Kernels))
	for _, s := range status.Kernels {
		byType[s.Type] = s
	}
	known := make(map[string]struct{}, len(kernels))
	for _, k := range kernels {
		known[k.KernelType] = struct{}{}
	}
	for t := range byType {
		if _, ok := known[t]; ok {
			continue
		}
		// Deleted from the panel while the node was offline: the agent
		// restored it from its local state, so remove it now.
		if _, err := h.sendNodeCommandWithTimeout(nodeID, "KernelControl", map[string]interface{}{
			"type": t, "action": "remove",
		}, kernelCommandTimeout, false, true); err != nil {
			log.Printf("kernel orphan removal failed node_id=%d kernel=%s err=%v", nodeID, t, err)
		}
	}
	for _, k := range kernels {
		if reapplied[k.ID] {
			continue
		}
		s, ok := byType[k.KernelType]
		if !ok || s.ConfigHash != k.ConfigHash {
			// The agent lost a config it had acknowledged (reinstall, state
			// wipe): push it again. A failed apply is left for the user or
			// the next reconnect instead of retrying a download every poll.
			if k.AppliedHash != k.ConfigHash || k.ConfigHash == "" {
				continue
			}
			go func(id int64) {
				if err := h.applyKernel(id, true); err != nil {
					log.Printf("kernel drift re-apply failed kernel_id=%d err=%v", id, err)
				}
			}(k.ID)
			continue
		}
		newStatus := kernelStateStatus(s, k.Enabled == 1)
		if newStatus == kernelStatusError && k.Status != kernelStatusError {
			msg := fmt.Sprintf("服务器：%s\n内核：%s", h.nodeLabel(nodeID), k.KernelType)
			if s.Error != "" {
				msg += "\n错误：" + truncate(s.Error, 300)
			}
			h.notifyForNode(nodeID, notifyEventKernelError, "内核运行出错", msg)
		}
		fields := map[string]interface{}{
			"status":       newStatus,
			"last_error":   s.Error,
			"applied_hash": s.ConfigHash,
			"updated_time": now,
		}
		if s.Version != "" {
			fields["installed_version"] = truncate(s.Version, 100)
		}
		_ = h.repo.UpdateNodeKernelFields(k.ID, fields)
	}

	h.applyNodeOnlineIPs(nodeID, status.UserIPs, time.UnixMilli(now))

	if !status.NftAvailable {
		return
	}
	if len(status.Counters) == 0 && len(status.Users) == 0 {
		return
	}
	samples := make([]repo.InboundCounterSample, 0, len(status.Counters))
	for _, c := range status.Counters {
		samples = append(samples, repo.InboundCounterSample{
			InboundID: c.InboundID,
			Protocol:  c.Proto,
			Direction: c.Dir,
			Epoch:     status.Epoch,
			Bytes:     c.Bytes,
		})
	}
	var batch flowUploadBatch
	applied, err := h.repo.ApplyCounterSnapshot(nodeID, "kernel", sequence, status.Epoch, func(tx *repo.Repository) error {
		users := make([]repo.SubscriptionCounterSample, 0, len(status.Users))
		for _, c := range status.Users {
			users = append(users, repo.SubscriptionCounterSample{SubscriptionID: c.ID, Direction: c.Dir, Bytes: c.Bytes})
		}
		if err := tx.ApplySubscriptionCounterSamples(nodeID, status.Epoch, users, now); err != nil {
			return err
		}
		if err := tx.ApplyInboundCounterSamples(samples, now); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		log.Printf("kernel traffic apply failed node_id=%d err=%v", nodeID, err)
		return
	}
	if applied {
		h.enforceFlowUploadBatch(nodeID, batch)
		if len(status.Users) > 0 {
			h.syncSubscriptions(time.UnixMilli(now))
		}
	}

}

func (h *Handler) runKernelStatusLoop(ctx context.Context) {
	defer h.jobsWG.Done()
	ticker := time.NewTicker(kernelStatusInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		nodeIDs, err := h.repo.ListKernelNodeIDs()
		if err != nil {
			log.Printf("kernel status node lookup failed: %v", err)
			continue
		}
		for _, nodeID := range nodeIDs {
			node, err := h.repo.GetNodeByID(nodeID)
			if err != nil || node == nil || node.Status != 1 {
				continue
			}
			h.refreshNodeKernelStatus(nodeID)
		}
	}
}

// nftCannotMark reports whether a node's nftables error (as the agent
// reported it) means the agent lacks CAP_NET_ADMIN: then it may not set
// socket marks either, and marked outbounds fail every dial with
// "operation not permitted".

// nftCannotMark reports whether a node's nftables error (as the agent
// reported it) means the agent lacks CAP_NET_ADMIN: then it may not set
// socket marks either, and marked outbounds fail every dial with
// "operation not permitted".
func nftCannotMark(nftErr string) bool {
	msg := strings.ToLower(nftErr)
	for _, s := range []string{"权限", "operation not permitted", "permission denied", "you must be root"} {
		if strings.Contains(msg, s) {
			return true
		}
	}
	return false
}
