package miscsystems

import (
	"context"
	"encoding/json"
	"math/rand/v2"
	"strconv"
	"strings"

	"aliveranme.io/ff-go-backend/internal/modules/economy"
	"aliveranme.io/ff-go-backend/internal/modules/roledata"
)

// guanzhiMeiyu 是官方 Exam\GuanYuan::addFenlu 的每日美誉档位：
// exam_conf.guanzhi.guanzhi_reward 的默认值 hanli=5 / shujishi=4 / zhixian=3
// （见官方源码注释与 getGuanzhiName 的 1→hanli、2→shujishi、其余→zhixian）。
// 官方 exam_conf 未归档，不能用 officialChenHao 的称号档位 number(1..4) 冒充美誉；
// 超出 1..3 的未知官职回 0，如实展示而不猜。
// yinpiao 由家园开关决定（homeland switchs==1 时 120/90/70），本包读不到家园
// 开关，统一回 0（doc.go 已列为差异）。
func guanzhiMeiyu(guanzhi int64) int64 {
	switch guanzhi {
	case 1:
		return 5
	case 2:
		return 4
	case 3:
		return 3
	default:
		return 0
	}
}

// UserGuanzhi 实现 get_user_guanzhi。
func (s *Service) UserGuanzhi(ctx context.Context, accountID string, userID int64) (map[string]any, error) {
	role, st, err := s.loadRoleState(ctx, accountID, userID)
	if err != nil {
		return nil, err
	}
	guanzhi, zhengji := officialValues(role, &st)
	normal := st.Official.IsNormal
	if normal == "" {
		normal = "Y"
	}
	if zhengji < 0 {
		normal = "N"
	}
	return map[string]any{
		"guanzhi":   guanzhi,
		"zhengji":   zhengji,
		"is_normal": normal,
	}, nil
}

