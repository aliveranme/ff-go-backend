package miscsystems

import (
	"context"
	"fmt"
	"math/rand/v2"
	"time"

	"aliveranme.io/ff-go-backend/internal/modules/economy"
	"aliveranme.io/ff-go-backend/internal/modules/mailbox"
	"aliveranme.io/ff-go-backend/internal/modules/roledata"
)

// maskCondition 类型（MaskConst.Condition / MakeMask.makecondition）。
const (
	condPrestige    int64 = 4  // 声望（只校验，不扣除）
	condYinpiao     int64 = 6  // 银票
	condSPCL        int64 = 7  // 饰品材料
	condZongheng    int64 = 8  // 雪矾
	condPayMaskMake int64 = 11 // 鹿胶（付费制作材料）
)

// MaskInfo 实现 get_makeMask_info。
func (s *Service) MaskInfo(ctx context.Context, accountID string, userID int64) (map[string]any, error) {
	_, st, err := s.loadRoleState(ctx, accountID, userID)
	if err != nil {
		return nil, err
	}
	sp, err := s.currency(ctx, accountID, userID, "spcl")
	if err != nil {
		return nil, err
	}
	pay, err := s.currency(ctx, accountID, userID, "paymaskmake")
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"spNum":       sp,
		"payNum":      pay,
		"randomList":  s.content.RandomMaskGroups(),
		"payMaskList": s.content.PayMaskInfo(st.madeSet()),
	}, nil
}

// MakeRandomMask 实现 make_randomMask：扣饰品材料，随机一件面具。
func (s *Service) MakeRandomMask(ctx context.Context, accountID string, userID int64, body map[string]any) (map[string]any, error) {
	cost, present, err := intParam(body, "cost")
	if err != nil || !present {
		return nil, failMessage(1, "参数异常")
	}
	grantType, grantPresent, err := intParam(body, "grantType")
	if err != nil || !grantPresent || (grantType != 1 && grantType != 2) {
		return nil, failMessage(1, "参数异常")
	}
	// 官方客户端 cost = ceil(100 × (1 - NPC 减速)) ∈ [1,100]；服务端钳制到
	// [1,100]（缺失/伪造值按上限 100 收费），不允许 0 材料免费产出。
	if cost <= 0 || cost > 100 {
		cost = 100
	}
	if grantType == 2 && s.mailer == nil {
		return nil, failMessage(3, "邮箱服务未配置")
	}
	if _, err := s.roles.Load(ctx, accountID, userID); err != nil {
		return nil, err
	}
	have, err := s.currency(ctx, accountID, userID, "spcl")
	if err != nil {
		return nil, err
	}
	if have < cost {
		return nil, failMessage(1, "饰品材料不足，无法制作")
	}
	pool := s.content.RandomMaskPool()
	if len(pool) == 0 {
		return nil, failMessage(1, "服务器异常，制作失败")
	}
	goodsID := pool[rand.IntN(len(pool))]
	good, ok := s.content.Good(goodsID)
	if !ok {
		return nil, failMessage(1, "服务器异常，制作失败")
	}

	balances, err := s.spendCurrencies(ctx, accountID, userID, []economy.CurrencyDelta{{Currency: "spcl", Amount: cost}})
	if err != nil {
		return nil, err
	}
	rollback := func() {
		_, _ = s.addCurrencies(context.WithoutCancel(ctx), accountID, userID,
			[]economy.CurrencyDelta{{Currency: "spcl", Amount: cost}})
	}
	if grantType == 2 {
		if err := s.deliverMail(ctx, accountID, userID, "面具制作",
			"背包空间不足，制作的面具已发放至邮箱，请及时领取",
			[]mailbox.SystemItem{{ID: good.ItemID, Num: 1}}); err != nil {
			rollback()
			return nil, err
		}
	}
	if err := s.updateState(ctx, accountID, userID, func(st *state, _ *roledata.Role) error {
		st.Mask.Gained = append(st.Mask.Gained, goodsID)
		if len(st.Mask.Gained) > 100 {
			st.Mask.Gained = st.Mask.Gained[len(st.Mask.Gained)-100:]
		}
		return nil
	}); err != nil {
		rollback()
		return nil, err
	}
	return map[string]any{"spNum": balances["spcl"], "goodsId": goodsID}, nil
}

