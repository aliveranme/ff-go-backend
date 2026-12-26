package account

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
	"aliveranme.io/ff-go-backend/internal/modules/wallet"
	"aliveranme.io/ff-go-backend/internal/officialapi"
)

// 这一段实现 UserController 里账号/实名/风控相关的 10 条官方接口。
// 官方实现分散在 tbl_user、tbl_attr_source、Redis 与国家防沉迷系统; 本模块
// 只扩展既有 account Store / saves / wallet, 状态落在角色档 _account。

// handleGetYuanbao 实现 GET /api/v5/get_yuanbao。
// 官方 CurrencyFactory('yuanbao')->getMine() 读账号级钱包, 这里同样走钱包账本。
func (m *Module) handleGetYuanbao(w http.ResponseWriter, r *http.Request) {
	accountID := officialapi.AccountID(r)
	userID := officialapi.UserID(r)
	if userID <= 0 {
		userID, _ = m.store.ActiveRole(r.Context(), accountID)
	}
	balance, err := m.yuanbaoBalance(r.Context(), accountID, userID)
	if err != nil {
		m.log.Error("reading yuanbao balance", "err", err)
		m.resp.Error(w, r, 1, "获取元宝失败")
		return
	}
	m.respondData(w, r, map[string]any{"yuanbao": balance})
}

func (m *Module) yuanbaoBalance(ctx context.Context, accountID string, userID int64) (int64, error) {
	if m.eco != nil && userID > 0 {
		view, err := m.eco.CurrencyView(ctx, accountID, userID, wallet.AccountCurrency)
		if err == nil {
			return view.Number, nil
		}
		if !errors.Is(err, roledata.ErrNotFound) {
			return 0, err
		}
	}
	if m.wallet == nil {
		return 0, nil
	}
	return m.wallet.Balance(ctx, accountID, strconv.FormatInt(userID, 10), wallet.AccountCurrency)
}

// handleGameUserInfoLegacy 实现 POST /api/v5/get_game_user_info。
//
// 官方 getGameUserInfo 只回 account(关卡上限/多存档/cid)、role(月卡/包月分身符)
// 和可选 notice, 与 get_game_user_info_2 的完整角色档是两套结构; 本服客户端
// 实际调 _2, 这条保持官方旧结构。购买表不在本模块, 关卡上限固定 10、月卡类为 0。
func (m *Module) handleGameUserInfoLegacy(w http.ResponseWriter, r *http.Request) {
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
		m.log.Error("ensuring account for legacy user info", "err", err)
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
	if errors.Is(err, ErrRoleNotFound) || (err == nil && roleMeta.AccountID != accountID) {
		m.resp.Business(w, r, payload(552, "用户不存在"))
		return
	}
	if err != nil {
		m.log.Error("reading role for legacy user info", "err", err)
		m.resp.Business(w, r, payload(1, "获取账号信息失败"))
		return
	}

	// UserController::getGameUserInfo (legacy) keeps the same account types as
	// _2: guanqialimit is a map, cid/createTime are numbers. The client indexes
	// guanqialimit even when no volume goods are owned.
	data := map[string]any{
		"account": map[string]any{
			"guanqialimit": guanqialimit(),
			"duocundang":   int64(0),
			"cid":          account.CID,
			"createTime":   account.CreatedAt.Unix(),
		},
		"role": map[string]any{
			"yueka":            int64(0),
			"baoyuefengshenfu": int64(0),
		},
	}
	m.respondData(w, r, data)
}