// UploadZhengji 实现 upload_zhengji：政绩增量累加，官职以上送值为准。
func (s *Service) UploadZhengji(ctx context.Context, accountID string, userID int64, body map[string]any) (map[string]any, error) {
	zhengji, zPresent, err := intParam(body, "zhengji")
	if err != nil || !zPresent {
		return nil, failMessage(1, "请求的参数为空")
	}
	guanzhi, gPresent, err := intParam(body, "guanzhi")
	if err != nil || !gPresent {
		return nil, failMessage(1, "请求的参数为空")
	}
	if guanzhi < 0 {
		guanzhi = 0
	}
	var total int64
	err = s.updateState(ctx, accountID, userID, func(st *state, role *roledata.Role) error {
		baseGuanzhi, baseZhengji := officialValues(role, st)
		if baseGuanzhi == 0 && guanzhi > 0 {
			baseGuanzhi = guanzhi
		}
		total = baseZhengji + zhengji
		st.Official.Guanzhi = baseGuanzhi
		st.Official.Zhengji = total
		if total < 0 {
			st.Official.IsNormal = "N"
		} else {
			st.Official.IsNormal = "Y"
		}
		role.SetInt("officialType", baseGuanzhi)
		role.SetInt("officialAchievement", total)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return map[string]any{"zhengji": total}, nil
}

// DeleteGuanzhi 实现 delete_my_guanzhi：清空官职并记 7 天辞官冷却。
func (s *Service) DeleteGuanzhi(ctx context.Context, accountID string, userID int64) (map[string]any, error) {
	until := s.nowTime().Unix() + 7*86400
	if err := s.updateState(ctx, accountID, userID, func(st *state, role *roledata.Role) error {
		st.Official.Guanzhi = 0
		st.Official.Zhengji = 0
		st.Official.FenluDay = ""
		st.Official.IsNormal = ""
		st.Official.CiGuanTill = until
		role.SetInt("officialType", 0)
		role.SetInt("officialAchievement", 0)
		return nil
	}); err != nil {
		return nil, err
	}
	return map[string]any{}, nil
}

// GuanzhiFenlu 实现 get_guanzhi_fenlu：每日一次美誉俸禄。
func (s *Service) GuanzhiFenlu(ctx context.Context, accountID string, userID int64) (map[string]any, error) {
	role, st, err := s.loadRoleState(ctx, accountID, userID)
	if err != nil {
		return nil, err
	}
	guanzhi, zhengji := officialValues(role, &st)
	if guanzhi <= 0 {
		return nil, failMessage(1, "你还没有官职，不能领取俸禄")
	}
	normal := "Y"
	if zhengji < 0 {
		normal = "N"
	}
	today := s.nowTime().Format(dailyLayout)
	if st.Official.FenluDay == today {
		return map[string]any{
			"guanzhi":   guanzhi,
			"zhengji":   zhengji,
			"is_normal": normal,
			"meiyu":     0,
			"yinpiao":   0,
		}, nil
	}
	meiyu := guanzhiMeiyu(guanzhi)
	if meiyu > 0 {
		if _, err := s.addCurrencies(ctx, accountID, userID,
			[]economy.CurrencyDelta{{Currency: "meiyu", Amount: meiyu}}); err != nil {
			return nil, err
		}
	}
	if err := s.updateState(ctx, accountID, userID, func(st *state, _ *roledata.Role) error {
		st.Official.FenluDay = today
		return nil
	}); err != nil {
		return nil, err
	}
	return map[string]any{
		"guanzhi":   guanzhi,
		"zhengji":   zhengji,
		"is_normal": normal,
		"meiyu":     meiyu,
		"yinpiao":   0,
	}, nil
}

// AddAnniversaryPoints 实现 add_zhounian_jifen。
//
// 官方 zhounianjf_config 存放在后台 Options 表，本包没有这份配置；这里按官方
// 算法保留“每日总上限”语义，缺省日上限 100 点（doc.go 记差异）。
func (s *Service) AddAnniversaryPoints(ctx context.Context, accountID string, userID int64, body map[string]any) (map[string]any, error) {
	addType := stringParam(body, "addType", "type")
	number, present, err := intParam(body, "number")
	if err != nil || !present || addType == "" {
		return nil, failMessage(1, "参数出错")
	}
	if number < 0 {
		number = 0
	}
	granted := int64(0)
	var total int64
	err = s.updateState(ctx, accountID, userID, func(st *state, role *roledata.Role) error {
		remaining := anniversaryDailyLimit - st.Jifen.DayTotal
		if remaining < 0 {
			remaining = 0
		}
		granted = number
		if granted > remaining {
			granted = remaining
		}
		st.Jifen.DayTotal += granted
		st.Jifen.Totals[addType] += granted
		// 官方活动商店/add_currency 读的角色档键是 zhounianqin_jf (钱包注册
		// 币种); 旧实现写 zhounianjf 导致奖励与消费两本账互不可见。
		total = role.Currency("zhounianqin_jf") + granted
		role.SetInt("zhounianqin_jf", total)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"number":       granted,
		"total":        total,
		"total_points": total,
	}, nil
}

const anniversaryDailyLimit int64 = 100

// MartialUpgradeAddCurrency 实现 martial_upgrade_add_currency。
// 官方按 martial_level_task_config 的传承档位发奖；配置缺失，本包按官方
// Python 补充实现固定发 skillUpItem01 ×1，且只发一次（status==2 语义）。
func (s *Service) MartialUpgradeAddCurrency(ctx context.Context, accountID string, userID int64, body map[string]any) (map[string]any, error) {
	kind, present, err := intParam(body, "type")
	if err != nil || !present {
		return nil, failMessage(1, "参数出错")
	}
	if _, cvPresent, err := intParam(body, "currencyVersion"); err != nil || !cvPresent {
		return nil, failMessage(1, "参数出错")
	}
	if kind != 1 {
		return nil, failMessage(1, "参数出错")
	}
	_, st, err := s.loadRoleState(ctx, accountID, userID)
	if err != nil {
		return nil, err
	}
	if st.Martial.Awarded > 0 {
		return nil, failMessage(1, "少侠已领取过奖励，无法再次领取。")
	}
	itemID := "skillUpItem01"
	item := s.content.BreakThrough(itemID)
	if _, err := s.addCurrencies(ctx, accountID, userID,
		[]economy.CurrencyDelta{{Currency: itemID, Amount: 1}}); err != nil {
		return nil, err
	}
	if err := s.updateState(ctx, accountID, userID, func(st *state, _ *roledata.Role) error {
		st.Martial.Awarded = 1
		return nil
	}); err != nil {
		return nil, err
	}
	role, err := s.roles.Load(ctx, accountID, userID)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"reward": []map[string]any{{
			"type": 3,
			"id":   itemID,
			"num":  1,
			"name": item.Name,
		}},
		"currencyVersion": currencyVersion(role),
		"msg":             "",
	}, nil
}

// YouxiaCondition 实现 get_youxia_upgradeCondition。
func (s *Service) YouxiaCondition(ctx context.Context, accountID string, userID int64, body map[string]any) (map[string]any, error) {
	if err := s.requireYouxia(body); err != nil {
		return nil, err
	}
	_, st, err := s.loadRoleState(ctx, accountID, userID)
	if err != nil {
		return nil, err
	}
	next, ok := s.content.NextYouxia(st.Youxia)
	if !ok {
		return nil, failMessage(1, "你已掌握全部技巧，无法再次提升了")
	}
	role, err := s.roles.Load(ctx, accountID, userID)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"id":              next.ID,
		"currencyVersion": currencyVersion(role),
	}, nil
}

// YouxiaUpgrade 实现 youxia_upgrade_condition。
func (s *Service) YouxiaUpgrade(ctx context.Context, accountID string, userID int64, body map[string]any) (map[string]any, error) {
	if err := s.requireYouxia(body); err != nil {
		return nil, err
	}
	_, st, err := s.loadRoleState(ctx, accountID, userID)
	if err != nil {
		return nil, err
	}
	next, ok := s.content.NextYouxia(st.Youxia)
	if !ok {
		return nil, failMessage(1, "你已掌握全部技巧，无法再次提升了")
	}
	costs := make([]economy.CurrencyDelta, 0, len(next.UnlockCondition))
	for _, pair := range next.UnlockCondition {
		name := stringOfPair(pair[0])
		amount := intOfPair(pair[1])
		if name == "" || amount <= 0 {
			continue
		}
		have, err := s.currency(ctx, accountID, userID, name)
		if err != nil {
			return nil, err
		}
		if have < amount {
			return nil, failMessage(1, "掌握心法武学所需消耗资源不足，无法掌握")
		}
		costs = append(costs, economy.CurrencyDelta{Currency: name, Amount: amount})
	}
	if len(costs) > 0 {
		if _, err := s.spendCurrencies(ctx, accountID, userID, costs); err != nil {
			return nil, err
		}
	}
	if err := s.updateState(ctx, accountID, userID, func(st *state, _ *roledata.Role) error {
		st.Youxia = next.ID
		return nil
	}); err != nil {
		if len(costs) > 0 {
			_, _ = s.addCurrencies(context.WithoutCancel(ctx), accountID, userID, costs)
		}
		return nil, err
	}
	role, err := s.roles.Load(ctx, accountID, userID)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"id":              next.ID,
		"currencyVersion": currencyVersion(role),
	}, nil
}

