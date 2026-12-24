package activity

import (
	"context"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
)

const danqingCurrencyID = "canyechoice"

// danqingActivity 解析并校验当前丹青阁活动。
func (s *Service) danqingActivity(st *state, params map[string]any) (string, DanqingWindow, bool) {
	activityID := strParam(params, "activityId", "activity_id")
	if activityID == "" {
		activityID = st.Danqing.CurrentActivityID
	}
	if activityID == "" {
		activityID = "danqingpavilion1"
	}
	window, ok := s.content.danqingWindow(activityID)
	if !ok {
		return "", DanqingWindow{}, false
	}
	st.Danqing.CurrentActivityID = activityID
	return activityID, window, true
}

// danqingActState 取（或创建）某活动的丹青阁状态。
func (s *danqingState) activity(activityID string) *danqingActState {
	act := s.Activities[activityID]
	if act == nil {
		act = &danqingActState{
			State:   map[string]int64{},
			Buy:     map[string]int64{},
			Items:   map[string][]int64{},
			Pending: map[string]*pendingClaimState{},
		}
		s.Activities[activityID] = act
	}
	if act.State == nil {
		act.State = map[string]int64{}
	}
	if act.Buy == nil {
		act.Buy = map[string]int64{}
	}
	if act.Items == nil {
		act.Items = map[string][]int64{}
	}
	if act.Pending == nil {
		act.Pending = map[string]*pendingClaimState{}
	}
	return act
}

