package activity

import (
	"context"
	"sort"
	"strconv"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
)

// cuilianBuyTimes 返回某礼包累计购买次数（旧档 stock 语义已按库存折算）。
func (s *Service) cuilianBuyTimes(act *cuilianState, gift CuilianGift) int64 {
	key := strconv.FormatInt(gift.ID, 10)
	if _, ok := act.BuyTimes[key]; !ok {
		act.BuyTimes[key] = 0
	}
	return max(0, act.BuyTimes[key])
}

// cuilianState 返回（state, stock）: 1=待领取, 2=已售罄/已结束, 0=可购买。
func (s *Service) cuilianState(act *cuilianState, gift CuilianGift) (int64, int64) {
	key := strconv.FormatInt(gift.ID, 10)
	stock := max(0, gift.Inventory-s.cuilianBuyTimes(act, gift))
	if _, ok := act.State[key]; !ok {
		if stock <= 0 {
			act.State[key] = 2
		} else {
			act.State[key] = 0
		}
	}
	if act.State[key] == 1 {
		return 1, stock
	}
	if stock <= 0 {
		act.State[key] = 2
	}
	return act.State[key], stock
}

// cuilianPrice 返回礼包支持的价格（元宝/鎏金叶）。
func cuilianPrice(gift CuilianGift) []any {
	out := make([]any, 0, 2)
	if gift.NeedYuanbao >= 0 {
		out = append(out, map[string]any{"priceUnit": "yuanbao", "number": gift.NeedYuanbao})
	}
	if gift.NeedIntegra >= 0 {
		out = append(out, map[string]any{"priceUnit": "liujinye", "number": gift.NeedIntegra})
	}
	return out
}

// CuilianList 实现 POST /api/v5/get_cuiLianCaiLiao_store_list。
func (s *Service) CuilianList(ctx context.Context, accountID string, userID int64, params map[string]any) (map[string]any, error) {
	return s.update(ctx, accountID, userID, func(role *roledata.Role, st *state) (map[string]any, error) {
		buy := make([]any, 0, len(s.content.Cuilian.Gifts))
		for _, gift := range s.content.Cuilian.Gifts {
			if gift.WhetherSell != 1 {
				continue
			}
			stateValue, stock := s.cuilianState(&st.Cuilian, gift)
			rewards := make([]any, 0, len(gift.Rewards))
			for _, raw := range gift.Rewards {
				gid, num, ok := pair(raw)
				if !ok {
					continue
				}
				rewards = append(rewards, map[string]any{"id": gid, "num": num})
			}
			buy = append(buy, map[string]any{
				"id": gift.ID, "type": gift.Type, "state": stateValue,
				"rewards": rewards, "text": gift.Name, "price": cuilianPrice(gift),
				"stock": stock, "original_price": gift.OriginalPrice,
			})
		}
		exchange := make([]any, 0, len(s.content.Cuilian.Exchanges))
		for _, row := range s.content.Cuilian.Exchanges {
			exchange = append(exchange, map[string]any{
				"id": row.ID, "type": row.Type, "goodsId": row.GoodsID, "integral": row.Integral,
			})
		}
		sort.Slice(exchange, func(i, j int) bool {
			return number(exchange[i].(map[string]any)["id"]) < number(exchange[j].(map[string]any)["id"])
		})
		yuanbao, err := s.balance(ctx, role, accountID, userID, "yuanbao")
		if err != nil {
			return nil, err
		}
		return map[string]any{
			"act_name":        "易金圩市",
			"detail_time":     "",
			"detail_desc":     []string{"购买淬炼材料礼包，多余材料可兑换鎏金叶。"},
			"integral_number": st.Cuilian.Integral,
			"integral_limit":  s.content.Cuilian.IntegralLimit,
			"currency_list": []any{
				map[string]any{"id": "yuanbao", "name": "元宝", "number": yuanbao},
				map[string]any{"id": "liujinye", "name": "鎏金叶", "number": role.Currency("liujinye")},
			},
			"buy_list":        buy,
			"exchange_list":   exchange,
			"currencyVersion": intParam(params, 0, "currencyVersion"),
		}, nil
	})
}

