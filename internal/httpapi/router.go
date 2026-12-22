// Package httpapi 组装路由与中间件。
package httpapi

import (
	"encoding/json"
	"log/slog"
	"net/http"

	"github.com/aliveranme/ff-go-backend/internal/version"
)

// NewHandler 返回挂好健康检查、版本信息与基础中间件的 http.Handler。
func NewHandler(log *slog.Logger) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", handleHealth)
	mux.HandleFunc("GET /readyz", handleHealth)
	mux.HandleFunc("GET /version", handleVersion)

	// 洋葱顺序: recoverPanic -> requestID -> accessLog -> mux
	var h http.Handler = mux
	h = accessLog(log, h)
	h = requestID(h)
	h = recoverPanic(log, h)
	return h
}

func handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func handleVersion(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, version.Get())
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
