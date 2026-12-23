package account

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"

	"aliveranme.io/ff-go-backend/internal/modules/saves"
	"aliveranme.io/ff-go-backend/internal/modules/wallet"
	"aliveranme.io/ff-go-backend/internal/officialapi"
)

//go:embed webrconfig.json
var webConfigJSON []byte

func (m *Module) handleCreateAccount(w http.ResponseWriter, r *http.Request) {
	accountID := officialapi.AccountID(r)
	if accountID == "local" {
		m.resp.Error(w, r, 551, "uuid非法")
		return
	}
	if err := m.store.EnsureAccount(r.Context(), accountID, r.Header.Get("channel")); err != nil {
		m.log.Error("ensuring account", "err", err)
		m.resp.Error(w, r, 4, "创建帐号失败")
		return
	}

	userID := officialapi.UserID(r)
	switch {
	case userID > 0:
		owner, err := m.store.RoleAccount(r.Context(), userID)
		if errors.Is(err, ErrRoleNotFound) || (err == nil && owner != accountID) {
			m.resp.Business(w, r, payload(552, "用户不存在"))
			return
		}
		if err != nil {
			m.log.Error("querying role owner", "err", err)
			m.resp.Error(w, r, 4, "创建帐号失败")
			return
		}
		if err := m.store.SetActiveRole(r.Context(), accountID, userID); err != nil {
			m.log.Error("setting active role", "err", err)
			m.resp.Error(w, r, 4, "创建帐号失败")
			return
		}
		m.resp.Business(w, r, payload(0, ""))

	case userID == -3:
		doc, err := m.resp.Decode(r)
		if err != nil {
			m.log.Debug("decoding create_account role data", "err", err)
		}
		doc = extractRoleData(doc)
		if len(bytes.TrimSpace(doc)) == 0 {
			m.resp.Error(w, r, 4, "创建帐号失败")
			return
		}
		if err := validateRoleDocument(doc); err != nil {
			m.resp.Error(w, r, 2, "用户数据异常")
			return
		}
		newID, err := m.store.CreateRole(r.Context(), accountID, roleName(doc))
		if err != nil {
			m.log.Error("creating role from uploaded data", "err", err)
			m.resp.Error(w, r, 3, "插入数据库错误")
			return
		}
		if err := m.saves.PutRoleSave(r.Context(), saves.RoleSave{AccountID: accountID, UserID: newID, SlotIndex: 1, Document: doc}); err != nil {
			m.log.Error("storing uploaded role save", "err", err)
			_ = m.store.DeleteRole(r.Context(), newID)
			m.resp.Error(w, r, 3, "插入数据库错误")
			return
		}
		m.resp.Business(w, r, map[string]any{
			"errcode": 0,
			"data":    map[string]any{"userid": newID},
			"rand_t":  officialapi.RandT(),
		})

	default:
		active, _ := m.store.ActiveRole(r.Context(), accountID)
		m.resp.Business(w, r, map[string]any{
			"errcode": 0,
			"data":    map[string]any{"userid": active},
			"rand_t":  officialapi.RandT(),
		})
	}
}

func (m *Module) handleCreateRole(w http.ResponseWriter, r *http.Request) {
	accountID := officialapi.AccountID(r)
	if accountID == "local" {
		m.resp.Error(w, r, 551, "uuid非法")
		return
	}
	if err := m.store.EnsureAccount(r.Context(), accountID, r.Header.Get("channel")); err != nil {
		m.log.Error("ensuring account", "err", err)
		m.resp.Error(w, r, 3, "插入数据库错误")
		return
	}
	userID, err := m.store.CreateRole(r.Context(), accountID, "")
	if err != nil {
		m.log.Error("creating role", "err", err)
		m.resp.Error(w, r, 3, "插入数据库错误")
		return
	}
	m.resp.Business(w, r, map[string]any{
		"errcode": 0,
		"data": map[string]any{
			"userid":  userID,
			"yuanbao": m.yuanbao(r, accountID, userID),
		},
		"rand_t": officialapi.RandT(),
	})
}

func (m *Module) handleGameUserInfo(w http.ResponseWriter, r *http.Request) {
	accountID := officialapi.AccountID(r)
	userID := officialapi.UserID(r)
	if userID <= 0 {
		userID, _ = m.store.ActiveRole(r.Context(), accountID)
	}
	if userID <= 0 {
		m.resp.Business(w, r, payload(552, "用户不存在"))
		return
	}
	save, err := m.saves.GetRoleSave(r.Context(), accountID, userID)
	if err != nil {
		if errors.Is(err, saves.ErrNoSave) {
			m.resp.Business(w, r, payload(1, "获取存档失败"))
			return
		}
		m.log.Error("loading role save", "err", err)
		m.resp.Business(w, r, payload(1, "获取存档失败"))
		return
	}
	role, err := roleObject(save.Document)
	if err != nil {
		m.log.Error("decoding role save", "err", err)
		m.resp.Business(w, r, payload(1, "获取存档失败"))
		return
	}
	setNumber(role, "userid", userID)
	setNumber(role, "yuanbao", m.yuanbao(r, accountID, userID))

	// Keep this response aligned with fz_boot_server.py. The client's
	// initUserDataFromWeb only tolerates a non-empty account/role when every
	// optional field is present (account.guanqialimit, role.yueka, ...).
	// Sending the full local save here makes that Lua function throw and the
	// caller receives nil, which surfaces as "网络错误". The official local
	// server intentionally returns empty account/role and lets the client use
	// its own save.
	data := map[string]any{
		"account": map[string]any{
			"userid":  userID,
			"yuanbao": m.yuanbao(r, accountID, userID),
		},
		"role":                  role,
		"notice":                []any{},
		"is_cheat":              0,
		"jiayuantch":            false,
		"hometch":               map[string]any{"switchs": 0},
		"task":                  map[string]any{},
		"selfCreateSkill":       []any{},
		"redDot":                map[string]any{},
		"bag_level":             0,
		"warehouse_level":       0,
		"arsenal_level":         0,
		"weaponhold_level":      0,
		"usedUiId":              "default",
		"flag_4399":             false,
		"isWhiteList":           false,
		"transferSign":          "",
		"mcmrestrictId":         0,
		"meridianTalentPage":    meridianTalentPage(role),
		"challengeMapCompleted": challengeMapCompleted(role),
	}
	m.resp.Business(w, r, map[string]any{
		"errcode": 0,
		"data":    data,
		"rand_t":  officialapi.RandT(),
	})
}