// danqingWindowGifts 返回窗口内的礼包（按 id 升序）。
func (s *Service) danqingWindowGifts(window DanqingWindow) []DanqingGift {
	wanted := make(map[int64]struct{}, len(window.PoolList))
	for _, id := range window.PoolList {
		wanted[id] = struct{}{}
	}
	out := make([]DanqingGift, 0)
	for _, gift := range s.content.Danqing.Gifts {
		if _, ok := wanted[jackpotNumber(gift.JackpotID)]; ok {
			out = append(out, gift)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// jackpotNumber 提取奖池 id 里的数字（`rewardPool1` → 1）。
func jackpotNumber(jackpot string) int64 {
	digits := ""
	for _, r := range jackpot {
		if r >= '0' && r <= '9' {
			digits += string(r)
		}
	}
	n, _ := strconv.ParseInt(digits, 10, 64)
	return n
}

// danqingPoolRows 返回某礼包奖池的全部可选行（按 rid 升序）。
func (s *Service) danqingPoolRows(gift DanqingGift) []DanqingPool {
	out := make([]DanqingPool, 0)
	for _, pool := range s.content.Danqing.Pools {
		if pool.JackpotID == gift.JackpotID {
			out = append(out, pool)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].RID < out[j].RID })
	return out
}

// danqingPoolEntries 把奖池行展开成奖励条目（未知商品跳过）。
func (s *Service) danqingPoolEntries(pool DanqingPool) []map[string]any {
	out := make([]map[string]any, 0, len(pool.Gifts))
	for _, raw := range pool.Gifts {
		gid, num, ok := pair(raw)
		if !ok {
			continue
		}
		good, exists := s.content.storeGood(gid)
		if !exists {
			continue
		}
		out = append(out, map[string]any{
			"goodsId": gid, "id": gid, "itemId": good.ItemID, "name": good.Name,
			"num": num, "number": num, "type": 1,
		})
	}
	return out
}

// danqingPendingRows 汇总所选奖池行的奖励（带 rid）。
func (s *Service) danqingPendingRows(gift DanqingGift, rids []int64) []map[string]any {
	rows := make([]map[string]any, 0)
	pools := s.danqingPoolRows(gift)
	for _, rid := range rids {
		var pool *DanqingPool
		for i := range pools {
			if pools[i].RID == rid {
				pool = &pools[i]
				break
			}
		}
		if pool == nil {
			continue
		}
		for _, entry := range s.danqingPoolEntries(*pool) {
			row := map[string]any{}
			for k, v := range entry {
				row[k] = v
			}
			row["rid"] = rid
			rows = append(rows, row)
		}
	}
	return rows
}

// danqingRewardView 合并同商品奖励并去掉 rid（客户端展示用）。
func danqingRewardView(rows []map[string]any) []map[string]any {
	merged := make([]map[string]any, 0, len(rows))
	index := map[string]int{}
	for _, row := range rows {
		gid, _ := row["goodsId"].(string)
		if pos, ok := index[gid]; ok {
			total := number(merged[pos]["number"]) + number(row["number"])
			merged[pos]["number"] = total
			merged[pos]["num"] = total
			continue
		}
		copied := map[string]any{}
		for k, v := range row {
			if k == "rid" {
				continue
			}
			copied[k] = v
		}
		index[gid] = len(merged)
		merged = append(merged, copied)
	}
	return merged
}

// danqingChooseRids 按礼包类型选择奖池行。
func (s *Service) danqingChooseRids(gift DanqingGift, act *danqingActState, rid int64) ([]int64, error) {
	pools := s.danqingPoolRows(gift)
	used := map[int64]struct{}{}
	for _, id := range act.Items[strconv.FormatInt(gift.ID, 10)] {
		used[id] = struct{}{}
	}
	switch gift.Type {
	case 1:
		if len(pools) != 1 {
			return nil, failf(codeBusiness, ErrConfig, "固定类型奖池奖励必须唯一")
		}
		return []int64{pools[0].RID}, nil
	case 2:
		for _, pool := range pools {
			if pool.RID != rid {
				continue
			}
			if _, seen := used[rid]; seen {
				return nil, failf(codeBusiness, ErrAlreadyClaimed, "自选奖励不存在或已兑换过")
			}
			return []int64{rid}, nil
		}
		return nil, failf(codeBusiness, ErrUnknownReward, "自选奖励不存在或已兑换过")
	case 3:
		available := make([]DanqingPool, 0, len(pools))
		for _, pool := range pools {
			if gift.Reduplicate == 2 {
				if _, seen := used[pool.RID]; seen {
					continue
				}
			}
			available = append(available, pool)
		}
		if len(available) == 0 {
			return nil, failf(codeBusiness, ErrPoolEmpty, "随机奖池已抽空")
		}
		count := int(max(1, gift.RewardNumber))
		out := make([]int64, 0, count)
		for range count {
			if len(available) == 0 {
				break
			}
			weights := make([]int64, len(available))
			for i, pool := range available {
				weights[i] = max(1, int64(math.Round(pool.Weight*100)))
			}
			chosen := pickWeightedRandom(weights)
			out = append(out, available[chosen].RID)
			available = append(available[:chosen], available[chosen+1:]...)
		}
		return out, nil
	default:
		return nil, failf(codeBusiness, ErrConfig, "未知礼包类型")
	}
}

// DanqingInfo 实现 POST /api/v5/get_danqing_pavilion_info。
func (s *Service) DanqingInfo(ctx context.Context, accountID string, userID int64, params map[string]any) (map[string]any, error) {
	return s.update(ctx, accountID, userID, func(role *roledata.Role, st *state) (map[string]any, error) {
		activityID, window, ok := s.danqingActivity(st, params)
		if !ok {
			return nil, failf(codeBusiness, ErrUnknownActivity, "活动未开启或 activityId 不匹配")
		}
		act := st.Danqing.activity(activityID)
		gifts := s.danqingWindowGifts(window)
		curIDs := make([]string, 0, 2)
		for _, gift := range gifts {
			cid := gift.Money
			if cid == "" {
				cid = danqingCurrencyID
			}
			if _, seen := indexOf(curIDs, cid); !seen {
				curIDs = append(curIDs, cid)
			}
		}
		if len(curIDs) == 0 {
			curIDs = append(curIDs, danqingCurrencyID)
		}
		list := make([]any, 0, len(gifts))
		for _, gift := range gifts {
			gid := strconv.FormatInt(gift.ID, 10)
			total := max(1, gift.Number)
			bought := act.Buy[gid]
			pending := act.Pending[gid]
			stateValue := int64(0)
			switch {
			case pending != nil:
				stateValue = 1
			case bought >= total:
				stateValue = 2
			}
			show := map[string]any{}
			used := map[int64]struct{}{}
			for _, rid := range act.Items[gid] {
				used[rid] = struct{}{}
			}
			for _, pool := range s.danqingPoolRows(gift) {
				if gift.Type == 2 {
					if _, skip := used[pool.RID]; skip {
						continue
					}
				}
				if rows := s.danqingPoolEntries(pool); len(rows) > 0 {
					show[strconv.FormatInt(pool.RID, 10)] = rows
				}
			}
			var reward any = []any{}
			if pending != nil {
				reward = pending.Reward
			}
			discount := any(float64(1))
			if gift.Discount != nil {
				discount = *gift.Discount
			}
			list = append(list, map[string]any{
				"id": gift.ID, "text": firstString(gift.Text, fmt.Sprintf("珍品%d", gift.ID)),
				"state": stateValue, "rewardType": gift.Type, "price": int64(gift.Condition),
				"buyTimes": bought, "totalTimes": total, "reward": reward, "showList": show,
				"currencyId": firstString(gift.Money, curIDs[0]),
				"discount":   discount, "rewardNumber": max(1, gift.RewardNumber),
				"reduplicate": gift.Reduplicate, "retrievaltype": gift.Retrieval,
			})
		}
		currencyList := make([]any, 0, len(curIDs))
		for _, cid := range curIDs {
			meta := s.content.currencyMeta(cid)
			balanceValue, err := s.balance(ctx, role, accountID, userID, cid)
			if err != nil {
				return nil, err
			}
			currencyList = append(currencyList, map[string]any{
				"id": cid, "name": meta.Name, "num": balanceValue, "icon": meta.Icon, "unit": cid,
			})
		}
		mainCurrency := curIDs[0]
		mainBalance, err := s.balance(ctx, role, accountID, userID, mainCurrency)
		if err != nil {
			return nil, err
		}
		return map[string]any{
			"act_name":        danqingName(activityID),
			"detail_desc":     []string{"用" + currencyNames(s, curIDs) + "兑换名家真迹。", "每档购买后需领取，售罄后不可再买。"},
			"currency_name":   s.displayCurrency(mainCurrency),
			"currency_number": mainBalance,
			"currencyList":    currencyList,
			"list":            list,
		}, nil
	})
}

func danqingName(activityID string) string {
	switch activityID {
	case "danqingpavilion1":
		return "丹青阁"
	case "xinshenpavilion":
		return "心神阁"
	case "tenyearspay":
		return "拾光"
	case "cangwupavilion":
		return "藏武"
	}
	return "丹青阁"
}

func currencyNames(s *Service, ids []string) string {
	names := make([]string, 0, len(ids))
	for _, id := range ids {
		names = append(names, s.displayCurrency(id))
	}
	return strings.Join(names, "、")
}

func indexOf(list []string, value string) (int, bool) {
	for i, entry := range list {
		if entry == value {
			return i, true
		}
	}
	return 0, false
}

// DanqingExchange 实现 POST /api/v5/exchange_danqing_pavilion_item。
func (s *Service) DanqingExchange(ctx context.Context, accountID string, userID int64, params map[string]any) (map[string]any, error) {
	return s.update(ctx, accountID, userID, func(role *roledata.Role, st *state) (map[string]any, error) {
		activityID, window, ok := s.danqingActivity(st, params)
		if !ok {
			return nil, failf(codeBusiness, ErrUnknownActivity, "活动未开启或 activityId 不匹配")
		}
		giftID := intParam(params, 0, "id", "giftId")
		rid := intParam(params, 0, "rid")
		gift, found := danqingGiftInWindow(s.danqingWindowGifts(window), giftID)
		if !found {
			return nil, failf(codeBusiness, ErrUnknownReward, "礼包不属于当前活动窗口")
		}
		act := st.Danqing.activity(activityID)
		key := strconv.FormatInt(gift.ID, 10)
		if act.Pending[key] != nil {
			return nil, failf(codeBusiness, ErrPendingClaim, "请先领取奖励！")
		}
		total := max(1, gift.Number)
		bought := act.Buy[key]
		if bought >= total {
			return nil, failf(codeBusiness, ErrLimitReached, "该奖励已达到兑换上限")
		}
		rids, err := s.danqingChooseRids(gift, act, rid)
		if err != nil {
			return nil, err
		}
		rows := s.danqingPendingRows(gift, rids)
		if len(rows) == 0 {
			return nil, failf(codeBusiness, ErrConfig, "奖池没有有效商品")
		}
		currency := gift.Money
		if currency == "" {
			currency = danqingCurrencyID
		}
		discount := 1.0
		if gift.Discount != nil {
			discount = *gift.Discount
		}
		price := int64(math.Ceil(math.Max(0, gift.Condition) * discount))
		have, err := s.balance(ctx, role, accountID, userID, currency)
		if err != nil {
			return nil, err
		}
		if have < price {
			return nil, failf(codeBusiness, ErrInsufficientToken, "%s不足（需要 %d，现有 %d）",
				s.displayCurrency(currency), price, have)
		}
		if price > 0 {
			if _, err := s.spendCurrency(ctx, role, accountID, userID, currency, price,
				fmt.Sprintf("activity:danqing:%s:%d:%d:%d", accountID, userID, gift.ID, bought+1), "activity:danqing"); err != nil {
				return nil, err
			}
		}
		act.Buy[key] = bought + 1
		act.State[key] = 1
		act.Pending[key] = &pendingClaimState{
			RIDs: rids, Remaining: rows, Reward: danqingRewardView(rows),
		}
		left, err := s.balance(ctx, role, accountID, userID, currency)
		if err != nil {
			return nil, err
		}
		return map[string]any{
			"msg": "兑换成功，请点击领取", "currency_number": left, "currencyVersion": 0,
		}, nil
	})
}

func danqingGiftInWindow(gifts []DanqingGift, giftID int64) (DanqingGift, bool) {
	for _, gift := range gifts {
		if gift.ID == giftID {
			return gift, true
		}
	}
	return DanqingGift{}, false
}

// DanqingClaim 实现 POST /api/v5/get_danqing_pavilion_reward。
func (s *Service) DanqingClaim(ctx context.Context, accountID string, userID int64, params map[string]any) (map[string]any, error) {
	return s.update(ctx, accountID, userID, func(role *roledata.Role, st *state) (map[string]any, error) {
		activityID, window, ok := s.danqingActivity(st, params)
		if !ok {
			return nil, failf(codeBusiness, ErrUnknownActivity, "活动未开启或 activityId 不匹配")
		}
		giftID := intParam(params, 0, "id", "rewardId", "giftId")
		gift, found := danqingGiftInWindow(s.danqingWindowGifts(window), giftID)
		if !found {
			return nil, failf(codeBusiness, ErrUnknownReward, "礼包不属于当前活动窗口")
		}
		act := st.Danqing.activity(activityID)
		key := strconv.FormatInt(gift.ID, 10)
		pending := act.Pending[key]
		if pending == nil {
			return nil, failf(codeBusiness, ErrNotClaimable, "该档尚未兑换或已经领取")
		}
		for len(pending.Remaining) > 0 {
			row := pending.Remaining[0]
			gid, _ := row["goodsId"].(string)
			num := number(row["number"])
			if err := s.grantGood(ctx, role, accountID, userID, gid, num,
				fmt.Sprintf("activity:danqing:claim:%s:%d:%d:%d:%s", accountID, userID, gift.ID, len(pending.Remaining), gid),
				"activity:danqing:claim"); err != nil {
				return nil, err
			}
			pending.Remaining = pending.Remaining[1:]
		}
		bought := act.Buy[key]
		total := max(1, gift.Number)
		if bought < total {
			act.State[key] = 0
		} else {
			act.State[key] = 2
		}
		if gift.Reduplicate == 2 {
			used := map[int64]struct{}{}
			for _, id := range act.Items[key] {
				used[id] = struct{}{}
			}
			for _, id := range pending.RIDs {
				if id > 0 {
					used[id] = struct{}{}
				}
			}
			merged := make([]int64, 0, len(used))
			for id := range used {
				merged = append(merged, id)
			}
			sort.Slice(merged, func(i, j int) bool { return merged[i] < merged[j] })
			act.Items[key] = merged
		}
		delete(act.Pending, key)
		return map[string]any{
			"rewards": pending.Reward, "msg": "领取成功",
			"yashi_expired_time": s.now().Unix() + 365*86400, "currencyVersion": 0,
		}, nil
	})
}
