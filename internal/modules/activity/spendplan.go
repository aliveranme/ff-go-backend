package activity

import (
	"context"
	"strconv"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
)

// spendTiers 是消耗计划的三档金额（与客户端写死的 30/100/300 一致）。
var spendTiers = []int64{30, 100, 300}

// hashIndex 是确定性加权抽样用的字符哈希（与 Python 的 _hash_idx 同算法）。
func hashIndex(key string, n int64) int64 {
	if n <= 0 {
		return 0
	}
	var hash int64
	for _, r := range key {
		hash = (hash*131 + int64(r)) & 0x7FFFFFFF
	}
	return hash % n
}

// dailypayPick 按 weight 确定性抽一件幸运礼包商品（同一天/同一档结果一致）。
func (s *Service) dailypayPick(ids []int64, key string) int64 {
	type candidate struct {
		id     int64
		weight int64
	}
	rows := make([]candidate, 0, len(ids))
	for _, id := range ids {
		good, ok := s.content.Dailypay.Goods[strconv.FormatInt(id, 10)]
		if !ok || good.ID == "" {
			continue
		}
		rows = append(rows, candidate{id: id, weight: good.Weight})
	}
	if len(rows) == 0 {
		return 0
	}
	var total int64
	for _, row := range rows {
		total += max(0, row.weight)
	}
	if total <= 0 {
		return rows[hashIndex(key, int64(len(rows)))].id
	}
	draw := hashIndex(key, total)
	var acc int64
	for _, row := range rows {
		acc += max(0, row.weight)
		if draw < acc {
			return row.id
		}
	}
	return rows[len(rows)-1].id
}

// dailypayBase 构造官方每日充值 4 档礼包内容；total 来自注入的充值账。
func (s *Service) dailypayBase(activityID string, total int64) (map[string]any, int64) {
	base := map[string]any{}
	day := s.now().Format("20060102")
	for _, tier := range s.content.Dailypay.Tiers {
		items := make([]any, 0, 4)
		for _, raw := range tier.Gifts {
			giftKey, count, ok := pair(raw)
			if !ok {
				continue
			}
			meta, ok := s.content.Dailypay.Gifts[giftKey]
			if !ok {
				continue
			}
			picks := meta.Goods
			if meta.Type == 2 {
				picked := s.dailypayPick(meta.Goods, activityID+"|"+strconv.FormatInt(tier.Money, 10)+"|"+day)
				if picked == 0 {
					continue
				}
				picks = []int64{picked}
			}
			for _, goodsID := range picks {
				good, ok := s.content.Dailypay.Goods[strconv.FormatInt(goodsID, 10)]
				if !ok {
					continue
				}
				store, ok := s.content.storeGood(good.ID)
				if !ok {
					continue
				}
				num := max(1, good.Num) * count
				items = append(items, map[string]any{
					"itemId": store.ItemID, "id": store.ItemID, "name": store.Name,
					"number": num, "count": num, "imagePath": store.Icon,
					"showType": 1, "isVirtual": 0, "nameDes": "",
				})
			}
		}
		base[strconv.FormatInt(tier.Money, 10)] = items
	}
	return base, total
}

// SpendPlanList 实现 GET /api/v5/get_spend_plan_gift_list/{action}。
func (s *Service) SpendPlanList(ctx context.Context, accountID string, userID int64, params map[string]any) (map[string]any, error) {
	activityID := strParam(params, "action", "activityId", "activity_id")
	total := s.rechargeTotalOf(ctx, accountID, userID)
	return s.update(ctx, accountID, userID, func(_ *roledata.Role, st *state) (map[string]any, error) {
		return s.spendPlanBody(st, activityID, total), nil
	})
}

