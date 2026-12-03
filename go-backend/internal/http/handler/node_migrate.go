package handler

import (
	"fmt"
	"net/http"
	"time"

	"go-backend/internal/http/response"
)

// nodeMigrateCommand hands out a fresh bootstrap for an existing node and
// returns the install command for the replacement machine. The agent that
// registers with the token takes over the same node identity; the panel then
// restores kernels, shared listeners and local forwards automatically.
func (h *Handler) nodeMigrateCommand(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		response.WriteJSON(w, response.ErrDefault("请求失败"))
		return
	}
	var req struct {
		ID int64 `json:"id"`
	}
	if err := decodeJSON(r.Body, &req); err != nil {
		response.WriteJSON(w, response.ErrDefault("请求参数错误"))
		return
	}
	if req.ID <= 0 {
		response.WriteJSON(w, response.ErrDefault("id不能为空"))
		return
	}
	node, err := h.repo.GetNodeByID(req.ID)
	if err != nil || node == nil {
		response.WriteJSON(w, response.Err(-2, "节点不存在"))
		return
	}
	if node.IsRemote == 1 {
		response.WriteJSON(w, response.ErrDefault("远程服务器不适用换机迁移:地址由对方面板管理"))
		return
	}

	bootstrapToken := newTunnelSecret()
	if err := h.repo.SetNodeBootstrapToken(req.ID, bootstrapToken); err != nil {
		response.WriteJSON(w, response.Err(-2, err.Error()))
		return
	}
	if err := h.repo.UpdateNodeMigratePending(req.ID, 1); err != nil {
		response.WriteJSON(w, response.Err(-2, err.Error()))
		return
	}

	address, err := h.panelAddressOrError()
	if err != nil {
		response.WriteJSON(w, response.ErrDefault(err.Error()))
		return
	}
	agentTag, agentVersion, err := resolveLatestAgentRelease()
	if err != nil {
		response.WriteJSON(w, response.Err(-2, fmt.Sprintf("获取最新Agent版本失败: %v", err)))
		return
	}
	enabled, proxyURL := h.getGithubProxyConfig()
	cmd := buildNodeInstallCommand(address, bootstrapToken, enabled, proxyURL, githubAgentRepo, agentTag, agentVersion)

	response.WriteJSON(w, response.OK(map[string]interface{}{
		"nodeId":         req.ID,
		"name":           node.Name,
		"installCommand": cmd,
		"hint":           "在新机器上以 root 执行;成功后回到此向导更新地址并确认恢复结果。",
	}))
}

// nodeMigrateCancel abandons a migration: the pending flag clears and the
// outstanding bootstrap is invalidated, so the command no longer registers.
func (h *Handler) nodeMigrateCancel(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		response.WriteJSON(w, response.ErrDefault("请求失败"))
		return
	}
	var req struct {
		ID int64 `json:"id"`
	}
	if err := decodeJSON(r.Body, &req); err != nil {
		response.WriteJSON(w, response.ErrDefault("请求参数错误"))
		return
	}
	if req.ID <= 0 {
		response.WriteJSON(w, response.ErrDefault("id不能为空"))
		return
	}
	if err := h.repo.ClearNodeBootstrapToken(req.ID); err != nil {
		response.WriteJSON(w, response.Err(-2, err.Error()))
		return
	}
	if err := h.repo.UpdateNodeMigratePending(req.ID, 0); err != nil {
		response.WriteJSON(w, response.Err(-2, err.Error()))
		return
	}
	response.WriteJSON(w, response.OK(nil))
}

// nodeRedeploy forces a full redeploy of everything the node participates in
// and reports the outcome per category.
func (h *Handler) nodeRedeploy(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		response.WriteJSON(w, response.ErrDefault("请求失败"))
		return
	}
	var req struct {
		ID int64 `json:"id"`
	}
	if err := decodeJSON(r.Body, &req); err != nil {
		response.WriteJSON(w, response.ErrDefault("请求参数错误"))
		return
	}
	if req.ID <= 0 {
		response.WriteJSON(w, response.ErrDefault("id不能为空"))
		return
	}
	report := h.redeployNode(req.ID)
	response.WriteJSON(w, response.OK(report))
}

// redeployNode aggregates the existing reconciliation primitives for one node
// and returns a summary. Shared by the migration wizard, the restore flow and
// the manual redeploy button.
func (h *Handler) redeployNode(nodeID int64) map[string]interface{} {
	report := map[string]interface{}{
		"nodeId":   nodeID,
		"tunnels":  map[string]interface{}{"ok": 0, "failed": []interface{}{}},
		"forwards": false,
		"kernels":  false,
	}
	if h == nil || h.repo == nil || h.wsServer == nil {
		return report
	}

	tunnelIDs, err := h.repo.ListActiveTunnelIDsByNode(nodeID)
	if err == nil {
		ok := 0
		failed := make([]interface{}, 0)
		for _, tunnelID := range tunnelIDs {
			name, _ := h.repo.GetTunnelName(tunnelID)
			if nftMode, entryNodeIDs, modeErr := h.tunnelUsesNftables(tunnelID); modeErr != nil {
				failed = append(failed, map[string]interface{}{"id": tunnelID, "name": name, "error": modeErr.Error()})
				continue
			} else if nftMode {
				if len(entryNodeIDs) == 0 {
					failed = append(failed, map[string]interface{}{"id": tunnelID, "name": name, "error": "nftables 转发缺少入口服务器"})
					continue
				}
				if rErr := h.reconcileNftablesNodeByRequest(entryNodeIDs[0]); rErr != nil {
					failed = append(failed, map[string]interface{}{"id": tunnelID, "name": name, "error": rErr.Error()})
					continue
				}
			} else if dErr := h.redeployTunnelAndForwards(tunnelID); dErr != nil {
				failed = append(failed, map[string]interface{}{"id": tunnelID, "name": name, "error": dErr.Error()})
				continue
			}
			ok++
		}
		report["tunnels"] = map[string]interface{}{"ok": ok, "failed": failed}
	}

	if node, nErr := h.getNodeRecord(nodeID); nErr == nil && node != nil && node.Status == 1 {
		h.reconcileNodeKernels(nodeID)
		h.reconcileSharedNodeRuntime(nodeID)
		report["forwards"] = h.redeployLocalNodeRuntime(nodeID)
		report["kernels"] = true
	} else {
		report["offline"] = true
	}

	return report
}

// panelAddressOrError returns the configured panel address for install
// commands, or a user-facing error.
func (h *Handler) panelAddressOrError() (string, error) {
	panelAddr, err := h.repo.GetViteConfigValue("ip")
	if err != nil {
		return "", fmt.Errorf("请先在设置 → 基本中填写并保存面板后端地址（IP:端口或域名:端口），再生成安装命令")
	}
	address := processServerAddress(panelAddr)
	if address == "" {
		return "", fmt.Errorf("请先在设置 → 基本中填写并保存面板后端地址（IP:端口或域名:端口），再生成安装命令")
	}
	return address, nil
}

// clearNodeMigratePending clears the migration flag once the node's agent has
// reconnected (called from the online hook).
func (h *Handler) clearNodeMigratePending(nodeID int64) {
	if h == nil || h.repo == nil {
		return
	}
	node, err := h.repo.GetNodeByID(nodeID)
	if err != nil || node == nil || node.MigratePending != 1 {
		return
	}
	_ = h.repo.UpdateNodeMigratePending(nodeID, 0)
	fmt.Printf("node %d (%s) migration completed at %s\n", nodeID, node.Name, time.Now().Format(time.RFC3339))
}
