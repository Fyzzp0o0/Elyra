package handler

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"math/big"
	"net/http"
	"strings"
	"time"

	"go-backend/internal/http/response"
	"go-backend/internal/store/model"
	"go-backend/internal/store/repo"
)

// tunnelFlowBothDirections is what the tunnel's flow column holds now that
// traffic is no longer billed: both directions count.
const tunnelFlowBothDirections = 2

func (h *Handler) tunnelCreate(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		response.WriteJSON(w, response.ErrDefault("请求失败"))
		return
	}
	var req map[string]interface{}
	if err := decodeJSON(r.Body, &req); err != nil {
		response.WriteJSON(w, response.ErrDefault("请求参数错误"))
		return
	}
	// No billing any more: every tunnel counts both directions, byte for byte.
	flow, trafficRatio := int64(tunnelFlowBothDirections), 1.0
	if err := validateTunnelConnectIPConstraints(req); err != nil {
		response.WriteJSON(w, response.ErrDefault(err.Error()))
		return
	}
	name := asString(req["name"])
	if name == "" {
		response.WriteJSON(w, response.ErrDefault("隧道名称不能为空"))
		return
	}
	nameDup, err := h.repo.TunnelNameExists(name)
	if err != nil {
		response.WriteJSON(w, response.Err(-2, err.Error()))
		return
	}
	if nameDup {
		response.WriteJSON(w, response.ErrDefault("隧道名称重复"))
		return
	}

	typeVal := asInt(req["type"], 1)
	status := asInt(req["status"], 1)
	inIP := asString(req["inIp"])
	ipPreference := asString(req["ipPreference"])
	probeTarget, probeTargetConfigured, err := parseTunnelProbeTargetFromRequest(req)
	if err != nil {
		response.WriteJSON(w, response.ErrDefault(err.Error()))
		return
	}
	probeTargetHost := ""
	probeTargetPort := 0
	if probeTargetConfigured {
		probeTargetHost = probeTarget.Host
		probeTargetPort = probeTarget.Port
	}
	now := time.Now().UnixMilli()
	inx := h.repo.NextIndex("tunnel")
	localDomain := h.federationLocalDomain()

	tx := h.repo.BeginTx()
	if tx.Error != nil {
		response.WriteJSON(w, response.Err(-2, tx.Error.Error()))
		return
	}
	defer func() { tx.Rollback() }()

	runtimeState, err := h.prepareTunnelCreateState(tx, req, typeVal, 0)
	if err != nil {
		response.WriteJSON(w, response.ErrDefault(err.Error()))
		return
	}
	runtimeState.IPPreference = ipPreference
	if strings.TrimSpace(inIP) == "" {
		inIP = buildTunnelInIP(runtimeState.InNodes, runtimeState.Nodes, ipPreference)
	}
	entryNodeIDs := make([]int64, 0, len(runtimeState.InNodes))
	for _, inNode := range runtimeState.InNodes {
		if inNode.NodeID > 0 {
			entryNodeIDs = append(entryNodeIDs, inNode.NodeID)
		}
	}
	if err := validateTunnelRuntimeBeforeApply(runtimeState); err != nil {
		response.WriteJSON(w, response.ErrDefault(err.Error()))
		return
	}

	var tunnelInIP sql.NullString
	if trimmed := strings.TrimSpace(inIP); trimmed != "" {
		tunnelInIP = sql.NullString{String: trimmed, Valid: true}
	}
	tunnelProtocol := TunnelProtocolElyraX
	// 与更新路径一致:类型2隧道以出口/链路协议为准(链路协议才是
	// secure/securex 判断与展示的依据)。
	if len(runtimeState.OutNodes) > 0 && strings.TrimSpace(runtimeState.OutNodes[0].Protocol) != "" {
		tunnelProtocol = strings.TrimSpace(runtimeState.OutNodes[0].Protocol)
	} else if len(runtimeState.InNodes) > 0 && strings.TrimSpace(runtimeState.InNodes[0].Protocol) != "" {
		tunnelProtocol = strings.TrimSpace(runtimeState.InNodes[0].Protocol)
	}
	tunnelSecret := newTunnelSecret()
	tunnel := model.Tunnel{
		Name:            name,
		TrafficRatio:    trafficRatio,
		Type:            typeVal,
		Protocol:        tunnelProtocol,
		Flow:            flow,
		CreatedTime:     now,
		UpdatedTime:     now,
		Status:          status,
		InIP:            tunnelInIP,
		Inx:             inx,
		IPPreference:    ipPreference,
		ProbeTargetHost: probeTargetHost,
		ProbeTargetPort: probeTargetPort,
		Engine:          "",
		Secret:          tunnelSecret,
		Transport:       runtimeState.Transport,
		Shape:           runtimeState.Shape,
		Obfs:            runtimeState.Obfs,
		PoolCfg:         tunnelPoolCfgJSON(runtimeState.PoolCfg),
	}
	if err := tx.Create(&tunnel).Error; err != nil {
		response.WriteJSON(w, response.Err(-2, err.Error()))
		return
	}
	tunnelID := tunnel.ID
	runtimeState.TunnelID = tunnelID
	runtimeState.Secret = tunnelSecret
	var federationBindings []repo.FederationTunnelBinding
	var federationReleaseRefs []federationRuntimeReleaseRef
	federationBindings, federationReleaseRefs, err = h.applyFederationRuntime(runtimeState, localDomain)
	if err != nil {
		tx.Rollback()
		err = errors.Join(err, h.releaseFederationRuntimeRefs(federationReleaseRefs))
		response.WriteJSON(w, response.ErrDefault(err.Error()))
		return
	}
	applyTunnelPortsToRequest(req, runtimeState)
	if err := h.replaceTunnelChainsTx(tx, tunnelID, req); err != nil {
		tx.Rollback()
		err = errors.Join(err, h.releaseFederationRuntimeRefs(federationReleaseRefs))
		response.WriteJSON(w, response.Err(-2, err.Error()))
		return
	}
	if err := h.repo.ReplaceFederationTunnelBindingsTx(tx, tunnelID, federationBindings); err != nil {
		tx.Rollback()
		err = errors.Join(err, h.releaseFederationRuntimeRefs(federationReleaseRefs))
		response.WriteJSON(w, response.Err(-2, err.Error()))
		return
	}
	if err := tx.Commit().Error; err != nil {
		tx.Rollback()
		err = errors.Join(err, h.releaseFederationRuntimeRefs(federationReleaseRefs))
		response.WriteJSON(w, response.Err(-2, err.Error()))
		return
	}
	if typeVal == 2 {
		createdChains, createdServices, applyErr := h.applyTunnelRuntime(runtimeState)
		if applyErr != nil {
			h.rollbackTunnelRuntime(createdChains, createdServices, tunnelID, tunnelProtocol)
			if cleanupErr := h.cleanupFederationRuntime(tunnelID); cleanupErr != nil {
				applyErr = errors.Join(applyErr, cleanupErr)
			}
			// 修复(ELYRA-017):本地隧道记录无论联邦清理成败都删除——
			// 旧逻辑在联邦清理失败时保留 DB 记录,留下"创建失败但存在"的幽灵隧道;
			// 联邦侧清理失败由释放重试/后续对账兜底。
			if delErr := h.deleteTunnelByID(tunnelID); delErr != nil {
				applyErr = errors.Join(applyErr, delErr)
			}
			response.WriteJSON(w, response.ErrDefault(applyErr.Error()))
			return
		}
	}
	response.WriteJSON(w, response.OKEmpty())
}

