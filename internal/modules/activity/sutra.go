package activity

import (
	"context"
	"fmt"
	"sort"
	"strconv"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
)

const sutraLevels = 5

// yashiExpired 读雅士特权到期时间 (与 shop/festival 同读 _shop.privilege)。
// 过期或未开通返回 0。
func (s *Service) yashiExpired(role *roledata.Role) int64 {
	shop, _ := role.Doc["_shop"].(map[string]any)
	privilege, _ := shop["privilege"].(map[string]any)
	until := number(privilege["yashi_expired_time"])
	if until > s.now().Unix() {
		return until
	}
	return 0
}

// sutraRefreshCost: 雅士凭特权按 refreshDiscount 计费, 否则 refreshMoney。
func (s *Service) sutraRefreshCost(role *roledata.Role) int64 {
	cfg := s.content.Sutra.Config
	if s.yashiExpired(role) > 0 && cfg.RefreshDiscount > 0 {
		return cfg.RefreshDiscount
	}
	return cfg.RefreshMoney
}

// sutraDiscountKey 对应官方 discount_status 的 "{levelType}_{goodsNum}"。
func sutraDiscountKey(row SutraGift) string {
	return fmt.Sprintf("%d:%d", row.LevelType, max(1, row.Number))
}

// SutraList 实现 POST /api/v5/get_sutra_pavilion_list。
func (s *Service) SutraList(ctx context.Context, accountID string, userID int64, params map[string]any) (map[string]any, error) {
	var (
		charged int64
		key     string
	)
	result, err := s.update(ctx, accountID, userID, func(role *roledata.Role, st *state) (map[string]any, error) {
		st.Sutra.rollover(s.now())
		if intParam(params, 0, "is_refresh", "isRefresh") != 0 {
			used := st.Sutra.RefreshUsed
			cost := int64(0)
			if used >= s.content.Sutra.Config.FreeTimes {
				cost = s.sutraRefreshCost(role)
			}
			if cost > 0 {
				key = fmt.Sprintf("activity:sutra:refresh:%s:%d:%d", accountID, userID, used)
				if _, err := s.spendCurrency(ctx, role, accountID, userID, "yuanbao", cost, key, "activity:sutra:refresh"); err != nil {
					return nil, err
				}
				charged = cost
			}
			st.Sutra.RefreshUsed++
			st.Sutra.Refresh++
		}
		return s.sutraListBody(role, st, params), nil
	})
	if err != nil {
		s.refundYuanbao(ctx, accountID, userID, charged, key, "activity:sutra:refresh:refund")
		return nil, err
	}
	return result, nil
}

// sutraListBody 构造藏经阁面板（覆盖层版本契约）。
func (s *Service) sutraListBody(role *roledata.Role, st *state, params map[string]any) map[string]any {
	rows := s.sutraShelf(st, params)
	pool := make([]any, 0, sutraLevels*4)
	for level := int64(1); level <= sutraLevels; level++ {
		levelRows := s.sutraLevelGifts(level)
		limit := min(4, len(levelRows))
		for i := range limit {
			row := levelRows[i]
			pool = append(pool, map[string]any{
				"levelType": level, "goodsId": row.GoodsID, "number": max(1, row.Number),
			})
		}
	}
	cost := int64(0)
	if st.Sutra.RefreshUsed >= s.content.Sutra.Config.FreeTimes {
		cost = s.sutraRefreshCost(role)
	}
	return map[string]any{
		"act_name":            "藏经阁",
		"detail_desc":         []string{"用元宝购买武学残页，每日可购买多次。", "江湖雅士购买残页享折扣。"},
		"buy_times":           st.Sutra.BuyTimes,
		"buy_limit":           s.content.Sutra.Config.BuyTimes,
		"refresh_currency":    "yuanbao",
		"refresh_cost":        cost,
		"yashiDiscountStatus": s.sutraYashiStatus(st),
		"yashiExpiredTime":    s.yashiExpired(role),
		"yashiDiscountInfo": map[string]any{
			"discount": s.content.Sutra.Config.DiscountsNum,
			"count":    s.content.Sutra.Config.Discounts,
		},
		"list":       rows,
		"rewardPool": pool,
	}
}

