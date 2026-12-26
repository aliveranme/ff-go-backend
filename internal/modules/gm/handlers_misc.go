package gm

import (
	"fmt"
	"net/http"
	"strings"
	"time"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
)

// maxGMItemGrant 是 GM 单次物品增减的合理上限, 防止误输入/溢出把存档撑爆。
const maxGMItemGrant int64 = 1_000_000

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
	if num == 0 {
		m.fail(w, r, 1, "数量不能为 0")
		return
	}
	if num > maxGMItemGrant || num < -maxGMItemGrant {
		m.fail(w, r, 1, fmt.Sprintf("数量超出合理范围（±%d）", maxGMItemGrant))
		return
	}
	account := officialAccount(r)
	userID := officialUser(r)

	switch itemID {
	case "forge_all", "refine_all":
		if num < 1 {
			m.fail(w, r, 1, "一键材料只支持正数数量")
			return
		}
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
		if num < 1 {
			m.fail(w, r, 1, "一键师门建设只支持正数数量")
			return
		}
		buildings, maxSgb, err := m.service.sectBuildMax(r.Context(), account, userID)
		if err != nil {
			m.failErr(w, r, err)
			return
		}
		m.ok(w, r, map[string]any{"buildings": buildings, "maxSgbpoint": maxSgb})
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
		if num < 0 {
			left, err := role.SpendItem(itemID, -num)
			if err != nil {
				return err
			}
			count = left
			return nil
		}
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
// 官方写 tbl_dream_reward(userid, skill, itype=5)。本服对应真账:
//   - _dreamworld.owned_skills (dreamworld 模块的 tbl_dream_reward 等价账);
//   - _mapshop.dream.skills (get_dream_reward_skill 读取的"丢失武学"清单)。
// 只写梦境域账本, 不动主角色武学。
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
		state, err := stateDocument(role, dreamWorldKey)
		if err != nil {
			return err
		}
		if _, exists := state["version"]; !exists {
			state["version"] = int64(1)
		}
		mapField(state, "owned_skills")[skill] = int64(1)
		if err := storeStateDocument(role, dreamWorldKey, state); err != nil {
			return err
		}
		mapshop, err := stateDocument(role, mapshopKey)
		if err != nil {
			return err
		}
		dream := mapField(mapshop, "dream")
		skills, _ := dream["skills"].([]any)
		found := false
		for _, entry := range skills {
			if existing, ok := entry.(string); ok && existing == skill {
				found = true
				break
			}
		}
		if !found {
			skills = append(skills, skill)
		}
		dream["skills"] = skills
		return storeStateDocument(role, mapshopKey, mapshop)
	})
	if err != nil {
		m.failErr(w, r, err)
		return
	}
	m.ok(w, r, map[string]any{"skill": skill})
}

