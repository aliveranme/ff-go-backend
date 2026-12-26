package festival

import (
	"context"
	"strconv"
	"strings"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
)

// ---------------------------------------------------------------- 江湖秘宝

// spendActivity 返回按活动隔离的秘宝账; 日限按活动日 (05:00 分界) 重置。
func (s *Service) spendActivity(st *state, activityID string) *spendActivity {
	if st.Spend.Activities == nil {
		st.Spend.Activities = map[string]*spendActivity{}
	}
	activity := st.Spend.Activities[activityID]
	if activity == nil {
		activity = &spendActivity{}
		st.Spend.Activities[activityID] = activity
	}
	if activity.Bought == nil {
		activity.Bought = counters{}
	}
	if activity.Period == nil {
		activity.Period = counters{}
	}
	if activity.Pending == nil {
		activity.Pending = counters{}
	}
	if activity.Claimed == nil {
		activity.Claimed = counters{}
	}
	day := s.today()
	if activity.Day != day {
		activity.Day = day
		activity.Bought = counters{}
	}
	return activity
}

func mibaoCounter(activity *spendActivity, gift mibaoGift) (*counters, string) {
	key := strconv.Itoa(gift.RID)
	if gift.LimitType == 2 {
		return &activity.Period, key
	}
	return &activity.Bought, key
}

func mibaoState(activity *spendActivity, gift mibaoGift) int64 {
	rows, key := mibaoCounter(activity, gift)
	if activity.Pending.get(key) > 0 {
		return 1
	}
	if rows.get(key) < gift.Count {
		return 0
	}
	return 2
}

func (s *Service) mibaoWindow(c *call) (mibaoWindow, string, error) {
	activityID := c.text("activity_id", c.text("activityId", ""))
	if activityID == "" {
		return mibaoWindow{}, "", failCode(5, "活动未开始、已结束或 activityId 不匹配")
	}
	window, ok := s.content.mibaoWindow(activityID)
	if !ok {
		return mibaoWindow{}, "", failCode(5, "活动未开始、已结束或 activityId 不匹配")
	}
	return window, activityID, nil
}

func mibaoRewardRows(gift mibaoGift) []map[string]any {
	rows := make([]map[string]any, 0, len(gift.Rewards))
	for _, pair := range gift.Rewards {
		num := pair.Num
		if num <= 0 {
			num = 1
		}
		rows = append(rows, map[string]any{"id": pair.ID, "num": num, "number": num})
	}
	return rows
}

func (s *Service) spendList(ctx context.Context, c *call) (any, error) {
	window, activityID, err := s.mibaoWindow(c)
	if err != nil {
		return nil, err
	}
	unlock := s.lock(c.account, c.userID)
	defer unlock()

	_, st, err := s.load(ctx, c.account, c.userID)
	if err != nil {
		return nil, err
	}
	activity := s.spendActivity(&st, activityID)
	list := make([]map[string]any, 0, len(window.ProductList))
	for _, gift := range s.content.mibaoGifts(window) {
		rows, key := mibaoCounter(activity, gift)
		remain := gift.Count - rows.get(key)
		if remain < 0 {
			remain = 0
		}
		limitLabel := "本日"
		if gift.LimitType == 2 {
			limitLabel = "活动期间"
		}
		list = append(list, map[string]any{
			"rid": gift.RID, "libaoName": gift.Name, "count": remain,
			"reward": mibaoRewardRows(gift), "state": mibaoState(activity, gift),
			"price": gift.Price, "productKey": gift.ProductKey,
			"pay_type": gift.PayType, "limit_type": gift.LimitType,
			"text1": gift.Name,
			"text2": limitLabel + "剩余购买" + strconv.FormatInt(remain, 10) + "次",
		})
	}
	end := int64(0)
	if len(window.EndTime) >= 6 {
		end = s.stamp(s.windowLabel(window.EndTime))
	}
	return map[string]any{
		"act_name":    "江湖秘宝",
		"detail_desc": []string{"活动期间消耗/购买可领取秘宝。", "每日购买次数有限，次日重置。"},
		"act_end":     s.format(end),
		"end_time":    end,
		"list":        list,
		"act_times":   1,
	}, nil
}