// handleIsChangedName 实现 GET /api/v5/is_changed_name。
//
// 官方 errcode: 1=已改名, 0=未改名 (客户端 RankingUI 只看 errcode);
// isChangeName 为 'D' 时回 errcode 2。本服把该标记放在角色档布尔字段
// isChangeName (客户端 Role.lua 的默认字段)。
func (m *Module) handleIsChangedName(w http.ResponseWriter, r *http.Request) {
	accountID := officialapi.AccountID(r)
	userID := officialapi.UserID(r)
	if userID <= 0 {
		userID, _ = m.store.ActiveRole(r.Context(), accountID)
	}

	changed, anomaly := false, false
	if userID > 0 {
		role, err := m.roles.Load(r.Context(), accountID, userID)
		switch {
		case err == nil:
			changed, anomaly = roleNameChanged(role)
		case errors.Is(err, roledata.ErrNotFound):
			// 没有存档 = 没改过名。
		default:
			m.log.Error("loading role for name state", "err", err)
			m.resp.Business(w, r, payload(1, "获取存档失败"))
			return
		}
	}
	if anomaly {
		m.resp.Business(w, r, payload(2, "角色名称异常，请修改角色名称后才能登记排行榜信息"))
		return
	}

	status := int64(0)
	if changed {
		status = 1
	}
	m.resp.Business(w, r, map[string]any{
		"errcode": status,
		"data": map[string]any{
			"isChanged": status,
			"dataVer":   m.versions.Next(),
		},
		"rand_t": officialapi.RandT(),
	})
}

// handleUpdateUsername 实现 POST /api/v5/update_username。
// 官方规则: 名字最长 4 个字符、只能改一次、全服唯一。
func (m *Module) handleUpdateUsername(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeObject(r)
	if err != nil {
		m.resp.Business(w, r, payload(2, "参数异常"))
		return
	}
	raw, present := body["name"]
	if !present || raw == nil {
		m.resp.Business(w, r, payload(544, "名字不存在"))
		return
	}
	name, ok := objectText(raw)
	if !ok || name == "" {
		m.resp.Business(w, r, payload(544, "名字不存在"))
		return
	}
	if utf8.RuneCountInString(name) > 4 {
		m.resp.Business(w, r, payload(545, "名字不合法，请重新取名"))
		return
	}
	for _, rn := range name {
		if unicode.IsControl(rn) {
			m.resp.Business(w, r, payload(545, "名字不合法，请重新取名"))
			return
		}
	}

	accountID, userID, role, ok := m.resolveRole(w, r)
	if !ok {
		return
	}
	// 官方先查全服重名, 再判"只能改一次"。
	stored, err := m.store.StoredRoleNameTaken(r.Context(), userID, name)
	if err != nil {
		m.log.Error("scanning stored role names", "err", err)
		m.resp.Business(w, r, payload(541, "修改名字失败"))
		return
	}
	if stored {
		m.resp.Business(w, r, payload(540, name+"名字已被使用"))
		return
	}
	if changed, anomaly := roleNameChanged(role); changed || anomaly {
		if anomaly {
			m.resp.Business(w, r, payload(2, "角色名称异常，请修改角色名称后才能登记排行榜信息"))
			return
		}
		m.resp.Business(w, r, payload(542, "只允许更改一次名字"))
		return
	}

	oldName := role.String("name")
	claimed, err := m.store.ClaimRoleName(r.Context(), userID, name)
	if err != nil {
		m.log.Error("claiming role name", "err", err)
		m.resp.Business(w, r, payload(541, "修改名字失败"))
		return
	}
	if !claimed {
		m.resp.Business(w, r, payload(540, name+"名字已被使用"))
		return
	}

	err = m.mutateAccount(r.Context(), accountID, userID, func(role *roledata.Role, st *accountState) error {
		role.SetString("name", name)
		role.Doc["isChangeName"] = true
		st.Profile.NameChangedAt = m.now().Unix()
		return nil
	})
	if err != nil {
		m.log.Error("updating role name", "err", err)
		if revertErr := m.store.SetRoleName(r.Context(), userID, oldName); revertErr != nil {
			m.log.Error("reverting role name", "err", revertErr)
		}
		m.resp.Business(w, r, payload(541, "修改名字失败"))
		return
	}
	m.resp.Business(w, r, payload(0, ""))
}