// MakePayMask 实现 make_payMask：按 makecondition 扣材料并记录已制作。
func (s *Service) MakePayMask(ctx context.Context, accountID string, userID int64, body map[string]any) (map[string]any, error) {
	id, present, err := intParam(body, "id")
	if err != nil || !present {
		return nil, failMessage(1, "参数异常")
	}
	spCost, spPresent, err := intParam(body, "spCost")
	if err != nil || !spPresent || spCost < 0 {
		return nil, failMessage(1, "参数异常")
	}
	grantType, grantPresent, err := intParam(body, "grantType")
	if err != nil || !grantPresent || (grantType != 1 && grantType != 2) {
		return nil, failMessage(1, "参数异常")
	}
	mask, ok := s.content.PayMask(id)
	if !ok || mask.GoodsID == "" {
		return nil, failMessage(1, "参数异常")
	}
	if grantType == 2 && s.mailer == nil {
		return nil, failMessage(3, "邮箱服务未配置")
	}
	role, st, err := s.loadRoleState(ctx, accountID, userID)
	if err != nil {
		return nil, err
	}
	if st.madeSet()[id] {
		return nil, failMessage(1, "已制作，不可重复制作")
	}
	gift, hasGift := s.content.GiftByGoods(mask.GoodsID)

	_ = role
	conditions := s.content.PayConditions(id)
	// 配置里的 type=7 饰品材料基价是收费上限；客户端 spCost 是 NPC 折扣后的值，
	// 0/负数/超过基价一律回落到基价，避免 0 材料制作或反向加材料（G2-63/G7-366）。
	spBase := int64(0)
	for _, cond := range conditions {
		if cond[0] == condSPCL && cond[1] > 0 {
			spBase += cond[1]
		}
	}
	if spBase > 0 {
		if spCost <= 0 || spCost > spBase {
			spCost = spBase
		}
	} else {
		spCost = 0
	}
	costs := make([]economy.CurrencyDelta, 0, 4)
	for _, cond := range conditions {
		kind, amount := cond[0], cond[1]
		switch kind {
		case condPrestige:
			prestige, err := s.walletBalance(ctx, accountID, userID, "prestige")
			if err != nil {
				return nil, err
			}
			if prestige < amount {
				return nil, failMessage(1, "声望不足，无法制作")
			}
		case condYinpiao:
			have, err := s.currency(ctx, accountID, userID, "yinpiao")
			if err != nil {
				return nil, err
			}
			if have < amount {
				return nil, failMessage(1, "银票不足，无法制作")
			}
			costs = append(costs, economy.CurrencyDelta{Currency: "yinpiao", Amount: amount})
		case condSPCL:
			have, err := s.currency(ctx, accountID, userID, "spcl")
			if err != nil {
				return nil, err
			}
			if spCost > 0 && have < spCost {
				return nil, failMessage(1, "饰品材料不足，无法制作")
			}
			if spCost > 0 {
				costs = append(costs, economy.CurrencyDelta{Currency: "spcl", Amount: spCost})
			}
		case condZongheng:
			have, err := s.currency(ctx, accountID, userID, "zongheng")
			if err != nil {
				return nil, err
			}
			if have < amount {
				return nil, failMessage(1, "雪矾不足，无法制作")
			}
			costs = append(costs, economy.CurrencyDelta{Currency: "zongheng", Amount: amount})
		case condPayMaskMake:
			have, err := s.currency(ctx, accountID, userID, "paymaskmake")
			if err != nil {
				return nil, err
			}
			if have < amount {
				return nil, failMessage(1, "鹿胶不足，无法制作")
			}
			costs = append(costs, economy.CurrencyDelta{Currency: "paymaskmake", Amount: amount})
		}
	}
	balances, err := s.spendCurrencies(ctx, accountID, userID, costs)
	if err != nil {
		return nil, err
	}
	rollback := func() {
		if len(costs) == 0 {
			return
		}
		_, _ = s.addCurrencies(context.WithoutCancel(ctx), accountID, userID, costs)
	}
	if grantType == 2 {
		good, _ := s.content.Good(mask.GoodsID)
		if err := s.deliverMail(ctx, accountID, userID, "面具制作",
			"背包空间不足，制作的面具已通过江湖邮驿发放，请及时领取",
			[]mailbox.SystemItem{{ID: good.ItemID, Num: 1}}); err != nil {
			rollback()
			return nil, err
		}
	}
	now := s.nowTime()
	if err := s.updateState(ctx, accountID, userID, func(st *state, _ *roledata.Role) error {
		st.Mask.Made = append(st.Mask.Made, id)
		if hasGift {
			st.Mask.Gifts[gift.GoodsID] = giftRecord{ReceiveTime: startOfDay(now).Unix()}
		}
		return nil
	}); err != nil {
		rollback()
		return nil, err
	}

	result := map[string]any{"goodsId": mask.GoodsID}
	if balance, ok := balances["spcl"]; ok {
		result["spNum"] = balance
	} else if value, err := s.currency(ctx, accountID, userID, "spcl"); err == nil {
		result["spNum"] = value
	}
	if balance, ok := balances["paymaskmake"]; ok {
		result["payNum"] = balance
	} else if value, err := s.currency(ctx, accountID, userID, "paymaskmake"); err == nil {
		result["payNum"] = value
	}
	return result, nil
}