func (s *Service) windowLabel(parts []int64) string {
	if len(parts) < 6 {
		return ""
	}
	return strings.Join([]string{
		strconv.FormatInt(parts[0], 10) + pad2(parts[1]) + pad2(parts[2]),
		pad2(parts[3]), pad2(parts[4]),
	}, ";")
}

func pad2(value int64) string {
	if value < 10 {
		return "0" + strconv.FormatInt(value, 10)
	}
	return strconv.FormatInt(value, 10)
}

func (s *Service) spendClaim(ctx context.Context, c *call) (any, error) {
	rid := c.integer("rid", 0)
	window, activityID, err := s.mibaoWindow(c)
	if err != nil {
		return nil, err
	}
	gift, ok := s.content.mibaoGift(int(rid), window)
	if !ok {
		return nil, failCode(5, "活动或奖励参数错误")
	}
	unlock := s.lock(c.account, c.userID)
	defer unlock()

	role, st, err := s.load(ctx, c.account, c.userID)
	if err != nil {
		return nil, err
	}
	activity := s.spendActivity(&st, activityID)
	if mibaoState(activity, gift) != 1 {
		return nil, fail("尚未购买该秘宝。")
	}
	rows, err := s.resolveKeys(gift.Rewards)
	if err != nil {
		return nil, err
	}
	if err := s.grant(ctx, c.account, c.userID, rows); err != nil {
		return nil, err
	}
	key := strconv.Itoa(gift.RID)
	activity.Claimed.add(key, 1)
	delete(activity.Pending, key)
	if err := s.storeState(ctx, c.account, c.userID, st); err != nil {
		return nil, err
	}
	return map[string]any{
		"reward": mibaoRewardRows(gift), "msg": "",
		"dataVer": s.dataVer(), "currencyVersion": currencyVersion(role),
	}, nil
}

func (s *Service) spendBuy(ctx context.Context, c *call) (any, error) {
	rid := c.integer("rid", 0)
	window, activityID, err := s.mibaoWindow(c)
	if err != nil {
		return nil, err
	}
	gift, ok := s.content.mibaoGift(int(rid), window)
	if !ok {
		return nil, failCode(5, "活动或商品参数错误")
	}
	// 扣款前先确认礼包内容全部能解析, 否则会出现"钱扣了货发不出"。
	if _, err := s.resolveKeys(gift.Rewards); err != nil {
		return nil, fail("奖励数据缺失")
	}
	if gift.PayType == 1 {
		return nil, fail("该礼包需在充值界面购买")
	}
	cost, err := strconv.ParseInt(strings.TrimSpace(gift.ProductKey), 10, 64)
	if err != nil || cost <= 0 {
		return nil, fail("礼包配置异常")
	}
	currency := map[int]string{2: "yinpiao", 3: "yuanbao", 4: "money"}[gift.PayType]
	if currency == "" {
		return nil, fail("礼包配置异常")
	}

	unlock := s.lock(c.account, c.userID)
	defer unlock()

	_, st, err := s.load(ctx, c.account, c.userID)
	if err != nil {
		return nil, err
	}
	activity := s.spendActivity(&st, activityID)
	if state := mibaoState(activity, gift); state != 0 {
		return nil, fail("该礼包已购买待领取或已售罄")
	}
	if err := s.spendCurrency(ctx, c.account, c.userID, currency, cost); err != nil {
		return nil, err
	}
	rows, key := mibaoCounter(activity, gift)
	rows.add(key, 1)
	activity.Pending.mark(key)
	if err := s.storeState(ctx, c.account, c.userID, st); err != nil {
		return nil, err
	}
	return map[string]any{}, nil
}

// ---------------------------------------------------------------- 叠金充值

const totalSpendStandard = 6
const totalSpendTiers = 7