// handleNewRealNameAuth 实现 POST /api/v5/new_real_auth。
// 官方把 ai/name/idNum 转给国家防沉迷系统; 本服只做格式/校验位/年龄校验,
// 并把脱敏结果记在角色档。返回的是本地校验结果, 不是国家系统报文。
func (m *Module) handleNewRealNameAuth(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeObject(r)
	if err != nil {
		m.resp.Business(w, r, payload(1, "参数错误"))
		return
	}
	ai, _ := objectText(body["ai"])
	if ai == "" {
		ai = officialapi.AccountID(r)
	}
	name, hasName := objectText(body["name"])
	idNum, hasID := objectText(body["idNum"])
	if ai == "" || !hasName || name == "" || !hasID || idNum == "" {
		m.resp.Business(w, r, payload(1, "参数错误"))
		return
	}
	info, valid := parseChineseID(idNum, m.now())
	if !valid {
		m.resp.Business(w, r, payload(1, "请填写正确的身份证号码"))
		return
	}

	accountID, userID, _, ok := m.resolveRole(w, r)
	if !ok {
		return
	}
	record := &realNameRecord{
		AI:         capText(ai, maxSessionText),
		NameMasked: maskName(name),
		IDMasked:   maskIDCard(idNum),
		Adult:      info.Adult,
		Status:     0,
		TS:         m.now().Unix(),
	}
	err = m.mutateAccount(r.Context(), accountID, userID, func(_ *roledata.Role, st *accountState) error {
		st.RealName = record
		return nil
	})
	if err != nil {
		m.log.Error("storing real-name record", "err", err)
		m.resp.Business(w, r, payload(1, "实名认证失败"))
		return
	}
	m.respondData(w, r, map[string]any{
		"status":  int64(0),
		"isadult": adultLabel(info.Adult),
		"adult":   info.Adult,
	})
}

// handleNewQueryRealName 实现 POST /api/v5/new_real_query。
// 只回脱敏姓名与证件号, 不再暴露原始值。
func (m *Module) handleNewQueryRealName(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeObject(r)
	if err != nil {
		m.resp.Business(w, r, payload(1, "参数错误"))
		return
	}
	ai, _ := objectText(body["ai"])
	if ai == "" {
		ai = officialapi.AccountID(r)
	}
	if ai == "" {
		m.resp.Business(w, r, payload(1, "参数错误"))
		return
	}

	_, _, role, ok := m.resolveRole(w, r)
	if !ok {
		return
	}
	st, err := loadAccountState(role)
	if err != nil {
		m.log.Error("loading real-name state", "err", err)
		m.resp.Business(w, r, payload(1, "查询失败"))
		return
	}
	if st.RealName == nil || st.RealName.AI != capText(ai, maxSessionText) {
		m.resp.Business(w, r, payload(1, "未查询到实名认证信息"))
		return
	}
	record := st.RealName
	m.respondData(w, r, map[string]any{
		"ai":      record.AI,
		"status":  record.Status,
		"isadult": adultLabel(record.Adult),
		"adult":   record.Adult,
		"name":    record.NameMasked,
		"idNum":   record.IDMasked,
	})
}

// handleReportRealLoginout 实现 POST /api/v5/report_real_loginout。
// 官方把 dataArr 原样上报国家系统; 本服没有上报资质, 只做本地有界审计,
// 事件按内容去重, pi 只存哈希。
func (m *Module) handleReportRealLoginout(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeObject(r)
	if err != nil {
		m.resp.Business(w, r, payload(1, "参数错误"))
		return
	}
	raw, present := body["dataArr"]
	if !present || raw == nil {
		m.resp.Business(w, r, payload(1, "参数错误"))
		return
	}
	items, ok := raw.([]any)
	if !ok {
		m.resp.Business(w, r, payload(1, "参数错误"))
		return
	}
	if len(items) > maxSessions {
		items = items[len(items)-maxSessions:]
	}
	events := make([]sessionEvent, 0, len(items))
	for _, item := range items {
		obj, ok := item.(map[string]any)
		if !ok {
			continue
		}
		if event, ok := sanitizeSession(obj, m.now().Unix()); ok {
			events = append(events, event)
		}
	}
	if len(events) == 0 {
		m.resp.Business(w, r, payload(1, "参数错误"))
		return
	}

	accountID, userID, _, ok := m.resolveRole(w, r)
	if !ok {
		return
	}
	err = m.mutateAccount(r.Context(), accountID, userID, func(_ *roledata.Role, st *accountState) error {
		seen := make(map[string]struct{}, len(st.Sessions))
		for _, existing := range st.Sessions {
			seen[existing.Key] = struct{}{}
		}
		for _, event := range events {
			if _, dup := seen[event.Key]; dup {
				continue
			}
			seen[event.Key] = struct{}{}
			st.Sessions = append(st.Sessions, event)
		}
		if len(st.Sessions) > maxSessions {
			st.Sessions = append([]sessionEvent(nil), st.Sessions[len(st.Sessions)-maxSessions:]...)
		}
		return nil
	})
	if err != nil {
		m.log.Error("storing login/logout events", "err", err)
		m.resp.Business(w, r, payload(2, "上报失败"))
		return
	}
	m.resp.Business(w, r, payload(0, ""))
}