// PayMaskGiftInfo 实现 get_payMask_gift_info。
func (s *Service) PayMaskGiftInfo(ctx context.Context, accountID string, userID int64) (map[string]any, error) {
	_, st, err := s.loadRoleState(ctx, accountID, userID)
	if err != nil {
		return nil, err
	}
	now := s.nowTime()
	lines := []string{"活动期间，制作下列特殊面具后可在发放时间内领取相应赠礼："}
	for _, gift := range s.content.MaskGifts {
		good, _ := s.content.Good(gift.GoodsID)
		rewards := make([]string, 0, len(gift.Rewards))
		for _, pair := range gift.Rewards {
			rewardGood, _ := s.content.Good(stringOfPair(pair[0]))
			name := rewardGood.Name
			if name == "" {
				name = stringOfPair(pair[0])
			}
			rewards = append(rewards, fmt.Sprintf("%s*%d", name, intOfPair(pair[1])))
		}
		lines = append(lines, fmt.Sprintf("%s：%s，每%d天可领取一次，共%d次",
			good.Name, joinComma(rewards), gift.RewardsDays, gift.Limit))
	}
	return map[string]any{
		"activityName": "墨千秋的赠礼",
		"activityDesc": lines,
		"giftList":     s.giftList(st, now),
	}, nil
}

// ReceivePayMaskGift 实现 receive_payMask_gift。
func (s *Service) ReceivePayMaskGift(ctx context.Context, accountID string, userID int64, body map[string]any) (map[string]any, error) {
	id, present, err := intParam(body, "id")
	if err != nil || !present || id <= 0 {
		return nil, failMessage(1, "参数异常")
	}
	dataVer, dvPresent, err := intParam(body, "dataVer")
	if err != nil || !dvPresent || dataVer <= 0 {
		return nil, failMessage(1, "参数异常")
	}
	cv, cvPresent, err := intParam(body, "currencyVersion")
	if err != nil || !cvPresent || cv <= 0 {
		return nil, failMessage(1, "参数异常")
	}
	gift, ok := s.content.Gift(id)
	if !ok || gift.RewardsDays <= 0 || len(gift.Rewards) == 0 {
		return nil, failMessage(1, "参数异常")
	}
	now := s.nowTime()
	begin, err := parseDeadline(gift.BeginTime)
	if err != nil {
		return nil, err
	}
	finish, err := parseDeadline(gift.FinishTime)
	if err != nil {
		return nil, err
	}
	if now.Before(begin) {
		return nil, failMessage(1, "赠礼发放时间未开始")
	}
	if now.After(finish) {
		return nil, failMessage(1, "赠礼发放时间已结束")
	}
	// 先把奖励的 shoplist 键解析成真 itemId/货币; 解析失败直接拒绝, 不标记领取。
	kind := make([]string, len(gift.Rewards))
	amount := make([]int64, len(gift.Rewards))
	for i, pair := range gift.Rewards {
		goodsKey := stringOfPair(pair[0])
		good, ok := s.content.Good(goodsKey)
		if !ok || good.ItemID == "" {
			return nil, failMessage(1, "商品不存在")
		}
		kind[i] = good.ItemID
		amount[i] = intOfPair(pair[1])
	}
	rewards := make([]map[string]any, 0, len(gift.Rewards))
	for _, pair := range gift.Rewards {
		rewards = append(rewards, map[string]any{"id": stringOfPair(pair[0]), "num": intOfPair(pair[1])})
	}
	next := startOfDay(now).Add(time.Duration(gift.RewardsDays) * 24 * time.Hour).Unix()
	if err := s.updateState(ctx, accountID, userID, func(st *state, role *roledata.Role) error {
		record, hasRecord := st.Mask.Gifts[gift.GoodsID]
		if !hasRecord {
			return failMessage(1, "面具未制作，无法领取赠礼")
		}
		if record.ReceiveTime > finish.Unix() {
			return failMessage(1, "赠礼已经全部领取")
		}
		if now.Unix() < record.ReceiveTime {
			return failMessage(1, "未到领取时间")
		}
		// 服务端真实发放 (客户端 GoodsHelper 对 itype 6/10 no-op):
		// 货币写角色档货币字段, 物品进背包; 与领取标记同一 Update 原子提交。
		for i, itemID := range kind {
			if amount[i] <= 0 {
				continue
			}
			if itemID == "yuanbao" {
				return failMessage(1, "参数异常")
			}
			if economy.IsKnownCurrency(itemID) {
				if _, err := role.AddCurrency(itemID, amount[i], 0); err != nil {
					return err
				}
				continue
			}
			role.AddItem(itemID, amount[i])
		}
		record.ReceiveTime = next
		record.Count++
		st.Mask.Gifts[gift.GoodsID] = record
		return nil
	}); err != nil {
		return nil, err
	}
	// 重新读取，保证 giftList 与落盘一致。
	_, st, err := s.loadRoleState(ctx, accountID, userID)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"rewards":         rewards,
		"giftList":        s.giftList(st, now),
		"msg":             "",
		"dataVer":         s.broadcastDataVer(),
		"currencyVersion": cv,
	}, nil
}