// DeleteYouxia 实现 delete_youxia_upgradeCondition。
func (s *Service) DeleteYouxia(ctx context.Context, accountID string, userID int64, body map[string]any) (map[string]any, error) {
	if _, present, err := intParam(body, "currencyVersion"); err != nil || !present {
		return nil, failMessage(1, "参数异常")
	}
	_, st, err := s.loadRoleState(ctx, accountID, userID)
	if err != nil {
		return nil, err
	}
	if st.Youxia <= 0 {
		return nil, failMessage(2, "无需删除的散人心法")
	}
	if err := s.updateState(ctx, accountID, userID, func(st *state, _ *roledata.Role) error {
		st.Youxia = 0
		return nil
	}); err != nil {
		return nil, err
	}
	role, err := s.roles.Load(ctx, accountID, userID)
	if err != nil {
		return nil, err
	}
	return map[string]any{"currencyVersion": currencyVersion(role)}, nil
}

func (s *Service) requireYouxia(body map[string]any) error {
	cv, present, err := intParam(body, "currencyVersion")
	if err != nil || !present || cv <= 0 {
		return failMessage(1, "参数异常")
	}
	family := stringParam(body, "familyId")
	if family != "youxia" {
		return failMessage(1, "你并非散人，无缘传授你相应功法")
	}
	return nil
}

