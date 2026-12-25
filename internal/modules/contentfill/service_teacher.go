package contentfill

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
)

// publishTimes 复刻官方 PublishTask 的等级→每日指派次数:
// [0,99]=0, [100,200]=2, [201,400]=3, [401,600]=4, [601,+]=5。
func publishTimes(level int64) int64 {
	switch {
	case level >= 601:
		return 5
	case level >= 401:
		return 4
	case level >= 201:
		return 3
	case level >= 100:
		return 2
	default:
		return 0
	}
}

// pickKeys 是确定性抽签 (与 Python _pick 同算法: md5 排序, 不用内建 hash)。
func pickKeys(seed string, pool []string, n int) []string {
	if len(pool) == 0 || n <= 0 {
		return []string{}
	}
	ordered := append([]string(nil), pool...)
	sort.Slice(ordered, func(i, j int) bool {
		return digest(seed+"|"+ordered[i]) < digest(seed+"|"+ordered[j])
	})
	if n < len(ordered) {
		ordered = ordered[:n]
	}
	return ordered
}

func digest(text string) string {
	sum := md5.Sum([]byte(text))
	return hex.EncodeToString(sum[:])
}

// ensureTeacherShop 按 05:00 游戏日重置个人货架; 无货架时抽一批。
func (s *Service) ensureTeacherShop(st *contentState, accountID string, userID int64, menpai, day string) {
	if st.TeacherShop.Day != day {
		st.TeacherShop.Day = day
		st.TeacherShop.Refresh = 0
		st.TeacherShop.Items = nil
		st.TeacherShop.Sold = map[string]bool{}
	}
	if len(st.TeacherShop.Items) == 0 {
		s.rollTeacherShop(st, accountID, userID, menpai, day)
	}
	if st.TeacherShop.Sold == nil {
		st.TeacherShop.Sold = map[string]bool{}
	}
}

func (s *Service) rollTeacherShop(st *contentState, accountID string, userID int64, menpai, day string) {
	pool := s.content.teacherPool(menpai)
	keys := make([]string, 0, len(pool))
	for _, good := range pool {
		keys = append(keys, good.ItemID)
	}
	sort.Strings(keys)
	seed := fmt.Sprintf("teacher|%s|%d|%s|%d", accountID, userID, day, st.TeacherShop.Refresh)
	st.TeacherShop.Items = pickKeys(seed, keys, int(s.content.teacher.GoodsNum))
	st.TeacherShop.Sold = map[string]bool{}
}

// shelfRows 生成客户端契约行:
//
//	id 只数在售行 (1..N), 与客户端 TeacherTaskSalesLayer 的 v.index 对齐;
//	status 0=在售 / 1=已售; price/buyPrice 是贡献点价。
func (s *Service) shelfRows(st *contentState) []any {
	rows := make([]any, 0, len(st.TeacherShop.Items))
	onsale := int64(0)
	for _, itemID := range st.TeacherShop.Items {
		good, ok := s.content.teacherGood(itemID)
		if !ok {
			continue
		}
		sold := st.TeacherShop.Sold[itemID]
		id := int64(0)
		status := int64(1)
		if !sold {
			onsale++
			id = onsale
			status = 0
		}
		rows = append(rows, map[string]any{
			"id":        id,
			"index":     id,
			"itemId":    good.ItemID,
			"goodsKey":  good.ShopKey,
			"name":      good.Name,
			"dsc":       good.Dsc,
			"icon":      good.Icon,
			"price":     good.Price,
			"buyPrice":  good.Price,
			"salePrice": maxInt64(1, good.Price/2),
			"number":    1,
			"count":     1,
			"priceUnit": gongxiandian,
			"unit":      "份",
			"status":    status,
		})
	}
	return rows
}

