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

	wrapped := middleware.Recover(mux)
	wrapped = middleware.JWT(middleware.AuthOptions{JWTSecret: jwtSecret, GetUserAuthState: h.GetUserAuthState})(wrapped)
	wrapped = middleware.RequestLog(wrapped)
	wrapped = middleware.CORSWithAllowlist(wrapped, h.CorsOriginAllowlist)
	return wrapped
}
