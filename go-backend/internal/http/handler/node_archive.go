package handler

import (
	"encoding/json"
	"net/http"

	"go-backend/internal/http/response"
	"go-backend/internal/store/repo"
)

// nodeArchiveList lists recycle-bin entries with a per-archive summary.
func (h *Handler) nodeArchiveList(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		response.WriteJSON(w, response.ErrDefault("请求失败"))
		return
	}
	archives, err := h.repo.ListNodeArchives()
	if err != nil {
		response.WriteJSON(w, response.Err(-2, err.Error()))
		return
	}
	items := make([]map[string]interface{}, 0, len(archives))
	for _, a := range archives {
		var snap repo.NodeArchiveSnapshot
		if json.Unmarshal([]byte(a.Snapshot), &snap) != nil {
			continue
		}
		items = append(items, map[string]interface{}{
			"id":        a.ID,
			"nodeId":    a.NodeID,
			"name":      a.Name,
			"deletedAt": a.DeletedAt,
			"reason":    a.Reason,
			"summary": map[string]int{
				"tunnels":  len(snap.ChainTunnels) + len(snap.FederationBindings),
				"forwards": len(snap.ForwardPorts),
				"kernels":  len(snap.Kernels),
			},
		})
	}
	response.WriteJSON(w, response.OK(items))
}

// nodeArchiveDetail returns one snapshot with the secret masked.
func (h *Handler) nodeArchiveDetail(w http.ResponseWriter, r *http.Request) {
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
	a, err := h.repo.GetNodeArchive(req.ID)
	if err != nil {
		response.WriteJSON(w, response.Err(-2, err.Error()))
		return
	}
	var snap repo.NodeArchiveSnapshot
	if err := json.Unmarshal([]byte(a.Snapshot), &snap); err != nil {
		response.WriteJSON(w, response.Err(-2, "快照损坏: "+err.Error()))
		return
	}
	snap.Node.Secret = "****"
	if snap.Node.BootstrapToken.Valid {
		snap.Node.BootstrapToken.String = "****"
	}
	response.WriteJSON(w, response.OK(map[string]interface{}{
		"id":        a.ID,
		"nodeId":    a.NodeID,
		"name":      a.Name,
		"deletedAt": a.DeletedAt,
		"reason":    a.Reason,
		"snapshot":  snap,
	}))
}

// nodeArchiveRestore writes the snapshot back and redeploys the node when it
// is reachable.
func (h *Handler) nodeArchiveRestore(w http.ResponseWriter, r *http.Request) {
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
	a, err := h.repo.GetNodeArchive(req.ID)
	if err != nil {
		response.WriteJSON(w, response.Err(-2, err.Error()))
		return
	}
	if a.Kind == "inbound" {
		inboundID, err := h.repo.RestoreInboundArchive(req.ID)
		if err != nil {
			response.WriteJSON(w, response.Err(-2, err.Error()))
			return
		}
		// 入站恢复后立即重推内核配置,恢复监听与分享链接。
		if row, rowErr := h.repo.GetNodeInbound(inboundID); rowErr == nil && row != nil {
			go h.applyKernel(row.KernelID, false)
		}
		response.WriteJSON(w, response.OK(map[string]interface{}{"inboundId": inboundID}))
		return
	}
	nodeID, err := h.repo.RestoreNodeArchive(req.ID)
	if err != nil {
		response.WriteJSON(w, response.Err(-2, err.Error()))
		return
	}
	// The restored node is offline until its agent reconnects; when it does,
	// onNodeOnline restores kernels/shared listeners/local forwards.
	go h.redeployNode(nodeID)
	response.WriteJSON(w, response.OK(map[string]interface{}{"nodeId": nodeID}))
}

// nodeArchivePurge removes an archive and its surviving traffic history.
func (h *Handler) nodeArchivePurge(w http.ResponseWriter, r *http.Request) {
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
	if err := h.repo.PurgeNodeArchive(req.ID); err != nil {
		response.WriteJSON(w, response.Err(-2, err.Error()))
		return
	}
	response.WriteJSON(w, response.OK(nil))
}