// teacherGongxiandian 读取并迁移客户端显示/经济模块使用的角色档贡献点。
// 客户端师门界面读 role:getCHAttrName("gongxiandian") (即角色档字段)，
// 而旧账本在 wallet 中；角色档缺失时把 wallet 余额迁入角色档一次。
func (s *Service) teacherGongxiandian(ctx context.Context, accountID string, userID int64, role *roledata.Role) (int64, bool, error) {
	if _, ok := role.Doc[gongxiandian]; ok {
		return role.Currency(gongxiandian), true, nil
	}
	ledgerBalance, err := s.balance(ctx, accountID, userID, gongxiandian)
	if err != nil {
		return 0, false, err
	}
	return ledgerBalance, false, nil
}

// TeacherShop 实现 get_teacher_shop: 官方每人每日 3 件, 刷新费 50×(已刷新次数+1) 元宝。
func (s *Service) TeacherShop(ctx context.Context, accountID string, userID int64, req teacherShopRequest) (map[string]any, error) {
	if req.Type != "normal" && req.Type != "refresh" {
		return nil, fail("invalid param")
	}
	day := s.gameDay()
	var rows []any
	var next int64
	var balance int64
	err := s.roles.Update(ctx, accountID, userID, func(role *roledata.Role) error {
		st := stateOf(role)
		s.ensureTeacherShop(st, accountID, userID, req.Menpai, day)
		if value, _, err := s.teacherGongxiandian(ctx, accountID, userID, role); err != nil {
			return err
		} else {
			balance = value
		}
		if req.Type == "refresh" {
			cost := s.content.teacher.BaseYuanbao * (st.TeacherShop.Refresh + 1)
			key := fmt.Sprintf("contentfill:teachershop:%s:%d:%s:%d", accountID, userID, day, st.TeacherShop.Refresh)
			if _, err := s.debit(ctx, key, accountID, userID, yuanbao, cost, "teacher shop refresh"); err != nil {
				return err
			}
			st.TeacherShop.Refresh++
			s.rollTeacherShop(st, accountID, userID, req.Menpai, day)
		}
		rows = s.shelfRows(st)
		// 下一次刷新价: 官方 (refresh_time + 1) * base_yuanbao。
		next = s.content.teacher.BaseYuanbao * (st.TeacherShop.Refresh + 1)
		return storeState(role, st)
	})
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"need_yuanbao": next,
		"goods_list":   rows,
		"list":         rows,
		"gongxiandian": balance,
		"dataVer":      s.dataVer(),
	}, nil
}

// teacherRowByRid 把 ride (客户端在售数组下标) 解析成货架行。
func (s *Service) teacherRowByRid(st *contentState, rid int64) (teacherGood, bool) {
	if rid <= 0 {
		return teacherGood{}, false
	}
	onsale := make([]teacherGood, 0, len(st.TeacherShop.Items))
	for _, itemID := range st.TeacherShop.Items {
		if st.TeacherShop.Sold[itemID] {
			continue
		}
		good, ok := s.content.teacherGood(itemID)
		if !ok {
			continue
		}
		onsale = append(onsale, good)
	}
	if rid <= int64(len(onsale)) {
		return onsale[rid-1], true
	}
	return teacherGood{}, false
}

