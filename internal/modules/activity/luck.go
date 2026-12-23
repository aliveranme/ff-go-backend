package activity

import (
	"context"
	"fmt"
	"math/rand/v2"
	"strconv"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
)

const defaultLuckActivity = "tianyuanqihe"

// luckFamily 解析门派名: 请求参数优先, 其次存档, 最后角色档 family。
func (s *Service) luckFamily(role *roledata.Role, params map[string]any, stored string) string {
	if family := strParam(params, "menpai"); family != "" {
		return family
	}
	if stored != "" {
		return stored
	}
	if family, ok := role.Doc["family"].(map[string]any); ok {
		if name, ok := family["name"].(string); ok && name != "" {
			return name
		}
		if id, ok := family["id"]; ok {
			return fmt.Sprint(id)
		}
	}
	return ""
}

// luckDiscount 按官方概率抽整轮折扣率。
func (s *Service) luckDiscount(cfg LuckConfig) float64 {
	rows := make([]LuckDiscount, 0)
	for _, row := range s.content.Luck.Discounts {
		if row.DiscountID == cfg.DiscountID {
			rows = append(rows, row)
		}
	}
	if len(rows) == 0 {
		return 1
	}
	weights := make([]int64, len(rows))
	for i, row := range rows {
		weights[i] = max(0, row.Probability)
	}
	var total int64
	for _, w := range weights {
		total += w
	}
	if total <= 0 {
		return 1
	}
	chosen := rows[pickWeightedRandom(weights)]
	if chosen.Rate <= 0 {
		return 1
	}
	return chosen.Rate
}

// luckRow 把官方奖池行转成货架行; 未知商品返回 false。
func (s *Service) luckRow(row LuckReward, discount float64) (luckRow, bool) {
	good, ok := s.content.storeGood(row.GoodsID)
	if !ok {
		return luckRow{}, false
	}
	disCost := int64(float64(row.BuyCost)*discount + 1e-9)
	return luckRow{
		RID: row.RID, RType: row.RType, GID: row.GoodsID, ID: good.ItemID,
		ItemID: good.ItemID, Name: firstString(row.Name, good.Name),
		IType: good.IType, Icon: good.Icon, Number: max(1, row.Number),
		BuyCurrency: row.BuyCurrency, BuyCost: row.BuyCost,
		Discount: discount, DisCost: disCost, State: 0,
	}, true
}

// luckRoll 按官方配置摇一轮 1/1/2/2 共 6 件，折扣整轮共享。
func (s *Service) luckRoll(cfg LuckConfig, family string) ([]luckRow, float64) {
	discount := s.luckDiscount(cfg)
	out := make([]luckRow, 0, 6)
	type rtypeCount struct {
		rtype int64
		count int64
	}
	for _, spec := range []rtypeCount{
		{1, cfg.MenpaiNum}, {2, cfg.PreciousNum}, {3, cfg.RareNum}, {4, cfg.OrdinaryNum},
	} {
		if spec.count <= 0 {
			continue
		}
		candidates := make([]luckRow, 0)
		for _, reward := range s.content.Luck.Rewards {
			if reward.RType != spec.rtype {
				continue
			}
			if spec.rtype == 1 && (reward.ConstraintType != 1 || reward.LimitParam != family) {
				continue
			}
			if row, ok := s.luckRow(reward, discount); ok {
				candidates = append(candidates, row)
			}
		}
		if len(candidates) == 0 {
			continue
		}
		rand.Shuffle(len(candidates), func(i, j int) { candidates[i], candidates[j] = candidates[j], candidates[i] })
		n := int(min(spec.count, int64(len(candidates))))
		out = append(out, candidates[:n]...)
	}
	return out, discount
}

// luckAct 取（或创建）某奇盒活动状态。
func (s *luckState) activity(activityID string) *luckActState {
	act := s.Activities[activityID]
	if act == nil {
		act = &luckActState{Discount: 1}
		s.Activities[activityID] = act
	}
	return act
}

