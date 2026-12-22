package activity

import (
	"context"
	"fmt"
	"strconv"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
)

const (
	duobaoActivityID = "jianghuduobao"
	duobaoToken      = "jinchanzhu"
	tokenMingwu      = "jianghuling"
	tokenMingwuEx    = "wuxueminglu"
	tokenMingren     = "yirenitem1"
	tokenMingrenEx   = "baifangmingtie"

	duobaoPriceYuanbao = 100
	duobaoBuyLimit     = 50
	mingwuDrawCost     = 80
)

// LotteryList 实现 GET /api/v5/get_lottery_treasure_list/{activity_id}。
func (s *Service) LotteryList(ctx context.Context, accountID string, userID int64, params map[string]any) (map[string]any, error) {
	activityID := strParam(params, "activity_id", "activityId")
	if activityID != duobaoActivityID {
		return nil, failf(codeBusiness, ErrUnknownActivity, "缺少 activity_id")
	}
	return s.update(ctx, accountID, userID, func(role *roledata.Role, st *state) (map[string]any, error) {
		gems := make([]any, 0, len(s.content.Duobao.Gifts))
		stockLeft := int64(0)
		for _, gift := range s.content.Duobao.Gifts {
			entry := s.duobaoEntry(role, st, gift)
			if len(entry) > 0 {
				gems = append(gems, entry)
			}
			stockLeft += max(0, s.duobaoStock(st, gift))
		}
		gem := map[string]any{}
		if pending, ok := s.content.duobaoGift(st.Duobao.Pending); ok && st.Duobao.Status == 1 {
			gem = s.duobaoEntry(role, st, pending)
		} else if len(gems) > 0 {
			gem = gems[0].(map[string]any)
		}
		if len(gem) > 0 {
			gem["rewardType"] = 1
			if _, ok := gem["rewards"]; !ok {
				gem["rewards"] = []any{}
			}
		}
		token := role.Currency(duobaoToken)
		pay := s.duobaoPay()
		emptyPool := int64(0)
		if stockLeft > 0 {
			emptyPool = 1
		}
		return map[string]any{
			"act_name":           "江湖夺宝",
			"name":               "江湖夺宝",
			"detail_desc":        []string{"消耗金蟾珠抽取珍宝，按全局绝对抽次触发保底。", "金蟾珠可在商城用元宝购买。"},
			"currency_name":      "金蟾珠",
			"currency_num":       token,
			"curr_lottery_times": st.Duobao.Times,
			"pay_num":            pay,
			"pay_currency_type":  duobaoToken,
			"pay_currency_num":   token,
			"lottery_status":     st.Duobao.Status,
			"lottery_gem":        gem,
			"currencyVersion":    0,
			"payCurrencyInfo": map[string]any{
				"id": duobaoToken, "name": "金蟾珠", "count": token,
				"price": duobaoPriceYuanbao, "buyLimit": duobaoBuyLimit,
				"buyNumber": st.Duobao.Bought,
				"desc":      "使用后可参与江湖夺宝一次。",
				"icon":      "Image/UI/StoreUI/lingpai2.png",
			},
			"is_empty_pool": emptyPool,
			"gem_list":      gems,
		}, nil
	})
}

// duobaoPay 返回每抽消耗的金蟾珠数量。
func (s *Service) duobaoPay() int64 {
	for _, level := range s.content.Duobao.Levels {
		if level.Money > 0 {
			return max(1, level.Condition)
		}
	}
	return 1
}

// duobaoStock 返回某奖品剩余库存，首次读取时按官方 num 初始化。
func (s *Service) duobaoStock(st *state, gift DuobaoGift) int64 {
	key := strconv.FormatInt(gift.RID, 10)
	if _, ok := st.Duobao.Stock[key]; !ok {
		st.Duobao.Stock[key] = max(0, gift.Num)
	}
	return st.Duobao.Stock[key]
}

// duobaoOptions 把奖品的 rewards 展开成客户端可选项（未知商品跳过）。
func (s *Service) duobaoOptions(gift DuobaoGift) []map[string]any {
	out := make([]map[string]any, 0, len(gift.Rewards))
	for _, raw := range gift.Rewards {
		gid, num, ok := pair(raw)
		if !ok {
			continue
		}
		good, exists := s.content.storeGood(gid)
		if !exists {
			continue
		}
		out = append(out, map[string]any{
			"rid": gid, "id": gid, "itemId": good.ItemID, "name": good.Name,
			"number": num, "num": num, "type": 1, "icon": good.Icon,
		})
	}
	return out
}