// sutraLevelGifts 返回某品质在售的货架行。
func (s *Service) sutraLevelGifts(level int64) []SutraGift {
	out := make([]SutraGift, 0, 64)
	for _, row := range s.content.Sutra.Gifts {
		if row.LevelType == level && row.Sell == 1 {
			out = append(out, row)
		}
	}
	return out
}

// sutraStock 返回某货架行剩余库存。
func (s *Service) sutraStock(st *state, row SutraGift) int64 {
	key := strconv.FormatInt(row.GiftID, 10)
	return max(0, row.Inventory-st.Sutra.Sold[key])
}

// sutraShelf 当前货架: 每品质按 shopSell 抽 n 行, 已买未领的行强制保留。
func (s *Service) sutraShelf(st *state, params map[string]any) []any {
	counts := map[int64]int{}
	for _, raw := range s.content.Sutra.Config.ShopSell {
		level, num, ok := pair(raw)
		if !ok {
			continue
		}
		parsed, err := strconv.ParseInt(level, 10, 64)
		if err != nil {
			continue
		}
		counts[parsed] = int(num)
	}
	activityID := strParam(params, "activity_id", "activityId")
	base := fmt.Sprintf("%s|%d|%s", gameDay(s.now()), st.Sutra.Refresh, activityID)
	out := make([]any, 0, sutraLevels*5)
	for level := int64(1); level <= sutraLevels; level++ {
		pool := make([]SutraGift, 0, 64)
		for _, row := range s.sutraLevelGifts(level) {
			if s.sutraStock(st, row) > 0 {
				pool = append(pool, row)
			}
		}
		n := counts[level]
		if n < 1 {
			n = 4
		}
		weights := make([]int64, len(pool))
		for i, row := range pool {
			weights[i] = max(1, row.Weight)
		}
		selector := newRNG(fmt.Sprintf("%s|%d", base, level))
		chosen := selector.pickN(weights, n)
		chosenIDs := map[int64]struct{}{}
		for _, idx := range chosen {
			chosenIDs[pool[idx].GiftID] = struct{}{}
			out = append(out, s.sutraEntry(st, pool[idx]))
		}
		for _, row := range s.sutraLevelGifts(level) {
			if _, ok := chosenIDs[row.GiftID]; ok {
				continue
			}
			if st.Sutra.State[strconv.FormatInt(row.GiftID, 10)] == 1 {
				out = append(out, s.sutraEntry(st, row))
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		left := out[i].(map[string]any)
		right := out[j].(map[string]any)
		li, _ := left["levelType"].(int64)
		ri, _ := right["levelType"].(int64)
		if li != ri {
			return li < ri
		}
		return number(left["id"]) < number(right["id"])
	})
	return out
}

// sutraEntry 构造一条货架行。
func (s *Service) sutraEntry(st *state, row SutraGift) map[string]any {
	key := strconv.FormatInt(row.GiftID, 10)
	stock := s.sutraStock(st, row)
	stateValue := st.Sutra.State[key]
	if stateValue == 0 && stock <= 0 {
		stateValue = 3
	}
	num := max(1, row.Number)
	return map[string]any{
		"id": row.GiftID, "goodsId": row.GoodsID, "number": num,
		"levelType": row.LevelType, "state": stateValue,
		"price": row.MoneyNumber, "discountPrice": row.DiscountPrice,
		"originalCost": row.OriginalCost, "currencyName": "元宝", "stock": stock,
		"rewards": []any{map[string]any{"id": row.GoodsID, "num": num, "number": num}},
	}
}

// sutraYashiStatus 构造 `yashiDiscountStatus[level][number]`。
func (s *Service) sutraYashiStatus(st *state) map[string]any {
	out := map[string]any{}
	for level := int64(1); level <= sutraLevels; level++ {
		nums := map[int64]struct{}{1: {}, 2: {}, 3: {}, 4: {}}
		for _, row := range s.sutraLevelGifts(level) {
			nums[max(1, row.Number)] = struct{}{}
		}
		ordered := make([]int64, 0, len(nums))
		for n := range nums {
			ordered = append(ordered, n)
		}
		sort.Slice(ordered, func(i, j int) bool { return ordered[i] < ordered[j] })
		row := map[string]any{}
		for _, n := range ordered {
			key := fmt.Sprintf("%d:%d", level, n)
			row[strconv.FormatInt(n, 10)] = st.Sutra.YashiUsed[key]
		}
		out[strconv.FormatInt(level, 10)] = row
	}
	return out
}

// sutraRowFromParams 解析 rewardId/id；giftId 优先, 兼容 goodsId 反查。
func (s *Service) sutraRowFromParams(params map[string]any) (SutraGift, bool) {
	rid := strParam(params, "rewardId", "id")
	if rid == "" {
		return SutraGift{}, false
	}
	if row, ok := s.content.sutraGift(rid); ok {
		return row, true
	}
	return s.content.sutraGiftByGoods(rid)
}

// SutraClaim 实现 POST /api/v5/get_sutra_pavilion_goods（领取已购商品）。
func (s *Service) SutraClaim(ctx context.Context, accountID string, userID int64, params map[string]any) (map[string]any, error) {
	row, ok := s.sutraRowFromParams(params)
	if !ok {
		return nil, failf(codeBusiness, ErrUnknownGoods, "商品不存在或已下架。")
	}
	key := strconv.FormatInt(row.GiftID, 10)
	return s.update(ctx, accountID, userID, func(role *roledata.Role, st *state) (map[string]any, error) {
		st.Sutra.rollover(s.now())
		if st.Sutra.State[key] != 1 {
			return nil, failf(codeBusiness, ErrNotClaimable, "该商品尚未购买或已经领取。")
		}
		number := max(1, row.Number)
		walletKey := fmt.Sprintf("activity:sutra:claim:%s:%d:%s", accountID, userID, key)
		if err := s.grantGood(ctx, role, accountID, userID, row.GoodsID, number, walletKey, "activity:sutra:claim"); err != nil {
			return nil, err
		}
		st.Sutra.State[key] = 2
		return map[string]any{
			"reward": s.shopReward(row.GoodsID, number), "msg": "领取成功", "currencyVersion": 0,
		}, nil
	})
}

// SutraBuy 实现 POST /api/v5/buy_sutra_pavilion_goods。
func (s *Service) SutraBuy(ctx context.Context, accountID string, userID int64, params map[string]any) (map[string]any, error) {
	row, ok := s.sutraRowFromParams(params)
	if !ok {
		return nil, failf(codeBusiness, ErrUnknownGoods, "商品不存在或已下架。")
	}
	key := strconv.FormatInt(row.GiftID, 10)
	var (
		charged   int64
		walletKey string
	)
	result, err := s.update(ctx, accountID, userID, func(role *roledata.Role, st *state) (map[string]any, error) {
		st.Sutra.rollover(s.now())
		if st.Sutra.BuyTimes >= s.content.Sutra.Config.BuyTimes {
			return nil, failf(codeBusiness, ErrLimitReached, "今日购买次数已达上限。")
		}
		walletKey = fmt.Sprintf("activity:sutra:buy:%s:%d:%s:%d", accountID, userID, key, st.Sutra.BuyTimes)
		if stateValue := st.Sutra.State[key]; stateValue != 0 {
			return nil, failf(codeBusiness, ErrAlreadyClaimed, "该商品已经购买。")
		}
		if s.sutraStock(st, row) <= 0 {
			return nil, failf(codeBusiness, ErrSoldOut, "该商品已售罄。")
		}
		discountKey := sutraDiscountKey(row)
		useDiscount := s.yashiExpired(role) > 0 && st.Sutra.YashiUsed[discountKey] < s.content.Sutra.Config.Discounts
		price := row.MoneyNumber
		if useDiscount && row.DiscountPrice > 0 {
			price = row.DiscountPrice
		}
		if price > 0 {
			if _, err := s.spendCurrency(ctx, role, accountID, userID, "yuanbao", price, walletKey, "activity:sutra:buy"); err != nil {
				return nil, err
			}
			charged = price
		}
		if useDiscount {
			st.Sutra.YashiUsed[discountKey]++
		}
		st.Sutra.BuyTimes++
		st.Sutra.Sold[key]++
		st.Sutra.State[key] = 1
		number := max(1, row.Number)
		return map[string]any{
			"msg":             "购买成功，请点击「领取」拿到物品",
			"buy_times":       st.Sutra.BuyTimes,
			"reward":          s.shopReward(row.GoodsID, number),
			"currencyVersion": 0,
		}, nil
	})
	if err != nil {
		s.refundYuanbao(ctx, accountID, userID, charged, walletKey, "activity:sutra:buy:refund")
		return nil, err
	}
	return result, nil
}
