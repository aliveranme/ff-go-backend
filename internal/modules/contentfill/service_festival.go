package contentfill

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"time"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
)

// ActivityList 实现 get_activity_list: 活动红点。
//
// type=1 (启动) 只读不写; type=2 (打开活动面板) 会把返回的活动标记为已查看。
// isSign 取角色档 _contentFill.activity.signed (本模块没有签到发奖端点, 缺省未签)。
func (s *Service) ActivityList(ctx context.Context, accountID string, userID int64, req activityListRequest) (map[string]any, error) {
	build := func(role *roledata.Role, st *contentState) map[string]any {
		seen := make(map[string]struct{}, len(st.Activity.Seen))
		for _, name := range st.Activity.Seen {
			seen[name] = struct{}{}
		}
		list := make([]any, 0, len(s.content.activityRows()))
		fresh := make([]string, 0, len(s.content.activityRows()))
		for _, row := range s.content.activityRows() {
			if _, ok := seen[row.Name]; ok {
				continue
			}
			list = append(list, row.Name)
			fresh = append(fresh, row.Name)
		}
		// isSign 接真实签到账 (_dailyMiscState.sign.signed 今日记录), 不再读
		// 从未写入的 _contentFill.activity.signed。
		signed := signedToday(role, s.now())
		if !signed && !containsString(fresh, "签到活动") {
			list = append(list, "签到活动")
			fresh = append(fresh, "签到活动")
		}
		isClick := "N"
		if len(list) > 0 {
			isClick = "Y"
		}
		isSign := "N"
		if signed {
			isSign = "Y"
		}
		if req.Type == 2 {
			merged := append([]string(nil), st.Activity.Seen...)
			for _, name := range fresh {
				if !containsString(merged, name) {
					merged = append(merged, name)
				}
			}
			st.Activity.Seen = merged
		}
		return map[string]any{
			"list":    list,
			"isClick": isClick,
			"isSign":  isSign,
			"type":    req.Type,
		}
	}

	if req.Type != 2 {
		role, err := s.roles.Load(ctx, accountID, userID)
		if err != nil {
			return nil, fmt.Errorf("contentfill: loading role: %w", err)
		}
		return build(role, stateOf(role)), nil
	}
	var payload map[string]any
	err := s.roles.Update(ctx, accountID, userID, func(role *roledata.Role) error {
		st := stateOf(role)
		payload = build(role, st)
		return storeState(role, st)
	})
	if err != nil {
		return nil, err
	}
	return payload, nil
}

// signedToday 读 dailymisc 签到账, 返回今日 (YYYYMMDD) 是否已签到。
// 只读角色档持久状态, 不写交叉域字段。
func signedToday(role *roledata.Role, now time.Time) bool {
	if role == nil {
		return false
	}
	raw := role.String("_dailyMiscState")
	if raw == "" {
		return false
	}
	var doc struct {
		Sign struct {
			Signed map[string]struct {
				Date string `json:"date"`
			} `json:"signed"`
		} `json:"sign"`
	}
	if err := json.Unmarshal([]byte(raw), &doc); err != nil {
		return false
	}
	today := now.Format("20060102")
	for _, row := range doc.Sign.Signed {
		if row.Date == today {
			return true
		}
	}
	return false
}

// FestivalMapInfo 实现 get_festivalmap_info: 与 mapGroup 等长的进度数组。
//
// dayTime/finalTime 是玩家服务端进度; 本仓库没有副本进度账, 回 0 (不瞎编)。
func (s *Service) FestivalMapInfo(_ context.Context, _ string, _ int64, req festivalMapRequest) ([]any, error) {
	group := req.GroupID
	if group == "" {
		return nil, fail("参数出错")
	}
	if _, err := strconv.ParseFloat(group, 64); err != nil {
		return nil, fail("参数出错")
	}
	rows, ok := s.content.festivalMaps(group)
	if !ok {
		return nil, fail("配置参数错误")
	}
	out := make([]any, 0, len(rows))
	for range rows {
		out = append(out, map[string]any{"dayTime": int64(0), "finalTime": int64(0)})
	}
	return out, nil
}