func (h *Handler) tunnelGet(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		response.WriteJSON(w, response.ErrDefault("请求失败"))
		return
	}
	id := idFromBody(r, w)
	if id <= 0 {
		return
	}
	items, err := h.repo.ListTunnels()
	if err != nil {
		response.WriteJSON(w, response.Err(-2, err.Error()))
		return
	}
	h.attachBestExitStates(items)
	for _, it := range items {
		if asInt64(it["id"], 0) == id {
			response.WriteJSON(w, response.OK(it))
			return
		}
	}
	response.WriteJSON(w, response.ErrDefault("隧道不存在"))
}

func (h *Handler) tunnelUpdate(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		response.WriteJSON(w, response.ErrDefault("请求失败"))
		return
	}
	var req map[string]interface{}
	if err := decodeJSON(r.Body, &req); err != nil {
		response.WriteJSON(w, response.ErrDefault("请求参数错误"))
		return
	}
	// No billing any more: every tunnel counts both directions, byte for byte.
	flow, trafficRatio := int64(tunnelFlowBothDirections), 1.0
	if err := validateTunnelConnectIPConstraints(req); err != nil {
		response.WriteJSON(w, response.ErrDefault(err.Error()))
		return
	}
	id := asInt64(req["id"], 0)
	if id <= 0 {
		response.WriteJSON(w, response.ErrDefault("隧道ID不能为空"))
		return
	}
	typeVal := asInt(req["type"], 1)
	ipPreference := asString(req["ipPreference"])
	_, hasProbeTargetHost := req["probeTargetHost"]
	_, hasProbeTargetPort := req["probeTargetPort"]
	probeTargetFieldsPresent := hasProbeTargetHost || hasProbeTargetPort
	probeTargetHost := ""
	probeTargetPort := 0
	if probeTargetFieldsPresent {
		probeTarget, probeTargetConfigured, err := parseTunnelProbeTargetFromRequest(req)
		if err != nil {
			response.WriteJSON(w, response.ErrDefault(err.Error()))
			return
		}
		if probeTargetConfigured {
			probeTargetHost = probeTarget.Host
			probeTargetPort = probeTarget.Port
		}
	}
	oldEntryNodeIDs, err := h.tunnelEntryNodeIDs(id)
	if err != nil {
		response.WriteJSON(w, response.ErrDefault(err.Error()))
		return
	}
	oldTunnel, err := h.getTunnelRecord(id)
	if err != nil || oldTunnel == nil {
		response.WriteJSON(w, response.ErrDefault("隧道不存在"))
		return
	}
	if !probeTargetFieldsPresent && oldTunnel != nil {
		probeTargetHost = oldTunnel.ProbeTargetHost
		probeTargetPort = oldTunnel.ProbeTargetPort
	}
	oldChainRows, err := h.listChainNodesForTunnel(id)
	if err != nil {
		response.WriteJSON(w, response.ErrDefault(err.Error()))
		return
	}

	now := time.Now().UnixMilli()
	localDomain := h.federationLocalDomain()

	// Check the complete request and known database constraints before changing
	// any existing listener or remote binding.
	validationTx := h.repo.BeginTx()
	if validationTx.Error != nil {
		response.WriteJSON(w, response.Err(-2, validationTx.Error.Error()))
		return
	}
	defer validationTx.Rollback()
	runtimeState, err := h.prepareTunnelCreateState(validationTx, req, typeVal, id)
	if err != nil {
		response.WriteJSON(w, response.ErrDefault(err.Error()))
		return
	}
	runtimeState.TunnelID = id
	runtimeState.IPPreference = ipPreference
	entryNodeIDs := make([]int64, 0, len(runtimeState.InNodes))
	for _, inNode := range runtimeState.InNodes {
		if inNode.NodeID > 0 {
			entryNodeIDs = append(entryNodeIDs, inNode.NodeID)
		}
	}
	if err := h.validateTunnelEntryPortConflictsForNewEntriesTx(validationTx, id, oldEntryNodeIDs, entryNodeIDs); err != nil {
		response.WriteJSON(w, response.ErrDefault(err.Error()))
		return
	}
	if err := validateTunnelRuntimeBeforeApply(runtimeState); err != nil {
		response.WriteJSON(w, response.ErrDefault(err.Error()))
		return
	}

	inIp := buildTunnelInIP(runtimeState.InNodes, runtimeState.Nodes, ipPreference)

	updateProtocol := TunnelProtocolElyraX
	if len(runtimeState.OutNodes) > 0 && strings.TrimSpace(runtimeState.OutNodes[0].Protocol) != "" {
		updateProtocol = strings.TrimSpace(runtimeState.OutNodes[0].Protocol)
	} else if len(runtimeState.InNodes) > 0 && strings.TrimSpace(runtimeState.InNodes[0].Protocol) != "" {
		updateProtocol = strings.TrimSpace(runtimeState.InNodes[0].Protocol)
	}
	updateSecret := ""
	if oldTunnel != nil {
		updateSecret = oldTunnel.Secret
	}
	if updateSecret == "" {
		updateSecret = newTunnelSecret()
	}
	runtimeState.Secret = updateSecret
	if err := h.repo.UpdateTunnelTx(validationTx, id, asString(req["name"]), typeVal,
		flow, trafficRatio, asInt(req["status"], 1),
		inIp, ipPreference, updateProtocol, probeTargetHost, probeTargetPort, now, updateSecret); err != nil {
		response.WriteJSON(w, response.Err(-2, err.Error()))
		return
	}
	if err := h.validateTunnelChainReplacementTx(validationTx, runtimeState); err != nil {
		response.WriteJSON(w, response.Err(-2, err.Error()))
		return
	}
	if err := validationTx.Rollback().Error; err != nil {
		response.WriteJSON(w, response.Err(-2, err.Error()))
		return
	}
	if err := h.cleanupFederationRuntime(id); err != nil {
		response.WriteJSON(w, response.ErrDefault(err.Error()))
		return
	}
	if oldTunnel.Type == 2 && typeVal != 2 {
		h.cleanupTunnelRuntime(id)
	}

	var federationBindings []repo.FederationTunnelBinding
	var federationReleaseRefs []federationRuntimeReleaseRef
	federationBindings, federationReleaseRefs, err = h.applyFederationRuntime(runtimeState, localDomain)
	if err != nil {
		err = errors.Join(err, h.releaseFederationRuntimeRefs(federationReleaseRefs))
		response.WriteJSON(w, response.ErrDefault(err.Error()))
		return
	}
	applyTunnelPortsToRequest(req, runtimeState)

	tx := h.repo.BeginTx()
	if tx.Error != nil {
		tx.Rollback()
		err := errors.Join(tx.Error, h.releaseFederationRuntimeRefs(federationReleaseRefs))
		response.WriteJSON(w, response.Err(-2, err.Error()))
		return
	}
	defer func() { tx.Rollback() }()

	if err := h.repo.UpdateTunnelTx(
		tx,
		id,
		asString(req["name"]),
		typeVal,
		flow,
		trafficRatio,
		asInt(req["status"], 1),
		inIp,
		ipPreference,
		updateProtocol,
		probeTargetHost,
		probeTargetPort,
		now,
		updateSecret,
	); err != nil {
		tx.Rollback()
		err = errors.Join(err, h.releaseFederationRuntimeRefs(federationReleaseRefs))
		response.WriteJSON(w, response.Err(-2, err.Error()))
		return
	}
	if err := h.repo.UpdateTunnelTransport(tx, id, runtimeState.Transport); err != nil {
		tx.Rollback()
		err = errors.Join(err, h.releaseFederationRuntimeRefs(federationReleaseRefs))
		response.WriteJSON(w, response.Err(-2, err.Error()))
		return
	}
	if err := h.repo.UpdateTunnelShape(tx, id, runtimeState.Shape); err != nil {
		tx.Rollback()
		err = errors.Join(err, h.releaseFederationRuntimeRefs(federationReleaseRefs))
		response.WriteJSON(w, response.Err(-2, err.Error()))
		return
	}
	if err := h.repo.UpdateTunnelObfs(tx, id, runtimeState.Obfs); err != nil {
		tx.Rollback()
		err = errors.Join(err, h.releaseFederationRuntimeRefs(federationReleaseRefs))
		response.WriteJSON(w, response.Err(-2, err.Error()))
		return
	}
	if err := h.repo.UpdateTunnelPoolCfg(tx, id, tunnelPoolCfgJSON(runtimeState.PoolCfg)); err != nil {
		tx.Rollback()
		err = errors.Join(err, h.releaseFederationRuntimeRefs(federationReleaseRefs))
		response.WriteJSON(w, response.Err(-2, err.Error()))
		return
	}
	if err := h.repo.DeleteChainTunnelsByTunnelTx(tx, id); err != nil {
		tx.Rollback()
		err = errors.Join(err, h.releaseFederationRuntimeRefs(federationReleaseRefs))
		response.WriteJSON(w, response.Err(-2, err.Error()))
		return
	}
	if err := h.replaceTunnelChainsTx(tx, id, req); err != nil {
		tx.Rollback()
		err = errors.Join(err, h.releaseFederationRuntimeRefs(federationReleaseRefs))
		response.WriteJSON(w, response.Err(-2, err.Error()))
		return
	}
	if err := h.repo.ReplaceFederationTunnelBindingsTx(tx, id, federationBindings); err != nil {
		tx.Rollback()
		err = errors.Join(err, h.releaseFederationRuntimeRefs(federationReleaseRefs))
		response.WriteJSON(w, response.Err(-2, err.Error()))
		return
	}

	newEntryNodeIDs := make([]int64, 0, len(runtimeState.InNodes))
	for _, in := range runtimeState.InNodes {
		if in.NodeID > 0 {
			newEntryNodeIDs = append(newEntryNodeIDs, in.NodeID)
		}
	}
	if err := h.validateTunnelEntryPortConflictsForNewEntriesTx(tx, id, oldEntryNodeIDs, newEntryNodeIDs); err != nil {
		tx.Rollback()
		err = errors.Join(err, h.releaseFederationRuntimeRefs(federationReleaseRefs))
		response.WriteJSON(w, response.ErrDefault(err.Error()))
		return
	}

	if err := tx.Commit().Error; err != nil {
		tx.Rollback()
		err = errors.Join(err, h.releaseFederationRuntimeRefs(federationReleaseRefs))
		response.WriteJSON(w, response.Err(-2, err.Error()))
		return
	}

	newEntryNodeIDs, _ = h.tunnelEntryNodeIDs(id)
	if !sameInt64Set(oldEntryNodeIDs, newEntryNodeIDs) {
		h.cleanupTunnelForwardRuntimesOnRemovedEntryNodes(id, oldEntryNodeIDs, newEntryNodeIDs)
		h.syncTunnelForwardsEntryPorts(id, newEntryNodeIDs)
	}

	if typeVal == 2 {
		applyRuntime := h.applyTunnelRuntime
		if oldTunnel != nil && oldTunnel.Type == 2 {
			applyRuntime = h.applyTunnelRuntimeUpsert
		}
		_, _, applyErr := applyRuntime(runtimeState)
		if applyErr != nil {
			// 修复(ELYRA-004/T-007):更新路径不再"回滚=对已成功节点发 Delete"
			// ——那会把部分成功放大为全隧道停摆。现在保留已成功节点的新运行时;
			// 离线/超时类失败由重连全量对账(onNodeOnline redeploy)补推并报成功,
			// 其它失败如实报错,管理员重试保存即可(UpdateChains/UpdateService 幂等)。
			applyErr = errors.Join(applyErr, h.cleanupFederationRuntime(id))
			if len(federationReleaseRefs) == 0 && shouldDeferTunnelRuntimeApplyError(applyErr) {
				response.WriteJSON(w, response.OKEmpty())
				return
			}
			response.WriteJSON(w, response.ErrDefault(applyErr.Error()))
			return
		}
		newChainRows, _ := h.listChainNodesForTunnel(id)
		h.cleanupObsoleteTunnelRuntime(id, oldChainRows, newChainRows)
	}

	oldType := 0
	if oldTunnel != nil {
		oldType = oldTunnel.Type
	}
	if tunnelForwardRuntimeNeedsSync(oldType, typeVal, oldEntryNodeIDs, newEntryNodeIDs) {
		forwards, fwdErr := h.listForwardsByTunnel(id)
		if fwdErr != nil {
			response.WriteJSON(w, response.OKEmpty())
			return
		}
		for i := range forwards {
			_ = h.syncForwardServices(&forwards[i], "UpdateService", true)
		}
	}

	response.WriteJSON(w, response.OKEmpty())
}

