package handler

import (
	"context"
	"errors"
	"net/http"

	"go-backend/internal/http/response"

	"go-backend/internal/store/model"
	"go-backend/internal/store/repo"

	"gorm.io/gorm"
)

// nftables 转发模式已剥离:以下接口保留空实现,调用方不再走该路径。
// (原先的校验/计划/SSH/定时采集/规则绑定已随端口转发类型一起移除。)

func isNftablesForwardMode(mode string) bool { return false }

func (h *Handler) nodeUsesNftables(nodeID int64) (bool, error) { return false, nil }

func (h *Handler) nodeUsesNftablesTx(tx *gorm.DB, nodeID int64) (bool, error) {
	return false, nil
}

func (h *Handler) tunnelUsesNftables(tunnelID int64) (bool, []int64, error) {
	return false, nil, nil
}

func (h *Handler) validateNftablesForwardRequest(tunnel *tunnelRecord, remoteAddr string, entryNodeIDs []int64) error {
	return nil
}

func (h *Handler) validateNftablesTunnelState(entryNodeIDs []int64) error { return nil }

func (h *Handler) validateNftablesTunnelStateTx(tx *gorm.DB, entryNodeIDs []int64) error {
	return nil
}

func (h *Handler) syncNftablesNode(nodeID int64) error { return nil }

func (h *Handler) syncNftablesNodeLocked(nodeID int64) error { return nil }

func (h *Handler) clearNftablesNode(nodeID int64) error { return nil }

func (h *Handler) reconcileNftablesNodeByRequest(nodeID int64) error { return nil }

func (h *Handler) controlNftablesForward(forward *forwardRecord, nodes []int64, command string) error {
	return nil
}

func (h *Handler) nodeNftablesTest(w http.ResponseWriter, r *http.Request) {
	writeNotSupported(w)
}

func (h *Handler) nodeNftablesReconcile(w http.ResponseWriter, r *http.Request) {
	writeNotSupported(w)
}

func (h *Handler) nodeNftablesClear(w http.ResponseWriter, r *http.Request) {
	writeNotSupported(w)
}

func writeNotSupported(w http.ResponseWriter) {
	response.WriteJSON(w, response.Err(403, "nftables 转发模式已移除"))
}

// buildNftablesNodePlan/loadNftablesSSHConfig/nftablesNodeIDFromRequest
// 等内部函数的调用点已移除;SSH 配置接口与模型保留(不影响其它功能)。

var _ = context.Background
var _ = errors.New
var _ = model.NodeSSHConfig{}
var _ = repo.NftRuleBindingInput{}
