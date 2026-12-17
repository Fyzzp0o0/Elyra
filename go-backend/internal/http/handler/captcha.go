package handler

import (
	"encoding/json"
	"go-backend/internal/http/response"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type captchaVerifyRequest struct {
	ID   string `json:"id"`
	Data string `json:"data"`
}

func (h *Handler) checkCaptcha(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		response.WriteJSON(w, response.ErrDefault("请求失败"))
		return
	}

	enabled, err := h.captchaEnabled()
	if err != nil {
		response.WriteJSON(w, response.Err(-2, err.Error()))
		return
	}
	if enabled {
		response.WriteJSON(w, response.OK(1))
		return
	}
	response.WriteJSON(w, response.OK(0))
}

func (h *Handler) captchaVerify(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		response.WriteJSON(w, response.ErrDefault("请求失败"))
		return
	}

	var req captchaVerifyRequest
	if err := decodeJSON(r.Body, &req); err != nil {
		h.writeCaptchaVerifyResult(w, false, "")
		return
	}
	id := strings.TrimSpace(req.ID)
	data := strings.TrimSpace(req.Data)
	if id == "" || data == "" {
		h.writeCaptchaVerifyResult(w, false, "")
		return
	}

	verified := false
	secretCfg, err := h.repo.GetConfigByName("cloudflare_secret_key")
	if err == nil && secretCfg != nil && strings.TrimSpace(secretCfg.Value) != "" {
		verified = h.verifyCloudflareTurnstile(data, strings.TrimSpace(secretCfg.Value))
	} else {
		verified = data == "ok"
	}
	if !verified {
		h.writeCaptchaVerifyResult(w, false, "")
		return
	}

	h.markCaptchaToken(id)
	h.writeCaptchaVerifyResult(w, true, id)
}

func (h *Handler) captchaEnabled() (bool, error) {
	cfg, err := h.repo.GetConfigByName("captcha_enabled")
	if err != nil {
		return false, err
	}
	if cfg == nil || !strings.EqualFold(strings.TrimSpace(cfg.Value), "true") {
		return false, nil
	}

	siteCfg, err := h.repo.GetConfigByName("cloudflare_site_key")
	if err != nil {
		return false, err
	}
	if siteCfg == nil || strings.TrimSpace(siteCfg.Value) == "" {
		return false, nil
	}

	secretCfg, err := h.repo.GetConfigByName("cloudflare_secret_key")
	if err != nil {
		return false, err
	}
	if secretCfg == nil || strings.TrimSpace(secretCfg.Value) == "" {
		return false, nil
	}

	return true, nil
}

func (h *Handler) markCaptchaToken(token string) {
	if h == nil {
		return
	}
	token = strings.TrimSpace(token)
	if token == "" {
		return
	}
	now := time.Now().UnixMilli()
	exp := now + int64(5*time.Minute/time.Millisecond)

	h.captchaMu.Lock()
	defer h.captchaMu.Unlock()
	if h.captchaTokens == nil {
		h.captchaTokens = make(map[string]int64)
	}
	for k, v := range h.captchaTokens {
		if v <= now {
			delete(h.captchaTokens, k)
		}
	}
	h.captchaTokens[token] = exp
}

func (h *Handler) consumeCaptchaToken(token string) bool {
	if h == nil {
		return false
	}
	token = strings.TrimSpace(token)
	if token == "" {
		return false
	}
	now := time.Now().UnixMilli()

	h.captchaMu.Lock()
	defer h.captchaMu.Unlock()
	if h.captchaTokens == nil {
		return false
	}
	for k, v := range h.captchaTokens {
		if v <= now {
			delete(h.captchaTokens, k)
		}
	}
	exp, ok := h.captchaTokens[token]
	if !ok {
		return false
	}
	delete(h.captchaTokens, token)
	return exp > now
}

func (h *Handler) writeCaptchaVerifyResult(w http.ResponseWriter, success bool, token string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	payload := map[string]interface{}{
		"success": success,
		"data": map[string]interface{}{
			"validToken": token,
		},
	}
	_ = json.NewEncoder(w).Encode(payload)
}

func (h *Handler) verifyCloudflareTurnstile(token, secretKey string) bool {
	if token == "" || secretKey == "" {
		return false
	}
	resp, err := http.PostForm("https://challenges.cloudflare.com/turnstile/v0/siteverify", url.Values{
		"secret":   {secretKey},
		"response": {token},
	})
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	var body struct {
		Success bool `json:"success"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return false
	}
	return body.Success
}