// ConfigTimes 实现 get_config_times：只报次数与本次元宝价，不扣钱。
func (s *Service) ConfigTimes(ctx context.Context, accountID string, userID int64, body map[string]any) (map[string]any, error) {
	action := stringParam(body, "com_config", "action")
	role, st, err := s.loadRoleState(ctx, accountID, userID)
	if err != nil {
		return nil, err
	}
	// 真实已用次数在 mapshop 的 _mapshop.config.counts（remove_config_point
	// 与扣款同账写入）；旧档 _misc.configTimes 只作兜底，避免界面永远显示首次免费。
	used := mapshopConfigTimes(role, action, s.nowTime().Format("2006-01-02"))
	if used <= 0 {
		used = st.ConfigTime[action]
	}
	cost := configTimesCost(action, used)
	yuanbao, err := s.walletBalance(ctx, accountID, userID, "yuanbao")
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"num":     used,
		"remove":  cost,
		"point":   "yuanbao",
		"yuanbao": yuanbao,
	}, nil
}

// configTimesCost 逐条照抄 DailyNewActivityController::getMeridianTimes 的 switch。
func configTimesCost(action string, used int64) int64 {
	switch action {
	case "JingMaiChongZhu":
		if used >= 1 {
			return 500
		}
		return 0
	case "YinYangHuHuang":
		if used >= 6 {
			return 3000
		}
		if used >= 1 {
			return used * 500
		}
		return 0
	case "refreshFuben", "RiverLamp":
		return 0
	case "FishingGame":
		if used >= 1 {
			return 50
		}
		return 0
	case "LadderLantern":
		return 10
	case "2020weekhztc1", "2020weekhztc2", "2020weekhztc3", "2020weekhztc4":
		return (used + 1) * 10
	default:
		return 0
	}
}

// CheckFailedHistorySign 实现 check_failed_history_sign。
// 官方按 tbl_sign_extra_prize 校验 trans_id；本服没有签到额外奖励账，
// 对合法 trans_id 放行（客户端只判 HTTP 200 并清理本地事务）。
func (s *Service) CheckFailedHistorySign(ctx context.Context, accountID string, userID int64, body map[string]any) (map[string]any, error) {
	trans := stringParam(body, "trans_id")
	if trans == "" {
		return nil, failMessage(4, "invalid transid")
	}
	return map[string]any{}, nil
}

// DiscountCoupon 实现 get_discount_coupon（NpcStoreController::setCouponCache）。
// 官方从 config_coupon_lists 读 3 个券名；配置缺失时接受请求体里的数值键。
func (s *Service) DiscountCoupon(ctx context.Context, accountID string, userID int64, body map[string]any) (map[string]any, error) {
	items := make(map[string]any)
	for key, raw := range body {
		if strings.HasPrefix(key, "_") {
			continue
		}
		value, ok := numberToInt64(raw)
		if !ok || value <= 0 {
			continue
		}
		items[key] = value
	}
	already := false
	if err := s.updateState(ctx, accountID, userID, func(st *state, _ *roledata.Role) error {
		if len(st.Coupons) > 0 {
			already = true
			return nil
		}
		for key, raw := range items {
			value, _ := numberToInt64(raw)
			st.Coupons[key] = value
		}
		return nil
	}); err != nil {
		return nil, err
	}
	if already {
		return map[string]any{"success": 1}, nil
	}
	return map[string]any{"success": 0, "items": items}, nil
}

// AddUserMingbi 实现 add_user_mingbi：按官方每日活动上限发放冥币。
func (s *Service) AddUserMingbi(ctx context.Context, accountID string, userID int64, body map[string]any) (map[string]any, error) {
	number, numberPresent, err := intParam(body, "number")
	if err != nil || !numberPresent || number < 0 {
		return nil, failMessage(1, "参数错误")
	}
	kind, kindPresent, err := intParam(body, "type")
	if err != nil || !kindPresent {
		return nil, failMessage(1, "参数错误")
	}
	need, needPresent, err := intParam(body, "isNeed")
	if err != nil || !needPresent || (need != 0 && need != 1) {
		return nil, failMessage(1, "参数错误")
	}
	base, ok := mingbiUpper[kind]
	if !ok {
		return nil, failMessage(1, "参数错误")
	}
	rate := 1.0
	if need == 1 {
		rate += 0.25 // 官方 mask_rate：佩戴面具 +25%
	}
	upper := int64(float64(base) * rate)
	var granted, used, balance int64
	err = s.updateState(ctx, accountID, userID, func(st *state, role *roledata.Role) error {
		key := strconv.FormatInt(kind, 10)
		used = st.Mingbi.Used[key]
		available := upper - used
		if available < 0 {
			available = 0
		}
		granted = number
		if granted > available {
			granted = available
		}
		st.Mingbi.Used[key] = used + granted
		used = st.Mingbi.Used[key]
		balance = role.Currency("mingbi") + granted
		return nil
	})
	if err != nil {
		return nil, err
	}
	if granted > 0 {
		if _, err := s.addCurrencies(ctx, accountID, userID,
			[]economy.CurrencyDelta{{Currency: "mingbi", Amount: granted}}); err != nil {
			return nil, err
		}
		balance, _ = s.currency(ctx, accountID, userID, "mingbi")
	}
	return map[string]any{
		"mingbi": used,
		"number": granted,
		"count":  balance,
		"total":  balance,
	}, nil
}

