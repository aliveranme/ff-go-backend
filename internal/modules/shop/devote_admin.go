package shop

import (
	"net/http"
	"strings"

	"aliveranme.io/ff-go-backend/internal/modules/economy"
	"aliveranme.io/ff-go-backend/internal/modules/roledata"
	"aliveranme.io/ff-go-backend/internal/officialapi"
)

// 三个 DevoteController 测试路由 (官方仅测试/运维使用):
//   - chuancheng_devote: 传承时把旧角色的贡献点清零并转给当前角色
//   - clear_canben_list: 清空残本/答题类缓存
//   - clear_devote_point: 清空请安贡献点记录
//
// 官方数据在 tbl_options + Redis; 本服等价状态在角色档 `_shop`。生产环境
// 仅 uuid 含 fzjhtest 的测试账号可访问, 与官方 is_production 门禁一致。

func (m *Module) devoteOK(w http.ResponseWriter, r *http.Request, extra map[string]any) {
	payload := map[string]any{"errcode": 0, "rand_t": officialapi.RandT()}
	for key, value := range extra {
		payload[key] = value
	}
	m.resp.Business(w, r, payload)
}

func (m *Module) devoteTestAllowed(r *http.Request) bool {
	return !m.production || strings.Contains(r.Header.Get("uuid"), "fzjhtest")
}

func (m *Module) handleChuanchengDevote(w http.ResponseWriter, r *http.Request) {
	if !m.devoteTestAllowed(r) {
		http.NotFound(w, r)
		return
	}
	body, err := m.decodeBody(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	accountID, userID := officialapi.AccountID(r), officialapi.UserID(r)
	oldUserID := intAt(body, "old_userid")
	if oldUserID <= 0 {
		m.resp.Error(w, r, 1, "old_userid 参数有误")
		return
	}
	if oldUserID == userID {
		m.devoteOK(w, r, map[string]any{"data": true})
		return
	}
	oldBalance, err := m.service.Balance(r.Context(), accountID, oldUserID, "gongxiandian")
	if err != nil {
		// 旧角色不存在时官方 inheritDevotePoint 返回 false, 但外层 errcode 仍为 0。
		m.devoteOK(w, r, map[string]any{"data": false})
		return
	}
	if oldBalance <= 0 {
		m.devoteOK(w, r, map[string]any{"data": true})
		return
	}
	if _, err := m.service.economy.UpdateCurrencies(r.Context(), accountID, oldUserID, "remove",
		[]economy.CurrencyDelta{{Currency: "gongxiandian", Amount: oldBalance}}, ""); err != nil {
		m.fail(w, r, err)
		return
	}
	if _, err := m.service.GrantCurrency(r.Context(), accountID, userID, "gongxiandian", oldBalance); err != nil {
		m.fail(w, r, err)
		return
	}
	m.devoteOK(w, r, map[string]any{"data": true})
}

func (m *Module) handleClearCanben(w http.ResponseWriter, r *http.Request) {
	if !m.devoteTestAllowed(r) {
		http.NotFound(w, r)
		return
	}
	if _, err := m.decodeBody(r); err != nil {
		m.fail(w, r, err)
		return
	}
	accountID, userID := officialapi.AccountID(r), officialapi.UserID(r)
	if err := m.service.roles.Update(r.Context(), accountID, userID, func(role *roledata.Role) error {
		root, _ := role.Doc[stateKey].(map[string]any)
		if root == nil {
			return nil
		}
		for _, key := range []string{"canben", "canben_list", "answer", "answer_data"} {
			delete(root, key)
		}
		if devote, ok := root["devote"].(map[string]any); ok {
			delete(devote, "canben")
		}
		return nil
	}); err != nil {
		m.fail(w, r, err)
		return
	}
	m.devoteOK(w, r, map[string]any{"msg": "清空残本列表数据"})
}

func (m *Module) handleClearDevotePoint(w http.ResponseWriter, r *http.Request) {
	if !m.devoteTestAllowed(r) {
		http.NotFound(w, r)
		return
	}
	if _, err := m.decodeBody(r); err != nil {
		m.fail(w, r, err)
		return
	}
	accountID, userID := officialapi.AccountID(r), officialapi.UserID(r)
	if err := m.service.roles.Update(r.Context(), accountID, userID, func(role *roledata.Role) error {
		root, _ := role.Doc[stateKey].(map[string]any)
		if root == nil {
			return nil
		}
		delete(root, "devote")
		return nil
	}); err != nil {
		m.fail(w, r, err)
		return
	}
	m.devoteOK(w, r, map[string]any{"msg": "清空请安记录"})
}
