package gm

import (
	"net/http"
	"strings"

	"aliveranme.io/ff-go-backend/internal/officialapi"
)

// guard 复刻官方 routes.php 的测试块门禁:
//
//	if (!is_production() || strpos($req->getHeaderLine('uuid'), "fzjhtest") !== false)
//
// 非生产环境放行; 生产环境只有 uuid 头包含 "fzjhtest" 的测试账号才放行。
// 官方在生产环境根本不注册这些路由 (404); 本实现保留路由并回显式
// errcode=1 + HTTP 403, 便于定位"按钮没反应"而不是静默成功。
func (m *Module) guard(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if m.production && !strings.Contains(r.Header.Get("uuid"), "fzjhtest") {
			m.deny(w, r)
			return
		}
		next(w, r)
	}
}

// deny 写出加密的 errcode=1 并把 HTTP 状态置为 403。Responder.Business
// 固定写 200, 所以这里直接用协议层加密后自行写状态码。
func (m *Module) deny(w http.ResponseWriter, r *http.Request) {
	payload := map[string]any{
		"errcode": 1,
		"errmsg":  "GM 接口仅在测试环境或带 fzjhtest uuid 的账号可用",
		"rand_t":  officialapi.RandT(),
	}
	body, err := m.proto.BusinessJSON(payload)
	if err != nil {
		m.log.Error("gm: encoding guard response", "err", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	for name, value := range m.proto.Headers(r.URL.Path, body) {
		w.Header().Set(name, value)
	}
	w.Header().Set("Content-Type", "application/json;charset=utf-8")
	w.WriteHeader(http.StatusForbidden)
	if _, err := w.Write(body); err != nil {
		m.log.Debug("gm: writing guard response", "err", err)
	}
}
