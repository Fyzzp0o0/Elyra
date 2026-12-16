package httpserver

import (
	"net/http"
	"os"

	"go-backend/internal/http/handler"
	"go-backend/internal/http/middleware"
)

func NewRouter(h *handler.Handler, jwtSecret string, webDir string) http.Handler {
	mux := http.NewServeMux()
	h.Register(mux)
	mux.Handle("/system-info", h.WebSocketHandler())
	if webDir != "" {
		if st, err := os.Stat(webDir); err == nil && st.IsDir() {
			mux.Handle("/", staticHandler(webDir))
		}
	}

	// 修复(ELYRA-006):Recover 置于最外层,覆盖 JWT/日志/CORS 全部中间件的 panic。
	wrapped := middleware.JWT(middleware.AuthOptions{JWTSecret: jwtSecret, GetUserAuthState: h.GetUserAuthState})(mux)
	wrapped = middleware.RequestLog(wrapped)
	wrapped = middleware.CORSWithAllowlist(wrapped, h.CorsOriginAllowlist)
	wrapped = middleware.Recover(wrapped)
	return wrapped
}