// giftList 复刻官方 getPayMaskGiftList 的 state 0~4。
func (s *Service) giftList(st state, now time.Time) []map[string]any {
	out := make([]map[string]any, 0, len(s.content.MaskGifts))
	for _, gift := range s.content.MaskGifts {
		if gift.RewardsDays <= 0 || len(gift.Rewards) == 0 {
			continue
		}
		begin, errBegin := parseDeadline(gift.BeginTime)
		finish, errFinish := parseDeadline(gift.FinishTime)
		if errBegin != nil || errFinish != nil || now.After(finish) {
			continue
		}
		entry := map[string]any{"id": gift.ID}
		if now.Before(begin) {
			entry["state"] = 0
			out = append(out, entry)
			continue
		}
		record, ok := st.Mask.Gifts[gift.GoodsID]
		if !ok {
			entry["state"] = 1
			out = append(out, entry)
			continue
		}
		switch {
		case record.ReceiveTime > finish.Unix():
			entry["state"] = 4
		case now.Unix() < record.ReceiveTime:
			entry["state"] = 2
			entry["nextReceiveTime"] = record.ReceiveTime
		default:
			entry["state"] = 3
		}
		out = append(out, entry)
	}
	return out
}

// MaskUpgrade 实现 mask_upgrade：校验并扣除 params 里的解锁材料。
func (s *Service) MaskUpgrade(ctx context.Context, accountID string, userID int64, body map[string]any) (map[string]any, error) {
	params, ok := paramPairs(body["params"])
	if !ok || len(params) == 0 {
		return nil, failMessage(1, "invalid param")
	}
	if _, present, err := intParam(body, "currencyVersion"); err != nil || !present {
		return nil, failMessage(1, "invalid param")
	} else if cv, _, _ := intParam(body, "currencyVersion"); cv <= 0 {
		return nil, failMessage(1, "invalid param")
	}
	names := map[int64]string{condPrestige: "声望", condYinpiao: "银票", condSPCL: "饰品材料", condZongheng: "雪矾"}
	spend := make(map[int64]int64, 4)
	for _, pair := range params {
		kind, amount := pair[0], pair[1]
		if amount < 0 {
			return nil, failMessage(1, "参数错误")
		}
		if _, known := names[kind]; !known {
			continue
		}
		spend[kind] += amount
	}
	for kind, amount := range spend {
		message := fmt.Sprintf("解锁所需%s不足", names[kind])
		switch kind {
		case condPrestige:
			prestige, err := s.walletBalance(ctx, accountID, userID, "prestige")
			if err != nil {
				return nil, err
			}
			if prestige < amount {
				return nil, failMessage(1, "声望未满足解锁条件")
			}
		case condYinpiao, condSPCL, condZongheng:
			currencyName := map[int64]string{condYinpiao: "yinpiao", condSPCL: "spcl", condZongheng: "zongheng"}[kind]
			have, err := s.currency(ctx, accountID, userID, currencyName)
			if err != nil {
				return nil, err
			}
			if have < amount {
				return nil, failMessage(1, message)
			}
		}
	}
	costs := make([]economy.CurrencyDelta, 0, 3)
	for _, kind := range []int64{condYinpiao, condSPCL, condZongheng} {
		if amount := spend[kind]; amount > 0 {
			currencyName := map[int64]string{condYinpiao: "yinpiao", condSPCL: "spcl", condZongheng: "zongheng"}[kind]
			costs = append(costs, economy.CurrencyDelta{Currency: currencyName, Amount: amount})
		}
	}
	if len(costs) > 0 {
		if _, err := s.spendCurrencies(ctx, accountID, userID, costs); err != nil {
			return nil, err
		}
	}
	role, err := s.roles.Load(ctx, accountID, userID)
	if err != nil {
		return nil, err
	}
	return map[string]any{"currencyVersion": currencyVersion(role)}, nil
}

func stringOfPair(value any) string {
	text, _ := stringOf(value)
	return text
}

func intOfPair(value any) int64 {
	number, _ := numberToInt64(value)
	return number
}

func joinComma(values []string) string {
	out := ""
	for index, value := range values {
		if index > 0 {
			out += "，"
		}
		out += value
	}
	return out
}
