package handler

import (
	"encoding/json"
	"fmt"
	"go-backend/internal/http/response"
	"go-backend/internal/security"
	"go-backend/internal/store/model"
	"go-backend/internal/store/repo"
	"io"
	"net/http"
	"strings"
	"time"
)

type backupExportRequest struct {
	Types []string `json:"types"`
	// IncludeCredentials 修复(ELYRA-054):默认导出剥离节点凭据;
	// 显式开启时必须提供 Password(导出内容整包加密)。
	IncludeCredentials bool   `json:"includeCredentials"`
	Password           string `json:"password"`
}

func (h *Handler) backupExport(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		response.WriteJSON(w, response.ErrDefault("请求失败"))
		return
	}

	var req backupExportRequest
	if err := decodeJSON(r.Body, &req); err != nil {
		response.WriteJSON(w, response.Err(500, "请求参数错误"))
		return
	}

	var backup interface{}
	var err error

	if len(req.Types) == 0 {
		backup, err = h.repo.ExportAll()
	} else {
		backup, err = h.repo.ExportPartial(req.Types)
	}

	if err != nil {
		response.WriteJSON(w, response.Err(-2, err.Error()))
		return
	}

	raw, err := json.Marshal(backup)
	if err != nil {
		response.WriteJSON(w, response.Err(-2, err.Error()))
		return
	}

	w.Header().Set("Content-Disposition", "attachment; filename=backup.json")
	w.Header().Set("Content-Type", "application/json")
	if req.IncludeCredentials {
		if strings.TrimSpace(req.Password) == "" {
			response.WriteJSON(w, response.Err(400, "包含凭据的导出必须设置密码"))
			return
		}
		crypto, err := security.NewAESCrypto(strings.TrimSpace(req.Password))
		if err != nil {
			response.WriteJSON(w, response.Err(-2, err.Error()))
			return
		}
		cipher, err := crypto.Encrypt(raw)
		if err != nil {
			response.WriteJSON(w, response.Err(-2, err.Error()))
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"encrypted": true, "data": cipher, "timestamp": time.Now().Unix(),
		})
		return
	}
	// 默认(不含凭据):剥离节点 secret 后导出。
	if data, ok := backup.(*model.BackupData); ok {
		for i := range data.Nodes {
			data.Nodes[i].Secret = ""
		}
	}
	scrubbed, err := json.Marshal(backup)
	if err != nil {
		response.WriteJSON(w, response.Err(-2, err.Error()))
		return
	}
	if err := json.NewEncoder(w).Encode(json.RawMessage(scrubbed)); err != nil {
		response.WriteJSON(w, response.Err(-2, err.Error()))
		return
	}
}

type backupImportRequest struct {
	Types []string `json:"types"`
	// Password 解密加密备份;ConfirmSecrets 显式确认导入含凭据的明文备份。
	Password       string `json:"password"`
	ConfirmSecrets bool   `json:"confirmSecrets"`
	repo.BackupData
}

func (h *Handler) backupImport(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		response.WriteJSON(w, response.ErrDefault("请求失败"))
		return
	}

	// 修复(ELYRA-054):支持加密备份——先按信封解析,encrypted=true 时
	// 用 Password 解密出内层数据再反序列化;明文备份含节点凭据时要求
	// confirmSecrets 显式确认。
	rawBody, err := io.ReadAll(r.Body)
	if err != nil {
		response.WriteJSON(w, response.Err(500, "请求参数错误"))
		return
	}
	var envelope struct {
		Encrypted bool   `json:"encrypted"`
		Data      string `json:"data"`
	}
	var req backupImportRequest
	if json.Unmarshal(rawBody, &envelope) == nil && envelope.Encrypted {
		if strings.TrimSpace(req.Password) == "" {
			response.WriteJSON(w, response.Err(400, "该备份已加密,请提供导入密码"))
			return
		}
		crypto, err := security.NewAESCrypto(strings.TrimSpace(req.Password))
		if err != nil {
			response.WriteJSON(w, response.Err(400, "导入密码无效"))
			return
		}
		plain, err := crypto.Decrypt(envelope.Data)
		if err != nil {
			response.WriteJSON(w, response.Err(400, "导入密码错误或备份损坏"))
			return
		}
		rawBody = plain
	}
	if err := json.Unmarshal(rawBody, &req); err != nil {
		response.WriteJSON(w, response.Err(500, "请求参数错误"))
		return
	}

	// 明文备份含凭据:要求显式确认(ELYRA-054 导入来源校验)。
	hasSecrets := false
	for _, n := range req.Nodes {
		if strings.TrimSpace(n.Secret) != "" {
			hasSecrets = true
			break
		}
	}
	if hasSecrets && !req.ConfirmSecrets {
		response.WriteJSON(w, response.Err(400, "该备份包含节点凭据,导入前请确认来源可信并显式确认(confirmSecrets)"))
		return
	}

	if len(req.Types) == 0 {
		response.WriteJSON(w, response.Err(500, "请选择要导入的数据类型"))
		return
	}

	autoBackup, err := h.repo.ExportAll()
	if err != nil {
		response.WriteJSON(w, response.Err(-2, fmt.Sprintf("导入前自动备份失败: %v", err)))
		return
	}

	if req.BackupData.Version == "" {
		response.WriteJSON(w, response.Err(500, "备份数据格式错误"))
		return
	}

	result, err := h.repo.Import(&req.BackupData, req.Types)
	if err != nil {
		response.WriteJSON(w, response.Err(-2, fmt.Sprintf("导入失败: %v", err)))
		return
	}

	h.reconcileAllKernelsAfterImport(result, &req.BackupData)

	result.AutoBackup = autoBackup
	response.WriteJSON(w, response.OK(result))
}

// reconcileAllKernelsAfterImport pushes restored kernels to the nodes that
// are online (they have no applied config yet); the rest get it when they
// reconnect.

// reconcileAllKernelsAfterImport pushes restored kernels to the nodes that
// are online (they have no applied config yet); the rest get it when they
// reconnect.
func (h *Handler) reconcileAllKernelsAfterImport(result *repo.ImportResult, backup *repo.BackupData) {
	if result.InboundsImported == 0 && (backup.Inbounds == nil || len(backup.Inbounds.Kernels) == 0) {
		return
	}
	go func() {
		nodeIDs, err := h.repo.ListKernelNodeIDs()
		if err != nil {
			return
		}
		for _, nodeID := range nodeIDs {
			h.reconcileNodeKernels(nodeID)
		}
	}()
}

// corsAllowlistCache 缓存 cors_origins 白名单(30s TTL),避免每请求查库。
