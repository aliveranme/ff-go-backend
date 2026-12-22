package account

import (
	"net/http"

	"aliveranme.io/ff-go-backend/internal/officialapi"
)

// 官方 routes.php 把 /get_account_state、/view_account_info 指向
// LoginController 中不存在的方法 (线上为 500)。本服按客户端需要的账号
// 元数据返回稳定结构, 不涉及支付或封禁状态。
func (m *Module) handleAccountState(w http.ResponseWriter, r *http.Request) {
	accountID := officialapi.AccountID(r)
	if accountID == "" {
		m.resp.Error(w, r, 1, "缺少账号标识")
		return
	}
	var active, slots int64
	var channel string
	err := m.store.db.QueryRowContext(r.Context(),
		`SELECT active_userid, slots_bought, channel FROM accounts WHERE account_id = ?`, accountID).
		Scan(&active, &slots, &channel)
	if err != nil {
		m.resp.Error(w, r, 1, "账号不存在")
		return
	}
	m.respondData(w, r, map[string]any{
		"state":         int64(0),
		"account_id":    accountID,
		"userid":        active,
		"slot_num":      slots,
		"channel":       channel,
		"is_guest":      int64(0),
		"need_realname": int64(0),
	})
}

func (m *Module) handleViewAccountInfo(w http.ResponseWriter, r *http.Request) {
	accountID := officialapi.AccountID(r)
	if accountID == "" {
		m.resp.Error(w, r, 1, "缺少账号标识")
		return
	}
	var active, slots, created int64
	var channel string
	err := m.store.db.QueryRowContext(r.Context(),
		`SELECT active_userid, slots_bought, channel, created_at_ms FROM accounts WHERE account_id = ?`, accountID).
		Scan(&active, &slots, &channel, &created)
	if err != nil {
		m.resp.Error(w, r, 1, "账号不存在")
		return
	}
	rows, err := m.store.db.QueryContext(r.Context(),
		`SELECT userid, role_id, name, created_at_ms FROM account_roles WHERE account_id = ? ORDER BY userid`, accountID)
	if err != nil {
		m.resp.Error(w, r, 1, "账号数据异常")
		return
	}
	defer func() { _ = rows.Close() }()
	roles := make([]any, 0, slots)
	for rows.Next() {
		var userID, createdMS int64
		var roleID, name string
		if err := rows.Scan(&userID, &roleID, &name, &createdMS); err != nil {
			m.resp.Error(w, r, 1, "账号数据异常")
			return
		}
		roles = append(roles, map[string]any{
			"userid": userID, "role_id": roleID, "name": name, "created_at_ms": createdMS,
		})
	}
	if err := rows.Err(); err != nil {
		m.resp.Error(w, r, 1, "账号数据异常")
		return
	}
	m.respondData(w, r, map[string]any{
		"account_id":    accountID,
		"channel":       channel,
		"active_userid": active,
		"slot_num":      slots,
		"created_at_ms": created,
		"roles":         roles,
	})
}