// spendPlanBody 按 activityId 分派两套契约。
func (s *Service) spendPlanBody(st *state, activityID string, rechargeTotal int64) map[string]any {
	switch activityID {
	case "dailyPay1":
		base, total := s.dailypayBase(activityID, rechargeTotal)
		list := map[string]any{}
		for key := range base {
			money, _ := strconv.ParseInt(key, 10, 64)
			stateValue := st.Spend.List[key]
			if stateValue == 0 && total >= money {
				stateValue = 1
			}
			list[key] = stateValue
		}
		return map[string]any{
			"config": map[string]any{"base": base, "strategy_id": 1},
			"list":   list, "shopping_money": total,
		}
	case "haoli_heguosui":
		tier := func(index int, money int64) map[string]any {
			goods := []Good{
				s.content.good(6 + index*2),
				s.content.good(7 + index*2),
				s.content.good(8 + index*2),
			}
			numbers := []int64{1, 2, 3}
			joined := ""
			for i, good := range goods {
				if i > 0 {
					joined += ";"
				}
				joined += good.ItemID + "," + strconv.FormatInt(numbers[i], 10)
			}
			return map[string]any{
				"idNum": index + 1,
				"name":  "累计充值 " + strconv.FormatInt(money, 10) + " 元宝",
				"image": goods[0].Icon, "timeText": "长期开放",
				"itemId": joined, "id": index + 1,
			}
		}
		first := make([]any, 0, len(spendTiers))
		second := make([]any, 0, len(spendTiers))
		status := map[string]any{}
		for i, money := range spendTiers {
			first = append(first, tier(i, money))
			second = append(second, tier(i, money*2))
			stateValue := st.Spend.List[strconv.FormatInt(money, 10)]
			if stateValue == 0 && i == 0 {
				stateValue = 1
			}
			status[strconv.Itoa(i+1)] = stateValue
		}
		return map[string]any{
			"spend_yuanbao":  st.Spend.Money,
			"first_yuanbao":  spendTiers[0],
			"second_yuanbao": spendTiers[0] * 2,
			"yuanbaoplan_reward": map[string]any{
				"first": first, "second": second,
			},
			"status": status,
		}
	}
	base := map[string]any{}
	for i, money := range spendTiers {
		entries := make([]any, 0, 3)
		for j, number := range []int64{1, 2, 3} {
			good := s.content.good(6 + i*2 + j)
			entries = append(entries, map[string]any{
				"itemId": good.ItemID, "id": good.ID, "name": good.Name,
				"number": number, "imagePath": good.Icon, "showType": 1,
				"nameDes": "", "isVirtual": 0, "count": number,
			})
		}
		base[strconv.FormatInt(money, 10)] = entries
	}
	list := map[string]any{}
	for i, money := range spendTiers {
		key := strconv.FormatInt(money, 10)
		stateValue := st.Spend.List[key]
		if stateValue == 0 && i == 0 {
			stateValue = 1
		}
		list[key] = stateValue
	}
	return map[string]any{
		"config": map[string]any{"base": base, "strategy_id": 1},
		"list":   list, "shopping_money": st.Spend.Money,
	}
}

// SpendPlanClaim 实现 POST /api/v5/receive_spend_plan_gift_list/{action}。
func (s *Service) SpendPlanClaim(ctx context.Context, accountID string, userID int64, params map[string]any) (map[string]any, error) {
	activityID := strParam(params, "action", "activityId", "activity_id")
	level := intParam(params, 0, "reward_lv", "idNum")
	rechargeTotal := s.rechargeTotalOf(ctx, accountID, userID)
	return s.update(ctx, accountID, userID, func(_ *roledata.Role, st *state) (map[string]any, error) {
		if activityID == "dailyPay1" {
			base, total := s.dailypayBase(activityID, rechargeTotal)
			if len(base) > 0 {
				keys := make([]int64, 0, len(base))
				for key := range base {
					value, err := strconv.ParseInt(key, 10, 64)
					if err == nil {
						keys = append(keys, value)
					}
				}
				sortInts(keys)
				key := level
				if _, ok := base[strconv.FormatInt(key, 10)]; !ok {
					if level >= 1 && int(level) <= len(keys) {
						key = keys[level-1]
					} else {
						key = keys[0]
					}
				}
				keyText := strconv.FormatInt(key, 10)
				if st.Spend.List[keyText] == 2 {
					return nil, failf(codeBusiness, ErrAlreadyClaimed, "该档位已领取")
				}
				if total < key {
					return nil, failf(codeBusiness, ErrNotClaimable, "累计充值未达到该档位")
				}
				st.Spend.List[keyText] = 2
				return map[string]any{"shopping_money": total, "list": st.Spend.List}, nil
			}
		}
		key := strconv.FormatInt(level, 10)
		valid := false
		for _, money := range spendTiers {
			if strconv.FormatInt(money, 10) == key {
				valid = true
				break
			}
		}
		if !valid {
			if level >= 1 && int(level) <= len(spendTiers) {
				key = strconv.FormatInt(spendTiers[level-1], 10)
			} else {
				key = strconv.FormatInt(spendTiers[0], 10)
			}
		}
		if st.Spend.List[key] == 2 {
			return nil, failf(codeBusiness, ErrAlreadyClaimed, "该档位已领取")
		}
		st.Spend.List[key] = 2
		if money, err := strconv.ParseInt(key, 10, 64); err == nil && money > st.Spend.Money {
			st.Spend.Money = money
		}
		good := s.content.good(6)
		return map[string]any{
			"data":           map[string]any{"name": good.Name, "number": 1, "id": good.ID},
			"shopping_money": st.Spend.Money, "list": st.Spend.List,
		}, nil
	})
}

func sortInts(values []int64) {
	for i := 1; i < len(values); i++ {
		for j := i; j > 0 && values[j] < values[j-1]; j-- {
			values[j], values[j-1] = values[j-1], values[j]
		}
	}
}