// totalSpendRows 按真实累充日账 (misc_extra.recharge.daily) 计算达标天数与
// 当日充值；每档状态 = 已领(2) / 达标可领(1) / 未达标(0)（G2-44）。
func (s *Service) totalSpendRows(ctx context.Context, c *call, st *state) (map[string]map[string]any, int64, int64) {
	daily := map[string]int64{}
	if s.rechargeDaily != nil {
		values, err := s.rechargeDaily(ctx, c.account, c.userID)
		if err == nil {
			daily = values
		}
	}
	var days int64
	for _, value := range daily {
		if value >= totalSpendStandard {
			days++
		}
	}
	today := daily[s.now().Format("20060102")]
	rows := make(map[string]map[string]any, totalSpendTiers)
	for i := 1; i <= totalSpendTiers; i++ {
		entry := s.content.catalogGoods(84 + i)
		key := strconv.Itoa(i)
		status := int64(0)
		switch {
		case st.TotalSpend.has(key):
			status = 2
		case days >= int64(i):
			status = 1
		}
		rows[key] = map[string]any{
			"award_type": 1, "total_day": i,
			"award_string": entry.Name + " X1",
			"status":       status,
			"award_box":    []map[string]any{ItemRow(entry, 1)},
			"id":           i,
			"needMoney":    int64(totalSpendStandard * i),
			"needDay":      i,
		}
	}
	return rows, days, today
}

func (s *Service) totalSpendDetail(ctx context.Context, c *call) (any, error) {
	unlock := s.lock(c.account, c.userID)
	defer unlock()

	_, st, err := s.load(ctx, c.account, c.userID)
	if err != nil {
		return nil, err
	}
	rows, days, today := s.totalSpendRows(ctx, c, &st)
	return map[string]any{
		"name": "叠金充值",
		"detail_desc": []string{
			"每日充值达到 " + strconv.Itoa(totalSpendStandard) + " 元记 1 天，累计天数可领取对应奖励。",
			"每档限领一次。",
		},
		"day": days, "spend_number": today,
		"standard_number": totalSpendStandard,
		"award_list":      rows, "list": rows,
	}, nil
}

func (s *Service) totalSpendClaim(ctx context.Context, c *call) (any, error) {
	raw := c.text("award_id", "")
	if raw == "" {
		raw = c.text("rid", "")
	}
	rid, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil {
		return nil, fail("奖励参数错误")
	}
	unlock := s.lock(c.account, c.userID)
	defer unlock()

	_, st, err := s.load(ctx, c.account, c.userID)
	if err != nil {
		return nil, err
	}
	rows, _, _ := s.totalSpendRows(ctx, c, &st)
	row, ok := rows[strconv.Itoa(rid)]
	if !ok {
		return nil, fail("奖励档位不存在")
	}
	switch stateInt(row["status"]) {
	case 2:
		return nil, fail("该奖励已领取")
	case 1:
	default:
		return nil, fail("累计充值天数不足")
	}
	entry := s.content.catalogGoods(84 + rid)
	if err := s.grant(ctx, c.account, c.userID, []grantRow{{Kind: grantItem, ItemID: entry.ItemID, Num: 1}}); err != nil {
		return nil, err
	}
	st.TotalSpend.mark(strconv.Itoa(rid))
	if err := s.storeState(ctx, c.account, c.userID, st); err != nil {
		return nil, err
	}
	return map[string]any{
		"award_box": []map[string]any{ItemRow(entry, 1)}, "msg": "",
		"reward": []map[string]any{ItemRow(entry, 1)},
	}, nil
}

// ---------------------------------------------------------------- 一元计划

func (s *Service) planClaim(ctx context.Context, c *call) (any, error) {
	rid := c.integer("rid", c.integer("id", 0))
	tier, ok := s.content.ybTier(int(rid))
	if !ok {
		return nil, fail("奖励档位不存在")
	}
	unlock := s.lock(c.account, c.userID)
	defer unlock()

	role, st, err := s.load(ctx, c.account, c.userID)
	if err != nil {
		return nil, err
	}
	if st.Plan.has(strconv.Itoa(tier.ID)) {
		return nil, fail("该奖励已领取")
	}
	spent, err := s.yuanbaoSpent(ctx, c.account, c.userID, &st)
	if err != nil {
		return nil, err
	}
	if spent < tier.Consume {
		return nil, fail("累计消耗未达标，无法领取。")
	}
	rows, err := s.resolveKeys(tier.Rewards)
	if err != nil {
		return nil, err
	}
	if err := s.grant(ctx, c.account, c.userID, rows); err != nil {
		return nil, err
	}
	display, err := s.keyRows(tier.Rewards)
	if err != nil {
		return nil, err
	}
	st.Plan.mark(strconv.Itoa(tier.ID))
	if err := s.storeState(ctx, c.account, c.userID, st); err != nil {
		return nil, err
	}
	return map[string]any{
		"reward": display, "msg": "", "dataVer": s.dataVer(),
		"currencyVersion": currencyVersion(role),
	}, nil
}

