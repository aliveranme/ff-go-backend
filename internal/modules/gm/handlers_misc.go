package gm

import (
	"fmt"
	"net/http"
	"strings"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
)

// handleExchangeGoods 实现 ShopController::testExchangeGoods:
// {itemId, num} → 背包物品 +num。forge_all/refine_all/sectbuild_max 是
// 客户端 GM 面板的一键整套扩展 id。
func (m *Module) handleExchangeGoods(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.failErr(w, r, err)
		return
	}
	itemID := stringParam(body, "itemId")
	num, present, err := intParam(body, "num", "number")
	if err != nil {
		m.failErr(w, r, err)
		return
	}
	if itemID == "" || !present {
		m.fail(w, r, 1, "参数错误")
		return
	}
	if num < 1 {
		num = 1
	}
	account := officialAccount(r)
	userID := officialUser(r)

	switch itemID {
	case "forge_all", "refine_all":
		ids := forgeMaterialIDs
		if itemID == "refine_all" {
			ids = refineMaterialIDs
		}
		err = m.service.update(r.Context(), account, userID, func(role *roledata.Role) error {
			for _, id := range ids {
				role.AddItem(id, 99)
			}
			return nil
		})
		if err != nil {
			m.failErr(w, r, err)
			return
		}
		m.ok(w, r, map[string]any{"granted": len(ids), "num": int64(99)})
		return
	case "sectbuild_max":
		var buildings int
		err = m.service.update(r.Context(), account, userID, func(role *roledata.Role) error {
			teacher, err := teacherDocument(role)
			if err != nil {
				return err
			}
			builds, ok := teacher["builds"].(map[string]any)
			if !ok || builds == nil {
				builds = map[string]any{}
				teacher["builds"] = builds
			}
			for _, raw := range builds {
				build, ok := raw.(map[string]any)
				if !ok {
					continue
				}
				build["exp"] = fistPointMax
				build["lv"] = int64(10)
				buildings++
			}
			teacher["diligent"] = fistPointMax
			teacher["featscount"] = fistPointMax
			return saveTeacherDocument(role, teacher)
		})
		if err != nil {
			m.failErr(w, r, err)
			return
		}
		m.ok(w, r, map[string]any{"buildings": buildings})
		return
	}

	if m.service.economy != nil {
		item, err := m.service.economy.AddItem(r.Context(), account, userID, itemID, num)
		if err != nil {
			m.failErr(w, r, err)
			return
		}
		m.ok(w, r, map[string]any{"itemId": item.ItemID, "count": item.Count, "num": item.Count})
		return
	}
	var count int64
	err = m.service.update(r.Context(), account, userID, func(role *roledata.Role) error {
		role.AddItem(itemID, num)
		count = role.ItemCount(itemID)
		return nil
	})
	if err != nil {
		m.failErr(w, r, err)
		return
	}
	m.ok(w, r, map[string]any{"itemId": itemID, "count": count, "num": count})
}

// handleOtherSkill 实现 DreamController::testAddDreamSkill:
// 只改梦境人物的技能池, 不动主角色技能。
func (m *Module) handleOtherSkill(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.failErr(w, r, err)
		return
	}
	skill := stringParam(body, "skill", "skillId")
	if skill == "" {
		m.fail(w, r, 1, "缺少 skill")
		return
	}
	account := officialAccount(r)
	userID := officialUser(r)
	err = m.service.update(r.Context(), account, userID, func(role *roledata.Role) error {
		dream, ok := role.Doc[dreamWorldKey].(map[string]any)
		if !ok || dream == nil {
			dream = map[string]any{}
			role.Doc[dreamWorldKey] = dream
		}
		attr := mapField(dream, "roleAttr")
		skills := mapField(attr, "skills")
		if _, exists := skills[skill]; !exists {
			skills[skill] = int64(1)
		}
		return nil
	})
	if err != nil {
		m.failErr(w, r, err)
		return
	}
	m.ok(w, r, map[string]any{"skill": skill})
}

