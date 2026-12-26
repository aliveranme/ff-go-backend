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
	existed, err := m.store.Exists(r.Context(), accountID)
	if err != nil {
		m.log.Error("checking account existence", "err", err)
		m.resp.Error(w, r, 4, "创建帐号失败")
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

	case userID == -1:
		// 官方 UserController::createAccount 对已存在 uuid 的 userid=-1 回 errcode=1。
		if existed {
			m.resp.Business(w, r, payload(1, ""))
			return
		}
		active, _ := m.store.ActiveRole(r.Context(), accountID)
		m.resp.Business(w, r, map[string]any{
			"errcode": 0,
			"data":    map[string]any{"userid": active},
			"rand_t":  officialapi.RandT(),
		})

	case userID == -3:
		m.handleCreateAccountWithDocument(w, r, accountID)

	default:
		active, _ := m.store.ActiveRole(r.Context(), accountID)
		m.resp.Business(w, r, map[string]any{
			"errcode": 0,
			"data":    map[string]any{"userid": active},
			"rand_t":  officialapi.RandT(),
		})
	}
}

func (m *Module) handleCreateAccountWithDocument(w http.ResponseWriter, r *http.Request, accountID string) {
	doc, err := m.resp.Decode(r)
	if err != nil {
		m.log.Debug("decoding create_account role data", "err", err)
	}
	doc = extractRoleData(doc)
	if len(bytes.TrimSpace(doc)) == 0 {
		m.resp.Error(w, r, 4, "创建帐号失败")
		return
	}
	normalized, _, err := saves.NormalizeRoleDocument(doc)
	if err != nil {
		m.resp.Error(w, r, 2, "用户数据异常")
		return
	}
	fingerprint, err := saves.RoleDocumentFingerprint(normalized)
	if err != nil {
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

	// 重试幂等：同一份角色档（忽略服务端分配的 userid）已落库时复用原角色，
	// 不再每次重试新建角色。
	existingSaves, err := m.saves.ListRoleSavesTx(r.Context(), tx, accountID)
	if err != nil {
		m.log.Error("listing existing role saves", "err", err)
		m.resp.Error(w, r, 3, "插入数据库错误")
		return
	}
	for _, existing := range existingSaves {
		existingDoc, _, normErr := saves.NormalizeRoleDocument(existing.Document)
		if normErr != nil {
			continue
		}
		existingFP, fpErr := saves.RoleDocumentFingerprint(existingDoc)
		if fpErr != nil || existingFP != fingerprint {
			continue
		}
		if _, roleErr := m.store.RoleInTx(r.Context(), tx, existing.UserID); roleErr != nil {
			continue
		}
		if err := m.store.SetActiveRoleInTx(r.Context(), tx, accountID, existing.UserID); err != nil {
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
			"data":    map[string]any{"userid": existing.UserID},
			"rand_t":  officialapi.RandT(),
		})
		return
	}

	// 复用 create_role 已分配但尚未 upload 的当前角色，避免遗留孤儿角色行。
	var targetUserID int64
	var targetRoleID string
	var targetSlot int
	activeUser, _ := m.store.ActiveRoleInTx(r.Context(), tx, accountID)
	if activeUser > 0 {
		if roleMeta, roleErr := m.store.RoleInTx(r.Context(), tx, activeUser); roleErr == nil && roleMeta.AccountID == accountID {
			if _, saveErr := saves.GetRoleInTx(r.Context(), tx, accountID, activeUser); errors.Is(saveErr, saves.ErrNoSave) {
				targetUserID = activeUser
				targetRoleID = roleMeta.RoleID
				if slot, found, slotErr := m.saves.LookupRoleSlotTx(r.Context(), tx, accountID, activeUser, targetRoleID); slotErr == nil && found && slot.SlotIndex > 0 {
					targetSlot = slot.SlotIndex
				}
			} else if saveErr != nil && !errors.Is(saveErr, saves.ErrNoSave) {
				m.log.Error("reading active role save", "err", saveErr)
				m.resp.Error(w, r, 3, "插入数据库错误")
				return
			}
		}
	}
	if targetUserID == 0 {
		newID, newRoleID, err := m.store.CreateRoleRecordInTx(r.Context(), tx, accountID, roleName(normalized))
		if err != nil {
			m.log.Error("creating role from uploaded data", "err", err)
			m.resp.Error(w, r, 3, "插入数据库错误")
			return
		}
		targetUserID = newID
		targetRoleID = newRoleID
	}
	if targetSlot == 0 {
		if slot, found, slotErr := m.saves.ActiveSlotTx(r.Context(), tx, accountID); slotErr == nil && found &&
			slot.RoleID == "" && slot.UserID == 0 && !slot.HasSave {
			targetSlot = slot.SlotIndex
		} else {
			if slotErr != nil {
				m.log.Error("reading active slot", "err", slotErr)
				m.resp.Error(w, r, 3, "插入数据库错误")
				return
			}
			free, freeErr := m.saves.FirstFreeSlotTx(r.Context(), tx, accountID)
			if freeErr != nil || free == 0 {
				if freeErr != nil {
					m.log.Error("finding free slot", "err", freeErr)
				}
				m.resp.Error(w, r, 3, "插入数据库错误")
				return
			}
			targetSlot = free
		}
	}
	normalizedDoc, err := saves.NormalizeRoleDocumentUserID(normalized, targetUserID)
	if err != nil {
		m.resp.Error(w, r, 2, "用户数据异常")
		return
	}
	if err := m.saves.WriteSlotTx(r.Context(), tx, accountID, targetSlot, targetRoleID, targetUserID, true); err != nil {
		m.log.Error("writing role slot", "err", err)
		m.resp.Error(w, r, 3, "插入数据库错误")
		return
	}
	if err := m.store.RaiseSlotsBoughtInTx(r.Context(), tx, accountID, targetSlot); err != nil {
		m.log.Error("raising slots bought", "err", err)
		m.resp.Error(w, r, 3, "插入数据库错误")
		return
	}
	if err := m.store.SetActiveRoleInTx(r.Context(), tx, accountID, targetUserID); err != nil {
		m.log.Error("setting active role", "err", err)
		m.resp.Error(w, r, 3, "插入数据库错误")
		return
	}
	if err := m.saves.PutRoleSaveInTx(r.Context(), tx, saves.RoleSave{
		AccountID: accountID, RoleID: targetRoleID, UserID: targetUserID, SlotIndex: targetSlot, Document: normalizedDoc,
	}); err != nil {
		m.log.Error("storing uploaded role save", "err", err)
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
		"data":    map[string]any{"userid": targetUserID},
		"rand_t":  officialapi.RandT(),
	})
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

	tx, err := m.store.BeginTx(r.Context())
	if err != nil {
		m.log.Error("beginning create_role transaction", "err", err)
		m.resp.Error(w, r, 3, "插入数据库错误")
		return
	}
	defer func() { _ = tx.Rollback() }()

	headerUserID := officialapi.UserID(r)
	resetUserID := int64(0)
	if headerUserID > 0 {
		if roleMeta, roleErr := m.store.RoleInTx(r.Context(), tx, headerUserID); roleErr == nil && roleMeta.AccountID == accountID {
			resetUserID = headerUserID
		} else if roleErr != nil && !errors.Is(roleErr, ErrRoleNotFound) {
			m.log.Error("reading role for reset", "err", roleErr)
			m.resp.Error(w, r, 3, "插入数据库错误")
			return
		}
	}

	var (
		targetSlot int
		carry      map[string]any
		oldRoleID  string
		oldName    string
		oldDoc     []byte
	)
	if resetUserID > 0 {
		// 官方 upload_user_file_3/chongzhi/3 重置前校验未领取邮件附件。
		unclaimed, mailErr := m.saves.HasUnclaimedMail(r.Context(), accountID, resetUserID)
		if mailErr != nil {
			m.log.Error("checking unclaimed mailbox for reset", "err", mailErr)
			m.resp.Business(w, r, payload(8, "服务器异常，请重试"))
			return
		}
		if unclaimed {
			m.resp.Business(w, r, payload(7, "当前角色还有附件未领取，请领完之后再来重置"))
			return
		}
		roleMeta, _ := m.store.RoleInTx(r.Context(), tx, resetUserID)
		oldRoleID, oldName = roleMeta.RoleID, roleMeta.Name
		if slot, found, slotErr := m.saves.LookupRoleSlotTx(r.Context(), tx, accountID, resetUserID, oldRoleID); slotErr == nil && found {
			targetSlot = slot.SlotIndex
		} else if slotErr != nil {
			m.log.Error("looking up role slot for reset", "err", slotErr)
			m.resp.Error(w, r, 3, "插入数据库错误")
			return
		}
		if activeSlot, found, activeErr := m.saves.ActiveSlotTx(r.Context(), tx, accountID); activeErr == nil && found && targetSlot == 0 {
			targetSlot = activeSlot.SlotIndex
		}
		oldSave, saveErr := saves.GetRoleInTx(r.Context(), tx, accountID, resetUserID)
		if saveErr == nil {
			oldDoc = oldSave.Document
			if oldRoleID == "" {
				oldRoleID = oldSave.RoleID
			}
			if targetSlot == 0 {
				targetSlot = oldSave.SlotIndex
			}
		} else if !errors.Is(saveErr, saves.ErrNoSave) {
			m.log.Error("reading role save for reset backup", "err", saveErr)
			m.resp.Error(w, r, 3, "插入数据库错误")
			return
		}
		if targetSlot <= 0 {
			targetSlot = 1
		}
		if err := m.store.BackupRoleInTx(r.Context(), tx, accountID, resetUserID, oldRoleID, oldName, "create_role", oldDoc); err != nil {
			m.log.Error("backing up reset role", "err", err)
			m.resp.Error(w, r, 3, "插入数据库错误")
			return
		}
		carry = roleCarryOver(oldDoc)
		if err := m.saves.RemoveRoleSaveTx(r.Context(), tx, accountID, oldRoleID, resetUserID); err != nil {
			m.log.Error("removing reset role save", "err", err)
			m.resp.Error(w, r, 3, "插入数据库错误")
			return
		}
		if err := m.store.DeleteRoleInTx(r.Context(), tx, accountID, resetUserID); err != nil {
			m.log.Error("deleting reset role", "err", err)
			m.resp.Error(w, r, 3, "插入数据库错误")
			return
		}
		if _, err := m.saves.ClearImportPendingTx(r.Context(), tx, accountID, ""); err != nil {
			m.log.Warn("clearing import pending on reset", "err", err)
		}
	} else {
		if slot, found, slotErr := m.saves.ActiveSlotTx(r.Context(), tx, accountID); slotErr == nil && found &&
			slot.RoleID == "" && slot.UserID == 0 && !slot.HasSave {
			targetSlot = slot.SlotIndex
		} else {
			if slotErr != nil {
				m.log.Error("reading active slot for create_role", "err", slotErr)
				m.resp.Error(w, r, 3, "插入数据库错误")
				return
			}
			free, freeErr := m.saves.FirstFreeSlotTx(r.Context(), tx, accountID)
			if freeErr != nil || free == 0 {
				if freeErr != nil {
					m.log.Error("finding free slot for create_role", "err", freeErr)
				}
				m.resp.Error(w, r, 3, "存档位已满")
				return
			}
			targetSlot = free
		}
	}

	userID, roleID, err := m.store.CreateRoleRecordInTx(r.Context(), tx, accountID, "")
	if err != nil {
		m.log.Error("creating role", "err", err)
		m.resp.Error(w, r, 3, "插入数据库错误")
		return
	}
	if err := m.saves.WriteSlotTx(r.Context(), tx, accountID, targetSlot, roleID, userID, true); err != nil {
		m.log.Error("writing new role slot", "err", err)
		m.resp.Error(w, r, 3, "插入数据库错误")
		return
	}
	if err := m.store.RaiseSlotsBoughtInTx(r.Context(), tx, accountID, targetSlot); err != nil {
		m.log.Error("raising slots bought", "err", err)
		m.resp.Error(w, r, 3, "插入数据库错误")
		return
	}
	if err := m.store.SetActiveRoleInTx(r.Context(), tx, accountID, userID); err != nil {
		m.log.Error("setting active role", "err", err)
		m.resp.Error(w, r, 3, "插入数据库错误")
		return
	}
	if len(carry) > 0 {
		seed := make(map[string]any, len(carry)+1)
		for key, value := range carry {
			seed[key] = value
		}
		seed["userid"] = userID
		seedRaw, marshalErr := json.Marshal(seed)
		if marshalErr != nil {
			m.log.Error("encoding role reset carry-over", "err", marshalErr)
			m.resp.Error(w, r, 3, "插入数据库错误")
			return
		}
		if err := m.saves.PutRoleSaveInTx(r.Context(), tx, saves.RoleSave{
			AccountID: accountID, RoleID: roleID, UserID: userID, SlotIndex: targetSlot, Document: seedRaw,
		}); err != nil {
			m.log.Error("storing role reset carry-over", "err", err)
			m.resp.Error(w, r, 3, "插入数据库错误")
			return
		}
	}
	if err := tx.Commit(); err != nil {
		m.log.Error("committing create_role", "err", err)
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

// roleCarryOver extracts account-level paid state that official createRole
// preserves across a role reset (monthly card/yashi/clone charm, purchase
// idempotency orders and account-level mixed-file keys).
func roleCarryOver(raw []byte) map[string]any {
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return nil
	}
	var role map[string]any
	switch typed := value.(type) {
	case map[string]any:
		role = typed
	case []any:
		if len(typed) == 0 {
			return nil
		}
		first, ok := typed[0].(map[string]any)
		if !ok {
			return nil
		}
		role = first
	default:
		return nil
	}
	out := map[string]any{}
	if shop, ok := role["_shop"].(map[string]any); ok {
		kept := map[string]any{}
		for _, key := range []string{"privilege", "privilegeSettled", "orders"} {
			if value, ok := shop[key]; ok {
				kept[key] = value
			}
		}
		if limits, ok := shop["limits"].(map[string]any); ok {
			giftLimits := map[string]any{}
			for key, value := range limits {
				if len(key) >= 5 && key[:5] == "gift|" {
					giftLimits[key] = value
				}
			}
			if len(giftLimits) > 0 {
				kept["limits"] = giftLimits
			}
		}
		if len(kept) > 0 {
			out["_shop"] = kept
		}
	}
	if extra, ok := role["_miscextra"].(map[string]any); ok {
		kept := map[string]any{}
		for _, key := range []string{"recharge", "yashi", "email_auth"} {
			if value, ok := extra[key]; ok {
				kept[key] = value
			}
		}
		if len(kept) > 0 {
			out["_miscextra"] = kept
		}
	}
	if mapshop, ok := role["_mapshop"].(map[string]any); ok {
		if value, ok := mapshop["spend_tier"]; ok {
			out["_mapshop"] = map[string]any{"spend_tier": value}
		}
	}
	return out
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
	if blocked, err := m.store.Blacklisted(r.Context(), accountID); err != nil {
		m.log.Warn("reading account blacklist", "err", err)
	} else if blocked {
		m.resp.Business(w, r, payload(1, "blacklist"))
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
