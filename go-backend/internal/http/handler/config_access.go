package handler

import (
	"encoding/base64"
	"fmt"
	"net/http"
	"strings"
	"time"

	"go-backend/internal/auth"
	"go-backend/internal/http/middleware"
	"go-backend/internal/http/response"
	"go-backend/internal/monitoring"
	"go-backend/internal/store/repo"
)

func (h *Handler) getPublicConfigByName(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		response.WriteJSON(w, response.ErrDefault("请求失败"))
		return
	}

	var req nameRequest
	if err := decodeJSON(r.Body, &req); err != nil {
		response.WriteJSON(w, response.ErrDefault("配置名称不能为空"))
		return
	}

	configName := strings.ToLower(strings.TrimSpace(req.Name))
	if configName == "" {
		response.WriteJSON(w, response.ErrDefault("配置名称不能为空"))
		return
	}
	if !repo.IsPublicConfigKey(configName) {
		response.WriteJSON(w, response.Err(403, "禁止访问敏感配置"))
		return
	}
	cfg, err := h.repo.GetConfigByName(configName)
	if err != nil {
		response.WriteJSON(w, response.Err(-2, err.Error()))
		return
	}
	if cfg == nil {
		response.WriteJSON(w, response.ErrDefault("配置不存在"))
		return
	}

	response.WriteJSON(w, response.OK(cfg))
}

// === 自 handler.go 拆分(ELYRA-005 步骤1) ===

type nameRequest struct {
	Name string `json:"name"`
}

type configSingleRequest struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

func (h *Handler) getConfigByName(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		response.WriteJSON(w, response.ErrDefault("请求失败"))
		return
	}

	var req nameRequest
	if err := decodeJSON(r.Body, &req); err != nil {
		response.WriteJSON(w, response.ErrDefault("配置名称不能为空"))
		return
	}
	if strings.TrimSpace(req.Name) == "" {
		response.WriteJSON(w, response.ErrDefault("配置名称不能为空"))
		return
	}
	configName := strings.ToLower(strings.TrimSpace(req.Name))
	if configName == "license_key" || configName == "license_machine_id" || configName == "machine_fingerprint" ||
		configName == gistConfigToken || configName == gistConfigPassword || configName == githubTokenConfig {
		response.WriteJSON(w, response.Err(403, "禁止访问系统授权凭据"))
		return
	}
	if repo.IsSensitiveConfigKey(configName) && !isAdminRequest(r) {
		response.WriteJSON(w, response.Err(403, "禁止访问敏感配置"))
		return
	}

	if _, ok := r.Context().Value(middleware.ClaimsContextKey).(auth.Claims); !ok && !repo.IsPublicConfigKey(configName) {
		response.WriteJSON(w, response.Err(401, "未登录或token已过期"))
		return
	}

	cfg, err := h.repo.GetConfigByName(configName)
	if err != nil {
		response.WriteJSON(w, response.Err(-2, err.Error()))
		return
	}
	if cfg == nil {
		response.WriteJSON(w, response.ErrDefault("配置不存在"))
		return
	}

	response.WriteJSON(w, response.OK(cfg))
}

func (h *Handler) getConfigs(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		response.WriteJSON(w, response.ErrDefault("请求失败"))
		return
	}

	cfgMap, err := h.repo.ListConfigs()
	if err != nil {
		response.WriteJSON(w, response.Err(-2, err.Error()))
		return
	}
	ctxClaims := r.Context().Value(middleware.ClaimsContextKey)
	claims, isAdmin := ctxClaims.(auth.Claims)
	if !isAdmin || claims.RoleID != 0 {
		cfgMap = repo.FilterSensitiveConfigs(cfgMap)
	}
	delete(cfgMap, "license_key")
	delete(cfgMap, "license_machine_id")
	delete(cfgMap, "machine_fingerprint")
	// The Gist token and password are never sent back, to admins either.
	delete(cfgMap, gistConfigToken)
	delete(cfgMap, gistConfigPassword)
	delete(cfgMap, githubTokenConfig)
	response.WriteJSON(w, response.OK(cfgMap))
}

func (h *Handler) updateConfigs(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		response.WriteJSON(w, response.ErrDefault("请求失败"))
		return
	}

	var payload map[string]string
	if err := decodeJSON(r.Body, &payload); err != nil {
		response.WriteJSON(w, response.ErrDefault("配置数据不能为空"))
		return
	}
	if len(payload) == 0 {
		response.WriteJSON(w, response.ErrDefault("配置数据不能为空"))
		return
	}
	if err := h.checkPasswordLoginSwitch(payload); err != nil {
		response.WriteJSON(w, response.ErrDefault(err.Error()))
		return
	}

	now := time.Now().UnixMilli()
	for k, v := range payload {
		key := strings.TrimSpace(k)
		if key == "" {
			continue
		}
		if repo.IsSensitiveConfigKey(key) && !isAdminRequest(r) {
			response.WriteJSON(w, response.Err(403, "禁止访问敏感配置"))
			return
		}
		if repo.IsSystemManagedConfigKey(key) {
			response.WriteJSON(w, response.ErrDefault("该配置由系统管理"))
			return
		}

		value, err := normalizeAndValidateConfigValue(key, v)
		if err != nil {
			response.WriteJSON(w, response.ErrDefault(err.Error()))
			return
		}

		prevPool := h.latencyPoolBefore(key)
		if err := h.repo.UpsertConfig(key, value, now); err != nil {
			response.WriteJSON(w, response.Err(-2, err.Error()))
			return
		}
		h.notifyTunnelQualityConfigChanged(key)
		h.onLatencyConfigChanged(key, prevPool)
	}

	response.WriteJSON(w, response.OKEmpty())
}

