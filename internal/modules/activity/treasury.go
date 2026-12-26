package activity

import (
	"context"
	"fmt"
	"strconv"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
)

// TreasuryInfo 实现 POST /api/v5/get_treasury_info。
func (s *Service) TreasuryInfo(ctx context.Context, accountID string, userID int64, _ map[string]any) (map[string]any, error) {
	return s.update(ctx, accountID, userID, func(role *roledata.Role, st *state) (map[string]any, error) {
		return s.treasuryInfoBody(role, st), nil
	})
}

// treasuryInfoBody 构造地仓府库面板。
func (s *Service) treasuryInfoBody(role *roledata.Role, st *state) map[string]any {
	pool := s.treasuryPool(st)
	byID := map[int64]TreasuryRandom{}
	for _, row := range s.content.Treasury.Random {
		byID[row.ID] = row
	}
	awards := make([]any, 0, len(pool))
	for i, fallback := range pool {
		index := int64(i + 1)
		awardID := st.Treasury.Drawn[strconv.FormatInt(index, 10)]
		row := fallback
		if found, ok := byID[awardID]; ok {
			row = found
		}
		good := StoreGood{}
		num := int64(0)
		if len(row.Gift) >= 2 {
			gid, giftNum, ok := pair(row.Gift)
			if ok {
				num = giftNum
				good = s.content.Store[gid]
			}
		}
		stateValue := int64(0)
		if awardID != 0 {
			stateValue = 1
		}
		awards = append(awards, map[string]any{
			"id": index, "state": stateValue, "awardId": awardID, "num": num,
			"gifttype": row.GiftType, "jackpottype": row.JackpotType,
			"icon": good.Icon, "name": good.Name, "comment": firstString(row.Comment, good.Name),
		})
	}
	return map[string]any{
		"act_name":              "地仓府库",
		"detail_desc":           []string{"消耗密钥开启宝箱，逐层深入府库。", "每层都有大奖，通关可得进度奖励。"},
		"help_desc":             "密钥可通过日常活动获得。",
		"secret_num1":           role.Currency("miyao"),
		"secret_num2":           st.Treasury.N2,
		"progress_award_states": s.treasuryProgress(st),
		"random_award_list": map[string]any{
			"floorNum":      st.Treasury.Floor,
			"random_awards": awards,
		},
	}
}

// treasuryPool 返回当前层的随机奖池（每 5 层切到珍稀池）。
func (s *Service) treasuryPool(st *state) []TreasuryRandom {
	want := int64(1)
	if st.Treasury.Floor%5 == 0 {
		want = 2
	}
	out := make([]TreasuryRandom, 0, len(s.content.Treasury.Random))
	for _, row := range s.content.Treasury.Random {
		if row.JackpotType == want {
			out = append(out, row)
		}
	}
	return out
}

// treasuryProgress 按累计消耗计算进度奖状态（1 达标 / 2 已领）。
func (s *Service) treasuryProgress(st *state) []any {
	out := make([]any, 0, len(s.content.Treasury.Progress))
	for i, row := range s.content.Treasury.Progress {
		id := row.ID
		if id == 0 {
			id = int64(i + 1)
		}
		key := strconv.FormatInt(id, 10)
		stateValue := st.Treasury.Progress[key]
		if stateValue == 0 && st.Treasury.N2 >= row.Condition {
			stateValue = 1
		}
		st.Treasury.Progress[key] = stateValue
		out = append(out, stateValue)
	}
	return out
}