func (s *Service) planList(ctx context.Context, c *call) (any, error) {
	unlock := s.lock(c.account, c.userID)
	defer unlock()

	_, st, err := s.load(ctx, c.account, c.userID)
	if err != nil {
		return nil, err
	}
	spent, err := s.yuanbaoSpent(ctx, c.account, c.userID, &st)
	if err != nil {
		return nil, err
	}
	list := make([]map[string]any, 0, len(s.content.config.YBConsume))
	base := map[string]any{}
	for _, tier := range s.content.config.YBConsume {
		display, err := s.keyRows(tier.Rewards)
		if err != nil {
			return nil, err
		}
		status := int64(0)
		if st.Plan.has(strconv.Itoa(tier.ID)) {
			status = 2
		} else if spent >= tier.Consume {
			status = 1
		}
		list = append(list, map[string]any{
			"rid": tier.ID, "id": tier.ID, "state": status,
			"text":       "累计消耗 " + strconv.FormatInt(tier.Consume, 10) + " 元宝",
			"need_money": tier.Consume, "target": tier.Consume,
			"rewards": display, "reward": display,
			"name": "累计消耗 " + strconv.FormatInt(tier.Consume, 10) + " 元宝",
			"desc": describeRows(display), "number": len(display),
		})
		base[strconv.Itoa(tier.ID)] = map[string]any{"1": display}
	}
	if err := s.storeState(ctx, c.account, c.userID, st); err != nil {
		return nil, err
	}
	return map[string]any{
		"act_name":       "一掷千金·消耗返礼",
		"detail_desc":    []string{"活动期间累计消耗元宝达到额度即可领取奖励。", "每档限领一次。"},
		"spend_yuanbao":  spent,
		"shopping_money": spent,
		"list":           list,
		"config":         map[string]any{"base": base, "strategy_id": 1},
		"end_time":       s.farFuture(),
	}, nil
}

// ---------------------------------------------------------------- 元宝消耗返利

func (s *Service) ybConsumeRewards(tier ybTier) ([]map[string]any, error) {
	rows := make([]map[string]any, 0, len(tier.Rewards))
	for _, pair := range tier.Rewards {
		entry, ok := s.content.storeGoods(pair.ID)
		if !ok || entry.ItemID == "" {
			return nil, fail("奖励商品不存在（%s）", pair.ID)
		}
		num := pair.Num
		if num <= 0 {
			num = 1
		}
		rows = append(rows, map[string]any{
			"id": entry.ItemID, "itemId": entry.ItemID, "name": entry.Name,
			"number": num, "num": num, "type": 1, "icon": entry.Icon, "itype": entry.IType,
		})
	}
	return rows, nil
}

func (s *Service) ybConsumeInfo(ctx context.Context, c *call) (any, error) {
	unlock := s.lock(c.account, c.userID)
	defer unlock()

	_, st, err := s.load(ctx, c.account, c.userID)
	if err != nil {
		return nil, err
	}
	spent, err := s.yuanbaoSpent(ctx, c.account, c.userID, &st)
	if err != nil {
		return nil, err
	}
	list := make([]map[string]any, 0, len(s.content.config.YBConsume))
	for _, tier := range s.content.config.YBConsume {
		rewards, err := s.ybConsumeRewards(tier)
		if err != nil {
			return nil, err
		}
		status := int64(0)
		if st.YBConsume.Got.has(strconv.Itoa(tier.ID)) {
			status = 2
		} else if spent >= tier.Consume {
			status = 1
		}
		list = append(list, map[string]any{
			"rid": tier.ID, "target": tier.Consume, "state": status,
			"rewards": rewards, "reward": rewards,
			"text": "累计消耗 " + strconv.FormatInt(tier.Consume, 10) + " 元宝",
		})
	}
	if err := s.storeState(ctx, c.account, c.userID, st); err != nil {
		return nil, err
	}
	return map[string]any{
		"act_name":     "元宝消耗返利",
		"detail_desc":  []string{"活动期间累计消耗元宝达到额度即可领取返利。", "每档限领一次。"},
		"detail_time":  s.format(s.now().Unix()) + " ~ " + s.format(s.farFuture()),
		"spend_number": spent,
		"list":         list,
		"end_time":     s.farFuture(),
	}, nil
}

