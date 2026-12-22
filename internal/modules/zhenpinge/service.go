package zhenpinge

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"strconv"
	"strings"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
	"aliveranme.io/ff-go-backend/internal/platform/dataver"
)

// Service 是珍品阁的领域入口。
//
// 账务边界与官方 Redis 实现一致:
//   - 江湖令/珍品券是角色档币种 (官方 "homeland:yxjianghuling1" 等缓存键),
//     物品也在角色档 items 容器;
//   - 抽奖保底计数、兑换库存与幂等回执写在 _zhenpinge, 与物品/货币同一次
//     roledata.Update 落盘, 所以扣款、发奖、计数要么全部成功要么全部不写;
//   - 本活动不消耗元宝, 因此不经过 wallet.Ledger。
type Service struct {
	roles    *roledata.Service
	content  *Content
	versions *dataver.Counter
	log      *slog.Logger
	// pick 是加权抽样器, 测试可替换成确定性下标。
	pick func(weights []float64) int
}

// NewService 构造领域服务。
func NewService(roles *roledata.Service, versions *dataver.Counter, log *slog.Logger) (*Service, error) {
	if roles == nil {
		return nil, errors.New("zhenpinge: roledata service is required")
	}
	if versions == nil {
		return nil, errors.New("zhenpinge: dataver counter is required")
	}
	if log == nil {
		log = slog.Default()
	}
	content, err := loadContent()
	if err != nil {
		return nil, err
	}
	return &Service{
		roles:    roles,
		content:  content,
		versions: versions,
		log:      log,
		pick:     pickWeighted,
	}, nil
}

// Content 暴露只读配表, 供测试断言。
func (s *Service) Content() *Content { return s.content }

// List 实现 GET /api/v5/get_zhenpinge_lottery_list/{activity_id}。
func (s *Service) List(ctx context.Context, accountID string, userID int64, params map[string]any) (map[string]any, error) {
	activityID := activityID(params)
	if activityID == "" {
		return nil, failf(codeBusiness, ErrInvalidRequest, "参数异常")
	}
	window, ok := s.content.activity(activityID)
	if !ok {
		return nil, failf(codeActivityClosed, ErrUnknownActivity, "活动不存在或活动参数无效")
	}

	role, err := s.roles.Load(ctx, accountID, userID)
	if err != nil {
		return nil, fmt.Errorf("zhenpinge: loading role %q/%d: %w", accountID, userID, err)
	}
	st, err := loadState(role)
	if err != nil {
		return nil, err
	}
	activity := st.lookup(window.ActivityID)

	lottery := make([]map[string]any, 0, len(s.content.Prizes))
	for _, prize := range s.content.Prizes {
		lottery = append(lottery, map[string]any{
			"id": prize.GoodsID, "num": prize.Num,
			"showType": prize.ShowType, "name": prize.Name,
		})
	}

	buttons := make([]map[string]any, 0, len(s.content.Buttons))
	for _, button := range s.content.Buttons {
		buttons = append(buttons, map[string]any{
			"id": button.ID, "name": button.Name,
			"good": button.Good, "good_name": button.GoodName,
			"goodName": button.GoodName, "removeCurrency": button.RemoveCurrency,
			"icon": button.ImagePath, "imagePath": button.ImagePath,
			"times": button.Times,
		})
	}

	exchanges := make([]map[string]any, 0, len(window.ProductList))
	for _, row := range s.content.exchanges(window.ActivityID) {
		remaining := row.Limit - activity.exchangeCount(row.ID)
		if remaining < 0 {
			remaining = 0
		}
		exchanges = append(exchanges, map[string]any{
			"id": row.ID, "goodsId": row.GoodsID, "name": row.Name,
			"title": row.Title, "need": row.Need, "number": row.Number,
			"num": row.Number, "introText": row.IntroText,
			"thankText": row.ThankText, "exchangeCount": remaining,
		})
	}

	currencyID, currencyName := s.currency()
	exchangeID, exchangeName := s.exchangeCurrency()
	return map[string]any{
		"act_name":      actName,
		"act_times":     1,
		"activityId":    window.ActivityID,
		"detail_time":   detailTime,
		"detail_desc":   []string{detailDescFirst, fmt.Sprintf(detailDescSecond, s.content.Base.BreakevenNum)},
		"end_time":      defaultEndTime,
		"lottery_times": activity.lotteryTimes(),
		"breakevenNum":  s.content.Base.BreakevenNum,
		"currency":      map[string]any{"id": currencyID, "name": currencyName, "count": role.Currency(currencyID)},
		"exchange_currency": map[string]any{
			"id": exchangeID, "name": exchangeName, "count": role.Currency(exchangeID),
		},
		"exchangeCurrencyCount": role.Currency(exchangeID),
		"buy_good": map[string]any{
			"id": buyGoodID, "itemId": s.content.Base.BuyGood[0], "name": s.content.Base.BuyGood[1],
		},
		"button":           buttons,
		"lottery_list":     lottery,
		"exchange_list":    exchanges,
		"pendingRequestId": "",
	}, nil
}