func (h *Handler) tunnelDelete(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		response.WriteJSON(w, response.ErrDefault("请求失败"))
		return
	}
	id := idFromBody(r, w)
	if id <= 0 {
		return
	}
	if err := h.cleanupFederationRuntime(id); err != nil {
		response.WriteJSON(w, response.ErrDefault(err.Error()))
		return
	}
	h.cleanupTunnelRuntime(id)
	if err := h.deleteTunnelByID(id); err != nil {
		response.WriteJSON(w, response.Err(-2, err.Error()))
		return
	}
	response.WriteJSON(w, response.OKEmpty())
}

func (h *Handler) tunnelDiagnose(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		response.WriteJSON(w, response.ErrDefault("请求失败"))
		return
	}
	id := asInt64FromBodyKey(r, w, "tunnelId")
	if id <= 0 {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), diagnosisRequestTimeout)
	defer cancel()
	result, err := h.diagnoseTunnelRuntime(ctx, id)
	if err != nil {
		if isNotFoundMessage(err.Error()) || strings.Contains(err.Error(), "不完整") {
			response.WriteJSON(w, response.ErrDefault(err.Error()))
			return
		}
		response.WriteJSON(w, response.Err(-2, err.Error()))
		return
	}
	response.WriteJSON(w, response.OK(result))
}