// handleReceiveAnniversary 实现 AnniversaryController::testReceiveReward/{date}:
// 记录指定日期为"已充值"测试日 (官方写周年充值日期账)。
func (m *Module) handleReceiveAnniversary(w http.ResponseWriter, r *http.Request) {
	date := pathValue(r, "date")
	if date == "" {
		m.fail(w, r, 1, "缺少日期")
		return
	}
	account := officialAccount(r)
	userID := officialUser(r)
	var dates []any
	err := m.service.update(r.Context(), account, userID, func(role *roledata.Role) error {
		ann, ok := role.Doc[gmAnniversaryKey].(map[string]any)
		if !ok || ann == nil {
			ann = map[string]any{}
			role.Doc[gmAnniversaryKey] = ann
		}
		list, _ := ann["pay_dates"].([]any)
		found := false
		for _, entry := range list {
			if text, _ := stringValue(entry); text == date {
				found = true
				break
			}
		}
		if !found {
			list = append(list, date)
		}
		ann["pay_dates"] = list
		dates = list
		return nil
	})
	if err != nil {
		m.failErr(w, r, err)
		return
	}
	m.ok(w, r, map[string]any{"date": date, "dates": dates})
}

// handleResetMyReward 实现 DuanwuController::testResetReward:
// 把龙舟奖励领取记录重置。Go 的真实账在 _festivalState.boat。
func (m *Module) handleResetMyReward(w http.ResponseWriter, r *http.Request) {
	account := officialAccount(r)
	userID := officialUser(r)
	var cleared int
	err := m.service.update(r.Context(), account, userID, func(role *roledata.Role) error {
		state, err := stateDocument(role, festivalKey)
		if err != nil {
			return err
		}
		if boat, ok := state["boat"].(map[string]any); ok {
			cleared = len(boat)
		}
		state["boat"] = map[string]any{}
		return storeStateDocument(role, festivalKey, state)
	})
	if err != nil {
		m.failErr(w, r, err)
		return
	}
	m.ok(w, r, map[string]any{"cleared": cleared})
}

// handleSetMeridianTalentPage 实现 TestController::testSetMeridianTalentPage:
// num 页天赋页 → 角色档 m_meridianImprintings.mPageList。
func (m *Module) handleSetMeridianTalentPage(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.failErr(w, r, err)
		return
	}
	num, present, err := intParam(body, "num")
	if err != nil {
		m.failErr(w, r, err)
		return
	}
	if !present || num <= 0 {
		m.fail(w, r, 1, "参数异常")
		return
	}
	account := officialAccount(r)
	userID := officialUser(r)
	err = m.service.update(r.Context(), account, userID, func(role *roledata.Role) error {
		imprintings, ok := role.Doc["m_meridianImprintings"].(map[string]any)
		if !ok || imprintings == nil {
			imprintings = map[string]any{
				"_MERIDATACOVERTVER_": int64(1),
				"mCurrPage":           int64(1),
				"mImprintingMap":      map[string]any{},
				"_rev":                int64(0),
			}
			role.Doc["m_meridianImprintings"] = imprintings
		}
		pages, ok := imprintings["mPageList"].(map[string]any)
		if !ok || pages == nil {
			pages = map[string]any{}
			imprintings["mPageList"] = pages
		}
		for i := int64(1); i <= num; i++ {
			key := fmt.Sprintf("%d", i)
			if _, exists := pages[key]; !exists {
				pages[key] = []any{}
			}
		}
		revision, _ := toInt64(imprintings["_rev"])
		imprintings["_rev"] = revision + 1
		return nil
	})
	if err != nil {
		m.failErr(w, r, err)
		return
	}
	m.ok(w, r, map[string]any{"num": num, "talentPage": num})
}