// TreasuryDraw 实现 POST /api/v5/treasury_lottery。
func (s *Service) TreasuryDraw(ctx context.Context, accountID string, userID int64, params map[string]any) (map[string]any, error) {
	indices := intList(params, "indexList")
	if len(indices) == 0 {
		return nil, failf(codeBusiness, ErrInvalidRequest, "请选择要开启的格子")
	}
	return s.update(ctx, accountID, userID, func(role *roledata.Role, st *state) (map[string]any, error) {
		pool := s.treasuryPool(st)
		seen := map[int64]struct{}{}
		for _, grid := range indices {
			if grid <= 0 || int(grid) > len(pool) {
				return nil, failf(codeBusiness, ErrInvalidRequest, "格子参数无效")
			}
			if _, dup := seen[grid]; dup {
				return nil, failf(codeBusiness, ErrInvalidRequest, "格子参数无效")
			}
			seen[grid] = struct{}{}
			if st.Treasury.Drawn[strconv.FormatInt(grid, 10)] != 0 {
				return nil, failf(codeBusiness, ErrAlreadyClaimed, "该格子已经开启")
			}
		}
		drawnAwards := map[int64]struct{}{}
		for _, awardID := range st.Treasury.Drawn {
			drawnAwards[awardID] = struct{}{}
		}
		available := make([]TreasuryRandom, 0, len(pool))
		for _, row := range pool {
			if _, drawn := drawnAwards[row.ID]; !drawn {
				available = append(available, row)
			}
		}
		selected := make([]int64, 0, len(indices))
		for range indices {
			if len(available) == 0 {
				return nil, failf(codeBusiness, ErrPoolEmpty, "当前层奖池已抽空")
			}
			weights := make([]int64, len(available))
			for i, row := range available {
				weights[i] = max(0, row.Weight)
			}
			var total int64
			for _, w := range weights {
				total += w
			}
			if total <= 0 {
				return nil, failf(codeBusiness, ErrConfig, "当前层奖池权重异常")
			}
			chosen := pickWeightedRandom(weights)
			selected = append(selected, available[chosen].ID)
			available = append(available[:chosen], available[chosen+1:]...)
		}
		cost := int64(len(indices))
		if _, err := s.spendCurrency(ctx, role, accountID, userID, "miyao", cost,
			fmt.Sprintf("activity:treasury:draw:%s:%d:%d", accountID, userID, st.Treasury.N2+cost), "activity:treasury:draw"); err != nil {
			return nil, failf(codeBusiness, ErrInsufficientToken, "密钥数量不足")
		}
		for i, grid := range indices {
			st.Treasury.Drawn[strconv.FormatInt(grid, 10)] = selected[i]
			st.Treasury.Claimed[strconv.FormatInt(selected[i], 10)] = 0
		}
		st.Treasury.N2 += cost
		return map[string]any{
			"awardIds": selected, "progress_award_states": s.treasuryProgress(st),
			"currencyVersion": 0,
		}, nil
	})
}