// duobaoEntry 构造奖池/宝石条目。
func (s *Service) duobaoEntry(_ *roledata.Role, st *state, gift DuobaoGift) map[string]any {
	if gift.RID == 0 {
		return map[string]any{}
	}
	options := s.duobaoOptions(gift)
	first := map[string]any{}
	if len(options) > 0 {
		first = options[0]
	}
	text := gift.Text
	if text == "" {
		text, _ = first["name"].(string)
	}
	return map[string]any{
		"level": gift.Level, "rid": first["rid"], "id": first["id"],
		"itemId": first["itemId"], "name": text, "icon": firstString(gift.Icon, first["icon"]),
		"number": 1, "num": s.duobaoStock(st, gift), "text": text,
		"type": 1, "showType": 1, "rewardType": gift.RewardType,
		"rewards": options,
	}
}

func firstString(values ...any) string {
	for _, v := range values {
		if s, ok := v.(string); ok && s != "" {
			return s
		}
	}
	return ""
}

// BuyLotteryCurrency 实现 POST /api/v5/buy_lottery_treasure_currency。
func (s *Service) BuyLotteryCurrency(ctx context.Context, accountID string, userID int64, params map[string]any) (map[string]any, error) {
	activityID := strParam(params, "activity_id", "activityId")
	if activityID != duobaoActivityID {
		return nil, failf(codeBusiness, ErrUnknownActivity, "缺少 activity_id")
	}
	count := intParam(params, 0, "number", "num")
	if count <= 0 {
		return nil, failf(codeBusiness, ErrInvalidRequest, "购买数量无效")
	}
	cost := int64(duobaoPriceYuanbao) * count
	var (
		charged int64
		key     string
	)
	result, err := s.update(ctx, accountID, userID, func(role *roledata.Role, st *state) (map[string]any, error) {
		if st.Duobao.Bought+count > duobaoBuyLimit {
			return nil, failf(codeBusiness, ErrLimitReached, "今日购买已达上限")
		}
		// 幂等键含购买批次: 同一批重放不二次扣款, 后续批次正常扣款。
		key = fmt.Sprintf("activity:duobao:buy:%s:%d:%d:%d:%d", accountID, userID, st.Duobao.Bought, count, cost)
		if _, err := s.spendCurrency(ctx, role, accountID, userID, "yuanbao", cost, key, "activity:duobao:buy"); err != nil {
			return nil, err
		}
		charged = cost
		if _, err := s.addCurrency(ctx, role, accountID, userID, duobaoToken, count, key+":token", "activity:duobao:buy"); err != nil {
			return nil, err
		}
		st.Duobao.Bought += count
		yuanbao, err := s.balance(ctx, role, accountID, userID, "yuanbao")
		if err != nil {
			return nil, err
		}
		return map[string]any{
			"status": 0, "currency_num": role.Currency(duobaoToken),
			"yuanbao": yuanbao, "currencyVersion": 0,
		}, nil
	})
	if err != nil {
		s.refundYuanbao(ctx, accountID, userID, charged, key, "activity:duobao:buy:refund")
		return nil, err
	}
	return result, nil
}