// LuckList 实现 POST /api/v5/get_luck_box_list。
func (s *Service) LuckList(ctx context.Context, accountID string, userID int64, params map[string]any) (map[string]any, error) {
	activityID := strParam(params, "activity_id", "activityId")
	if activityID == "" {
		activityID = defaultLuckActivity
	}
	cfg, ok := s.content.luckConfig(activityID)
	if !ok {
		return nil, failf(codeBusiness, ErrUnknownActivity, "活动不存在或配置错误")
	}
	var charged int64
	refreshKey := ""
	result, err := s.update(ctx, accountID, userID, func(role *roledata.Role, st *state) (map[string]any, error) {
		act := st.Luck.activity(activityID)
		act.rollover(s.now().Format("20060102"))
		family := s.luckFamily(role, params, act.Menpai)
		pending := false
		for _, row := range act.List {
			if row.State == 1 {
				pending = true
				break
			}
		}
		if !pending && (act.Menpai != family || len(act.List) == 0) {
			act.Menpai = family
			act.List, act.Discount = s.luckRoll(cfg, family)
		}
		if refreshParam(params) {
			if act.BuyTimes >= cfg.MaxLimit {
				return nil, failf(codeBusiness, ErrLimitReached, "购买次数耗尽，无法再次刷新")
			}
			for _, row := range act.List {
				if row.State == 1 {
					return nil, failf(codeBusiness, ErrPendingClaim, "还有未领取奖励，请领取后再次刷新")
				}
			}
			if act.RefreshTimes >= cfg.FreeTimes && cfg.RefreshCost > 0 {
				refreshKey = fmt.Sprintf("activity:luck:refresh:%s:%d:%d:%d", accountID, userID, act.BuyTimes, act.RefreshTimes)
				if _, err := s.spendCurrency(ctx, role, accountID, userID, cfg.RefreshCurrency, cfg.RefreshCost, refreshKey, "activity:luck:refresh"); err != nil {
					return nil, err
				}
				if cfg.RefreshCurrency == "yuanbao" {
					charged = cfg.RefreshCost
				}
			}
			act.List, act.Discount = s.luckRoll(cfg, act.Menpai)
			act.RefreshTimes++
		}
		refreshCost := int64(0)
		if act.RefreshTimes >= cfg.FreeTimes {
			refreshCost = cfg.RefreshCost
		}
		list := make([]any, 0, len(act.List))
		for _, row := range act.List {
			list = append(list, row)
		}
		return map[string]any{
			"act_name": "天缘奇盒", "detail_time": "",
			"detail_desc": []string{"每轮随机刷新门派、珍贵、稀有与普通奖励。",
				"购买后请先领取，领取后可刷新下一轮。"},
			"display_list":     s.luckDisplay(act.Menpai),
			"list":             list,
			"refresh_currency": cfg.RefreshCurrency,
			"refresh_cost":     refreshCost,
			"buy_times":        act.BuyTimes,
			"buy_limit":        cfg.MaxLimit,
		}, nil
	})
	if err != nil {
		if charged > 0 {
			s.refundYuanbao(ctx, accountID, userID, charged, refreshKey, "activity:luck:refresh:refund")
		}
		return nil, err
	}
	return result, nil
}

// luckDisplay 返回奇盒奖池的文字预览。
func (s *Service) luckDisplay(family string) []any {
	out := make([]any, 0, len(s.content.Luck.Rewards))
	for _, row := range s.content.Luck.Rewards {
		if row.RType == 1 && (row.ConstraintType != 1 || row.LimitParam != family) {
			continue
		}
		text := row.Name + "X" + strconv.FormatInt(max(1, row.Number), 10)
		if row.Describe != "" {
			text += "    (" + row.Describe + ")"
		}
		out = append(out, map[string]any{"rtype": row.RType, "text": text})
	}
	return out
}

// refreshParam 判断 `is_refresh` 是否打开（兼容 "Y"/true/1）。
func refreshParam(params map[string]any) bool {
	if value, ok := params["is_refresh"]; ok {
		switch t := value.(type) {
		case string:
			return t == "Y" || t == "y" || t == "1" || t == "true"
		case bool:
			return t
		case float64:
			return t != 0
		}
	}
	if value, ok := params["isRefresh"]; ok {
		if s, ok := value.(string); ok {
			return s == "Y" || s == "y" || s == "1" || s == "true"
		}
	}
	return false
}