// CuilianBuy 实现 POST /api/v5/buy_cuiLianCaiLiao_store_goods。
func (s *Service) CuilianBuy(ctx context.Context, accountID string, userID int64, params map[string]any) (map[string]any, error) {
	giftID := intParam(params, 0, "id", "giftId")
	var charged int64
	chargedCurrency := ""
	walletKey := ""
	result, err := s.update(ctx, accountID, userID, func(role *roledata.Role, st *state) (map[string]any, error) {
		gift, ok := s.content.cuilianGift(giftID)
		if !ok {
			return nil, failf(codeBusiness, ErrUnknownGoods, "参数错误")
		}
		stateValue, stock := s.cuilianState(&st.Cuilian, gift)
		if stateValue == 1 {
			return nil, failf(codeBusiness, ErrPendingClaim, "请先领取奖励再购买")
		}
		if stateValue == 2 || stock <= 0 {
			return nil, failf(codeBusiness, ErrSoldOut, "已售罄")
		}
		unit := strParam(params, "currencyId", "currency_id")
		price := int64(-1)
		for _, row := range cuilianPrice(gift) {
			entry := row.(map[string]any)
			if entry["priceUnit"] == unit {
				price = number(entry["number"])
				break
			}
		}
		if price < 0 {
			return nil, failf(codeBusiness, ErrInvalidRequest, "该礼包不支持此货币")
		}
		have, err := s.balance(ctx, role, accountID, userID, unit)
		if err != nil {
			return nil, err
		}
		if have < price {
			return nil, failf(codeBusiness, ErrInsufficientToken, "所需消耗%s不足，购买失败", s.displayCurrency(unit))
		}
		if price > 0 {
			walletKey = "activity:cuilian:buy:" + accountID + ":" + strconv.FormatInt(userID, 10) +
				":" + strconv.FormatInt(gift.ID, 10) + ":" + strconv.FormatInt(s.cuilianBuyTimes(&st.Cuilian, gift)+1, 10)
			if _, err := s.spendCurrency(ctx, role, accountID, userID, unit, price, walletKey, "activity:cuilian:buy"); err != nil {
				return nil, err
			}
			if unit == "yuanbao" {
				charged = price
				chargedCurrency = unit
			}
		}
		key := strconv.FormatInt(gift.ID, 10)
		st.Cuilian.BuyTimes[key] = s.cuilianBuyTimes(&st.Cuilian, gift) + 1
		st.Cuilian.State[key] = 1
		left, err := s.balance(ctx, role, accountID, userID, unit)
		if err != nil {
			return nil, err
		}
		return map[string]any{
			"currencyVersion": intParam(params, 0, "currencyVersion"),
			"currency":        map[string]any{unit: left},
		}, nil
	})
	if err != nil {
		if chargedCurrency == "yuanbao" {
			s.refundYuanbao(ctx, accountID, userID, charged, walletKey, "activity:cuilian:buy:refund")
		}
		return nil, err
	}
	return result, nil
}