// TreasuryClaim 实现 POST /api/v5/get_treasury_reward。
func (s *Service) TreasuryClaim(ctx context.Context, accountID string, userID int64, params map[string]any) (map[string]any, error) {
	typ := intParam(params, 2, "rewardType")
	if typ != 1 && typ != 2 {
		return nil, failf(codeBusiness, ErrInvalidRequest, "奖励类型无效")
	}
	ids := intList(params, "awardIds")
	if len(ids) == 0 {
		return nil, failf(codeBusiness, ErrInvalidRequest, "奖励编号无效")
	}
	seen := map[int64]struct{}{}
	for _, id := range ids {
		if id <= 0 {
			return nil, failf(codeBusiness, ErrInvalidRequest, "奖励编号无效")
		}
		if _, dup := seen[id]; dup {
			return nil, failf(codeBusiness, ErrInvalidRequest, "奖励编号无效")
		}
		seen[id] = struct{}{}
	}
	dataVer := intParam(params, 0, "dataVer")
	isEmail := emailParam(params)
	return s.update(ctx, accountID, userID, func(role *roledata.Role, st *state) (map[string]any, error) {
		configs := map[int64]TreasuryRandom{}
		if typ == 1 {
			states := s.treasuryProgress(st)
			for i, row := range s.content.Treasury.Progress {
				id := row.ID
				if id == 0 {
					id = int64(i + 1)
				}
				configs[id] = TreasuryRandom{ID: id, Gift: row.Gift, GiftType: 1}
			}
			for _, id := range ids {
				if _, ok := configs[id]; !ok || int(id) > len(states) || number(states[id-1]) != 1 {
					return nil, failf(codeBusiness, ErrNotClaimable, "进度奖励未达标或已领取")
				}
			}
		} else {
			for _, row := range s.treasuryPool(st) {
				configs[row.ID] = row
			}
			drawn := map[int64]struct{}{}
			for _, awardID := range st.Treasury.Drawn {
				drawn[awardID] = struct{}{}
			}
			for _, id := range ids {
				if _, ok := configs[id]; !ok {
					return nil, failf(codeBusiness, ErrUnknownReward, "随机奖励未抽取或已领取")
				}
				if _, ok := drawn[id]; !ok {
					return nil, failf(codeBusiness, ErrNotClaimable, "随机奖励未抽取或已领取")
				}
				if st.Treasury.Claimed[strconv.FormatInt(id, 10)] != 0 {
					return nil, failf(codeBusiness, ErrAlreadyClaimed, "随机奖励未抽取或已领取")
				}
			}
		}
		rewards := make([]any, 0, len(ids))
		mailed := false
		for _, id := range ids {
			row := configs[id]
			gid, num, ok := pair(row.Gift)
			if !ok {
				// 官方表里 gifttype=3 的格子没有奖励, 领取后只关格子。
				if len(row.Gift) >= 2 {
					return nil, failf(codeBusiness, ErrConfig, "奖励配置异常")
				}
				continue
			}
			entry := s.shopReward(gid, num)
			if entry == nil {
				return nil, failf(codeBusiness, ErrUnknownGoods, "奖励商品不存在（%s）", gid)
			}
			entry["goodsId"] = gid
			sent, err := s.grantGoodWithEmail(ctx, role, accountID, userID, gid, num,
				fmt.Sprintf("activity:treasury:claim:%s:%d:%d:%d", accountID, userID, st.Treasury.Floor, id),
				"activity:treasury:claim", isEmail)
			if err != nil {
				return nil, err
			}
			if sent {
				mailed = true
			}
			rewards = append(rewards, entry)
		}
		for _, id := range ids {
			if typ == 1 {
				st.Treasury.Progress[strconv.FormatInt(id, 10)] = 2
			} else {
				st.Treasury.Claimed[strconv.FormatInt(id, 10)] = 1
			}
		}
		msg := ""
		if mailed {
			msg = "物品已达上限，已发放至邮箱，请及时领取。"
		}
		return map[string]any{
			"awardIds": ids, "rewards": rewards, "msg": msg,
			"dataVer": dataVer, "currencyVersion": 0,
		}, nil
	})
}

// TreasuryNext 实现 GET /api/v5/enter_next_treasury。
func (s *Service) TreasuryNext(ctx context.Context, accountID string, userID int64, _ map[string]any) (map[string]any, error) {
	return s.update(ctx, accountID, userID, func(role *roledata.Role, st *state) (map[string]any, error) {
		byID := map[int64]TreasuryRandom{}
		for _, row := range s.content.Treasury.Random {
			byID[row.ID] = row
		}
		canEnter := false
		for _, awardID := range st.Treasury.Drawn {
			row := byID[awardID]
			claimed := st.Treasury.Claimed[strconv.FormatInt(awardID, 10)] == 1
			if !claimed && len(row.Gift) > 0 {
				return nil, failf(codeBusiness, ErrPendingClaim, "还有未领取奖励，请先领取")
			}
			if claimed && row.GiftType == 1 {
				canEnter = true
			}
		}
		if !canEnter {
			return nil, failf(codeBusiness, ErrNotClaimable, "未打开珍稀府库，不可进入下一层")
		}
		st.Treasury.Floor = max(1, st.Treasury.Floor) + 1
		st.Treasury.Drawn = map[string]int64{}
		st.Treasury.Claimed = map[string]int64{}
		info := s.treasuryInfoBody(role, st)
		return map[string]any{
			"random_award_list":     info["random_award_list"],
			"progress_award_states": info["progress_award_states"],
			"currencyVersion":       0,
		}, nil
	})
}
