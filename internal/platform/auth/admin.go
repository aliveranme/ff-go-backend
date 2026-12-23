package auth

import (
	"encoding/json"
	"net/http"
	"strings"
)

// AdminHandler exposes tenant token provisioning. Every route requires an
// authenticated admin (bootstrap FF_ADMIN_TOKEN or a stored admin token).
func (m *Middleware) AdminHandler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /admin/auth/tenants", m.handleList)
	mux.HandleFunc("POST /admin/auth/tenants", m.handleProvision)
	mux.HandleFunc("DELETE /admin/auth/tenants/{account}", m.handleRevoke)
	return mux
}

func (m *Middleware) handleList(w http.ResponseWriter, r *http.Request) {
	if !IsAdmin(r) {
		writeJSON(w, http.StatusForbidden, map[string]any{"errcode": 403, "errmsg": "需要管理员权限"})
		return
	}
	if m.cfg.Store == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"errcode": 503, "errmsg": "鉴权存储未配置"})
		return
	}
	tenants, err := m.cfg.Store.List(r.Context())
	if err != nil {
		m.cfg.Log.ErrorContext(r.Context(), "auth: list tenants", "err", err)
		writeJSON(w, http.StatusInternalServerError, map[string]any{"errcode": 500, "errmsg": "读取租户失败"})
		return
	}
	rows := make([]map[string]any, 0, len(tenants))
	for _, tenant := range tenants {
		rows = append(rows, map[string]any{
			"account_id": tenant.AccountID,
			"role":       tenant.Role,
			"created_at": tenant.CreatedAt,
			"last_used":  tenant.LastUsed,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"errcode": 0, "data": rows})
}

func (m *Middleware) handleProvision(w http.ResponseWriter, r *http.Request) {
	if !IsAdmin(r) {
		writeJSON(w, http.StatusForbidden, map[string]any{"errcode": 403, "errmsg": "需要管理员权限"})
		return
	}
	if m.cfg.Store == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"errcode": 503, "errmsg": "鉴权存储未配置"})
		return
	}
	var body struct {
		AccountID string `json:"account_id"`
		Role      string `json:"role"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"errcode": 400, "errmsg": "参数错误"})
		return
	}
	token, err := m.cfg.Store.Provision(r.Context(), body.AccountID, body.Role)
	if err == nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"errcode":    0,
			"account_id": strings.TrimSpace(body.AccountID),
			"role":       defaultRole(body.Role),
			"token":      token,
		})
		return
	}
	writeJSON(w, http.StatusBadRequest, map[string]any{"errcode": 400, "errmsg": err.Error()})
}

func (m *Middleware) handleRevoke(w http.ResponseWriter, r *http.Request) {
	if !IsAdmin(r) {
		writeJSON(w, http.StatusForbidden, map[string]any{"errcode": 403, "errmsg": "需要管理员权限"})
		return
	}
	if m.cfg.Store == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"errcode": 503, "errmsg": "鉴权存储未配置"})
		return
	}
	ok, err := m.cfg.Store.Revoke(r.Context(), r.PathValue("account"))
	if err != nil {
		m.cfg.Log.ErrorContext(r.Context(), "auth: revoke tenant", "err", err)
		writeJSON(w, http.StatusInternalServerError, map[string]any{"errcode": 500, "errmsg": "撤销失败"})
		return
	}
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]any{"errcode": 404, "errmsg": "租户不存在"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"errcode": 0})
}

func defaultRole(role string) string {
	if strings.TrimSpace(role) == "" {
		return RolePlayer
	}
	return role
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}