// mingbiUpper 是官方 MingbiController::$mingbi_upper：
// 抓鬼 1680 / 生死簿 1440 / 奈何桥 2442 / 中元 700。
var mingbiUpper = map[int64]int64{1: 1680, 2: 1440, 3: 2442, 4: 700}

// ShopExchangeGoods 实现 shop_exchange_goods。
//
// 官方 ShopController 是玩家摆摊商店（依赖 social 域）；本服没有摆摊账，
// 因此只实现 Python 补充口径的周年活动商店（zhounianqin_jf / zhounianqin_cz），
// 价格取官方活动商店 100×档位，其余 shop_id 明确回“商店不存在”。
func (s *Service) ShopExchangeGoods(ctx context.Context, accountID string, userID int64, body map[string]any) (map[string]any, error) {
	itemID := stringParam(body, "itemId")
	shopID := stringParam(body, "shop_id")
	transID := stringParam(body, "client_trans_id")
	number, numberPresent, err := intParam(body, "number")
	if err != nil || !numberPresent || number <= 0 || itemID == "" || shopID == "" || transID == "" {
		return nil, failMessage(1, "兑换商品参数出错")
	}
	if _, present, err := intParam(body, "currencyVersion"); err != nil || !present {
		return nil, failMessage(1, "兑换商品参数出错")
	}
	currency := "zhounianqin_jf"
	switch shopID {
	case "zhounianqin_jf":
	case "zhounianqin_cz":
		currency = "zhounianqin_cz"
	default:
		return nil, failMessage(1, "商店不存在")
	}
	good, ok := s.shopExchangeGood(itemID)
	if !ok {
		return nil, failMessage(1, "商品不存在")
	}
	if number > 99 {
		return nil, failMessage(1, "兑换商品已达上限")
	}
	cost := good.Price * number
	var response map[string]any
	err = s.updateState(ctx, accountID, userID, func(st *state, role *roledata.Role) error {
		// 同一 client_trans_id 回放上次结果，不重复扣券/发货（G7-489）。
		if cached, ok := st.ExchangeClaims[transID]; ok && cached != nil {
			response = cached
			return nil
		}
		spentKey := shopID + "|" + good.ItemID
		if st.ExchangeSpent[spentKey]+number > 99 {
			return failMessage(1, "兑换商品已达上限")
		}
		if cost > 0 && role.Currency(currency) < cost {
			return failMessage(1, "积分不足，需要 "+strconv.FormatInt(cost, 10))
		}
		if cost > 0 {
			if _, err := role.AddCurrency(currency, -cost, 0); err != nil {
				return failMessage(1, "积分不足，需要 "+strconv.FormatInt(cost, 10))
			}
			// 与 economy 扣款一致：货币变更递增角色 currencyVersion。
			role.SetInt("currencyVersion", currencyVersion(role)+1)
		}
		// 充值积分商店由客户端本地发货；礼券商店服务端补发（官方 GoodsPretreatment）。
		// 扣款、发货、回执与限购计数在同一次 roledata.Update 中提交，失败整体回滚。
		if shopID != "zhounianqin_cz" {
			before := role.ItemCount(good.ItemID)
			role.AddItem(good.ItemID, number)
			if got := role.ItemCount(good.ItemID); got < before+number {
				return failMessage(1, "物品发放失败")
			}
		}
		st.ExchangeSpent[spentKey] += number
		balance := role.Currency(currency)
		itype := good.IType
		if itype != 1 && itype != 2 {
			itype = 3
		}
		response = map[string]any{
			"romove_point": cost,
			"total_points": balance,
			"reward": map[string]any{
				"itemId": good.ItemID,
				"name":   good.Name,
				"number": number,
				"itype":  itype,
			},
			"msg": "",
		}
		if len(st.ExchangeClaims) >= 200 {
			for key := range st.ExchangeClaims {
				delete(st.ExchangeClaims, key)
				if len(st.ExchangeClaims) < 200 {
					break
				}
			}
		}
		st.ExchangeClaims[transID] = response
		return nil
	})
	if err != nil {
		return nil, err
	}
	return response, nil
}