// FirstGiftInfo 实现 get_first_festival_gift: 0 未充值 / 1 可领 / 2 已领。
func (s *Service) FirstGiftInfo(ctx context.Context, accountID string, userID int64) (map[string]any, error) {
	role, err := s.roles.Load(ctx, accountID, userID)
	if err != nil {
		return nil, fmt.Errorf("contentfill: loading role: %w", err)
	}
	st := stateOf(role)
	total, err := s.rechargeTotal(ctx, accountID, userID, st)
	if err != nil {
		return nil, err
	}
	status := int64(0)
	switch {
	case st.Festival.FirstClaimed:
		status = 2
	case total > 0:
		status = 1
	}
	rows := make([]any, 0, len(s.content.firstGifts()))
	for _, item := range s.content.firstGifts() {
		rows = append(rows, giftRow(item))
	}
	msg := ""
	if status == 2 {
		msg = "已经领取过首充奖励"
	}
	return map[string]any{
		"status": status,
		"reward": rows,
		"msg":    msg,
	}, nil
}

// ReceiveFirstGift 实现 receive_first_festival_gift: 真发货 + 记账, 重试回 errcode 1。
func (s *Service) ReceiveFirstGift(ctx context.Context, accountID string, userID int64, req receiveFirstRequest) (map[string]any, error) {
	if req.Key != 0 && req.Key != 1 {
		return nil, fail("参数错误")
	}
	items := s.content.firstGifts()
	if len(items) == 0 {
		return nil, fail("首充奖励配置读取失败")
	}
	var payload map[string]any
	err := s.roles.Update(ctx, accountID, userID, func(role *roledata.Role) error {
		st := stateOf(role)
		if st.Festival.FirstClaimed {
			return fail("已经领取过首充奖励")
		}
		total, err := s.rechargeTotal(ctx, accountID, userID, st)
		if err != nil {
			return err
		}
		if total <= 0 {
			return fail("尚未充值，无法领取首充奖励")
		}
		rows := make([]any, 0, len(items))
		for _, item := range items {
			role.AddItem(item.ItemID, item.Count)
			rows = append(rows, giftRow(item))
		}
		st.Festival.FirstClaimed = true
		st.Festival.FirstOrder = req.OrderID
		payload = map[string]any{
			"status": int64(2),
			"reward": rows,
			"msg":    "首充奖励已发放",
		}
		return storeState(role, st)
	})
	if err != nil {
		return nil, err
	}
	return payload, nil
}

// MultiGiftList 实现 get_multi_festival_gift_list: list/gift_list 都是以档位金额
// 字符串为键的表 (客户端 tonumber(k) 排序, 不能给数组)。
func (s *Service) MultiGiftList(ctx context.Context, accountID string, userID int64) (map[string]any, error) {
	role, err := s.roles.Load(ctx, accountID, userID)
	if err != nil {
		return nil, fmt.Errorf("contentfill: loading role: %w", err)
	}
	st := stateOf(role)
	total, err := s.rechargeTotal(ctx, accountID, userID, st)
	if err != nil {
		return nil, err
	}
	claimed := make(map[int64]struct{}, len(st.Festival.MultiClaimed))
	for _, money := range st.Festival.MultiClaimed {
		claimed[money] = struct{}{}
	}
	list := map[string]any{}
	gifts := map[string]any{}
	for _, money := range s.content.tierOrder() {
		items, ok := s.content.tierGifts(money)
		if !ok {
			continue
		}
		state := int64(0)
		if _, done := claimed[money]; done {
			state = 2
		} else if total >= money {
			state = 1
		}
		list[fmt.Sprint(money)] = state
		rows := make([]any, 0, len(items))
		for _, item := range items {
			rows = append(rows, map[string]any{
				"itemId":    item.ItemID,
				"number":    item.Count,
				"name":      item.Name,
				"imagePath": item.Icon,
				"showType":  1,
				"nameDes":   "",
				"goodsKey":  item.Key,
				"origItem":  item.Orig,
			})
		}
		gifts[fmt.Sprint(money)] = rows
	}
	now := int64(0)
	for _, money := range s.content.tierOrder() {
		state, ok := list[fmt.Sprint(money)]
		if !ok {
			continue
		}
		if value, _ := state.(int64); value == 0 || value == 1 {
			now = money
			break
		}
	}
	if now == 0 && len(s.content.tierOrder()) > 0 {
		now = s.content.tierOrder()[len(s.content.tierOrder())-1]
	}
	return map[string]any{
		"list":           list,
		"gift_list":      gifts,
		"shopping_money": total,
		"config":         map[string]any{"strategy_id": int64(1), "base": gifts, "now_money": now},
		"now_money":      now,
		"msg":            "",
	}, nil
}