func (m *Module) handleWebConfig(w http.ResponseWriter, r *http.Request) {
	var cfg map[string]any
	if err := json.Unmarshal(webConfigJSON, &cfg); err != nil {
		m.log.Error("decoding web config template", "err", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	if data, ok := cfg["data"].(map[string]any); ok {
		checklist, _ := data["PackageChecklist"].(map[string]any)
		if checklist == nil {
			checklist = map[string]any{}
			data["PackageChecklist"] = checklist
		}
		checklist["guanfang"] = map[string]any{"2.1.02": true}
	}
	cfg["rand_t"] = officialapi.RandT()
	m.resp.Business(w, r, cfg)
}

func (m *Module) yuanbao(r *http.Request, accountID string, userID int64) int64 {
	if m.wallet == nil {
		return 0
	}
	snapshot, err := m.wallet.Snapshot(r.Context(), accountID, strconv.FormatInt(userID, 10))
	if err != nil {
		m.log.Warn("reading wallet snapshot", "err", err)
		return 0
	}
	return snapshot[wallet.AccountCurrency]
}

func payload(code int, message string) map[string]any {
	out := map[string]any{"errcode": code, "rand_t": officialapi.RandT()}
	if message != "" {
		out["errmsg"] = message
	}
	return out
}

// extractRoleData 兼容客户端把 roleData 再包一层 {"roleData": ...} 的写法。
func extractRoleData(doc []byte) []byte {
	doc = bytes.TrimSpace(doc)
	if len(doc) == 0 || doc[0] != '{' {
		return doc
	}
	var wrapper map[string]json.RawMessage
	if err := json.Unmarshal(doc, &wrapper); err != nil {
		return doc
	}
	inner, ok := wrapper["roleData"]
	if !ok {
		return doc
	}
	return inner
}

func validateRoleDocument(doc []byte) error {
	doc = bytes.TrimSpace(doc)
	if len(doc) == 0 {
		return errors.New("empty role document")
	}
	if doc[0] == '[' {
		var arr []json.RawMessage
		if err := json.Unmarshal(doc, &arr); err != nil || len(arr) == 0 {
			return fmt.Errorf("invalid role array: %w", err)
		}
		var obj map[string]json.RawMessage
		if err := json.Unmarshal(arr[0], &obj); err != nil {
			return fmt.Errorf("invalid role object: %w", err)
		}
		return nil
	}
	if doc[0] == '{' {
		var obj map[string]json.RawMessage
		if err := json.Unmarshal(doc, &obj); err != nil {
			return fmt.Errorf("invalid role object: %w", err)
		}
		return nil
	}
	return errors.New("role document must be object or array")
}

func roleObject(doc []byte) (map[string]any, error) {
	doc = bytes.TrimSpace(doc)
	if len(doc) == 0 {
		return nil, errors.New("empty role document")
	}
	raw := doc
	if doc[0] == '[' {
		var arr []json.RawMessage
		if err := json.Unmarshal(doc, &arr); err != nil {
			return nil, err
		}
		if len(arr) == 0 {
			return nil, errors.New("empty role array")
		}
		raw = arr[0]
	}
	var obj map[string]any
	if err := json.Unmarshal(raw, &obj); err != nil {
		return nil, err
	}
	return obj, nil
}

func roleName(doc []byte) string {
	obj, err := roleObject(doc)
	if err != nil {
		return ""
	}
	name, _ := obj["name"].(string)
	return name
}

// meridianTalentPage returns the numeric page count expected by
// MeridianRoleSystemImpl:repairMeridianData. Official JmSkillPage starts at one;
// GM-created pages are contiguous, so the largest numeric key is the count.
func meridianTalentPage(role map[string]any) int64 {
	count := int64(1)
	imprintings, ok := role["m_meridianImprintings"].(map[string]any)
	if !ok {
		return count
	}
	switch pages := imprintings["mPageList"].(type) {
	case map[string]any:
		for raw := range pages {
			page, err := strconv.ParseInt(raw, 10, 64)
			if err == nil && page > count {
				count = page
			}
		}
	case []any:
		if int64(len(pages)) > count {
			count = int64(len(pages))
		}
	}
	return count
}

// challengeMapCompleted keeps the official array shape. The challenge domain is
// not mounted yet; preserve an uploaded array when present and otherwise return
// the same empty array as the official login response instead of numeric zero.
func challengeMapCompleted(role map[string]any) []any {
	completed, ok := role["challengeMapCompleted"].([]any)
	if !ok || completed == nil {
		return []any{}
	}
	return completed
}

func setNumber(obj map[string]any, key string, value int64) {
	obj[key] = value
}

func (m *Module) handleReportCheat(w http.ResponseWriter, r *http.Request) {
	m.resp.Business(w, r, payload(0, ""))
}
