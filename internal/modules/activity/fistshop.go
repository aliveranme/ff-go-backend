package activity

import (
	"context"
	"fmt"
	"sort"
	"strconv"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
)

// fistQuota 返回道具占比（costConf.rewards 的 `[rid, 百分比]`）。
func (s *Service) fistQuota() map[string]float64 {
	out := map[string]float64{}
	for _, raw := range s.content.FistShop.Cost.Rewards {
		id, num, ok := pair(raw)
		if !ok {
			continue
		}
		out[id] = float64(num) / 100
	}
	if len(out) == 0 {
		out["1"] = 0.25
		out["2"] = 0.75
	}
	return out
}

// fistDayNums 每日档位数量: floor(bonus × dayCost × quota ÷ price)。
func (s *Service) fistDayNums(dayID, tier, dayCost int64) map[string]int64 {
	bonus := s.fistDayBonus(dayID, tier)
	out := map[string]int64{}
	for rid, quota := range s.fistQuota() {
		conf := s.content.FistShop.Rewards[rid]
		price := max(1, conf.Price)
		out[rid] = int64(bonus * float64(dayCost) * quota / float64(price))
	}
	return out
}

// fistDayBonus 返回 dayConf[day].bonus[tier]/100。
func (s *Service) fistDayBonus(dayID, tier int64) float64 {
	day := s.content.FistShop.Days[strconv.FormatInt(dayID, 10)]
	idx := int(max(1, tier))
	if idx >= 1 && idx <= len(day.Bonus) {
		return float64(day.Bonus[idx-1]) / 100
	}
	return 1
}

// fistSpecialNums 特惠数量: floor(rate × cost × quota ÷ price)。
func (s *Service) fistSpecialNums(rate float64, cost int64) map[string]int64 {
	out := map[string]int64{}
	for rid, quota := range s.fistQuota() {
		conf := s.content.FistShop.Rewards[rid]
		price := max(1, conf.Price)
		out[rid] = int64(rate * float64(cost) * quota / float64(price))
	}
	return out
}

// fistRewardRows 构造客户端要的 `[{goodsId, number}]`。
func (s *Service) fistRewardRows(nums map[string]int64) []any {
	ids := make([]string, 0, len(nums))
	for rid := range nums {
		ids = append(ids, rid)
	}
	sort.Strings(ids)
	out := make([]any, 0, len(ids))
	for _, rid := range ids {
		conf, ok := s.content.FistShop.Rewards[rid]
		if !ok || conf.GoodsID == "" || nums[rid] <= 0 {
			continue
		}
		out = append(out, map[string]any{"goodsId": conf.GoodsID, "number": nums[rid]})
	}
	return out
}

// grantFistNums 真发固身元气/特性见解; 任一项失败则返回错误（由调用方退款）。
func (s *Service) grantFistNums(ctx context.Context, role *roledata.Role, accountID string, userID int64, nums map[string]int64, keyPrefix string) error {
	ids := make([]string, 0, len(nums))
	for rid := range nums {
		ids = append(ids, rid)
	}
	sort.Strings(ids)
	for _, rid := range ids {
		conf, ok := s.content.FistShop.Rewards[rid]
		if !ok || conf.GoodsID == "" || nums[rid] <= 0 {
			continue
		}
		if err := s.grantGood(ctx, role, accountID, userID, conf.GoodsID, nums[rid],
			keyPrefix+":"+rid, "activity:fistshop"); err != nil {
			return err
		}
	}
	return nil
}