// handleUploadAttrLog 实现 POST /api/v5/upload_attr_log。
//
// 官方 Common\recordAttrSource::AddAttrSource 以 version 为幂等键:
// 已存在且有明细时回 errcode 1 + data.errmsg="数据已存在"; 本服保留该语义,
// 但明细按条数和版本数有界, 旧版本会被淘汰。
func (m *Module) handleUploadAttrLog(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeObject(r)
	if err != nil {
		m.resp.Business(w, r, payload(1, "参数有误"))
		return
	}
	codeVersion, okCode := objectText(body["codeVersion"])
	version, okVersion := objectText(body["version"])
	attrName, okAttr := objectText(body["attrName"])
	logsRaw, hasLogs := body["logs"]
	if !okCode || codeVersion == "" || !okVersion || version == "" || !okAttr || attrName == "" || !hasLogs || logsRaw == nil {
		m.resp.Business(w, r, payload(1, "参数有误"))
		return
	}
	logs, ok := logsRaw.(map[string]any)
	if !ok {
		m.resp.Business(w, r, payload(1, "参数有误"))
		return
	}
	entries := sanitizeAttrLogs(logs)
	if len(entries) == 0 {
		m.resp.Business(w, r, payload(2, "添加失败"))
		return
	}

	accountID, userID, _, ok := m.resolveRole(w, r)
	if !ok {
		return
	}
	logVersion := randomLogVersion()
	versionKey := capText(version, maxAttrText)
	duplicate := false
	err = m.mutateAccount(r.Context(), accountID, userID, func(_ *roledata.Role, st *accountState) error {
		if _, exists := st.Attr.Records[versionKey]; exists {
			duplicate = true
			return nil
		}
		st.Attr.Records[versionKey] = attrRecord{
			CodeVersion: capText(codeVersion, maxAttrText),
			AttrName:    capText(attrName, maxAttrText),
			LogVersion:  logVersion,
			TS:          m.now().Unix(),
			Entries:     entries,
		}
		st.Attr.Order = append(st.Attr.Order, versionKey)
		return nil
	})
	if err != nil {
		m.log.Error("storing attr log", "err", err)
		m.resp.Business(w, r, payload(2, "添加失败"))
		return
	}
	if duplicate {
		// 与官方 get_fail_info 的字段位置一致: errcode 在顶层, errmsg 在 data 内。
		m.resp.Business(w, r, map[string]any{
			"errcode": 1,
			"data": map[string]any{
				"errmsg":     "数据已存在",
				"logVersion": logVersion,
			},
			"rand_t": officialapi.RandT(),
		})
		return
	}
	m.respondData(w, r, map[string]any{"logVersion": logVersion})
}