func (h *Handler) tunnelUpdateOrder(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		response.WriteJSON(w, response.ErrDefault("请求失败"))
		return
	}
	var req struct {
		Tunnels []struct {
			ID  int64 `json:"id"`
			Inx int   `json:"inx"`
		} `json:"tunnels"`
	}
	if err := decodeJSON(r.Body, &req); err != nil {
		response.WriteJSON(w, response.ErrDefault("请求参数错误"))
		return
	}
	for _, t := range req.Tunnels {
		h.repo.UpdateTunnelOrder(t.ID, t.Inx, time.Now().UnixMilli())
	}
	response.WriteJSON(w, response.OKEmpty())
}

func (h *Handler) tunnelBatchDelete(w http.ResponseWriter, r *http.Request) {
	ids := idsFromBody(r, w)
	if ids == nil {
		return
	}
	success := 0
	fail := 0
	failures := make([]batchFailureDetail, 0)
	for _, id := range ids {
		tunnelName, _ := h.repo.GetTunnelName(id)
		if _, err := h.getTunnelRecord(id); err != nil {
			fail++
			failures = appendBatchFailure(failures, id, tunnelName, err)
			continue
		}
		if err := h.cleanupFederationRuntime(id); err != nil {
			fail++
			failures = appendBatchFailure(failures, id, tunnelName, err)
			continue
		}
		h.cleanupTunnelRuntime(id)
		if err := h.deleteTunnelByID(id); err != nil {
			fail++
			failures = appendBatchFailure(failures, id, tunnelName, err)
		} else {
			success++
		}
	}
	response.WriteJSON(w, response.OK(batchOperationResult{SuccessCount: success, FailCount: fail, Failures: failures}))
}

