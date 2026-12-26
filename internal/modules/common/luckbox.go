package common

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
)

const activityStateKey = "_activity"

// Shelf 返回（必要时生成）某奇盒活动当前的官方货架。
// 它不是官方路由, 只供模块测试与组合根诊断使用; 购买/领取会自动补货架。
func (s *Service) Shelf(ctx context.Context, accountID string, userID int64, activityID string) (map[string]any, error) {
	activityID = strings.TrimSpace(activityID)
	if activityID == "" {
		activityID = "tianyuanqihe"
	}
	cfg, ok := s.content.luckConfig(activityID)
	if !ok {
		return nil, fail(codeBusiness, "活动不存在或配置错误")
	}
	var out map[string]any
	err := s.mutate(ctx, accountID, userID, func(role *roledata.Role, st *state) error {
		act, err := s.ensureShelf(role, st, cfg, activityID, accountID, userID)
		if err != nil {
			return err
		}
		list := make([]any, 0, len(act.Rows))
		for _, row := range act.Rows {
			list = append(list, row)
		}
		out = map[string]any{
			"activity_id": activityID,
			"list":        list,
			"discount":    act.Discount,
			"buy_times":   act.BuyTimes,
			"buy_limit":   cfg.MaxLimit,
			"day":         act.Day,
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// BuyLuckBox 实现 POST /api/v5/buy_luck_box_good。
func (s *Service) BuyLuckBox(ctx context.Context, accountID string, userID int64, params map[string]any) (map[string]any, error) {
	activityID := textParam(params, "activity_id", "activityId")
	rid, ok := positiveParam(params, "rid", "id")
	if activityID == "" || !ok {
		return nil, fail(codeBusiness, "参数异常")
	}
	dataVer, dataOK := positiveParam(params, "dataVer")
	currencyVersion, versionOK := positiveParam(params, "currencyVersion")
	if !dataOK || !versionOK {
		return nil, fail(codeBusiness, "参数异常")
	}
	cfg, ok := s.content.luckConfig(activityID)
	if !ok {
		return nil, fail(codeBusiness, "活动不存在或配置错误")
	}
	buyID := textParam(params, "buy_id", "buyId", "trans_id", "transId")
	if len(buyID) > 128 {
		buyID = buyID[:128]
	}
	var charged int64
	chargeCurrency := ""
	chargeKey := ""
	var out map[string]any
	result, err := s.update(ctx, accountID, userID, func(role *roledata.Role, st *state) (map[string]any, error) {
		act, err := s.ensureShelf(role, st, cfg, activityID, accountID, userID)
		if err != nil {
			return nil, err
		}
		if buyID != "" {
			if replay := decodeStored(act.Buys[buyID]); replay != nil {
				return replay, nil
			}
		}
		index := -1
		for i, row := range act.Rows {
			if row.RID == rid {
				index = i
				break
			}
		}
		if index < 0 {
			return nil, fail(codeBusiness, "参数错误")
		}
		row := act.Rows[index]
		switch row.State {
		case 1:
			return nil, fail(codeBusiness, "此奖励已购买，无需再次购买")
		case 2:
			return nil, fail(codeBusiness, "此奖励已领取，刷新后可继续购买新商品")
		}
		if act.BuyTimes >= cfg.MaxLimit {
			return nil, fail(codeBusiness, "本期购买次数已满，请下次活动再次购买")
		}
		if row.BuyCurrency != "yuanbao" && row.BuyCurrency != "yinpiao" {
			return nil, fail(codeBusiness, "参数异常")
		}
		cost := row.DisCost
		if cost > 0 {
			have, err := s.balance(ctx, role, accountID, userID, row.BuyCurrency)
			if err != nil {
				return nil, err
			}
			if have < cost {
				return nil, fail(codeBusiness, fmt.Sprintf("所需消耗%s不足，购买失败", currencyLabel(row.BuyCurrency)))
			}
		}
		chargeCurrency = row.BuyCurrency
		chargeKey = fmt.Sprintf("luck:buy:%s:%d:%d:%d:%s", activityID, userID, rid, act.BuyTimes, uniqueLedgerSuffix())
		if _, err := s.spendCurrency(ctx, role, accountID, userID, row.BuyCurrency, cost, chargeKey, "luckbox buy"); err != nil {
			return nil, fail(codeBusiness, "扣款失败，无法购买")
		}
		if cost > 0 {
			charged = cost
		}
		act.Rows[index].State = 1
		act.BuyTimes++
		out = map[string]any{
			"buy_times":       act.BuyTimes,
			"state":           int64(1),
			"dataVer":         dataVer,
			"currencyVersion": currencyVersion,
		}
		if buyID != "" {
			act.Buys[buyID] = storeMap(out)
		}
		s.mirrorActivity(role, activityID, act)
		return out, nil
	})
	if err != nil {
		if charged > 0 {
			s.refund(ctx, nil, accountID, userID, chargeCurrency, charged, chargeKey, "luckbox buy refund")
		}
		return nil, err
	}
	return result, nil
}

// GetLuckBox 实现 POST /api/v5/get_luck_box_good。
func (s *Service) GetLuckBox(ctx context.Context, accountID string, userID int64, params map[string]any) (map[string]any, error) {
	activityID := textParam(params, "activity_id", "activityId")
	rid, ok := positiveParam(params, "rid", "id")
	if activityID == "" || !ok {
		return nil, fail(codeBusiness, "参数异常")
	}
	dataVer, dataOK := positiveParam(params, "dataVer")
	currencyVersion, versionOK := positiveParam(params, "currencyVersion")
	if !dataOK || !versionOK {
		return nil, fail(codeBusiness, "参数异常")
	}
	cfg, ok := s.content.luckConfig(activityID)
	if !ok {
		return nil, fail(codeBusiness, "活动不存在或配置错误")
	}
	claimID := textParam(params, "trans_id", "transId", "claim_id", "claimId")
	if len(claimID) > 128 {
		claimID = claimID[:128]
	}
	return s.update(ctx, accountID, userID, func(role *roledata.Role, st *state) (map[string]any, error) {
		act, err := s.ensureShelf(role, st, cfg, activityID, accountID, userID)
		if err != nil {
			return nil, err
		}
		if claimID != "" {
			if replay := decodeStored(act.Claims[claimID]); replay != nil {
				return replay, nil
			}
		}
		index := -1
		for i, row := range act.Rows {
			if row.RID == rid {
				index = i
				break
			}
		}
		if index < 0 {
			return nil, fail(codeBusiness, "参数错误")
		}
		row := act.Rows[index]
		if row.State == 2 {
			return nil, fail(codeBusiness, "此奖励已领取，刷新后可继续购买新商品")
		}
		if row.State != 1 {
			return nil, fail(codeBusiness, "未购买奖励，无法领取")
		}
		itemID := strings.TrimSpace(row.ItemID)
		if itemID == "" {
			good, ok := s.content.good(row.GID)
			if !ok {
				return nil, fail(codeBusiness, "配置异常")
			}
			itemID = good.ItemID
		}
		if itemID == "" {
			return nil, fail(codeBusiness, "配置异常")
		}
		number := row.Number
		if number <= 0 {
			number = 1
		}
		if !grantRoleItem(role, itemID, number) {
			return nil, fail(codeBusiness, "奖励领取失败")
		}
		act.Rows[index].State = 2
		response := map[string]any{
			"reward": map[string]any{
				"itype":  row.IType,
				"id":     itemID,
				"itemId": itemID,
				"number": number,
				"num":    number,
				"name":   row.Name,
				"icon":   row.Icon,
				"rid":    row.RID,
			},
			"dataVer":         dataVer,
			"currencyVersion": currencyVersion,
			"msg":             "",
		}
		if claimID != "" {
			act.Claims[claimID] = storeMap(response)
		}
		s.mirrorActivity(role, activityID, act)
		return response, nil
	})
}

// ensureShelf 复用已有货架; 没有时先尝试导入 activity 模块的 _activity 货架,
// 再按官方奖池确定性地摇一轮（保证模块单独运行时购买/领取仍有定义）。
func (s *Service) ensureShelf(role *roledata.Role, st *state, cfg LuckConfig, activityID, accountID string, userID int64) (*luckActState, error) {
	act := st.activity(activityID)
	day := gameDay(s.now())
	// activity 模块刷新货架后以它为准（即使本模块已有旧的本地行），避免
	// 购买/领奖分写两处 state 导致面板与领奖不同步（G7-14）。
	if rows, discount, buyTimes, ok := importActivityShelf(role, activityID); ok && len(rows) > 0 {
		act.Day = day
		act.Rows = rows
		act.Discount = discount
		if buyTimes > act.BuyTimes {
			act.BuyTimes = buyTimes
		}
		return act, nil
	}
	if len(act.Rows) > 0 {
		return act, nil
	}
	act.Day = day
	rows, discount, err := s.rollShelf(role, cfg, activityID, accountID, userID, day)
	if err != nil {
		return nil, err
	}
	act.Rows = rows
	act.Discount = discount
	return act, nil
}

// rollShelf 按官方 1/1/2/2 档位与整轮折扣摇一轮。
func (s *Service) rollShelf(role *roledata.Role, cfg LuckConfig, activityID, accountID string, userID int64, day string) ([]luckRow, float64, error) {
	family := strings.TrimSpace(role.String("menpai"))
	seed := fmt.Sprintf("%s|%d|%s|%s|%s", accountID, userID, activityID, day, family)
	noise := newRNG(seed)
	discount := s.rollDiscount(cfg, noise)
	specs := []struct {
		rtype int64
		count int64
	}{
		{1, cfg.MenpaiNum}, {2, cfg.PreciousNum}, {3, cfg.RareNum}, {4, cfg.OrdinaryNum},
	}
	out := make([]luckRow, 0, 6)
	for _, spec := range specs {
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
			good, ok := s.content.good(reward.GoodsID)
			if !ok {
				continue
			}
			// 官方 intval(bcmul(buy_cost, discount)) 是截断, 不是四舍五入。
			cost := int64(float64(reward.BuyCost)*discount + 1e-9)
			if cost < 0 {
				cost = 0
			}
			number := reward.Number
			if number <= 0 {
				number = 1
			}
			candidates = append(candidates, luckRow{
				RID: reward.RID, RType: reward.RType, GID: reward.GoodsID,
				ID: good.ItemID, ItemID: good.ItemID,
				Name: firstString(reward.Name, good.Name), IType: good.IType,
				Icon: good.Icon, Number: number,
				BuyCurrency: reward.BuyCurrency, BuyCost: reward.BuyCost,
				Discount: discount, DisCost: cost, State: 0,
			})
		}
		if len(candidates) == 0 {
			continue
		}
		noise.shuffle(len(candidates), func(i, j int) { candidates[i], candidates[j] = candidates[j], candidates[i] })
		take := int(spec.count)
		if take > len(candidates) {
			take = len(candidates)
		}
		out = append(out, candidates[:take]...)
	}
	if len(out) == 0 {
		return nil, 0, fail(codeBusiness, "服务器配置错误")
	}
	return out, discount, nil
}

// rollDiscount 按官方折扣概率选整轮折扣。
func (s *Service) rollDiscount(cfg LuckConfig, noise *rng) float64 {
	candidates := make([]LuckDiscount, 0)
	var total int64
	for _, row := range s.content.Luck.Discounts {
		if row.DiscountID != cfg.DiscountID || row.Probability <= 0 || row.Rate <= 0 {
			continue
		}
		candidates = append(candidates, row)
		total += row.Probability
	}
	if total <= 0 {
		return 1
	}
	roll := int64(noise.intn(int(total)))
	for _, row := range candidates {
		if roll < row.Probability {
			return row.Rate
		}
		roll -= row.Probability
	}
	return candidates[len(candidates)-1].Rate
}

func firstString(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

// importActivityShelf 读 activity 模块写在 `_activity.luckbox.activities` 的货架。
func importActivityShelf(role *roledata.Role, activityID string) ([]luckRow, float64, int64, bool) {
	if role == nil {
		return nil, 0, 0, false
	}
	doc := decodeActivityDoc(role)
	if doc == nil {
		return nil, 0, 0, false
	}
	luckbox := objectAt(doc, "luckbox")
	activities := objectAt(luckbox, "activities")
	act := objectAt(activities, activityID)
	if act == nil {
		return nil, 0, 0, false
	}
	rawRows, ok := act["list"].([]any)
	if !ok || len(rawRows) == 0 {
		return nil, 0, 0, false
	}
	rows := make([]luckRow, 0, len(rawRows))
	for _, raw := range rawRows {
		encoded, err := json.Marshal(raw)
		if err != nil {
			continue
		}
		var row luckRow
		if err := json.Unmarshal(encoded, &row); err != nil {
			continue
		}
		if row.RID <= 0 {
			continue
		}
		rows = append(rows, row)
	}
	if len(rows) == 0 {
		return nil, 0, 0, false
	}
	rate := 1.0
	if value, ok := act["discount"].(json.Number); ok {
		if parsed, err := value.Float64(); err == nil && parsed > 0 {
			rate = parsed
		}
	} else if value, ok := act["discount"].(float64); ok && value > 0 {
		rate = value
	}
	times, _ := toInt64(act["buy_times"])
	return rows, rate, times, true
}

// mirrorActivity 把购买/领取状态写回 activity 的货架行 (仅在货架已存在时)。
func (s *Service) mirrorActivity(role *roledata.Role, activityID string, act *luckActState) {
	if role == nil || act == nil {
		return
	}
	doc := decodeActivityDoc(role)
	if doc == nil {
		return
	}
	luckbox := objectAt(doc, "luckbox")
	activities := objectAt(luckbox, "activities")
	activity := objectAt(activities, activityID)
	if activity == nil {
		return
	}
	rawRows, ok := activity["list"].([]any)
	if !ok || len(rawRows) == 0 {
		return
	}
	states := make(map[int64]int64, len(act.Rows))
	for _, row := range act.Rows {
		states[row.RID] = row.State
	}
	for _, raw := range rawRows {
		row, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		rid, ok := toInt64(row["rid"])
		if !ok {
			continue
		}
		if state, exists := states[rid]; exists {
			row["state"] = state
		}
	}
	activity["buy_times"] = act.BuyTimes
	raw, err := json.Marshal(doc)
	if err != nil {
		s.log.Warn("common: encoding activity mirror", "err", boundedMessage(err))
		return
	}
	role.SetString(activityStateKey, string(raw))
}

func decodeActivityDoc(role *roledata.Role) map[string]any {
	raw := strings.TrimSpace(role.String(activityStateKey))
	if raw == "" {
		return nil
	}
	var doc map[string]any
	decoder := json.NewDecoder(strings.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(&doc); err != nil {
		return nil
	}
	return doc
}

func objectAt(doc map[string]any, key string) map[string]any {
	if doc == nil {
		return nil
	}
	value, _ := doc[key].(map[string]any)
	return value
}