// Draw 实现 POST /api/v5/do_zhenpinge_lottery。
func (s *Service) Draw(ctx context.Context, accountID string, userID int64, params map[string]any) (map[string]any, error) {
	activityID := activityID(params)
	if activityID == "" {
		return nil, failf(codeBusiness, ErrInvalidRequest, "参数异常")
	}
	window, ok := s.content.activity(activityID)
	if !ok {
		return nil, failf(codeActivityClosed, ErrUnknownActivity, "活动不存在或活动参数无效")
	}
	times := intParam(params, "times")
	if times <= 0 {
		return nil, failf(codeBusiness, ErrInvalidRequest, "参数有误！")
	}

	key, fingerprint := requestInfo("do_zhenpinge_lottery", activityID, params)
	currencyVersion := intParam(params, "currencyVersion")

	var out map[string]any
	err := s.roles.Update(ctx, accountID, userID, func(role *roledata.Role) error {
		st, err := loadState(role)
		if err != nil {
			return err
		}
		activity := st.activity(window.ActivityID)

		if replay, found, err := s.replay(activity, key, fingerprint); err != nil {
			return err
		} else if found {
			out = replay
			return nil
		}

		button, ok := s.content.button(times)
		if !ok {
			return failf(codeBusiness, ErrInvalidRequest, "参数有误！")
		}
		cost := button.RemoveCurrency
		if cost < 0 {
			return failf(codeBusiness, ErrConfig, "抽奖配置异常")
		}
		balance := role.Currency(s.currencyID())
		if balance < cost {
			return failf(codeInsufficientJL, ErrInsufficientCoin, "你的江湖令数量不够，无法抽奖！")
		}

		weights := make([]float64, 0, len(s.content.Prizes))
		pool := make([]prizeDef, 0, len(s.content.Prizes))
		total := 0.0
		for _, prize := range s.content.Prizes {
			if prize.GoodsID == "" || prize.Prob <= 0 {
				continue
			}
			pool = append(pool, prize)
			weights = append(weights, prize.Prob)
			total += prize.Prob
		}
		if len(pool) == 0 || total <= 0 {
			return failf(codeBusiness, ErrConfig, "抽奖奖池配置异常")
		}
		breakPrize, ok := s.content.breakPrize()
		if !ok {
			return failf(codeBusiness, ErrConfig, "保底配置异常")
		}

		counter := activity.LotteryTimes
		rewards := make([]prizeDef, 0, times)
		for range times {
			index := s.pick(weights)
			if index < 0 || index >= len(pool) {
				index = 0
			}
			prize := pool[index]
			if s.content.Base.BreakevenNum > 0 && counter+1 >= s.content.Base.BreakevenNum &&
				prize.GoodsID != s.content.Base.BreakReward {
				// 官方逐次规则: 替换当次结果, 不额外 append 保底奖励。
				prize = breakPrize
				counter = 0
			} else if prize.GoodsID == s.content.Base.BreakReward {
				counter = 0
			} else {
				counter++
			}
			if prize.Num <= 0 {
				return failf(codeBusiness, ErrConfig, "抽奖奖励数量配置异常")
			}
			rewards = append(rewards, prize)
		}

		// 先扣款再发奖; 任一步失败都会让整个 roledata.Update 回滚。
		if _, err := role.SpendCurrency(s.currencyID(), cost); err != nil {
			return failf(codeInsufficientJL, ErrInsufficientCoin, "你的江湖令数量不够，无法抽奖！")
		}
		prizes := make([]map[string]any, 0, len(rewards))
		for _, reward := range rewards {
			if err := s.grant(role, reward.GoodsID, reward.Num); err != nil {
				return err
			}
			prizes = append(prizes, map[string]any{"id": reward.GoodsID, "num": reward.Num})
		}

		activity.LotteryTimes = counter
		data := map[string]any{
			"remove_currency":   cost,
			"prize":             prizes,
			"currency":          role.Currency(s.currencyID()),
			"exchange_currency": role.Currency(s.exchangeCurrencyID()),
			"lottery_times":     activity.LotteryTimes,
			"dataVer":           s.versions.Next(),
			"currencyVersion":   currencyVersion,
		}
		if key != "" {
			activity.remember(key, requestRecord{
				Fingerprint: fingerprint,
				Data:        data,
				Note:        fmt.Sprintf("★ 珍品阁抽奖 %d 次（- %d %s）", len(prizes), cost, s.currencyID()),
			})
		}
		if err := saveState(role, st); err != nil {
			return err
		}
		out = data
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("zhenpinge: drawing lottery for %q/%d: %w", accountID, userID, err)
	}
	return out, nil
}

// Exchange 实现 POST /api/v5/exchange_zhenpinge_goods。
func (s *Service) Exchange(ctx context.Context, accountID string, userID int64, params map[string]any) (map[string]any, error) {
	activityID := activityID(params)
	if activityID == "" {
		return nil, failf(codeBusiness, ErrInvalidRequest, "参数异常")
	}
	window, ok := s.content.activity(activityID)
	if !ok {
		return nil, failf(codeActivityClosed, ErrUnknownActivity, "活动不存在或活动参数无效")
	}

	id := intParam(params, "id")
	if id <= 0 {
		id = intParam(params, "rewardId")
	}
	num := intParam(params, "num")
	if num <= 0 {
		num = intParam(params, "exchangeNum")
	}
	if id <= 0 || num <= 0 {
		return nil, failf(codeBusiness, ErrInvalidRequest, "参数异常")
	}
	row, ok := s.content.exchange(window.ActivityID, id)
	if !ok {
		return nil, failf(codeBusiness, ErrInvalidRequest, "参数异常")
	}

	key, fingerprint := requestInfo("exchange_zhenpinge_goods", activityID, params)
	currencyVersion := intParam(params, "currencyVersion")

	var out map[string]any
	err := s.roles.Update(ctx, accountID, userID, func(role *roledata.Role) error {
		st, err := loadState(role)
		if err != nil {
			return err
		}
		activity := st.activity(window.ActivityID)

		if replay, found, err := s.replay(activity, key, fingerprint); err != nil {
			return err
		} else if found {
			out = replay
			return nil
		}

		used := activity.exchangeCount(row.ID)
		if used >= row.Limit {
			return failf(codeBusiness, ErrLimitReached, "已达兑换上限，兑换失败")
		}
		if next, ok := addInt64(used, num); !ok || next > row.Limit {
			return failf(codeBusiness, ErrLimitReached, "剩余兑换库存不足，兑换失败")
		}
		need, ok := mulInt64(row.Need, num)
		if !ok {
			return failf(codeBusiness, ErrInvalidRequest, "参数异常")
		}
		number, ok := mulInt64(row.Number, num)
		if !ok || number <= 0 {
			return failf(codeBusiness, ErrConfig, "兑换配置异常")
		}
		exchangeID := s.exchangeCurrencyID()
		if role.Currency(exchangeID) < need {
			return failf(codeBusiness, ErrInsufficientCoin, "珍品券数量不足，兑换失败")
		}

		if _, err := role.SpendCurrency(exchangeID, need); err != nil {
			return failf(codeBusiness, ErrInsufficientCoin, "珍品券数量不足，兑换失败")
		}
		if err := s.grant(role, row.GoodsID, number); err != nil {
			return err
		}
		activity.ExchangeCounts[exchangeKey(row.ID)] = used + num

		data := map[string]any{
			"reward":                map[string]any{"id": row.GoodsID, "num": number},
			"msg":                   "兑换成功",
			"exchangeCurrencyCount": role.Currency(exchangeID),
			"dataVer":               s.versions.Next(),
			"currencyVersion":       currencyVersion,
		}
		if key != "" {
			activity.remember(key, requestRecord{
				Fingerprint: fingerprint,
				Data:        data,
				Note:        fmt.Sprintf("★ 珍品阁兑换 %s×%d（- %d 券）", row.Name, number, need),
			})
		}
		if err := saveState(role, st); err != nil {
			return err
		}
		out = data
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("zhenpinge: exchanging %d for %q/%d: %w", id, accountID, userID, err)
	}
	return out, nil
}

// replay 在显式幂等键下回放上次结果; 同键不同请求报冲突。
func (s *Service) replay(activity *activityState, key, fingerprint string) (map[string]any, bool, error) {
	if key == "" {
		return nil, false, nil
	}
	record, ok := activity.Requests[key]
	if !ok {
		return nil, false, nil
	}
	if record.Fingerprint != fingerprint {
		return nil, false, failf(codeBusiness, ErrIdempotency, "幂等键已用于不同请求")
	}
	return cloneMap(record.Data), true, nil
}

// grant 按官方 GoodsProcess 的 itype 口径发奖。
//
//	itype 1/2/3/9 → 客户端物品 (特殊物品本服暂按普通物品入包)
//	itype 4       → 服务器货币 (本活动只有 diligent)
//	itype 5       → 服务器缓存物品 (yxjianghuling1/zhenpinquan1 即币种)
//	itype 6       → 可回档资源 (accpoint/characterPoint 写拳脚账)
func (s *Service) grant(role *roledata.Role, goodsID string, num int64) error {
	if num <= 0 {
		return failf(codeBusiness, ErrInvalidRequest, "奖励数量无效")
	}
	good, ok := s.content.goods(goodsID)
	if !ok {
		return failf(codeBusiness, ErrUnknownGoods, "商品不存在")
	}
	switch {
	case goodsID == buyGoodID || good.ItemID == "yxjianghuling1":
		if _, err := role.AddCurrency(s.currencyID(), num, 0); err != nil {
			return fmt.Errorf("zhenpinge: adding %s: %w", s.currencyID(), err)
		}
		return nil
	case good.ItemID == "zhenpinquan1":
		if _, err := role.AddCurrency(s.exchangeCurrencyID(), num, 0); err != nil {
			return fmt.Errorf("zhenpinge: adding %s: %w", s.exchangeCurrencyID(), err)
		}
		return nil
	case good.ItemID == "accpoint":
		return grantFistResource(role, "accpoint", num)
	case good.ItemID == "characterPoint":
		return grantFistResource(role, "characterPoint", num)
	case good.IType == 4:
		// 官方 CurrencyFactory 币种 (diligent); 本仓库没有独立门派账, 写角色档币种字段。
		if _, err := role.AddCurrency(good.ItemID, num, 0); err != nil {
			return fmt.Errorf("zhenpinge: adding %s: %w", good.ItemID, err)
		}
		return nil
	default:
		before := role.ItemCount(good.ItemID)
		role.AddItem(good.ItemID, num)
		if got := role.ItemCount(good.ItemID); got != before+num {
			return failf(codeBusiness, ErrUnknownGoods, "奖励发放失败")
		}
		return nil
	}
}

// grantFistResource 与 activity 模块同一口子: 保留 _fist 的未知字段, 只递增目标值。
func grantFistResource(role *roledata.Role, key string, num int64) error {
	doc := map[string]any{}
	if raw := role.String("_fist"); raw != "" {
		decoder := json.NewDecoder(strings.NewReader(raw))
		decoder.UseNumber()
		if err := decoder.Decode(&doc); err != nil {
			return fmt.Errorf("zhenpinge: decoding fist state: %w", ErrCorruptState)
		}
	}
	current := int64(0)
	switch value := doc[key].(type) {
	case json.Number:
		if n, err := value.Int64(); err == nil {
			current = n
		}
	case float64:
		current = int64(value)
	}
	doc[key] = current + num
	encoded, err := json.Marshal(doc)
	if err != nil {
		return fmt.Errorf("zhenpinge: encoding fist state: %w", err)
	}
	role.SetString("_fist", string(encoded))
	return nil
}

func (s *Service) currency() (string, string) {
	return s.content.Base.Currency[0], s.content.Base.Currency[1]
}

func (s *Service) currencyID() string {
	id, _ := s.currency()
	return id
}

func (s *Service) exchangeCurrency() (string, string) {
	return s.content.Base.ExchangeCurrency[0], s.content.Base.ExchangeCurrency[1]
}

func (s *Service) exchangeCurrencyID() string {
	id, _ := s.exchangeCurrency()
	return id
}

// activityID 从 path/body/query 里取活动 id; 别名与官方客户端一致。
func activityID(params map[string]any) string {
	for _, key := range []string{"activity_id", "activityId"} {
		if value := paramString(params, key); value != "" {
			return value
		}
	}
	return ""
}

// requestInfo 生成显式幂等键与请求指纹。
//
// 指纹只覆盖官方写接口的业务字段 (activityId 单独传入), 不包含 query 噪声。
// 只有客户端显式给 requestId/idempotencyKey 时才回放: 相同的自动指纹不足以
// 证明是重试, 否则连续两次合法的同参数抽奖会被误当成重放。
func requestInfo(endpoint, activityID string, params map[string]any) (key, fingerprint string) {
	canonical := map[string]any{}
	for _, field := range []string{
		"times", "id", "rewardId", "num", "exchangeNum", "dataVer", "currencyVersion",
	} {
		if value, ok := params[field]; ok {
			canonical[field] = value
		}
	}
	payload := map[string]any{"endpoint": endpoint, "activityId": activityID, "body": canonical}
	raw, err := json.Marshal(payload)
	if err != nil {
		raw = []byte(fmt.Sprintf("%s|%s|%v", endpoint, activityID, canonical))
	}
	sum := sha256.Sum256(raw)
	fingerprint = hex.EncodeToString(sum[:])

	for _, field := range []string{"requestId", "request_id", "idempotencyKey", "idempotency_key"} {
		id := paramString(params, field)
		if id == "" {
			continue
		}
		if len(id) > maxIdempotencyChars {
			id = id[:maxIdempotencyChars]
		}
		return "id:" + id, fingerprint
	}
	return "", fingerprint
}

func paramString(params map[string]any, key string) string {
	value, ok := params[key]
	if !ok {
		return ""
	}
	switch v := value.(type) {
	case string:
		return strings.TrimSpace(v)
	case json.Number:
		return v.String()
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	case int:
		return strconv.Itoa(v)
	case int64:
		return strconv.FormatInt(v, 10)
	default:
		return ""
	}
}

// intParam 读整数参数; 同时接受 JSON number、数字字符串与路径参数。
func intParam(params map[string]any, key string) int64 {
	value, ok := params[key]
	if !ok {
		return 0
	}
	switch v := value.(type) {
	case json.Number:
		if n, err := v.Int64(); err == nil {
			return n
		}
	case float64:
		return int64(v)
	case int:
		return int64(v)
	case int64:
		return v
	case string:
		n, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64)
		if err == nil {
			return n
		}
	}
	return 0
}

// pickWeighted 按官方 prob 权重抽一个下标 (官方 Lottery 用 mt_rand 加权)。
func pickWeighted(weights []float64) int {
	total := 0.0
	for _, weight := range weights {
		if weight > 0 {
			total += weight
		}
	}
	if total <= 0 {
		return 0
	}
	roll := rand.Float64() * total
	last := 0
	for i, weight := range weights {
		if weight <= 0 {
			continue
		}
		last = i
		roll -= weight
		if roll < 0 {
			return i
		}
	}
	// 浮点尾差时回最后一个正权重项, 不退到零权重项。
	return last
}

// cloneMap 深拷贝回执, 防止回放时被调用方改动状态。
func cloneMap(source map[string]any) map[string]any {
	if source == nil {
		return nil
	}
	raw, err := json.Marshal(source)
	if err != nil {
		return map[string]any{}
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		return map[string]any{}
	}
	return out
}