// LotteryDraw 实现 POST /api/v5/lottery_treasure_result。
func (s *Service) LotteryDraw(ctx context.Context, accountID string, userID int64, params map[string]any) (map[string]any, error) {
	activityID := strParam(params, "activity_id", "activityId")
	if activityID != duobaoActivityID {
		return nil, failf(codeBusiness, ErrUnknownActivity, "缺少 activity_id")
	}
	return s.update(ctx, accountID, userID, func(role *roledata.Role, st *state) (map[string]any, error) {
		if st.Duobao.Status == 1 {
			return nil, failf(codeBusiness, ErrPendingClaim, "请先领取上一件夺宝奖励。")
		}
		gift, ok := s.duobaoPick(st)
		if !ok {
			return nil, failf(codeBusiness, ErrPoolEmpty, "本次奖品已抽空，期待下次活动")
		}
		options := s.duobaoOptions(gift)
		if len(options) == 0 {
			return nil, failf(codeBusiness, ErrConfig, "奖励数据缺失。")
		}
		pay := s.duobaoPay()
		key := fmt.Sprintf("activity:duobao:draw:%s:%d:%d", accountID, userID, st.Duobao.Times+1)
		if _, err := s.spendCurrency(ctx, role, accountID, userID, duobaoToken, pay, key, "activity:duobao:draw"); err != nil {
			return nil, failf(codeBusiness, ErrInsufficientToken, "金蟾珠不足。")
		}
		rid := strconv.FormatInt(gift.RID, 10)
		st.Duobao.Times++
		st.Duobao.Status = 1
		st.Duobao.Pending = gift.RID
		st.Duobao.Claim = nil
		st.Duobao.Stock[rid] = max(0, st.Duobao.Stock[rid]-1)
		entry := s.duobaoEntry(role, st, gift)
		picked := options[0]
		return map[string]any{
			"rewards": map[string]any{
				"text": entry["text"], "rid": picked["rid"], "id": picked["itemId"],
				"name": picked["name"], "number": picked["number"], "type": 1,
			},
			"status": 1, "currency_num": role.Currency(duobaoToken),
			"curr_lottery_times": st.Duobao.Times, "currencyVersion": 0,
		}, nil
	})
}

// duobaoPick 按官方绝对抽次规则挑一件奖品（保底档只在该抽强制）。
func (s *Service) duobaoPick(st *state) (DuobaoGift, bool) {
	levels := make(map[int64]DuobaoLevel, len(s.content.Duobao.Levels))
	for _, level := range s.content.Duobao.Levels {
		levels[level.Level] = level
	}
	nextTimes := st.Duobao.Times + 1
	var pool, minimum []DuobaoGift
	for _, gift := range s.content.Duobao.Gifts {
		if s.duobaoStock(st, gift) <= 0 {
			continue
		}
		cfg := levels[gift.Level]
		if cfg.Breakeven != 0 {
			if cfg.Highest > 0 && cfg.Highest == nextTimes {
				minimum = append(minimum, gift)
			} else if nextTimes >= cfg.Lowest {
				pool = append(pool, gift)
			}
			continue
		}
		pool = append(pool, gift)
	}
	if len(minimum) > 0 {
		pool = minimum
	}
	if len(pool) == 0 {
		return DuobaoGift{}, false
	}
	weights := make([]int64, len(pool))
	for i, gift := range pool {
		weights[i] = max(1, gift.Weight)
	}
	return pool[pickWeightedRandom(weights)], true
}

// LotteryClaim 实现 POST /api/v5/lottery_treasure_reward。
func (s *Service) LotteryClaim(ctx context.Context, accountID string, userID int64, params map[string]any) (map[string]any, error) {
	activityID := strParam(params, "activity_id", "activityId")
	if activityID != duobaoActivityID {
		return nil, failf(codeBusiness, ErrUnknownActivity, "缺少 activity_id")
	}
	rid := strParam(params, "rid", "rewardId")
	return s.update(ctx, accountID, userID, func(role *roledata.Role, st *state) (map[string]any, error) {
		if st.Duobao.Status != 1 {
			return nil, failf(codeBusiness, ErrNotClaimable, "当前没有待领取的夺宝奖励。")
		}
		gift, ok := s.content.duobaoGift(st.Duobao.Pending)
		if !ok {
			return nil, failf(codeBusiness, ErrConfig, "奖励数据缺失。")
		}
		options := s.duobaoOptions(gift)
		var picked map[string]any
		for _, option := range options {
			if option["rid"] == rid {
				picked = option
				break
			}
		}
		if picked == nil {
			return nil, failf(codeBusiness, ErrUnknownReward, "请选择要领取的奖励。")
		}
		gid, _ := picked["rid"].(string)
		number := number(picked["number"])
		claim := st.Duobao.Claim
		if claim != nil && (claim.Gift != gift.RID || claim.RID != rid) {
			return nil, failf(codeBusiness, ErrInvalidRequest, "待领取奖励与请求不匹配")
		}
		if claim == nil {
			claim = &duobaoClaimState{Gift: gift.RID, RID: rid}
			st.Duobao.Claim = claim
		}
		if !claim.Granted {
			key := fmt.Sprintf("activity:duobao:claim:%s:%d:%d:%s", accountID, userID, st.Duobao.Times, gid)
			if err := s.grantGood(ctx, role, accountID, userID, gid, number, key, "activity:duobao:claim"); err != nil {
				return nil, err
			}
			claim.Granted = true
		}
		st.Duobao.Status = 0
		st.Duobao.Pending = 0
		st.Duobao.Claim = nil
		return map[string]any{
			"rewards": map[string]any{
				"id": picked["itemId"], "itemId": picked["itemId"], "name": picked["name"],
				"number": number, "type": 1, "icon": picked["icon"], "rid": picked["rid"],
			},
			"msg": "领取成功", "yashi_expired_time": 0,
			"currencyVersion": 0, "currency_num": role.Currency(duobaoToken),
		}, nil
	})
}

