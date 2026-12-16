package handler

import (
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"go-backend/internal/http/response"
)

// 修复(ELYRA-008):/open_api/sub_store 以明文口令鉴权且无速率限制,是
// 口令枚举面。这里用进程内滑动窗口限流(每 IP 每分钟 60 次,远超订阅
// 客户端正常轮询频率,足以阻断在线枚举),不依赖外部存储。
const (
	subStoreRateWindow = time.Minute
	subStoreRateMax    = 60
)

type ipRateWindow struct {
	mu   sync.Mutex
	hits map[string][]time.Time
}

var subStoreLimiter = &ipRateWindow{hits: make(map[string][]time.Time)}

func (l *ipRateWindow) allow(ip string) bool {
	return l.allowMax(ip, subStoreRateMax)
}

// allowMax 是通用限流判定(ELYRA-027 复用):max 为窗口内允许次数。
func (l *ipRateWindow) allowMax(ip string, max int) bool {
	if max <= 0 {
		return true
	}
	now := time.Now()
	cutoff := now.Add(-subStoreRateWindow)
	l.mu.Lock()
	defer l.mu.Unlock()
	list := l.hits[ip]
	keep := list[:0]
	for _, t := range list {
		if t.After(cutoff) {
			keep = append(keep, t)
		}
	}
	if len(keep) >= max {
		l.hits[ip] = keep
		return false
	}
	l.hits[ip] = append(keep, now)
	return true
}

// loginLimiter 保护口令/第三方登录鉴权面(ELYRA-027):每 IP 每分钟
// 默认 30 次,可由 vite_config login_rate_limit_per_min 调整,0=关闭。
var loginLimiter = &ipRateWindow{hits: make(map[string][]time.Time)}

const defaultLoginRatePerMin = 30

var loginRateCache = struct {
	sync.Mutex
	at    time.Time
	value int
	ok    bool
}{}

func (h *Handler) loginRateLimitPerMin() int {
	loginRateCache.Lock()
	defer loginRateCache.Unlock()
	if loginRateCache.ok && time.Since(loginRateCache.at) < 30*time.Second {
		return loginRateCache.value
	}
	value := defaultLoginRatePerMin
	if h != nil && h.repo != nil {
		if cfg, err := h.repo.GetConfigByName("login_rate_limit_per_min"); err == nil && cfg != nil {
			if n, err := strconv.Atoi(strings.TrimSpace(cfg.Value)); err == nil {
				value = n
			}
		}
	}
	loginRateCache.value, loginRateCache.at, loginRateCache.ok = value, time.Now(), true
	return value
}

// rejectLoginRateLimited 在鉴权入口调用:超限返回 429。
func (h *Handler) rejectLoginRateLimited(w http.ResponseWriter, r *http.Request) bool {
	if !loginLimiter.allowMax(subStoreClientIP(r), h.loginRateLimitPerMin()) {
		response.WriteJSON(w, response.Err(429, "尝试过于频繁，请稍后再试"))
		return true
	}
	return false
}

// subStoreClientIP extracts the peer IP for rate limiting.
func subStoreClientIP(r *http.Request) string {
	if r == nil {
		return ""
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil || host == "" {
		return r.RemoteAddr
	}
	return host
}

func (h *Handler) rejectSubStoreRateLimited(w http.ResponseWriter, r *http.Request) bool {
	if !subStoreLimiter.allow(subStoreClientIP(r)) {
		response.WriteJSON(w, response.Err(429, "请求过于频繁，请稍后再试"))
		return true
	}
	return false
}