// handleCheckPaySign 实现 POST /api/v5/check_pay_sign。
//
// 单机/自用部署不接 IAP：商品键命中本地充值目录时当场发货（元宝入钱包、
// 月卡/雅士续期、累计充值入账），并按 order_id 幂等；未知商品仍按官方失败
// 信封拒绝，避免"点了成功但没发货"。
func (m *Module) handleCheckPaySign(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeObject(r)
	if err != nil {
		m.resp.Business(w, r, payload(1, "参数异常"))
		return
	}
	key, ok := objectText(body["key"])
	if !ok || key == "" {
		m.resp.Business(w, r, payload(1, "缺少商品key"))
		return
	}
	activityID := ""
	if value, present := body["activity_id"]; present && value != nil {
		parsed, ok := objectText(value)
		if !ok {
			m.resp.Business(w, r, payload(1, "参数异常"))
			return
		}
		activityID = parsed
	}
	if value, present := body["dataVer"]; present && value != nil {
		if _, ok := objectInt(value); !ok {
			m.resp.Business(w, r, payload(1, "参数异常"))
			return
		}
	}
	if value, present := body["currencyVersion"]; present && value != nil {
		if _, ok := objectInt(value); !ok {
			m.resp.Business(w, r, payload(1, "参数异常"))
			return
		}
	}

	orderID := ""
	for _, name := range []string{"order_id", "orderId", "trans_id", "transaction_id"} {
		if value, present := body[name]; present && value != nil {
			if parsed, ok := objectText(value); ok {
				orderID = parsed
				break
			}
		}
	}

	accountID := officialapi.AccountID(r)
	userID := officialapi.UserID(r)
	if m.localRecharge != nil && userID > 0 {
		receipt, handled, grantErr := m.localRecharge.GrantLocalRecharge(r.Context(), accountID, userID, orderID, key)
		if grantErr != nil {
			m.log.ErrorContext(r.Context(), "account: payment short-circuit failed",
				"account", accountID, "user", userID, "key", key, "err", grantErr)
			m.resp.Business(w, r, payload(1, "充值发货失败，请重试"))
			return
		}
		if handled {
			if m.paymentRecords != nil {
				if err := m.paymentRecords.RecordShortCircuit(r.Context(), accountID, userID,
					textOf(receipt["order_id"]), key, receipt); err != nil {
					m.log.ErrorContext(r.Context(), "account: recording short-circuit payment",
						"account", accountID, "user", userID, "err", err)
				}
			}
			data := map[string]any{
				"key": key, "activity_id": activityID, "mock_unlock": true,
			}
			for name, value := range receipt {
				data[name] = value
			}
			m.respondData(w, r, data)
			return
		}
	}

	if m.payTestKey != "" && key == m.payTestKey {
		// 兼容旧的本地联调键: 只表示形状可接受, 不发货币/商品。
		m.respondData(w, r, map[string]any{"test_channel": true})
		return
	}
	m.resp.Business(w, r, payload(1, "该商品未配置本地充值"))
}

func textOf(value any) string {
	text, _ := objectText(value)
	return text
}

// handleDeleteLoginYuanbaoCache 实现 GET /api/v5/delete_login_yuanbao_cache。
//
// 官方这是测试路由 (routes.php 的测试块), 清当天 "loginyb_<userid>_<Ymd>"。
// 本服没有 Options 表, 直接清 dailymisc 的 _dailyMiscState.login, 使
// get_login_yuanbao 当天可再次领取; 只影响调用者自己的角色。
func (m *Module) handleDeleteLoginYuanbaoCache(w http.ResponseWriter, r *http.Request) {
	if m.production && !strings.Contains(r.Header.Get("uuid"), "fzjhtest") {
		http.NotFound(w, r)
		return
	}
	accountID, userID, role, ok := m.resolveRole(w, r)
	if !ok {
		return
	}
	if strings.TrimSpace(role.String(dailyMiscStateKey)) == "" {
		m.resp.Business(w, r, payload(0, ""))
		return
	}
	today := m.now().Format("2006-01-02")
	err := m.roles.Update(r.Context(), accountID, userID, func(role *roledata.Role) error {
		var state map[string]any
		if err := json.Unmarshal([]byte(role.String(dailyMiscStateKey)), &state); err != nil {
			return err
		}
		if state == nil {
			state = map[string]any{}
		}
		login, _ := state["login"].(map[string]any)
		if login == nil {
			login = map[string]any{}
		}
		login["last"] = ""
		login["got"] = 0
		days, _ := login["days"].(map[string]any)
		if days == nil {
			days = map[string]any{}
		}
		days[today] = 0
		login["days"] = days
		state["login"] = login
		raw, err := json.Marshal(state)
		if err != nil {
			return err
		}
		role.SetString(dailyMiscStateKey, string(raw))
		return nil
	})
	if err != nil {
		m.log.Error("clearing login yuanbao cache", "err", err)
		m.resp.Business(w, r, payload(1, "删除失败"))
		return
	}
	m.resp.Business(w, r, payload(0, ""))
}

