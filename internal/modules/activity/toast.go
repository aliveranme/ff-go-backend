package activity

import (
	"context"
	"strconv"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
)

// festivalRows 按官方档位现算 state（2 已领 / 1 达标 / 0 未达标）。
func festivalRows(content FestivalContent, count int64, claimed map[string]int64) []any {
	rows := make([]any, 0, len(content.Tiers))
	for _, tier := range content.Tiers {
		stateValue := int64(0)
		if claimed != nil && claimed[strconv.FormatInt(tier.RID, 10)] != 0 {
			stateValue = 2
		} else if count >= tier.AwardLim {
			stateValue = 1
		}
		giftIDs := make([]any, 0, len(tier.GiftIDs))
		for _, id := range tier.GiftIDs {
			if id >= 0 {
				giftIDs = append(giftIDs, id)
			}
		}
		rows = append(rows, map[string]any{
			"rid": tier.RID, "state": stateValue, "gift_ids": giftIDs,
			"rtype": tier.RType, "award_limit": tier.AwardLim, "level": tier.Level,
		})
	}
	return rows
}

// festivalGiftList 构造 `gifts_list`（map: tostring(giftId) -> 商品数组）。
func festivalGiftList(content FestivalContent, fallback func(int, int) []Good) map[string]any {
	out := make(map[string]any, len(content.Gifts))
	for gid, rows := range content.Gifts {
		items := make([]any, 0, len(rows))
		for _, row := range rows {
			items = append(items, rewardGoods(row.ID, row.Num))
		}
		out[gid] = items
	}
	if len(out) == 0 && fallback != nil {
		for i, good := range fallback(0, 3) {
			out[strconv.Itoa(i+1)] = []any{rewardGoods(good.ID, 1)}
		}
	}
	return out
}

// festivalJackpot 展示随机奖池全量（商品键）。
func festivalJackpot(content FestivalContent) []any {
	out := make([]any, 0, len(content.Jackpot))
	for _, row := range content.Jackpot {
		if row.GoodsID == "" {
			continue
		}
		out = append(out, rewardGoods(row.GoodsID, max(1, row.Number)))
	}
	return out
}

// festivalPick 按 prob 权重抽一件随机奖励。
func festivalPick(content FestivalContent) []any {
	pool := make([]JackpotRow, 0, len(content.Jackpot))
	for _, row := range content.Jackpot {
		if row.GoodsID != "" {
			pool = append(pool, row)
		}
	}
	if len(pool) == 0 {
		return nil
	}
	weights := make([]int64, len(pool))
	for i, row := range pool {
		weights[i] = max(1, row.Prob)
	}
	chosen := pool[pickWeightedRandom(weights)]
	return []any{rewardGoods(chosen.GoodsID, max(1, chosen.Number))}
}

// reservedBlank 是客户端写死的三个共饮档键。
func reservedBlank() map[string]any {
	return map[string]any{"1": 2, "10": 20, "50": 100, "2": 4, "5": 10}
}

// ToastList 实现 GET /api/v5/get_toast_reward_list。
func (s *Service) ToastList(ctx context.Context, accountID string, userID int64, _ map[string]any) (map[string]any, error) {
	role, st, err := s.inspect(ctx, accountID, userID)
	if err != nil {
		return nil, err
	}
	content := s.content.Toast
	return map[string]any{
		"act_name": "醉仙楼",
		"detail_desc": []string{"共饮一次可获得奖励，共饮次数越多奖励越好。",
			"组团共饮可领取团队奖励。"},
		"help_desc":        "共饮需要消耗酒钱，酒钱可用碎银购买。",
		"personal_count":   st.Toast.Count,
		"collective_count": max(0, st.Toast.Count-2),
		"baiduo":           role.Currency("baiduo"),
		"reserved_blank":   reservedBlank(),
		"is_toast":         true,
		"gifts_list":       festivalGiftList(content, func(start, n int) []Good { return s.content.goodsN(start, n) }),
		"list":             festivalRows(content, st.Toast.Count, st.Toast.State),
		"expel_reward":     festivalJackpot(content),
	}, nil
}

