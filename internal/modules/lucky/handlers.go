package lucky

import (
	"net/http"
	"strings"
)

// 本文件是 3 条官方路由的薄适配层: 解析入参、调用领域方法、写加密应答。

func (m *Module) handleBuyLuckyBox(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) { return m.service.buyBox(r.Context(), c) })
}

func (m *Module) handleLuckyPoint(w http.ResponseWriter, r *http.Request) {
	m.invoke(w, r, func(c *call) (any, error) { return m.service.getLuckyPoint(r.Context(), c) })
}

// handleDelMoneyCeiling 复现 routes.php 的测试块守卫: 生产环境只有 uuid 含
// "fzjhtest" 的请求可达, 其余按未注册路由返回 404。
func (m *Module) handleDelMoneyCeiling(w http.ResponseWriter, r *http.Request) {
	if m.production && !strings.Contains(r.Header.Get("uuid"), "fzjhtest") {
		http.NotFound(w, r)
		return
	}
	m.invoke(w, r, func(c *call) (any, error) { return m.service.delMoneyCeiling(r.Context(), c) })
}