// handleReceiveAnniversary 实现 AnniversaryController::testReceiveReward/{date}。
//
// 官方这个测试口只把"充值特惠"活动的指定日期从 0 置 1 (Redis 哈希);
// 本服的十载共此约按登录累计天数/等级解锁, 没有充值日期账本。为避免写
// 调试影子键或伪造成功, 这里明确返回未支持。
func (m *Module) handleReceiveAnniversary(w http.ResponseWriter, r *http.Request) {
	date := pathValue(r, "date")
	if date == "" {
		m.fail(w, r, 1, "缺少日期")
		return
	}
	m.fail(w, r, 1, "本服周年活动按登录天数发放，没有充值日期账本")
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

// yuanbaoPlanTiers 是官方 YuanbaoPlan::testForYuanbapPlan 直接替换消耗额的档位。
var yuanbaoPlanTiers = map[int64]struct{}{
	100: {}, 500: {}, 900: {}, 1500: {}, 2400: {}, 3200: {}, 6000: {}, 10000: {},
}

// handleWish 实现 WishController::testWish/{type}。
//
// 官方 1..5 清祈福/祝福/应缘记录, 其他 type 走元宝计划测试。Go 的祈福账本
// 在 _social.wishes, 应缘记录在 _dailyMiscState.roommate, 元宝计划在
// _festivalState.plan / ybconsume; 1/2 对应的每日次数限制本服没有, 等价于
// 无需清理。不再写 _gmWish 调试键。
func (m *Module) handleWish(w http.ResponseWriter, r *http.Request) {
	wishType, err := pathInt(r, "type")
	if err != nil || wishType <= 0 {
		m.fail(w, r, 1, "参数异常")
		return
	}
	account := officialAccount(r)
	userID := officialUser(r)
	if wishType == 1 || wishType == 2 {
		// 官方清 Redis 每日祈福/祝福次数; 本服 social 没有每日次数上限。
		m.ok(w, r, map[string]any{"type": wishType, "cleared": int64(0), "no_daily_limit": true})
		return
	}
	if wishType >= 3 && wishType <= 5 {
		var cleared int64
		err = m.service.update(r.Context(), account, userID, func(role *roledata.Role) error {
			switch wishType {
			case 3:
				social, err := objectDocument(role, socialKey)
				if err != nil {
					return err
				}
				wishes, _ := social["wishes"].([]any)
				for _, raw := range wishes {
					wish, ok := raw.(map[string]any)
					if !ok {
						continue
					}
					if users, ok := wish["wished_users"].([]any); ok && len(users) > 0 {
						cleared++
					}
					wish["wished_users"] = []any{}
				}
				return storeObjectDocument(role, socialKey, social)
			case 4:
				daily, err := stateDocument(role, dailyMiscKey)
				if err != nil {
					return err
				}
				if list, ok := daily["roommate"].([]any); ok {
					cleared = int64(len(list))
				}
				daily["roommate"] = []any{}
				return storeStateDocument(role, dailyMiscKey, daily)
			default: // 5: 清该角色所有祈福数据
				social, err := objectDocument(role, socialKey)
				if err != nil {
					return err
				}
				if wishes, ok := social["wishes"].([]any); ok {
					cleared = int64(len(wishes))
				}
				social["wishes"] = []any{}
				if err := storeObjectDocument(role, socialKey, social); err != nil {
					return err
				}
				daily, err := stateDocument(role, dailyMiscKey)
				if err != nil {
					return err
				}
				daily["roommate"] = []any{}
				if err := storeStateDocument(role, dailyMiscKey, daily); err != nil {
					return err
				}
				mapshop, err := stateDocument(role, mapshopKey)
				if err != nil {
					return err
				}
				if seventh, ok := mapshop["seventh"].(map[string]any); ok {
					delete(seventh, "open_mark")
					if err := storeStateDocument(role, mapshopKey, mapshop); err != nil {
						return err
					}
				}
				return nil
			}
		})
		if err != nil {
			m.failErr(w, r, err)
			return
		}
		m.ok(w, r, map[string]any{"type": wishType, "cleared": cleared})
		return
	}
	err = m.service.update(r.Context(), account, userID, func(role *roledata.Role) error {
		state, err := stateDocument(role, festivalKey)
		if err != nil {
			return err
		}
		_, isTier := yuanbaoPlanTiers[wishType]
		switch {
		case wishType == 6:
			// 重置全部档次与消耗额。
			state["plan"] = map[string]any{}
			state["ybconsume"] = map[string]any{"got": map[string]any{}, "spent": int64(0)}
		case wishType == 7:
			// 只清领取状态, 已消耗元宝保留。
			state["plan"] = map[string]any{}
			mapField(state, "ybconsume")["got"] = map[string]any{}
		case isTier:
			mapField(state, "ybconsume")["spent"] = wishType
		default:
			ybconsume := mapField(state, "ybconsume")
			current, _ := toInt64(ybconsume["spent"])
			ybconsume["spent"] = current + wishType
		}
		return storeStateDocument(role, festivalKey, state)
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

// handleDeleteFondDreamRole 实现 DreamController::deleteFondDreamRole:
// 官方只删「昨天 00:00 之后创建、type=2、status=4」的南柯对局。本服对应
// _dreamworld.fond; 只有 status=4 且 created_at 在昨天 00:00 之后才清空。
func (m *Module) handleDeleteFondDreamRole(w http.ResponseWriter, r *http.Request) {
	account := officialAccount(r)
	userID := officialUser(r)
	deleted := false
	err := m.service.update(r.Context(), account, userID, func(role *roledata.Role) error {
		state, err := stateDocument(role, dreamWorldKey)
		if err != nil {
			return err
		}
		fond, ok := state["fond"].(map[string]any)
		if !ok || len(fond) == 0 {
			return nil
		}
		status, _ := toInt64(fond["status"])
		created, _ := toInt64(fond["created_at"])
		now := m.service.nowTime()
		dayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
		threshold := dayStart.AddDate(0, 0, -1).Unix()
		if status != 4 || created < threshold {
			return nil
		}
		delete(state, "fond")
		deleted = true
		return storeStateDocument(role, dreamWorldKey, state)
	})
	if err != nil {
		m.failErr(w, r, err)
		return
	}
	m.ok(w, r, map[string]any{"deleted": deleted})
}

// handleResetDailyRecord 实现 CommonController::resetDailyRecord/{type};
// 官方只有 type=1 (每日孝敬师傅次数), 真实账在 _dailyMiscState.respect。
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
		daily, err := stateDocument(role, dailyMiscKey)
		if err != nil {
			return err
		}
		daily["respect"] = map[string]any{"times": int64(0), "point": int64(0)}
		delete(role.Doc, legacyGMDailyKey)
		return storeStateDocument(role, dailyMiscKey, daily)
	})
	if err != nil {
		m.failErr(w, r, err)
		return
	}
	m.ok(w, r, nil)
}

// handleCrontabCountZhengji: 本仓库政绩即时累计, 没有周结算队列;
// 返回真实政绩 (officialAchievement / _misc.official.zhengji)。
func (m *Module) handleCrontabCountZhengji(w http.ResponseWriter, r *http.Request) {
	role, err := m.service.load(r.Context(), officialAccount(r), officialUser(r))
	if err != nil {
		m.failErr(w, r, err)
		return
	}
	zhengji := role.Int("officialAchievement")
	if zhengji <= 0 {
		misc, err := objectDocument(role, miscKey)
		if err != nil {
			m.failErr(w, r, err)
			return
		}
		if official, ok := misc["official"].(map[string]any); ok {
			zhengji, _ = toInt64(official["zhengji"])
		}
	}
	m.ok(w, r, map[string]any{"zhengji": zhengji})
}

// handleCrontabGenExamReward: 科举奖励即时领取, 没有先生成奖励单的账。
func (m *Module) handleCrontabGenExamReward(w http.ResponseWriter, r *http.Request) {
	m.ok(w, r, map[string]any{"id": pathValue(r, "type")})
}

// ---- 科举 / 官职清理 ----

// clearMiscOfficial 清空 _misc.official 的官职/政绩镜像 (miscsystems 在
// 角色档 official* 为 0 时会回退读这份账, 必须同步清)。
func clearMiscOfficial(role *roledata.Role, clearCiguan bool) error {
	if role == nil {
		return nil
	}
	if _, exists := role.Doc[miscKey]; !exists {
		return nil
	}
	misc, err := objectDocument(role, miscKey)
	if err != nil {
		return err
	}
	official, ok := misc["official"].(map[string]any)
	if !ok || official == nil {
		return nil
	}
	for _, key := range []string{"guanzhi", "zhengji", "fenluDay", "isNormal"} {
		delete(official, key)
	}
	if clearCiguan {
		delete(official, "ciguanTill")
	}
	return storeObjectDocument(role, miscKey, misc)
}

// clearExamRecords 清空 mapshop 的科举成绩 (官方 tbl_exam_record)。
func clearExamRecords(role *roledata.Role) error {
	if role == nil {
		return nil
	}
	if _, exists := role.Doc[mapshopKey]; !exists {
		return nil
	}
	state, err := stateDocument(role, mapshopKey)
	if err != nil {
		return err
	}
	exam, ok := state["exam"].(map[string]any)
	if !ok || exam == nil {
		return nil
	}
	exam["records"] = map[string]any{}
	return storeStateDocument(role, mapshopKey, state)
}

// clearExamRole 清真实科举/官职账: 角色档 officialType/officialAchievement、
// _timeLimitFlags 的乡试/省试/殿试标记、_misc.official; 同时删除历史影子键。
func clearExamRole(role *roledata.Role, all bool) error {
	role.SetInt("officialType", 0)
	role.SetInt("officialAchievement", 0)
	if flags, ok := role.Doc["_timeLimitFlags"].(map[string]any); ok {
		for key := range flags {
			if containsAny(key, "乡试", "省试", "殿试", "科举") {
				delete(flags, key)
			}
		}
	}
	if err := clearMiscOfficial(role, all); err != nil {
		return err
	}
	delete(role.Doc, legacyGMExamKey)
	delete(role.Doc, legacyGMOfficialKey)
	return nil
}

func (m *Module) handleDeleteAllData(w http.ResponseWriter, r *http.Request) {
	account := officialAccount(r)
	userID := officialUser(r)
	err := m.service.update(r.Context(), account, userID, func(role *roledata.Role) error {
		if err := clearExamRole(role, true); err != nil {
			return err
		}
		if err := clearExamRecords(role); err != nil {
			return err
		}
		daily, err := stateDocument(role, dailyMiscKey)
		if err != nil {
			return err
		}
		daily["exam"] = map[string]any{}
		return storeStateDocument(role, dailyMiscKey, daily)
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
		if err := clearExamRole(role, false); err != nil {
			return err
		}
		return clearExamRecords(role)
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
	cleared := 0
	err := m.service.update(r.Context(), account, userID, func(role *roledata.Role) error {
		state, err := stateDocument(role, mapshopKey)
		if err != nil {
			return err
		}
		exam, ok := state["exam"].(map[string]any)
		if !ok || exam == nil {
			return nil
		}
		records, ok := exam["records"].(map[string]any)
		if !ok || records == nil {
			return nil
		}
		for _, raw := range records {
			record, ok := raw.(map[string]any)
			if !ok {
				continue
			}
			if _, exists := record["rank"]; exists {
				delete(record, "rank")
				cleared++
			}
		}
		delete(role.Doc, legacyGMExamKey)
		return storeStateDocument(role, mapshopKey, state)
	})
	if err != nil {
		m.failErr(w, r, err)
		return
	}
	m.ok(w, r, map[string]any{"cleared": cleared})
}

func (m *Module) handleDeleteCiguanRedis(w http.ResponseWriter, r *http.Request) {
	account := officialAccount(r)
	userID := officialUser(r)
	err := m.service.update(r.Context(), account, userID, func(role *roledata.Role) error {
		if _, exists := role.Doc[miscKey]; exists {
			misc, err := objectDocument(role, miscKey)
			if err != nil {
				return err
			}
			if official, ok := misc["official"].(map[string]any); ok {
				delete(official, "ciguanTill")
				if err := storeObjectDocument(role, miscKey, misc); err != nil {
					return err
				}
			}
		}
		delete(role.Doc, legacyGMExamKey)
		delete(role.Doc, legacyGMOfficialKey)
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