func (s *Service) ybConsumeClaim(ctx context.Context, c *call) (any, error) {
	rid := c.integer("rid", c.integer("id", 0))
	if rid == 0 {
		return nil, fail("奖励参数错误")
	}
	tier, ok := s.content.ybTier(int(rid))
	if !ok {
		return nil, fail("奖励档位不存在")
	}
	unlock := s.lock(c.account, c.userID)
	defer unlock()

	_, st, err := s.load(ctx, c.account, c.userID)
	if err != nil {
		return nil, err
	}
	if st.YBConsume.Got.has(strconv.Itoa(tier.ID)) {
		return nil, fail("该奖励已领取")
	}
	spent, err := s.yuanbaoSpent(ctx, c.account, c.userID, &st)
	if err != nil {
		return nil, err
	}
	if spent < tier.Consume {
		return nil, fail("累计消耗未达标，无法领取。")
	}
	rows, err := s.resolveKeys(tier.Rewards)
	if err != nil {
		return nil, err
	}
	if err := s.grant(ctx, c.account, c.userID, rows); err != nil {
		return nil, err
	}
	rewards, err := s.ybConsumeRewards(tier)
	if err != nil {
		return nil, err
	}
	st.YBConsume.Got.mark(strconv.Itoa(tier.ID))
	if err := s.storeState(ctx, c.account, c.userID, st); err != nil {
		return nil, err
	}
	return map[string]any{"rewards": rewards, "msg": "", "dataVer": s.dataVer()}, nil
}

// ---------------------------------------------------------------- 招财金宝

func (s *Service) zhaocaiInfo(ctx context.Context, c *call) (any, error) {
	unlock := s.lock(c.account, c.userID)
	defer unlock()

	_, st, err := s.load(ctx, c.account, c.userID)
	if err != nil {
		return nil, err
	}
	total := s.recharge(ctx, c.account, c.userID)
	list := make([]map[string]any, 0, len(s.content.config.Caishenbang.Tiers))
	rewards := map[string]any{}
	for _, tier := range s.content.config.Caishenbang.Tiers {
		status := int64(0)
		if st.Zhaocai.has(strconv.Itoa(tier.ID)) {
			status = 2
		} else if total >= tier.NeedMoney {
			status = 1
		}
		giftIDs := make([]string, 0, len(tier.GiftIDs))
		for _, id := range tier.GiftIDs {
			key := strconv.Itoa(id)
			rows := make([]map[string]any, 0, 4)
			for _, pair := range s.content.caishenGifts(key) {
				entry, ok := s.content.storeGoods(pair.ID)
				if !ok || entry.ItemID == "" {
					continue
				}
				num := pair.Num
				if num <= 0 {
					num = 1
				}
				rows = append(rows, map[string]any{
					"gid": entry.ID, "itemId": entry.ItemID, "id": entry.ItemID,
					"number": num, "num": num, "name": entry.Name, "type": 1,
					"icon": entry.Icon,
				})
			}
			if len(rows) == 0 {
				continue
			}
			giftIDs = append(giftIDs, key)
			rewards[key] = rows
		}
		list = append(list, map[string]any{
			"id": tier.ID, "status": status, "needMoney": tier.NeedMoney,
			"idType": tier.IDType, "rewards": giftIDs, "rewardType": tier.IDType,
		})
	}
	return map[string]any{
		"act_name":       "财神帮的聚宝盆",
		"detail_desc":    []string{"累计充值达到指定金额即可开箱。", "多选档位每次只能选一份奖励，每档限领一次。"},
		"shopping_money": total,
		"list":           list,
		"rewards":        rewards,
		"end_time":       s.farFuture(),
	}, nil
}