// shopDayList 返回 dayConf 的原始行（客户端用于展示天数设定）。
func (s *Service) shopDayList() []any {
	ids := make([]int64, 0, len(s.content.FistShop.Days))
	for key := range s.content.FistShop.Days {
		id, err := strconv.ParseInt(key, 10, 64)
		if err != nil {
			continue
		}
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	out := make([]any, 0, len(ids))
	for _, id := range ids {
		day := s.content.FistShop.Days[strconv.FormatInt(id, 10)]
		out = append(out, map[string]any{
			"id": day.ID, "discount": day.Discount, "probability": day.Probability,
			"bonus": day.Bonus, "rewards": day.Rewards,
		})
	}
	return out
}

// fistSpecialEligible 复现官方 buyShopDailyGoods/getShopInfo:
// 完成全部 7 天日常支付 (len(DailySelect) >= len(shopDayConfig)) 才有特惠资格。
// 旧档可能把 SpecialState 缺省写成 1, 这里只信真实支付记录。
func (s *Service) fistSpecialEligible(st *state) bool {
	days := len(s.content.FistShop.Days)
	return days > 0 && len(st.Fist.DailySelect) >= days
}

// fistSpecialState 计算对外展示/购买校验用的特惠状态 (0 不可买 / 1 可买 / 2 已买)。
func (s *Service) fistSpecialState(st *state) int64 {
	if st.Fist.SpecialState == 2 {
		return 2
	}
	if s.fistSpecialEligible(st) {
		return 1
	}
	return 0
}

// FistShopInfo 实现 GET /api/v5/get_fistFootShop_info。
func (s *Service) FistShopInfo(ctx context.Context, accountID string, userID int64, _ map[string]any) (map[string]any, error) {
	return s.update(ctx, accountID, userID, func(_ *roledata.Role, st *state) (map[string]any, error) {
		maxCost := st.Fist.DayCost * max(1, s.content.FistShop.Cost.Multiple)
		rate := float64(st.Fist.Discount) / 100
		maxPaid := int64(0)
		for _, day := range st.Fist.DailySelect {
			if day > maxPaid {
				maxPaid = day
			}
		}
		dailySelect := make([]any, 0, maxPaid)
		for day := int64(1); day <= maxPaid; day++ {
			dailySelect = append(dailySelect, st.Fist.DailyTiers[strconv.FormatInt(day, 10)])
		}
		return map[string]any{
			"activityName": "通武积市",
			"activityDesc": []string{"每日可支付一次元宝，领取固身元气与特性见解。",
				"累计支付天数越多，特惠基数越高。"},
			"dailyDefaultCost":      s.content.FistShop.Cost.MinLimit,
			"dailySelectCost":       st.Fist.DayCost,
			"specialOfferState":     s.fistSpecialState(st),
			"specialOfferStartDate": s.now().Unix() + 365*86400,
			"specialOfferOrder": map[string]any{
				"cost": maxCost, "useDiscountRate": st.Fist.Discount,
				"gain": s.fistRewardRows(s.fistSpecialNums(rate, maxCost)),
			},
			"discountRate":    st.Fist.Discount,
			"dailySelectList": dailySelect,
			"dailyPaidDays":   st.Fist.DailySelect,
			"shopDayList":     s.shopDayList(),
			"costConf": map[string]any{
				"minlimit": s.content.FistShop.Cost.MinLimit,
				"maxlimit": s.content.FistShop.Cost.MaxLimit,
				"multiple": s.content.FistShop.Cost.Multiple,
				"rewards":  s.content.FistShop.Cost.Rewards,
				"icon":     s.content.FistShop.Cost.Icon,
			},
		}, nil
	})
}

// FistShopSetCost 实现 POST /api/v5/set_fistFootShop_dailyCost。
func (s *Service) FistShopSetCost(ctx context.Context, accountID string, userID int64, params map[string]any) (map[string]any, error) {
	lo := max(1, s.content.FistShop.Cost.MinLimit)
	hi := max(lo, s.content.FistShop.Cost.MaxLimit)
	return s.update(ctx, accountID, userID, func(_ *roledata.Role, st *state) (map[string]any, error) {
		want := intParam(params, st.Fist.DayCost, "dailySelectCost", "daySelectCost", "cost")
		if want > 0 {
			st.Fist.DayCost = max(lo, min(hi, want))
		} else {
			st.Fist.DayCost = lo
		}
		return map[string]any{
			"dailySelectCost": st.Fist.DayCost, "msg": "设置成功",
			"dataVer": intParam(params, 0, "dataVer"),
		}, nil
	})
}

// FistShopBuyDaily 实现 POST /api/v5/buy_fistFootShop_dailyGoods。
func (s *Service) FistShopBuyDaily(ctx context.Context, accountID string, userID int64, params map[string]any) (map[string]any, error) {
	dayID := intParam(params, 0, "dayId")
	var charged int64
	walletKey := ""
	result, err := s.update(ctx, accountID, userID, func(role *roledata.Role, st *state) (map[string]any, error) {
		day, ok := s.content.FistShop.Days[strconv.FormatInt(dayID, 10)]
		if !ok || containsInt(st.Fist.DailySelect, dayID) {
			return nil, failf(codeBusiness, ErrLimitReached, "该天商品不可购买")
		}
		for prev := int64(1); prev < dayID; prev++ {
			if !containsInt(st.Fist.DailySelect, prev) {
				return nil, failf(codeBusiness, ErrNotPurchased, "请先完成前一天的支付")
			}
		}
		today := s.now().Format("20060102")
		if st.Fist.LastPaidDate >= today {
			return nil, failf(codeBusiness, ErrLimitReached, "今日已完成支付，请明日再来")
		}
		dayCost := st.Fist.DayCost
		tier := s.fistRollTier(dayID)
		walletKey = fmt.Sprintf("activity:fistshop:day:%s:%d:%d:%d", accountID, userID, dayID, dayCost)
		if _, err := s.spendCurrency(ctx, role, accountID, userID, "yuanbao", dayCost, walletKey, "activity:fistshop:day"); err != nil {
			return nil, err
		}
		charged = dayCost
		nums := s.fistDayNums(dayID, tier, dayCost)
		if err := s.grantFistNums(ctx, role, accountID, userID, nums, walletKey); err != nil {
			return nil, err
		}
		st.Fist.DailySelect = append(st.Fist.DailySelect, dayID)
		st.Fist.DailyTiers[strconv.FormatInt(dayID, 10)] = tier
		st.Fist.LastPaidDate = today
		next := s.content.FistShop.Days[strconv.FormatInt(dayID+1, 10)]
		st.Fist.Discount = min(300, max(st.Fist.Discount, max(day.Discount, next.Discount)))
		if int64(len(st.Fist.DailySelect)) >= 7 {
			st.Fist.SpecialState = 1
		}
		return map[string]any{
			"discountRate": st.Fist.Discount, "specialOfferState": st.Fist.SpecialState,
			"tierId": tier, "dayId": dayID, "reward": s.fistRewardRows(nums),
			"msg": "购买成功", "dataVer": intParam(params, 0, "dataVer"),
		}, nil
	})
	if err != nil {
		s.refundYuanbao(ctx, accountID, userID, charged, walletKey, "activity:fistshop:day:refund")
		return nil, err
	}
	return result, nil
}

// fistRollTier 按 dayConf.probability 摇出中奖档（1/2/3）。
func (s *Service) fistRollTier(dayID int64) int64 {
	day := s.content.FistShop.Days[strconv.FormatInt(dayID, 10)]
	prob := day.Probability
	if len(prob) == 0 {
		return 1
	}
	var total int64
	for _, p := range prob {
		total += max(0, p)
	}
	if total <= 0 {
		return 1
	}
	draw := randInt(1, total)
	var acc int64
	for i, p := range prob {
		acc += max(0, p)
		if draw <= acc {
			return int64(i + 1)
		}
	}
	return 1
}

// FistShopBuySpecial 实现 POST /api/v5/buy_fistFootShop_specialOffer。
func (s *Service) FistShopBuySpecial(ctx context.Context, accountID string, userID int64, params map[string]any) (map[string]any, error) {
	var charged int64
	walletKey := ""
	result, err := s.update(ctx, accountID, userID, func(role *roledata.Role, st *state) (map[string]any, error) {
		switch s.fistSpecialState(st) {
		case 2:
			return nil, failf(codeBusiness, ErrLimitReached, "已支付过特惠商品，不可重复支付！")
		case 0:
			// 官方 buyShopSpecialOffer: 需先完成 7 天日常支付才能购买特惠。
			return nil, failf(codeBusiness, ErrNotClaimable, "未满足特惠购买条件，无法购买")
		}
		dayCost := st.Fist.DayCost
		hi := dayCost * max(1, s.content.FistShop.Cost.Multiple)
		lo := max(1, s.content.FistShop.Cost.MinLimit)
		want := intParam(params, hi, "specialOfferCost")
		pay := hi
		if want > 0 {
			pay = max(lo, min(hi, want))
		}
		rate := float64(max(100, st.Fist.Discount)) / 100
		walletKey = fmt.Sprintf("activity:fistshop:special:%s:%d:%d", accountID, userID, pay)
		if _, err := s.spendCurrency(ctx, role, accountID, userID, "yuanbao", pay, walletKey, "activity:fistshop:special"); err != nil {
			return nil, err
		}
		charged = pay
		nums := s.fistSpecialNums(rate, pay)
		if err := s.grantFistNums(ctx, role, accountID, userID, nums, walletKey); err != nil {
			return nil, err
		}
		st.Fist.SpecialState = 2
		return map[string]any{
			"specialOfferCost": pay, "useDiscountRate": st.Fist.Discount,
			"reward": s.fistRewardRows(nums), "specialOfferState": 2,
			"msg": "购买成功", "dataVer": intParam(params, 0, "dataVer"),
		}, nil
	})
	if err != nil {
		s.refundYuanbao(ctx, accountID, userID, charged, walletKey, "activity:fistshop:special:refund")
		return nil, err
	}
	return result, nil
}