// MingwuList 实现 get_mingwu_lottery_list / get_mingren_lottery_list。
func (s *Service) MingwuList(ctx context.Context, accountID string, userID int64, isMingren bool, params map[string]any) (map[string]any, error) {
	role, _, err := s.inspect(ctx, accountID, userID)
	if err != nil {
		return nil, err
	}
	actID := strParam(params, "activity_id", "activityId")
	if actID == "" {
		if isMingren {
			actID = "jianghuyirenlu"
		} else {
			actID = "jianghumingwu"
		}
	}
	lottery := make([]any, 0, 8)
	for i, g := range s.content.goodsN(4, 8) {
		show := int64(0)
		if i < 4 {
			show = 1
		}
		lottery = append(lottery, map[string]any{
			"id": g.ID, "itemId": g.ItemID, "name": g.Name, "icon": g.Icon,
			"number": 1, "num": 1, "itype": 1, "inde": 0, "price": (i + 1) * 10,
			"dsc1": g.Dsc, "dsc2": truncate(g.Dsc, 24), "share": "",
			"to": 0, "from": 0, "showType": show, "prob": 1.0 / 8,
		})
	}
	tokenID, exchangeID := tokenMingwu, tokenMingwuEx
	curName, exchangeName, actName := "江湖令", "武学名录", "江湖名武录"
	if isMingren {
		tokenID, exchangeID = tokenMingren, tokenMingrenEx
		curName, exchangeName, actName = "异人名帖", "拜会名帖", "江湖名人录"
	}
	body := map[string]any{
		"act_id": actID, "act_name": actName, "detail_time": "长期开放",
		"detail_desc": []string{
			"每次抽奖必定获得一件武学珍宝。",
			"抽奖获得的兑换币可在下方兑换珍稀奖励。",
		},
		"end_time":          s.now().Unix() + 365*86400,
		"lottery_list":      lottery,
		"exchange_currency": s.cur(exchangeID, exchangeName, role.Currency(exchangeID)),
		"currency":          s.cur(tokenID, curName, role.Currency(tokenID)),
		"buy_good":          map[string]any{"id": 5580, "itemId": "yxjianghuling1", "name": curName},
		"button": []any{
			map[string]any{"name": "抽一次", "times": 1, "removeCurrency": mingwuDrawCost, "removeYb": mingwuDrawCost,
				"imagePath": "Image/UI/StoreUI/lingpai2.png"},
			map[string]any{"name": "抽五次", "times": 5, "removeCurrency": mingwuDrawCost * 5, "removeYb": mingwuDrawCost * 5,
				"imagePath": "Image/UI/StoreUI/lingpai2.png"},
		},
		"act_times": 1,
	}
	if isMingren {
		yuanbao, err := s.balance(ctx, role, accountID, userID, "yuanbao")
		if err != nil {
			return nil, err
		}
		body["baifangmingtie"] = role.Currency(tokenMingrenEx)
		body["yuanbao"] = yuanbao
	}
	return body, nil
}