// ReceiveMultiGift 实现 receive_multi_festival_gift: 按档位真发货, 档位只可领一次。
func (s *Service) ReceiveMultiGift(ctx context.Context, accountID string, userID int64, req receiveMultiRequest) (map[string]any, error) {
	if _, ok := s.content.tierGifts(req.Key); !ok {
		return nil, fail("档位不存在")
	}
	items, _ := s.content.tierGifts(req.Key)
	var payload map[string]any
	err := s.roles.Update(ctx, accountID, userID, func(role *roledata.Role) error {
		st := stateOf(role)
		total, err := s.rechargeTotal(ctx, accountID, userID, st)
		if err != nil {
			return err
		}
		if total < req.Key {
			return fail("累计充值未达到该档位")
		}
		for _, money := range st.Festival.MultiClaimed {
			if money == req.Key {
				return fail("该档位奖励已领取")
			}
		}
		back := items[0].ItemID
		rows := make([]any, 0, len(items))
		for _, item := range items {
			role.AddItem(item.ItemID, item.Count)
			rows = append(rows, giftRow(item))
			if req.ItemID != "" && req.ItemID == item.ItemID {
				back = item.ItemID
			}
		}
		st.Festival.MultiClaimed = append(st.Festival.MultiClaimed, req.Key)
		payload = map[string]any{
			"itemId":         back,
			"reward":         rows,
			"msg":            "领取成功",
			"shopping_money": total,
			"list":           []any{},
		}
		return storeState(role, st)
	})
	if err != nil {
		return nil, err
	}
	return payload, nil
}

// InitTestFestivalData 实现 init_test_festival_data (联调后门):
// 把 productId 对应的真实充值额加进本角色的模拟充值账, 供首充/累充面板联调。
// 它不动钱包、不动玩家资产, 只影响本模块的充值判定。
func (s *Service) InitTestFestivalData(ctx context.Context, accountID string, userID int64, req festivalTestRequest) (map[string]any, error) {
	key := req.Key
	if key == "" {
		return nil, failCode(1, "参数错误")
	}
	amount, ok := s.content.productPrice(key)
	if !ok {
		if parsed, err := strconv.ParseInt(key, 10, 64); err == nil && parsed > 0 {
			amount, ok = parsed, true
		}
	}
	if !ok || amount <= 0 {
		return nil, fail("商品不存在")
	}
	var total int64
	err := s.roles.Update(ctx, accountID, userID, func(role *roledata.Role) error {
		st := stateOf(role)
		st.Festival.TestRecharge += amount
		st.Festival.TestProduct = key
		total = st.Festival.TestRecharge
		return storeState(role, st)
	})
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"shopping_money": total,
		"test":           int64(1),
		"key":            key,
	}, nil
}

// CleanTestFestivalData 实现 clean_test_festival_data: 清空本角色的节庆账。
func (s *Service) CleanTestFestivalData(ctx context.Context, accountID string, userID int64) (map[string]any, error) {
	err := s.roles.Update(ctx, accountID, userID, func(role *roledata.Role) error {
		st := stateOf(role)
		st.Festival = festivalState{}
		return storeState(role, st)
	})
	if err != nil {
		return nil, err
	}
	return map[string]any{"clean": int64(1)}, nil
}

// giftRow 是首充/累充奖励的统一应答行: id 用 itemId (客户端 addItemCount 只认它),
// goodsKey 用商店键 (服务端发放通道认它), 两套 id 都给出。
func giftRow(item giftItem) map[string]any {
	return map[string]any{
		"id":       item.ItemID,
		"itemId":   item.ItemID,
		"goodsKey": item.Key,
		"num":      item.Count,
		"count":    item.Count,
		"name":     item.Name,
		"image":    item.Icon,
	}
}

func containsString(rows []string, target string) bool {
	for _, row := range rows {
		if row == target {
			return true
		}
	}
	return false
}