// resolveRole 解析当前角色; 失败时已写好响应。
func (m *Module) resolveRole(w http.ResponseWriter, r *http.Request) (string, int64, *roledata.Role, bool) {
	accountID := officialapi.AccountID(r)
	userID := officialapi.UserID(r)
	if userID <= 0 {
		userID, _ = m.store.ActiveRole(r.Context(), accountID)
	}
	if userID <= 0 {
		m.resp.Business(w, r, payload(552, "用户不存在"))
		return "", 0, nil, false
	}
	role, err := m.roles.Load(r.Context(), accountID, userID)
	if err != nil {
		if errors.Is(err, roledata.ErrNotFound) {
			// 角色行存在但还没上传存档 (create_role 后): 回存档失败,
			// 只有 userid 根本不属于本账号时才回 552。
			_, ownerErr := m.store.RoleAccount(r.Context(), userID)
			switch {
			case errors.Is(ownerErr, ErrRoleNotFound):
				m.resp.Business(w, r, payload(552, "用户不存在"))
			case ownerErr != nil:
				m.log.Error("querying role owner", "err", ownerErr)
				m.resp.Business(w, r, payload(1, "获取存档失败"))
			default:
				m.resp.Business(w, r, payload(1, "获取存档失败"))
			}
			return "", 0, nil, false
		}
		m.log.Error("loading role", "err", err)
		m.resp.Business(w, r, payload(1, "获取存档失败"))
		return "", 0, nil, false
	}
	return accountID, userID, role, true
}

func (m *Module) respondData(w http.ResponseWriter, r *http.Request, data any) {
	m.resp.Business(w, r, map[string]any{
		"errcode": 0,
		"data":    data,
		"rand_t":  officialapi.RandT(),
	})
}

func (m *Module) decodeObject(r *http.Request) (map[string]any, error) {
	plain, err := m.resp.Decode(r)
	if err != nil {
		return nil, err
	}
	if len(strings.TrimSpace(string(plain))) == 0 {
		return map[string]any{}, nil
	}
	var body map[string]any
	if err := json.Unmarshal(plain, &body); err != nil {
		return nil, err
	}
	if body == nil {
		body = map[string]any{}
	}
	return body, nil
}

func roleNameChanged(role *roledata.Role) (changed bool, anomaly bool) {
	if role == nil {
		return false, false
	}
	changed, anomaly = nameChanged(role)
	if changed || anomaly {
		return changed, anomaly
	}
	state, err := loadAccountState(role)
	if err != nil {
		return false, true
	}
	return state.Profile.NameChangedAt > 0, false
}

func nameChanged(role *roledata.Role) (changed bool, anomaly bool) {
	switch value := role.Doc["isChangeName"].(type) {
	case bool:
		return value, false
	case string:
		switch strings.ToUpper(strings.TrimSpace(value)) {
		case "Y":
			return true, false
		case "N", "":
			return false, false
		default:
			return false, true
		}
	case nil:
		return false, false
	default:
		return false, true
	}
}

func objectText(value any) (string, bool) {
	switch v := value.(type) {
	case string:
		return strings.TrimSpace(v), true
	case json.Number:
		return v.String(), true
	case float64:
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return "", false
		}
		return strconv.FormatFloat(v, 'f', -1, 64), true
	case int:
		return strconv.Itoa(v), true
	case int64:
		return strconv.FormatInt(v, 10), true
	default:
		return "", false
	}
}

func objectInt(value any) (int64, bool) {
	switch v := value.(type) {
	case json.Number:
		n, err := v.Int64()
		return n, err == nil
	case float64:
		if math.IsNaN(v) || math.IsInf(v, 0) || math.Trunc(v) != v || math.Abs(v) > 1<<53 {
			return 0, false
		}
		return int64(v), true
	case int:
		return int64(v), true
	case int64:
		return v, true
	case string:
		n, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64)
		return n, err == nil
	default:
		return 0, false
	}
}