// handleSpendPlan 实现 CommonController::testSpendPlan/{action}/{type}[/{val}].
func (m *Module) handleSpendPlan(w http.ResponseWriter, r *http.Request) {
	action := pathValue(r, "action")
	planType := pathValue(r, "type")
	if action == "" || planType == "" {
		m.fail(w, r, 1, "参数异常")
		return
	}
	value := int64(0)
	valuePresent := false
	if raw := pathValue(r, "val"); raw != "" {
		parsed, ok := toInt64(raw)
		if !ok {
			m.fail(w, r, 1, "参数异常")
			return
		}
		value, valuePresent = parsed, true
	}
	if action == "add" && !valuePresent {
		m.fail(w, r, 1, "参数异常")
		return
	}
	account := officialAccount(r)
	userID := officialUser(r)
	var spent int64
	err := m.service.update(r.Context(), account, userID, func(role *roledata.Role) error {
		state, err := stateDocument(role, festivalKey)
		if err != nil {
			return err
		}
		totalSpend, ok := state["total_spend"].(map[string]any)
		if !ok || totalSpend == nil {
			totalSpend = map[string]any{}
			state["total_spend"] = totalSpend
		}
		switch planType {
		case "reset":
			for key := range totalSpend {
				delete(totalSpend, key)
			}
		case "add":
			current, _ := toInt64(totalSpend["spent"])
			totalSpend["spent"] = current + value
			ybconsume := mapField(state, "ybconsume")
			ybSpent, _ := toInt64(ybconsume["spent"])
			ybconsume["spent"] = ybSpent + value
		case "newpay":
			key := "daily_" + m.service.today()
			current, _ := toInt64(totalSpend[key])
			totalSpend[key] = current + value
		default:
			return fmt.Errorf("%w: 未知 type=%s", errBadRequest, planType)
		}
		spent, _ = toInt64(totalSpend["spent"])
		return storeStateDocument(role, festivalKey, state)
	})
	if err != nil {
		m.failErr(w, r, err)
		return
	}
	m.ok(w, r, map[string]any{"action": action, "type": planType, "spent": spent})
}

// handleWish 实现 WishController::testWish/{type}. 本仓库没有官方祈福 Redis
// 账本 (social 的七夕祈福是另一套), 1..5 只记调试清理标记; 6/7 重置累充计划。
func (m *Module) handleWish(w http.ResponseWriter, r *http.Request) {
	wishType, err := pathInt(r, "type")
	if err != nil {
		m.fail(w, r, 1, "参数异常")
		return
	}
	account := officialAccount(r)
	userID := officialUser(r)
	if wishType >= 1 && wishType <= 5 {
		var cleared []any
		err = m.service.update(r.Context(), account, userID, func(role *roledata.Role) error {
			wish, ok := role.Doc[gmWishKey].(map[string]any)
			if !ok || wish == nil {
				wish = map[string]any{}
				role.Doc[gmWishKey] = wish
			}
			list, _ := wish["cleared_types"].([]any)
			found := false
			for _, entry := range list {
				if number, _ := toInt64(entry); number == wishType {
					found = true
					break
				}
			}
			if !found {
				list = append(list, wishType)
			}
			wish["cleared_types"] = list
			cleared = list
			return nil
		})
		if err != nil {
			m.failErr(w, r, err)
			return
		}
		m.ok(w, r, map[string]any{"type": wishType, "cleared": cleared})
		return
	}
	if wishType == 6 || wishType == 7 {
		err = m.service.update(r.Context(), account, userID, func(role *roledata.Role) error {
			state, err := stateDocument(role, festivalKey)
			if err != nil {
				return err
			}
			state["total_spend"] = map[string]any{}
			if wishType == 6 {
				state["ybconsume"] = map[string]any{"spent": int64(0)}
			}
			return storeStateDocument(role, festivalKey, state)
		})
		if err != nil {
			m.failErr(w, r, err)
			return
		}
		m.ok(w, r, map[string]any{"type": wishType})
		return
	}
	err = m.service.update(r.Context(), account, userID, func(role *roledata.Role) error {
		wish, ok := role.Doc[gmWishKey].(map[string]any)
		if !ok || wish == nil {
			wish = map[string]any{}
			role.Doc[gmWishKey] = wish
		}
		wish["last_type"] = wishType
		return nil
	})
	if err != nil {
		m.failErr(w, r, err)
		return
	}
	m.ok(w, r, map[string]any{"type": wishType})
}

// handleYueka 开通/顺延月卡 30 天 (extension; shop 读同一 privilege 字段)。
func (m *Module) handleYueka(w http.ResponseWriter, r *http.Request) {
	expiry, err := m.grantYueka(r.Context(), officialAccount(r), officialUser(r), 30)
	if err != nil {
		m.failErr(w, r, err)
		return
	}
	m.ok(w, r, map[string]any{"yuekaExpiredTime": expiry, "privilegeExpiredTime": expiry})
}

