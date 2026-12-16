package handler

import (
	"net"
	"net/http"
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
	if len(keep) >= subStoreRateMax {
		l.hits[ip] = keep
		return false
	}
	l.hits[ip] = append(keep, now)
	return true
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