func (h *Handler) tunnelRotateSecret(w http.ResponseWriter, r *http.Request) {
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
		response.WriteJSON(w, response.ErrDefault("隧道ID无效"))
		return
	}
	tunnel, err := h.getTunnelRecord(req.ID)
	if err != nil {
		response.WriteJSON(w, response.Err(-2, "隧道不存在"))
		return
	}
	newSecret := newTunnelSecret()
	if err := h.repo.UpdateTunnelSecret(tunnel.ID, newSecret, time.Now().UnixMilli()); err != nil {
		response.WriteJSON(w, response.Err(-2, "更新密钥失败: "+err.Error()))
		return
	}
	if err := h.redeployTunnelAndForwards(tunnel.ID); err != nil {
		response.WriteJSON(w, response.Err(-2, "密钥已更新但重下发失败: "+err.Error()))
		return
	}
	response.WriteJSON(w, response.OK(map[string]interface{}{
		"id":     tunnel.ID,
		"secret": newSecret,
	}))
}

func (h *Handler) tunnelBatchRedeploy(w http.ResponseWriter, r *http.Request) {
	ids := idsFromBody(r, w)
	if ids == nil {
		return
	}
	success := 0
	fail := 0
	failures := make([]batchFailureDetail, 0)
	for _, tunnelID := range ids {
		tunnel, tunnelErr := h.getTunnelRecord(tunnelID)
		tunnelName := ""
		if tunnelErr == nil && tunnel != nil {
			tunnelName, _ = h.repo.GetTunnelName(tunnelID)
		}
		if tunnelErr != nil {
			fail++
			failures = appendBatchFailure(failures, tunnelID, tunnelName, tunnelErr)
			continue
		}
		if err := h.redeployTunnelAndForwards(tunnelID); err != nil {
			fail++
			failures = appendBatchFailure(failures, tunnelID, tunnelName, err)
			continue
		}
		success++
	}
	response.WriteJSON(w, response.OK(batchOperationResult{SuccessCount: success, FailCount: fail, Failures: failures}))
}