// handleDeleteInitialMeirongwan 实现 UserController::testDeleteInitialMeirongwan:
// 清掉美容丸/消耗品的使用限制标记。
func (m *Module) handleDeleteInitialMeirongwan(w http.ResponseWriter, r *http.Request) {
	account := officialAccount(r)
	userID := officialUser(r)
	changed := 0
	err := m.service.update(r.Context(), account, userID, func(role *roledata.Role) error {
		for _, box := range []string{"_flags", "_dayFlags"} {
			flags, ok := role.Doc[box].(map[string]any)
			if !ok {
				continue
			}
			for key := range flags {
				if containsAny(key, "商城物品使用限制", "经验潜能次数", "药品使用时间", "限制消耗品服用时间") {
					delete(flags, key)
					changed++
				}
			}
		}
		return nil
	})
	if err != nil {
		m.failErr(w, r, err)
		return
	}
	m.ok(w, r, map[string]any{"changed": changed})
}

func containsAny(value string, needles ...string) bool {
	for _, needle := range needles {
		if strings.Contains(value, needle) {
			return true
		}
	}
	return false
}

// handleDeleteAllUIThemes 实现 TestController::testDeleteAllUiThemes:
// 删除非默认主题并恢复默认主题。
func (m *Module) handleDeleteAllUIThemes(w http.ResponseWriter, r *http.Request) {
	account := officialAccount(r)
	userID := officialUser(r)
	err := m.service.update(r.Context(), account, userID, func(role *roledata.Role) error {
		role.Doc["uiThemes"] = []any{}
		role.Doc["usedUiId"] = "default"
		return nil
	})
	if err != nil {
		m.failErr(w, r, err)
		return
	}
	if m.service.themeReset != nil {
		if err := m.service.themeReset(r.Context(), account); err != nil {
			m.log.Warn("resetting ui themes", "err", err)
		}
	}
	m.ok(w, r, nil)
}

// handleDeleteFondDreamRole 实现 DreamController::deleteFondDreamRole。
func (m *Module) handleDeleteFondDreamRole(w http.ResponseWriter, r *http.Request) {
	account := officialAccount(r)
	userID := officialUser(r)
	err := m.service.update(r.Context(), account, userID, func(role *roledata.Role) error {
		dream, ok := role.Doc[dreamWorldKey].(map[string]any)
		if !ok || dream == nil {
			dream = map[string]any{}
			role.Doc[dreamWorldKey] = dream
		}
		dream["fondRoleAttr"] = map[string]any{}
		dream["floor"] = int64(0)
		dream["pijuan"] = int64(0)
		delete(dream, "fondRunning")
		return nil
	})
	if err != nil {
		m.failErr(w, r, err)
		return
	}
	m.ok(w, r, nil)
}

// handleResetDailyRecord 实现 CommonController::resetDailyRecord/{type};
// 官方只有 type=1 (每日孝敬师傅次数)。
func (m *Module) handleResetDailyRecord(w http.ResponseWriter, r *http.Request) {
	recordType, err := pathInt(r, "type")
	if err != nil {
		m.fail(w, r, 1, "参数异常")
		return
	}
	if recordType != 1 {
		m.fail(w, r, 1, "错误的重置类型")
		return
	}
	account := officialAccount(r)
	userID := officialUser(r)
	err = m.service.update(r.Context(), account, userID, func(role *roledata.Role) error {
		daily, ok := role.Doc[gmDailyKey].(map[string]any)
		if !ok || daily == nil {
			daily = map[string]any{}
			role.Doc[gmDailyKey] = daily
		}
		daily["respect"] = map[string]any{"times": int64(0), "point": int64(0)}
		return nil
	})
	if err != nil {
		m.failErr(w, r, err)
		return
	}
	m.ok(w, r, nil)
}

// handleCrontabCountZhengji: 本仓库政绩即时累计, 没有周结算队列。
func (m *Module) handleCrontabCountZhengji(w http.ResponseWriter, r *http.Request) {
	role, err := m.service.load(r.Context(), officialAccount(r), officialUser(r))
	if err != nil {
		m.failErr(w, r, err)
		return
	}
	official, _ := role.Doc[gmOfficialKey].(map[string]any)
	zhengji, _ := toInt64(official["zhengji"])
	m.ok(w, r, map[string]any{"zhengji": zhengji})
}

