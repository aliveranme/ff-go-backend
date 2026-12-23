package gm

import (
	"net/http"
	"strings"

	"aliveranme.io/ff-go-backend/internal/platform/auth"
)

// guard 复刻官方 routes.php 的测试块门禁:
//
//	if (!is_production() || strpos($req->getHeaderLine('uuid'), "fzjhtest") !== false)
//
// 非生产环境放行; 生产环境只有 uuid 头包含 "fzjhtest" 的测试账号才放行。
// 官方在这些请求上根本不注册路由，因此这里也返回普通 404，不发明私有的
// 403 或加密错误体。
func (m *Module) guard(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if m.disabled {
			http.NotFound(w, r)
			return
		}
		if m.allowAll || auth.IsAdmin(r) || !m.production {
			next(w, r)
			return
		}
		if strings.Contains(r.Header.Get("uuid"), "fzjhtest") {
			next(w, r)
			return
		}
		http.NotFound(w, r)
	}
}
