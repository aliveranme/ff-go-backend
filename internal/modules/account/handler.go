package account

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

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
		tx, err := m.store.BeginTx(r.Context())
		if err != nil {
			m.log.Error("beginning role creation transaction", "err", err)
			m.resp.Error(w, r, 3, "插入数据库错误")
			return
		}
		defer func() { _ = tx.Rollback() }()
		newID, err := m.store.CreateRoleInTx(r.Context(), tx, accountID, roleName(doc))
		if err != nil {
			m.log.Error("creating role from uploaded data", "err", err)
			m.resp.Error(w, r, 3, "插入数据库错误")
			return
		}
		normalized, err := saves.NormalizeRoleDocumentUserID(doc, newID)
		if err != nil {
			m.resp.Error(w, r, 2, "用户数据异常")
			return
		}
		if err := m.saves.PutRoleSaveInTx(r.Context(), tx, saves.RoleSave{AccountID: accountID, UserID: newID, SlotIndex: 1, Document: normalized}); err != nil {
			m.log.Error("storing uploaded role save", "err", err)
			m.resp.Error(w, r, 3, "插入数据库错误")
			return
		}
		if err := m.store.SetActiveRoleInTx(r.Context(), tx, accountID, newID); err != nil {
			m.log.Error("setting active role", "err", err)
			m.resp.Error(w, r, 3, "插入数据库错误")
			return
		}
		if err := tx.Commit(); err != nil {
			m.log.Error("committing role creation", "err", err)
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

	account, err := m.store.EnsureAccountRecord(
		r.Context(), accountID, r.Header.Get("channel"), r.Header.Get("platform"),
	)
	if err != nil {
		m.log.Error("ensuring account for login", "err", err)
		m.resp.Business(w, r, payload(1, "获取账号信息失败"))
		return
	}
	roleMeta, err := m.store.Role(r.Context(), userID)
	switch {
	case errors.Is(err, ErrRoleNotFound):
		m.resp.Business(w, r, payload(552, "用户不存在"))
		return
	case err != nil:
		m.log.Error("reading role metadata", "err", err)
		m.resp.Business(w, r, payload(1, "获取账号信息失败"))
		return
	}
	if roleMeta.AccountID != accountID {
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

	state := newAccountState()
	if stored, loadErr := m.roles.Load(r.Context(), accountID, userID); loadErr == nil {
		if parsed, parseErr := loadAccountState(stored); parseErr == nil {
			state = parsed
		} else {
			m.log.Error("reading account state", "err", parseErr)
		}
	}
	if err := m.store.TouchAccount(r.Context(), accountID); err != nil {
		m.log.Warn("touching account login", "err", err)
	}
	loginData := officialLoginData(account, roleMeta, role, state, time.Now(), m.realNameRequired)
	if usedTheme, err := m.store.UsedUITheme(r.Context(), accountID); err == nil && usedTheme != "" {
		loginData["usedUiId"] = usedTheme
	} else if err != nil {
		m.log.Warn("reading used ui theme", "err", err)
	}
	m.resp.Business(w, r, map[string]any{
		"errcode": 0,
		"data":    loginData,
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
		if m.localInfoURL != "" {
			data["UPLAdsList"] = map[string]any{}
			data["WeiXinSHareList"] = map[string]bool{"default": false}
			data["ShiMingList"] = map[string]bool{"default": false}
			data["FenXiangList"] = map[string]string{"default": m.localInfoURL}
		}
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

func (m *Module) handleReportCheat(w http.ResponseWriter, r *http.Request) {
	m.resp.Business(w, r, payload(0, ""))
}