// MingwuDraw 实现 do_mingwu_lottery / do_mingren_lottery（路径参数 times）。
func (s *Service) MingwuDraw(ctx context.Context, accountID string, userID int64, isMingren bool, params map[string]any) (map[string]any, error) {
	times := intParam(params, 1, "times")
	if times < 1 {
		times = 1
	}
	if times > 9 {
		times = 9
	}
	tokenID, exchangeID := tokenMingwu, tokenMingwuEx
	label := "名武录"
	if isMingren {
		tokenID, exchangeID = tokenMingren, tokenMingrenEx
		label = "名人录"
	}
	return s.update(ctx, accountID, userID, func(role *roledata.Role, st *state) (map[string]any, error) {
		target := &st.Mingwu
		if isMingren {
			target = &st.Mingren
		}
		prize := make([]any, 0, int(times))
		for i := range int(times) {
			g := s.content.good(4 + int((target.Times+int64(i))%8))
			prize = append(prize, map[string]any{
				"sendFrom": "client", "itemId": g.ItemID, "id": g.ID, "name": g.Name,
				"number": 1, "icon": g.Icon, "type": 1, "itype": 1,
			})
		}
		key := fmt.Sprintf("activity:mingwu:%s:%s:%d:%d", accountID, label, userID, target.Times+times)
		if _, err := s.spendCurrency(ctx, role, accountID, userID, tokenID, mingwuDrawCost*times, key, "activity:mingwu:draw"); err != nil {
			return nil, failf(codeBusiness, ErrInsufficientToken, "令牌不足。")
		}
		target.Times += times
		if _, err := s.addCurrency(ctx, role, accountID, userID, exchangeID, times, key+":exchange", "activity:mingwu:draw"); err != nil {
			return nil, err
		}
		body := map[string]any{
			"prize": prize, "currency": role.Currency(tokenID),
			"exchange_currency": role.Currency(exchangeID), "currencyVersion": 0,
		}
		if isMingren {
			yuanbao, err := s.balance(ctx, role, accountID, userID, "yuanbao")
			if err != nil {
				return nil, err
			}
			body["yuanbao"] = yuanbao
			body["baifangmingtie"] = role.Currency(tokenMingrenEx)
		}
		return body, nil
	})
}

// DetectGoods 实现 POST /api/v5/detection_goods。
func (s *Service) DetectGoods(ctx context.Context, accountID string, userID int64, params map[string]any) (map[string]any, error) {
	role, _, err := s.inspect(ctx, accountID, userID)
	if err != nil {
		return nil, err
	}
	itemID := strParam(params, "itemId", "goodsId")
	if itemID == "" {
		itemID = tokenMingrenEx
	}
	var count int64
	if itemID == tokenMingrenEx || itemID == tokenMingwuEx {
		count = role.Currency(itemID)
	} else {
		count = ownedItem(role, itemID)
	}
	return map[string]any{"numbers": count, "id": itemID, "name": itemID, "count": count}, nil
}

// EmployMaterials 实现 POST /api/v5/employ_materials（客户端 checkItemIsCanUse）。
func (s *Service) EmployMaterials(ctx context.Context, accountID string, userID int64, params map[string]any) (map[string]any, error) {
	itemID := strParam(params, "itemId", "goodsId")
	if itemID == "" {
		return nil, failf(codeBusiness, ErrInvalidRequest, "缺少物品 id")
	}
	count := intParam(params, 1, "number")
	if count < 1 {
		count = 1
	}
	return s.update(ctx, accountID, userID, func(role *roledata.Role, st *state) (map[string]any, error) {
		var left int64
		if itemID == tokenMingrenEx || itemID == tokenMingwuEx {
			value, err := s.spendCurrency(ctx, role, accountID, userID, itemID, count,
				fmt.Sprintf("activity:employ:%s:%d:%s", accountID, userID, itemID), "activity:employ")
			if err != nil {
				return nil, failf(codeBusiness, ErrInsufficientToken, "数量不足")
			}
			left = value
		} else {
			value, err := spendItem(role, itemID, count)
			if err != nil {
				return nil, err
			}
			left = value
		}
		return map[string]any{"numbers": left, "status": 1, "msg": "消耗成功", "id": itemID}, nil
	})
}

// truncate 按字节截断（描述字段仅用于展示）。
func truncate(text string, limit int) string {
	if len(text) <= limit {
		return text
	}
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}
	return string(runes[:limit])
}
