package handler

import (
	"go-backend/internal/auth"
	"go-backend/internal/http/response"
	"go-backend/internal/security"
	"log"
	"net/http"
	"strings"
	"time"
)

type loginRequest struct {
	Username  string `json:"username"`
	Password  string `json:"password"`
	CaptchaID string `json:"captchaId"`
}

func (h *Handler) login(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		response.WriteJSON(w, response.ErrDefault("请求失败"))
		return
	}
	// 修复(ELYRA-027):口令登录按 IP 限流(默认 30 次/分钟,可配置关闭)。
	if h.rejectLoginRateLimited(w, r) {
		return
	}

	var req loginRequest
	if err := decodeJSON(r.Body, &req); err != nil {
		response.WriteJSON(w, response.Err(500, "请求参数错误"))
		return
	}

	if strings.TrimSpace(req.Username) == "" {
		response.WriteJSON(w, response.Err(500, "用户名不能为空"))
		return
	}
	if strings.TrimSpace(req.Password) == "" {
		response.WriteJSON(w, response.Err(500, "密码不能为空"))
		return
	}

	captchaEnabled, err := h.captchaEnabled()
	if err != nil {
		response.WriteJSON(w, response.Err(-2, err.Error()))
		return
	}
	if captchaEnabled {
		captchaID := strings.TrimSpace(req.CaptchaID)
		if captchaID == "" {
			response.WriteJSON(w, response.ErrDefault("验证码校验失败"))
			return
		}

		if !h.consumeCaptchaToken(captchaID) {
			secretCfg, err := h.repo.GetConfigByName("cloudflare_secret_key")
			if err != nil || secretCfg == nil || strings.TrimSpace(secretCfg.Value) == "" {
				response.WriteJSON(w, response.ErrDefault("验证码校验失败"))
				return
			}

			if !h.verifyCloudflareTurnstile(captchaID, strings.TrimSpace(secretCfg.Value)) {
				response.WriteJSON(w, response.ErrDefault("验证码校验失败"))
				return
			}
		}
	}

	user, err := h.repo.GetUserByUsername(req.Username)
	if err != nil {
		response.WriteJSON(w, response.Err(-2, err.Error()))
		return
	}
	if user == nil {
		response.WriteJSON(w, response.ErrDefault("账号或密码错误"))
		return
	}
	// 修复(ELYRA-030):状态判定先于口令验证——停用账号不再暴露"口令已猜对"。
	if user.Status == 0 {
		response.WriteJSON(w, response.ErrDefault("账号被停用"))
		return
	}
	passwordMatched, passwordWasLegacy := security.VerifyPassword(user.Pwd, req.Password)
	if !passwordMatched {
		response.WriteJSON(w, response.ErrDefault("账号或密码错误"))
		return
	}
	if user.RoleID == 0 && h.adminPasswordLoginDisabled() {
		response.WriteJSON(w, response.ErrDefault("已禁止密码登录，请使用 GitHub 或通行证密钥登录"))
		return
	}
	issueAt := time.Now()
	if passwordWasLegacy {
		updatedAt := time.Now().UnixMilli()
		hashedPassword, err := security.HashPassword(req.Password)
		if err != nil {
			log.Printf("legacy password rehash skipped user_id=%d path=login err=%v", user.ID, err)
		} else if err := h.repo.UpdateUserPassword(user.ID, hashedPassword, updatedAt); err != nil {
			log.Printf("legacy password rehash update skipped user_id=%d path=login err=%v", user.ID, err)
		} else {
			issueAt = time.UnixMilli(updatedAt + 1)
		}
	}

	// 默认口令判定:口令验证已通过,若明文即默认口令,则该管理员仍处于
	// "默认口令未改"状态,令牌携带 dpc 声明,由中间件强制改密(SEC-001)。
	defaultPasswordPending := req.Password == "admin_user"
	token, err := auth.GenerateTokenWithFlags(user.ID, user.User, user.RoleID, h.jwtSecret, issueAt, defaultPasswordPending)
	if err != nil {
		response.WriteJSON(w, response.Err(-2, err.Error()))
		return
	}

	requirePasswordChange := req.Username == "admin_user" || req.Password == "admin_user"
	response.WriteJSON(w, response.OK(map[string]interface{}{
		"token":                 token,
		"name":                  user.User,
		"role_id":               user.RoleID,
		"requirePasswordChange": requirePasswordChange,
	}))
}