func (h *Handler) updateSingleConfig(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		response.WriteJSON(w, response.ErrDefault("请求失败"))
		return
	}

	var req configSingleRequest
	if err := decodeJSON(r.Body, &req); err != nil {
		response.WriteJSON(w, response.ErrDefault("配置名称不能为空"))
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		response.WriteJSON(w, response.ErrDefault("配置名称不能为空"))
		return
	}
	if repo.IsSensitiveConfigKey(name) && !isAdminRequest(r) {
		response.WriteJSON(w, response.Err(403, "禁止访问敏感配置"))
		return
	}
	if repo.IsSystemManagedConfigKey(name) {
		response.WriteJSON(w, response.ErrDefault("该配置由系统管理"))
		return
	}

	value, err := normalizeAndValidateConfigValue(name, req.Value)
	if err != nil {
		response.WriteJSON(w, response.ErrDefault(err.Error()))
		return
	}
	if err := h.checkPasswordLoginSwitch(map[string]string{name: value}); err != nil {
		response.WriteJSON(w, response.ErrDefault(err.Error()))
		return
	}

	if value == "" && name != "app_logo" && name != "app_favicon" {
		response.WriteJSON(w, response.ErrDefault("配置值不能为空"))
		return
	}

	prevPool := h.latencyPoolBefore(name)
	if err := h.repo.UpsertConfig(name, value, time.Now().UnixMilli()); err != nil {
		response.WriteJSON(w, response.Err(-2, err.Error()))
		return
	}
	h.notifyTunnelQualityConfigChanged(name)
	h.onLatencyConfigChanged(name, prevPool)

	response.WriteJSON(w, response.OKEmpty())
}

func isAdminRequest(r *http.Request) bool {
	if r == nil {
		return false
	}
	claims, ok := r.Context().Value(middleware.ClaimsContextKey).(auth.Claims)
	return ok && claims.RoleID == 0
}

func normalizeAndValidateConfigValue(key, value string) (string, error) {
	switch strings.TrimSpace(key) {
	case latencyTargetsConfigKey:
		return normalizeLatencyTargetsConfig(value)
	case "app_logo", "app_favicon":
		normalized := strings.TrimSpace(value)
		if normalized == "" {
			return "", nil
		}

		if !strings.HasPrefix(normalized, pngDataURLPrefix) {
			return "", fmt.Errorf("品牌图片必须通过上传生成 PNG 数据")
		}

		if len(normalized) > maxBrandAssetDataURLBytes {
			return "", fmt.Errorf("品牌图片过大，请上传更小图片")
		}

		payload := strings.TrimSpace(strings.TrimPrefix(normalized, pngDataURLPrefix))
		if payload == "" {
			return "", fmt.Errorf("品牌图片数据不能为空")
		}

		if _, err := base64.StdEncoding.DecodeString(payload); err != nil {
			return "", fmt.Errorf("品牌图片数据格式无效")
		}

		return pngDataURLPrefix + payload, nil
	case monitorTunnelQualityEnabledConfigKey:
		normalized := strings.TrimSpace(strings.ToLower(value))
		switch normalized {
		case "true", "false":
			return normalized, nil
		default:
			return "", fmt.Errorf("隧道质量检测开关配置值无效")
		}
	case monitoring.ConfigMonitorRetentionDays:
		return monitoring.NormalizeMonitoringRetentionDays(value)
	case monitoring.ConfigTunnelQualityProbeIntervalSec:
		return monitoring.NormalizeTunnelQualityProbeIntervalSeconds(value)
	default:
		return value, nil
	}
}

func (h *Handler) notifyTunnelQualityConfigChanged(key string) {
	if h == nil || h.qualityProber == nil {
		return
	}
	switch strings.TrimSpace(key) {
	case monitorTunnelQualityEnabledConfigKey, monitoring.ConfigTunnelQualityProbeIntervalSec:
		h.qualityProber.NotifyConfigChanged()
	}
}

func (h *Handler) isTunnelQualityMonitoringEnabled() bool {
	if h == nil || h.repo == nil {
		return true
	}

	cfg, err := h.repo.GetConfigByName(monitorTunnelQualityEnabledConfigKey)
	if err != nil || cfg == nil {
		return true
	}

	return strings.TrimSpace(strings.ToLower(cfg.Value)) != "false"
}
