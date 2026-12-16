package middleware

import (
	"fmt"
	"net/http"

	"go-backend/internal/http/response"
)

func Recover(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				// 修复(ELYRA-006):panic 恢复必须以 HTTP 500 呈现,
				// 否则监控/网关把内部错误误判为业务成功。
				w.WriteHeader(http.StatusInternalServerError)
				response.WriteJSON(w, response.Err(-2, fmt.Sprint(rec)))
			}
		}()
		next.ServeHTTP(w, r)
	})
}