// CuilianExchange 实现 POST /api/v5/exchange_cuiLianCaiLiao_store_integral。
func (s *Service) CuilianExchange(ctx context.Context, accountID string, userID int64, params map[string]any) (map[string]any, error) {
	exchangeID := intParam(params, 0, "id")
	count := intParam(params, 0, "num", "number")
	if count <= 0 {
		return nil, failf(codeBusiness, ErrInvalidRequest, "兑换数量无效")
	}
	return s.update(ctx, accountID, userID, func(role *roledata.Role, st *state) (map[string]any, error) {
		row, ok := s.content.cuilianExchange(exchangeID)
		if !ok {
			return nil, failf(codeBusiness, ErrUnknownReward, "兑换项不存在")
		}
		material, exists := s.content.storeGood(row.GoodsID)
		if !exists {
			return nil, failf(codeBusiness, ErrUnknownGoods, "材料配置不存在")
		}
		have := ownedItem(role, material.ItemID)
		if have < count {
			return nil, failf(codeBusiness, ErrInsufficientItem, "材料不足，需要 %d", count)
		}
		gain := row.Integral * count
		limit := s.content.Cuilian.IntegralLimit
		if limit > 0 && st.Cuilian.Integral+gain > limit {
			return nil, failf(codeBusiness, ErrLimitReached, "积分已达上限，兑换失败")
		}
		if _, err := spendItem(role, material.ItemID, count); err != nil {
			return nil, failf(codeBusiness, ErrInsufficientItem, "材料扣除失败")
		}
		if _, err := s.addCurrency(ctx, role, accountID, userID, "liujinye", gain, "", "activity:cuilian:exchange"); err != nil {
			return nil, err
		}
		st.Cuilian.Integral += gain
		return map[string]any{
			"items":           []any{map[string]any{"id": row.GoodsID, "num": -count}},
			"integral_number": st.Cuilian.Integral,
			"currencyVersion": intParam(params, 0, "currencyVersion"),
		}, nil
	})
}

// CuilianClaim 实现 POST /api/v5/get_cuiLianCaiLiao_store_reward。
func (s *Service) CuilianClaim(ctx context.Context, accountID string, userID int64, params map[string]any) (map[string]any, error) {
	rid := intParam(params, 0, "rid", "id")
	return s.update(ctx, accountID, userID, func(role *roledata.Role, st *state) (map[string]any, error) {
		gift, ok := s.content.cuilianGift(rid)
		if !ok {
			return nil, failf(codeBusiness, ErrUnknownGoods, "参数错误")
		}
		key := strconv.FormatInt(gift.ID, 10)
		pending := st.Cuilian.Pending[key]
		if pending == nil {
			stateValue, _ := s.cuilianState(&st.Cuilian, gift)
			if stateValue != 1 {
				if stateValue == 0 {
					return nil, failf(codeBusiness, ErrNotPurchased, "请先购买")
				}
				return nil, failf(codeBusiness, ErrSoldOut, "已售罄")
			}
			rows := make([]map[string]any, 0, len(gift.Rewards))
			for _, raw := range gift.Rewards {
				gid, num, ok := pair(raw)
				if !ok {
					continue
				}
				rows = append(rows, map[string]any{"id": gid, "num": num, "number": num})
			}
			if len(rows) == 0 {
				return nil, failf(codeBusiness, ErrConfig, "奖励数据缺失")
			}
			pending = &pendingClaimState{Remaining: rows, Reward: rows}
			st.Cuilian.Pending[key] = pending
		}
		if len(pending.Remaining) == 0 && len(pending.Reward) == 0 {
			return nil, failf(codeBusiness, ErrConfig, "奖励数据缺失")
		}
		for len(pending.Remaining) > 0 {
			row := pending.Remaining[0]
			gid, _ := row["id"].(string)
			num := number(row["num"])
			grantKey := "activity:cuilian:claim:" + accountID + ":" + strconv.FormatInt(userID, 10) +
				":" + key + ":" + strconv.Itoa(len(pending.Remaining))
			if err := s.grantGood(ctx, role, accountID, userID, gid, num, grantKey, "activity:cuilian:claim"); err != nil {
				return nil, err
			}
			pending.Remaining = pending.Remaining[1:]
		}
		left := max(0, gift.Inventory-s.cuilianBuyTimes(&st.Cuilian, gift))
		if left <= 0 {
			st.Cuilian.State[key] = 2
		} else {
			st.Cuilian.State[key] = 0
		}
		delete(st.Cuilian.Pending, key)
		return map[string]any{
			"rewards": pending.Reward, "msg": "领取成功",
			"dataVer":            intParam(params, 0, "dataVer"),
			"yashi_expired_time": s.now().Unix() + 365*86400,
			"currencyVersion":    intParam(params, 0, "currencyVersion"),
		}, nil
	})
}