// handleCrontabGenExamReward: 科举奖励即时领取, 没有先生成奖励单的账。
func (m *Module) handleCrontabGenExamReward(w http.ResponseWriter, r *http.Request) {
	m.ok(w, r, map[string]any{"id": pathValue(r, "type")})
}

// ---- 科举 / 官职清理 ----

func clearExamRole(role *roledata.Role, all bool) {
	if value, _ := toInt64(role.Doc["officialType"]); value != 0 {
		role.Doc["officialType"] = int64(0)
	}
	if achievement, ok := role.Doc["officialAchievement"].(map[string]any); ok && len(achievement) > 0 {
		role.Doc["officialAchievement"] = map[string]any{}
	}
	if flags, ok := role.Doc["_timeLimitFlags"].(map[string]any); ok {
		for key := range flags {
			if containsAny(key, "乡试", "省试", "殿试", "科举") {
				delete(flags, key)
			}
		}
	}
	exam, ok := role.Doc[gmExamKey].(map[string]any)
	if !ok || exam == nil {
		exam = map[string]any{}
		role.Doc[gmExamKey] = exam
	}
	if all {
		for key := range exam {
			delete(exam, key)
		}
	} else {
		delete(exam, "score")
		delete(exam, "rank")
	}
}

func (m *Module) handleDeleteAllData(w http.ResponseWriter, r *http.Request) {
	account := officialAccount(r)
	userID := officialUser(r)
	err := m.service.update(r.Context(), account, userID, func(role *roledata.Role) error {
		clearExamRole(role, true)
		daily, ok := role.Doc[gmDailyKey].(map[string]any)
		if !ok || daily == nil {
			daily = map[string]any{}
			role.Doc[gmDailyKey] = daily
		}
		daily["exam"] = map[string]any{}
		return nil
	})
	if err != nil {
		m.failErr(w, r, err)
		return
	}
	m.ok(w, r, nil)
}

func (m *Module) handleDeleteUserPoint(w http.ResponseWriter, r *http.Request) {
	account := officialAccount(r)
	userID := officialUser(r)
	err := m.service.update(r.Context(), account, userID, func(role *roledata.Role) error {
		clearExamRole(role, false)
		return nil
	})
	if err != nil {
		m.failErr(w, r, err)
		return
	}
	m.ok(w, r, nil)
}

func (m *Module) handleDeleteUserPointRank(w http.ResponseWriter, r *http.Request) {
	account := officialAccount(r)
	userID := officialUser(r)
	err := m.service.update(r.Context(), account, userID, func(role *roledata.Role) error {
		exam, ok := role.Doc[gmExamKey].(map[string]any)
		if !ok || exam == nil {
			exam = map[string]any{}
			role.Doc[gmExamKey] = exam
		}
		delete(exam, "rank")
		return nil
	})
	if err != nil {
		m.failErr(w, r, err)
		return
	}
	m.ok(w, r, nil)
}

func (m *Module) handleDeleteCiguanRedis(w http.ResponseWriter, r *http.Request) {
	account := officialAccount(r)
	userID := officialUser(r)
	err := m.service.update(r.Context(), account, userID, func(role *roledata.Role) error {
		exam, ok := role.Doc[gmExamKey].(map[string]any)
		if !ok || exam == nil {
			exam = map[string]any{}
			role.Doc[gmExamKey] = exam
		}
		delete(exam, "ciguanUntil")
		if official, ok := role.Doc[gmOfficialKey].(map[string]any); ok {
			delete(official, "ciguanUntil")
		}
		return nil
	})
	if err != nil {
		m.failErr(w, r, err)
		return
	}
	m.ok(w, r, nil)
}

// handleModifyQixiCtime 实现 CountController::modifyTime（测试路由）。
//
// 官方向管理库 tbl_count_details 回拨 ctime；本服没有该管理库，等价数据
// 为空，因此校验参数后按官方空结果返回成功，不伪造计数。
func (m *Module) handleModifyQixiCtime(w http.ResponseWriter, r *http.Request) {
	if _, err := pathInt(r, "num"); err != nil {
		m.fail(w, r, 1, "参数有误")
		return
	}
	if officialAccount(r) == "" || officialUser(r) == 0 {
		m.fail(w, r, 1, "参数有误")
		return
	}
	m.ok(w, r, map[string]any{"errcode": 0, "errmsg": "修改成功"})
}
