package middleware

import (
	"net/http"
	"strings"
)

func CORS(next http.Handler) http.Handler {
	return CORSWithAllowlist(next, nil)
}

// CORSWithAllowlist 在配置了跨域白名单(vite_config cors_origins,逗号分隔)时
// 收紧 CORS:仅对白名单内 Origin 回显允许头;未配置时保持全通配(历史默认,
// 兼容桌面/移动端与旧客户端)。修复(ELYRA-007)的配置门控硬化。
func CORSWithAllowlist(next http.Handler, allowlist func() []string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if allowlist != nil {
			if list := allowlist(); len(list) > 0 {
				origin := strings.TrimSpace(r.Header.Get("Origin"))
				allowed := false
				for _, entry := range list {
					if entry = strings.TrimSpace(entry); entry != "" && origin == entry {
						allowed = true
						break
					}
				}
				if allowed {
					w.Header().Set("Access-Control-Allow-Origin", origin)
					w.Header().Set("Access-Control-Allow-Credentials", "true")
					w.Header().Set("Access-Control-Allow-Headers", "*")
					w.Header().Set("Access-Control-Allow-Methods", "GET, POST, DELETE, PUT, OPTIONS")
					w.Header().Set("Access-Control-Expose-Headers", "Authorization")
				}
				if r.Method == http.MethodOptions {
					w.WriteHeader(http.StatusNoContent)
					return
				}
				next.ServeHTTP(w, r)
				return
			}
		}
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Headers", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, DELETE, PUT, OPTIONS")
		w.Header().Set("Access-Control-Expose-Headers", "Authorization")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}