// ToastClaim 实现 POST /api/v5/get_toast_reward。
func (s *Service) ToastClaim(ctx context.Context, accountID string, userID int64, params map[string]any) (map[string]any, error) {
	return s.update(ctx, accountID, userID, func(_ *roledata.Role, st *state) (map[string]any, error) {
		rid := intParam(params, 1, "rewardId", "rid")
		var tier *FestivalTier
		for i := range s.content.Toast.Tiers {
			if s.content.Toast.Tiers[i].RID == rid {
				tier = &s.content.Toast.Tiers[i]
				break
			}
		}
		if st.Toast.State[strconv.FormatInt(rid, 10)] != 0 {
			return nil, failf(codeBusiness, ErrAlreadyClaimed, "该档奖励已经领取")
		}
		if tier == nil || tier.AwardLim <= 0 || st.Toast.Count < tier.AwardLim {
			return nil, failf(codeBusiness, ErrNotClaimable, "共饮次数不足，无法领取该档")
		}
		giftID := intParam(params, 0, "giftId", "gift_id")
		if !containsInt(tier.GiftIDs, giftID) {
			if len(tier.GiftIDs) > 0 {
				giftID = tier.GiftIDs[0]
			} else {
				giftID = 0
			}
		}
		var rows any
		if giftID != 0 {
			rows = s.content.Toast.Gifts[strconv.FormatInt(giftID, 10)]
		}
		items, ok := rows.([]RewardPair)
		if !ok || len(items) == 0 {
			fallback := make([]any, 0, 2)
			for _, good := range s.content.goodsN(int(36+(rid-1)*2), 2) {
				fallback = append(fallback, rewardGoods(good.ID, 1))
			}
			rows = fallback
		} else {
			converted := make([]any, 0, len(items))
			for _, item := range items {
				converted = append(converted, rewardGoods(item.ID, item.Num))
			}
			rows = converted
		}
		st.Toast.State[strconv.FormatInt(rid, 10)] = 2
		return map[string]any{"rewards": rows, "newDataVer": 1, "msg": "领取成功"}, nil
	})
}

// ToastDrink 实现 POST /api/v5/toast_qian。
func (s *Service) ToastDrink(ctx context.Context, accountID string, userID int64, params map[string]any) (map[string]any, error) {
	count := intParam(params, 1, "number", "num")
	if count < 1 {
		count = 1
	}
	return s.update(ctx, accountID, userID, func(role *roledata.Role, st *state) (map[string]any, error) {
		if _, err := s.spendCurrency(ctx, role, accountID, userID, "baiduo", count,
			"", "activity:toast:drink"); err != nil {
			return nil, failf(codeBusiness, ErrInsufficientToken, "佳酿不足，无法共饮 %d 坛", count)
		}
		st.Toast.Drink += count
		st.Toast.Count += count
		canye := 60 * count
		if _, err := s.addCurrency(ctx, role, accountID, userID, "canyechoice", canye, "", "activity:toast:drink"); err != nil {
			return nil, err
		}
		rewards := festivalPick(s.content.Toast)
		if len(rewards) == 0 {
			rewards = make([]any, 0, 2)
			for _, good := range s.content.goodsN(36+int(st.Toast.Drink)%4, 2) {
				rewards = append(rewards, rewardGoods(good.ID, 1))
			}
		}
		return map[string]any{
			"baiduo": role.Currency("baiduo"), "rewards": rewards,
			"msg": "共饮成功，醉仙武意 +" + strconv.FormatInt(canye, 10),
		}, nil
	})
}

// NianList 实现 GET /api/v5/get_expel_reward_list。
func (s *Service) NianList(ctx context.Context, accountID string, userID int64, _ map[string]any) (map[string]any, error) {
	role, st, err := s.inspect(ctx, accountID, userID)
	if err != nil {
		return nil, err
	}
	content := s.content.Nian
	bianpao := role.Currency("bianpao")
	return map[string]any{
		"act_name": "年兽",
		"detail_desc": []string{"用爆竹驱赶年兽，驱赶成功可得奖励。",
			"全服驱赶进度达标可领集体奖励。"},
		"help_desc":        "爆竹可用元宝购买。",
		"personal_count":   st.Nian.Count,
		"collective_count": max(0, st.Nian.Count-2),
		"bianpao":          bianpao,
		"baiduo":           bianpao,
		"reserved_blank":   reservedBlank(),
		"is_toast":         false,
		"gifts_list":       festivalGiftList(content, func(start, n int) []Good { return s.content.goodsN(start, n) }),
		"list":             festivalRows(content, st.Nian.Count, st.Nian.Claimed),
		"expel_reward":     festivalJackpot(content),
	}, nil
}

func containsInt(list []int64, value int64) bool {
	for _, entry := range list {
		if entry == value {
			return true
		}
	}
	return false
}