func (s *Service) zhaocaiClaim(ctx context.Context, c *call) (any, error) {
	rid := c.integer("id", 0)
	if rid == 0 {
		return nil, fail("奖励参数错误")
	}
	rewardID := c.integer("reward_id", c.integer("rewardId", 0))
	tier, ok := s.content.caishenTier(int(rid))
	if !ok {
		return nil, fail("奖励档位不存在")
	}
	unlock := s.lock(c.account, c.userID)
	defer unlock()

	_, st, err := s.load(ctx, c.account, c.userID)
	if err != nil {
		return nil, err
	}
	if st.Zhaocai.has(strconv.Itoa(tier.ID)) {
		return nil, fail("该奖励已领取")
	}
	if s.recharge(ctx, c.account, c.userID) < tier.NeedMoney {
		return nil, fail("累计充值未达到该档位")
	}
	pickedKey := ""
	for _, id := range tier.GiftIDs {
		key := strconv.Itoa(id)
		if rewardID == 0 || strconv.FormatInt(rewardID, 10) == key {
			pickedKey = key
			break
		}
	}
	if pickedKey == "" {
		return nil, fail("请选择一份奖励")
	}
	pairs := s.content.caishenGifts(pickedKey)
	rows, err := s.resolveKeys(pairs)
	if err != nil {
		return nil, err
	}
	if err := s.grant(ctx, c.account, c.userID, rows); err != nil {
		return nil, err
	}
	display := make([]map[string]any, 0, len(pairs))
	for _, pair := range pairs {
		entry, ok := s.content.storeGoods(pair.ID)
		if !ok {
			continue
		}
		num := pair.Num
		if num <= 0 {
			num = 1
		}
		display = append(display, map[string]any{
			"type": 1, "itemId": entry.ItemID, "id": entry.ItemID,
			"number": num, "num": num, "name": entry.Name,
		})
	}
	st.Zhaocai.mark(strconv.Itoa(tier.ID))
	if err := s.storeState(ctx, c.account, c.userID, st); err != nil {
		return nil, err
	}
	return map[string]any{
		"reward": display, "msg": "", "dataVer": s.dataVer(),
		"currencyVersion": 0, "yashi_expired_time": 0,
	}, nil
}

// ---------------------------------------------------------------- 醒梦

// wakingPoint 读玩家最高梦境层数。真相在梦境结算 (dream_world) 里;
// 本机没有梦境模块时读角色档的同名字段, 缺省 0。
func (s *Service) wakingPoint(role *roledata.Role) int64 {
	for _, key := range []string{"wakingPoint", "maxFloor"} {
		if value, ok := toInt64(role.Doc[key]); ok && value > 0 {
			return value
		}
	}
	return 0
}

func wakingRewardRows(gift wakingGift) []map[string]any {
	rows := make([]map[string]any, 0, len(gift.Rewards))
	for _, reward := range gift.Rewards {
		num := reward.Number
		if num <= 0 {
			num = 1
		}
		rewardType := reward.Type
		if rewardType == 0 {
			rewardType = 1
		}
		rows = append(rows, map[string]any{
			"id": reward.ID, "type": rewardType, "number": num, "num": num,
			"name": reward.Name,
		})
	}
	return rows
}

func (s *Service) wakingGrants(gift wakingGift) []grantRow {
	rows := make([]grantRow, 0, len(gift.Rewards))
	for _, reward := range gift.Rewards {
		num := reward.Number
		if num <= 0 {
			num = 1
		}
		id := reward.ID
		if id == "yxjianghuling1" {
			rows = append(rows, grantRow{Kind: grantCurrency, ItemID: "jianghuling", Num: num})
			continue
		}
		if reward.Type == 3 {
			rows = append(rows, grantRow{Kind: grantCurrency, ItemID: id, Num: num})
			continue
		}
		rows = append(rows, grantRow{Kind: grantItem, ItemID: id, Num: num})
	}
	return rows
}