// sanitizeSession 只保留官方 loginout collections 认的字段; 其余一律丢弃。
func sanitizeSession(obj map[string]any, now int64) (sessionEvent, bool) {
	event := sessionEvent{TS: now}
	for key, dst := range map[string]*string{"no": &event.No, "ai": &event.AI, "si": &event.SI} {
		if text, ok := objectText(obj[key]); ok && text != "" {
			*dst = capText(text, maxSessionText)
		}
	}
	if pi, ok := objectText(obj["pi"]); ok && pi != "" {
		event.PIH = hashToken(pi)
	}
	for key, dst := range map[string]*int64{"bt": &event.BT, "ot": &event.OT, "ct": &event.CT} {
		if n, ok := objectInt(obj[key]); ok {
			*dst = clampTimestamp(n)
		}
	}
	if event.No == "" && event.AI == "" && event.SI == "" && event.PIH == "" &&
		event.BT == 0 && event.OT == 0 && event.CT == 0 {
		return sessionEvent{}, false
	}
	key := event.No + "|" + event.AI + "|" + event.SI + "|" + event.PIH + "|" +
		strconv.FormatInt(event.BT, 10) + "|" + strconv.FormatInt(event.OT, 10) + "|" +
		strconv.FormatInt(event.CT, 10)
	event.Key = hashToken(key)
	return event, true
}

func clampTimestamp(value int64) int64 {
	const maxTimestamp = int64(10_000_000_000_000) // 毫秒级上限, 约公元 2286 年
	if value < 0 || value > maxTimestamp {
		return 0
	}
	return value
}

// sanitizeAttrLogs 把 logs 摊平成有界明细: 最多 200 条路径、每条 20 条、
// 总计 500 条; 额外字段只保留短标量。
func sanitizeAttrLogs(logs map[string]any) []attrEntry {
	entries := make([]attrEntry, 0, len(logs))
	paths := 0
	for path, raw := range logs {
		if paths >= maxAttrPaths || len(entries) >= maxAttrEntries {
			break
		}
		items, ok := raw.([]any)
		if !ok {
			continue
		}
		paths++
		kept := 0
		for _, item := range items {
			if kept >= maxAttrEntriesPerPath || len(entries) >= maxAttrEntries {
				break
			}
			obj, ok := item.(map[string]any)
			if !ok {
				continue
			}
			entry := attrEntry{Path: capText(strings.TrimSpace(path), maxAttrText)}
			if n, ok := objectInt(obj["startTime"]); ok {
				entry.Start = clampTimestamp(n)
			}
			if n, ok := objectInt(obj["finishTime"]); ok {
				entry.Finish = clampTimestamp(n)
			}
			if n, ok := objectInt(obj["value"]); ok {
				entry.Value = n
			}
			entry.Extra = sanitizeAttrExtra(obj)
			entries = append(entries, entry)
			kept++
		}
	}
	return entries
}

func sanitizeAttrExtra(obj map[string]any) map[string]any {
	extra := map[string]any{}
	for key, value := range obj {
		if key == "startTime" || key == "finishTime" || key == "value" {
			continue
		}
		if len(extra) >= maxAttrExtraKeys {
			break
		}
		key = capText(strings.TrimSpace(key), 32)
		if key == "" {
			continue
		}
		switch v := value.(type) {
		case string:
			if v == "" {
				continue
			}
			extra[key] = capText(v, maxAttrExtraText)
		case bool:
			extra[key] = v
		case float64:
			if math.IsNaN(v) || math.IsInf(v, 0) {
				continue
			}
			extra[key] = v
		case json.Number:
			extra[key] = v
		default:
			continue
		}
	}
	if len(extra) == 0 {
		return nil
	}
	return extra
}

func randomLogVersion() string {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return fmt.Sprintf("%x", time.Now().UnixNano())
	}
	return hex.EncodeToString(buf)
}
