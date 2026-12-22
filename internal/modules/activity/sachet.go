package activity

import (
	"context"
	"sort"
	"strconv"
)

// SachetList 实现 GET /api/v5/get_sachet_attic_new_list/{activity_id}。
func (s *Service) SachetList(ctx context.Context, accountID string, userID int64, _ map[string]any) (map[string]any, error) {
	role, st, err := s.inspect(ctx, accountID, userID)
	if err != nil {
		return nil, err
	}
	levels := s.sachetActiveLevels()
	exchange := make([]any, 0, len(levels))
	rewards := map[string]any{}
	for idx, level := range levels {
		gifts := s.sachetLevelGifts(level.Level)
		rewardIDs := make([]any, 0, len(gifts))
		for _, gift := range gifts {
			if gift.ID > 0 {
				rewardIDs = append(rewardIDs, gift.ID)
			}
		}
		selected := st.Sachet.Selected[strconv.FormatInt(level.Level, 10)]
		exchangeValue := selected
		if exchangeValue == 0 && len(gifts) > 0 {
			exchangeValue = gifts[0].ID
		}
		exchange = append(exchange, map[string]any{
			"rewardLevel": level.Level,
			"text":        firstString(level.Text, "第"+strconv.FormatInt(level.Level, 10)+"格"),
			"status":      sachetStatus(st, levels, idx),
			"type":        level.Type,
			"rewardIds":   rewardIDs,
			"exchangeId":  exchangeValue,
		})
		for _, gift := range gifts {
			rows := make([]any, 0, len(gift.Rewards))
			for _, raw := range gift.Rewards {
				gid, num, ok := pair(raw)
				if !ok {
					continue
				}
				rows = append(rows, map[string]any{"id": gid, "num": num, "number": num})
			}
			rewards[strconv.FormatInt(gift.ID, 10)] = map[string]any{
				"text": gift.Text, "price": gift.Price, "rewards": rows,
			}
		}
	}
	return map[string]any{
		"name":            "香囊秘阁",
		"detail_desc":     []string{"用香囊钥匙兑换秘阁奖励。", "每档解锁后可自选其中一份。"},
		"currency_name":   "香囊钥匙",
		"currency_number": role.Currency("xiangnang"),
		"help_text":       "香囊钥匙可通过活动获得。",
		"exchange_list":   exchange,
		"rewards":         rewards,
	}, nil
}

// sachetActiveLevels 取最近一期（startTime 最大）并按 level 升序。
func (s *Service) sachetActiveLevels() []SachetLevel {
	periods := map[string][]SachetLevel{}
	order := make([]string, 0)
	for _, level := range s.content.Sachet.Levels {
		key := ""
		for _, part := range level.StartTime {
			key += strconv.FormatInt(part, 10) + ","
		}
		if _, seen := periods[key]; !seen {
			order = append(order, key)
		}
		periods[key] = append(periods[key], level)
	}
	if len(order) == 0 {
		return nil
	}
	best := order[0]
	for _, key := range order[1:] {
		if key > best {
			best = key
		}
	}
	out := periods[best]
	sort.Slice(out, func(i, j int) bool { return out[i].Level < out[j].Level })
	return out
}

// sachetLevelGifts 返回某档的全部礼包。
func (s *Service) sachetLevelGifts(level int64) []SachetGift {
	out := make([]SachetGift, 0)
	for _, gift := range s.content.Sachet.Gifts {
		if gift.Level == level {
			out = append(out, gift)
		}
	}
	return out
}

// sachetStatus 0=可兑换 1=未解锁 2=已兑换。
func sachetStatus(st *state, levels []SachetLevel, idx int) int64 {
	level := strconv.FormatInt(levels[idx].Level, 10)
	if _, done := st.Sachet.Got[level]; done {
		return 2
	}
	if idx == 0 {
		return 0
	}
	prev := strconv.FormatInt(levels[idx-1].Level, 10)
	if _, done := st.Sachet.Got[prev]; done {
		return 0
	}
	return 1
}