// BuyTeacherGood 实现 buy_teacher_good: 扣贡献点 → 发货 → 标记售出。
func (s *Service) BuyTeacherGood(ctx context.Context, accountID string, userID int64, req buyTeacherRequest) (map[string]any, error) {
	if req.Rid <= 0 {
		return nil, fail("商品数据出错")
	}
	day := s.gameDay()
	var payload map[string]any
	err := s.roles.Update(ctx, accountID, userID, func(role *roledata.Role) error {
		st := stateOf(role)
		if st.TeacherShop.Day != day {
			return fail("当前商品列表已过期，请重新进入商品页面")
		}
		good, ok := s.teacherRowByRid(st, req.Rid)
		if !ok {
			return fail("商品不存在")
		}
		if st.TeacherShop.Sold[good.ItemID] {
			return fail("这件商品已经售出了")
		}
		have, fromRole, err := s.teacherGongxiandian(ctx, accountID, userID, role)
		if err != nil {
			return err
		}
		if have < good.Price {
			return fail("师门贡献点不足")
		}
		key := fmt.Sprintf("contentfill:teacherbuy:%s:%d:%s:%s", accountID, userID, day, good.ItemID)
		var after int64
		if fromRole {
			after, err = role.AddCurrency(gongxiandian, -good.Price, 0)
			if err != nil {
				if errors.Is(err, roledata.ErrInsufficientCurrency) {
					return fail("师门贡献点不足")
				}
				return err
			}
			// 旧 wallet 账本仍有余额时同步扣减，保持账本与角色档一致。
			if ledgerBalance, err := s.balance(ctx, accountID, userID, gongxiandian); err == nil && ledgerBalance >= good.Price {
				if _, err := s.debit(ctx, key, accountID, userID, gongxiandian, good.Price, "teacher shop buy "+good.ItemID); err != nil {
					return err
				}
			}
		} else {
			after, err = s.debit(ctx, key, accountID, userID, gongxiandian, good.Price, "teacher shop buy "+good.ItemID)
			if err != nil {
				return err
			}
		}
		role.AddItem(good.ItemID, 1)
		st.TeacherShop.Sold[good.ItemID] = true
		payload = map[string]any{
			"itemId":       good.ItemID,
			"goodsKey":     good.ShopKey,
			"count":        1,
			"rid":          req.Rid,
			"dev_point":    after,
			"gongxiandian": after,
		}
		return storeState(role, st)
	})
	if err != nil {
		return nil, err
	}
	return payload, nil
}

// AddZhipaiRecord 实现 add_zhipai_task_record: 当日指派上限来自官方等级表,
// 同一 record_id 重发按幂等处理 (身份冲突回 errcode 1)。
func (s *Service) AddZhipaiRecord(ctx context.Context, accountID string, userID int64, req zhipaiRequest) (map[string]any, error) {
	if req.HireUserID == "" {
		return nil, fail("valid param")
	}
	recordID := req.RecordID
	if recordID == "" || recordID == "0" {
		if req.TaskID == "" {
			return nil, fail("指派任务数据不完整")
		}
		recordID = req.HireUserID + "-" + req.TaskID
	}
	if len(recordID) > 160 {
		return nil, fail("指派任务数据不完整")
	}
	day := s.gameDay()
	err := s.roles.Update(ctx, accountID, userID, func(role *roledata.Role) error {
		st := stateOf(role)
		if st.Zhipai.Day != day {
			st.Zhipai.Day = day
			st.Zhipai.Count = 0
			st.Zhipai.Records = nil
		}
		for _, existing := range st.Zhipai.Records {
			if existing.RecordID != recordID {
				continue
			}
			if existing.HireUserID != req.HireUserID || (req.TaskID != "" && existing.TaskID != req.TaskID) {
				return fail("任务编号冲突")
			}
			return nil
		}
		level := req.MyLv
		if level <= 0 {
			level = role.Int("lv")
		}
		limit := publishTimes(level)
		if st.Zhipai.Count >= limit {
			return failCode(4, "已达今日指派上限")
		}
		now := s.now().Unix()
		st.Zhipai.Records = append(st.Zhipai.Records, zhipaiRecord{
			RecordID:   recordID,
			HireUserID: req.HireUserID,
			UserID:     req.HireUserID,
			Username:   req.Username,
			TaskName:   req.TaskName,
			TaskID:     req.TaskID,
			SpendTime:  req.SpendTime,
			UpdateTime: s.now().Format("2006-01-02 15:04:05"),
			CompleteAt: now + maxInt64(0, req.SpendTime)*60,
			Day:        day,
		})
		st.Zhipai.Count++
		return storeState(role, st)
	})
	if err != nil {
		return nil, err
	}
	return map[string]any{"record_id": recordID, "dataVer": s.dataVer()}, nil
}