func (h *Handler) deleteTunnelByID(id int64) error {
	if h == nil || h.repo == nil {
		return errors.New("repository not initialized")
	}

	tunnelName, _ := h.repo.GetTunnelName(id)
	if err := h.repo.DeleteTunnelCascade(id); err != nil {
		return err
	}
	shareID, port, ok := parsePeerShareInfoFromFederationTunnelName(tunnelName)
	if !ok {
		return nil
	}

	return h.repo.MarkPeerShareRuntimeReleasedByPort(shareID, port, time.Now().UnixMilli())
}

func (h *Handler) tunnelEntryNodeIDs(tunnelID int64) ([]int64, error) {
	return h.repo.TunnelEntryNodeIDs(tunnelID)
}

func (h *Handler) pickTunnelPort(tunnelID int64) int {
	entryNodes, err := h.tunnelEntryNodeIDs(tunnelID)
	if err != nil || len(entryNodes) == 0 {
		return 10000
	}

	var commonAvailable []int
	firstNode := true

	for _, nodeID := range entryNodes {
		portRange, err := h.repo.GetNodePortRange(nodeID)
		if err != nil {
			continue
		}
		if portRange == "" {
			portRange = "1000-65535"
		}

		nodePorts, err := parsePorts(portRange)
		if err != nil {
			continue
		}

		used, err := h.getUsedPorts(nodeID)
		if err != nil {
			continue
		}

		var available []int
		for _, p := range nodePorts {
			if !used[p] {
				available = append(available, p)
			}
		}

		if firstNode {
			commonAvailable = available
			firstNode = false
		} else {
			set := make(map[int]bool)
			for _, p := range available {
				set[p] = true
			}
			var newCommon []int
			for _, p := range commonAvailable {
				if set[p] {
					newCommon = append(newCommon, p)
				}
			}
			commonAvailable = newCommon
		}

		if len(commonAvailable) == 0 {
			break
		}
	}

	if len(commonAvailable) > 0 {
		idx, _ := rand.Int(rand.Reader, big.NewInt(int64(len(commonAvailable))))
		return commonAvailable[idx.Int64()]
	}

	return 10000
}