// shopExchangeGood 按 itemId 查活动商店商品；客户端偶尔上送商品表键（id），
// 同样反查到对应 itemId（LiQuan 类商品必须按 itemId 发货，G7-291）。
func (s *Service) shopExchangeGood(itemID string) (ShopGood, bool) {
	if good, ok := s.content.ShopGood(itemID); ok {
		return good, true
	}
	for _, good := range s.content.ShopGoods {
		if good.ID == itemID {
			return good, true
		}
	}
	return ShopGood{}, false
}

// RandomUserData 实现 get_random_userdata：优先从真实角色档取一个玩家，
// 没有其它角色时退回 npc.lua 的名字（官方从排行榜取，本服无排行榜服务）。
func (s *Service) RandomUserData(ctx context.Context, accountID string, userID int64) (map[string]any, error) {
	if s.store != nil && s.store.Ready() {
		var rawID int64
		var document []byte
		err := s.store.db.QueryRowContext(ctx,
			`SELECT userid, document FROM role_saves WHERE userid <> ? ORDER BY RANDOM() LIMIT 1`,
			userID,
		).Scan(&rawID, &document)
		if err == nil {
			if name, sex, id, ok := roleIdentity(document, rawID); ok {
				return map[string]any{"id": id, "name": name, "sex": sex}, nil
			}
		}
	}
	if len(s.content.NPCs) == 0 {
		return map[string]any{"id": "ghost01", "name": "无名", "sex": "男"}, nil
	}
	npc := s.content.NPCs[rand.IntN(len(s.content.NPCs))]
	return map[string]any{"id": npc.ID, "name": npc.Name, "sex": npc.Sex}, nil
}

// roleIdentity 解析角色档里的 name/sex/userid（裸对象或 [对象, ...] 尾数组）。
func roleIdentity(document []byte, fallbackID int64) (string, string, string, bool) {
	decoder := json.NewDecoder(strings.NewReader(string(document)))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return "", "", "", false
	}
	doc, ok := value.(map[string]any)
	if !ok {
		list, listOK := value.([]any)
		if !listOK || len(list) == 0 {
			return "", "", "", false
		}
		doc, ok = list[0].(map[string]any)
		if !ok {
			return "", "", "", false
		}
	}
	name, _ := doc["name"].(string)
	if strings.TrimSpace(name) == "" {
		return "", "", "", false
	}
	sex, _ := doc["sex"].(string)
	if sex != "男" && sex != "女" {
		sex = "男"
	}
	id := strconv.FormatInt(fallbackID, 10)
	if number, ok := numberToInt64(doc["userid"]); ok && number > 0 {
		id = strconv.FormatInt(number, 10)
	}
	return name, sex, id, true
}

// mapshopConfigTimes 读取 mapshop 模块 remove_config_point 记录的当日/累计
// 次数（只读他人状态）。与 mapshop.state.config 的日切白名单保持一致：
// FishingGame/RiverLamp/LadderLantern 与 2020weekhztc1..4 按自然日清零，
// JingMaiChongZhu/YinYangHuHuang 为累计计数。
func mapshopConfigTimes(role *roledata.Role, action, today string) int64 {
	if role == nil || action == "" {
		return 0
	}
	raw, ok := role.Doc["_mapshop"].(map[string]any)
	if !ok {
		return 0
	}
	config, ok := raw["config"].(map[string]any)
	if !ok {
		return 0
	}
	counts, ok := config["counts"].(map[string]any)
	if !ok {
		return 0
	}
	used := intOfPair(counts[action])
	if used <= 0 {
		return 0
	}
	day, _ := config["day"].(string)
	if day != today {
		switch action {
		case "FishingGame", "RiverLamp", "LadderLantern",
			"2020weekhztc1", "2020weekhztc2", "2020weekhztc3", "2020weekhztc4":
			return 0
		}
	}
	return used
}