// ZhipaiRecords 实现 get_zhipai_task_record: 今日记录按更新时间倒序, 最多 15 条。
func (s *Service) ZhipaiRecords(ctx context.Context, accountID string, userID int64) ([]any, error) {
	role, err := s.roles.Load(ctx, accountID, userID)
	if err != nil {
		return nil, fmt.Errorf("contentfill: loading role: %w", err)
	}
	st := stateOf(role)
	day := s.gameDay()
	now := s.now().Unix()
	rows := make([]zhipaiRecord, 0, len(st.Zhipai.Records))
	for _, row := range st.Zhipai.Records {
		if row.Day != day {
			continue
		}
		rows = append(rows, row)
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].UpdateTime > rows[j].UpdateTime })
	if len(rows) > taskRecordLimit {
		rows = rows[:taskRecordLimit]
	}
	out := make([]any, 0, len(rows))
	for _, row := range rows {
		out = append(out, map[string]any{
			"record_id":     row.RecordID,
			"reward_id":     row.RecordID,
			"hire_userid":   row.HireUserID,
			"userid":        row.UserID,
			"username":      row.Username,
			"task_name":     row.TaskName,
			"task_id":       row.TaskID,
			"from_userid":   "",
			"from_username": "",
			"reward":        []any{},
			"is_get":        nil,
			"update_time":   row.UpdateTime,
			"complete_at":   row.CompleteAt,
			"pending":       now < row.CompleteAt,
			"day":           row.Day,
		})
	}
	return out, nil
}

// FreshTaskByYuanbao 实现 fresh_task_by_yuanbao: 客户端只看 errcode, 服务端真扣元宝。
func (s *Service) FreshTaskByYuanbao(ctx context.Context, accountID string, userID int64, req freshTaskRequest) (map[string]any, error) {
	cost := req.Yuanbao
	if cost < 0 {
		cost = 0
	}
	if cost > freshTaskMaxCost {
		cost = freshTaskMaxCost
	}
	if cost > 0 {
		if _, err := s.debit(ctx, fmt.Sprintf("contentfill:freshtask:%s:%d:%d", accountID, userID, s.now().UnixNano()), accountID, userID, yuanbao, cost, "teacher task refresh"); err != nil {
			return nil, err
		}
	}
	balance, err := s.balance(ctx, accountID, userID, yuanbao)
	if err != nil {
		return nil, err
	}
	left := int64(0)
	if cost == 0 {
		left = freshTaskFreeTimes
	}
	return map[string]any{
		"yuanbao":    balance,
		"cost":       cost,
		"free_times": freshTaskFreeTimes,
		"left":       left,
		"dataVer":    s.dataVer(),
	}, nil
}

// SpeedUpTeacherTask 是私服扩展端点 (无官方路由): 固定 5 小时/次, 10 元宝/小时。
func (s *Service) SpeedUpTeacherTask(ctx context.Context, accountID string, userID int64, req speedUpRequest) (map[string]any, error) {
	hours := req.Hours
	if hours == 0 {
		hours = speedUpHours
	}
	if hours != speedUpHours {
		return nil, fail("加速时长已调整为%d小时", speedUpHours)
	}
	cost := int64(speedUpHours * speedUpPerHour)
	if _, err := s.debit(ctx, fmt.Sprintf("contentfill:speedup:%s:%d:%d", accountID, userID, s.now().UnixNano()), accountID, userID, yuanbao, cost, "teacher task speed up"); err != nil {
		return nil, err
	}
	balance, err := s.balance(ctx, accountID, userID, yuanbao)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"hours":          hours,
		"cost":           cost,
		"yuanbao":        balance,
		"price_per_hour": speedUpPerHour,
		"dataVer":        s.dataVer(),
	}, nil
}

func maxInt64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}