func (s *Service) wakingInfo(ctx context.Context, c *call) (any, error) {
	unlock := s.lock(c.account, c.userID)
	defer unlock()

	role, st, err := s.load(ctx, c.account, c.userID)
	if err != nil {
		return nil, err
	}
	floor := s.wakingPoint(role)
	unlocked := st.Waking.Unlocked > 0
	list := make([]map[string]any, 0, len(s.content.config.Waking.Gifts))
	for _, gift := range s.content.config.Waking.Gifts {
		pool, _ := s.content.wakingPool(gift.JackpotID)
		paidLocked := pool.Type == 2 && !unlocked
		status := int64(1)
		if st.Waking.Got.has(strconv.Itoa(gift.ID)) {
			status = 2
		} else if paidLocked || floor < gift.Condition {
			status = 0
		}
		name := pool.Name
		if name == "" {
			name = gift.JackpotID
		}
		text := gift.Text
		if text == "" {
			text = "梦境到达" + strconv.FormatInt(gift.Condition, 10) + "层"
		}
		list = append(list, map[string]any{
			"rid": gift.ID, "state": status,
			"rewards":     wakingRewardRows(gift),
			"jackpotId":   gift.JackpotID,
			"jackpotName": name,
			"giftText":    gift.GiftText,
			"text":        text,
		})
	}
	paid, _ := s.content.wakingPaidPool()
	currencyName := map[int]string{1: "人民币", 2: "人民币", 3: "元宝", 4: "碎银"}[paid.PayType]
	if currencyName == "" {
		currencyName = "元宝"
	}
	return map[string]any{
		"act_name":    "醒梦堂",
		"detail_time": "长期开放",
		"detail_desc": []string{"层层向上挑战，达到对应层数可领取奖励。", "解锁酣然入梦后可领取付费奖池奖励。"},
		"list":        list,
		"max_floor":   floor,
		"goods": map[string]any{
			"jackpotId": paid.JackpotID, "pay_number": paid.PayNumber,
			"product_key": paid.ProductKey, "currency_name": currencyName,
			"pay_type": paid.PayType, "pay_state": boolInt(unlocked),
		},
		"end_time": s.farFuture(),
	}, nil
}

func (s *Service) wakingClaim(ctx context.Context, c *call) (any, error) {
	rid := c.integer("rid", 0)
	gift, ok := s.content.wakingGift(int(rid))
	if !ok {
		return nil, fail("奖励参数错误")
	}
	unlock := s.lock(c.account, c.userID)
	defer unlock()

	role, st, err := s.load(ctx, c.account, c.userID)
	if err != nil {
		return nil, err
	}
	if st.Waking.Got.has(strconv.Itoa(gift.ID)) {
		return nil, fail("该奖励已领取")
	}
	pool, _ := s.content.wakingPool(gift.JackpotID)
	if pool.Type == 2 && st.Waking.Unlocked == 0 {
		return nil, fail("请先解锁酣然入梦奖池")
	}
	if floor := s.wakingPoint(role); floor < gift.Condition {
		return nil, fail("梦境层数未达标（需要第%d层）", gift.Condition)
	}
	rows := s.wakingGrants(gift)
	if len(rows) == 0 {
		return nil, fail("奖励数据缺失")
	}
	if err := s.grant(ctx, c.account, c.userID, rows); err != nil {
		return nil, err
	}
	st.Waking.Got.mark(strconv.Itoa(gift.ID))
	if err := s.storeState(ctx, c.account, c.userID, st); err != nil {
		return nil, err
	}
	return map[string]any{
		"rewards": wakingRewardRows(gift), "msg": "", "dataVer": s.dataVer(),
	}, nil
}

func (s *Service) wakingUnlock(ctx context.Context, c *call) (any, error) {
	jackpot := c.text("jackpotId", "")
	paid, ok := s.content.wakingPool(jackpot)
	if !ok {
		paid, ok = s.content.wakingPaidPool()
	}
	if !ok || paid.Type != 2 {
		return nil, fail("付费奖池不存在")
	}
	if paid.PayType == 1 || paid.PayType == 2 {
		return nil, fail("请通过充值界面解锁")
	}
	currency := map[int]string{3: "yuanbao", 4: "money"}[paid.PayType]
	if currency == "" || paid.PayNumber <= 0 {
		return nil, fail("付费配置异常")
	}
	unlock := s.lock(c.account, c.userID)
	defer unlock()

	_, st, err := s.load(ctx, c.account, c.userID)
	if err != nil {
		return nil, err
	}
	if st.Waking.Unlocked > 0 {
		return nil, fail("已解锁，无需重复购买")
	}
	if err := s.spendCurrency(ctx, c.account, c.userID, currency, paid.PayNumber); err != nil {
		return nil, err
	}
	st.Waking.Unlocked = 1
	if err := s.storeState(ctx, c.account, c.userID, st); err != nil {
		return nil, err
	}
	return map[string]any{"msg": "解锁成功"}, nil
}
