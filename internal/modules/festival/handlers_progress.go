package festival

import (
	"context"
	"math"
	"strconv"
	"strings"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
)

// ---------------------------------------------------------------- 武学校场

// skillLevels 复刻客户端 Role_Skill:getLv: exp<8 时 lv=exp, 否则 ((exp-1)/0.015)^(1/3)。
func skillLevels(role *roledata.Role) map[string]int64 {
	out := map[string]int64{}
	raw, ok := role.Doc["skills"]
	if !ok {
		return out
	}
	switch typed := raw.(type) {
	case map[string]any:
		for id, value := range typed {
			record, _ := value.(map[string]any)
			exp := int64(0)
			if record != nil {
				exp, _ = toInt64(record["exp"])
			} else {
				exp, _ = toInt64(value)
			}
			out[id] = skillLevel(exp)
		}
	case []any:
		for _, value := range typed {
			record, _ := value.(map[string]any)
			if record == nil {
				continue
			}
			id := stringValue(record["id"])
			exp, _ := toInt64(record["exp"])
			if id != "" {
				out[id] = skillLevel(exp)
			}
		}
	}
	return out
}

func skillLevel(exp int64) int64 {
	if exp < 8 {
		if exp < 0 {
			return 0
		}
		return exp
	}
	level := int64(math.Pow(float64(exp-1)/0.015, 1.0/3.0))
	if level < 0 {
		return 0
	}
	return level
}

func stringValue(value any) string {
	switch typed := value.(type) {
	case string:
		return typed
	case jsonNumber:
		return typed.String()
	default:
		return ""
	}
}

// jsonNumber 让 stringValue 认识 json.Number, 而不必在每处转换。
type jsonNumber interface{ String() string }

func practiceKey(activity string, rid int) string {
	return activity + ":" + strconv.Itoa(rid)
}

func practiceUnlockKey(activity, jackpot string) string {
	return "unlock:" + activity + ":" + jackpot
}

// practiceFieldFor 查某活动/奖池对应的官方 practiceField 配置行。
func (s *Service) practiceFieldFor(activity, jackpot string) (practiceField, bool) {
	for _, field := range s.content.config.Practice.Fields {
		if field.ActivityID == activity && field.JackpotID == jackpot {
			return field, true
		}
	}
	return practiceField{}, false
}

// practiceRewardUnlocked 按奖池配置判断该档奖励是否解锁:
// payType 1 (免费) 恒解锁; payType 2 (需充值订单 productKey) 无订单时不解锁;
// payType 3 (元宝解锁) 读已购状态; 无配置时回落旧 activity-wide 解锁账。
func (s *Service) practiceRewardUnlocked(st *state, activity, jackpot string) bool {
	if field, ok := s.practiceFieldFor(activity, jackpot); ok {
		switch field.PayType {
		case 1:
			return true
		case 3:
			return st.Practice.Unlocked.has(practiceUnlockKey(activity, jackpot))
		case 2:
			return false
		}
	}
	if strings.Contains(strings.ToLower(jackpot), "extra") {
		return st.Practice.Unlocked.has(activity) || st.Practice.Unlocked.has("unlocked")
	}
	return true
}

func (s *Service) practiceActivity(c *call) string {
	return c.text("activityId", c.text("activity_id", ""))
}

func (s *Service) practiceList(ctx context.Context, c *call) (any, error) {
	activity := s.practiceActivity(c)
	unlock := s.lock(c.account, c.userID)
	defer unlock()

	role, st, err := s.load(ctx, c.account, c.userID)
	if err != nil {
		return nil, err
	}
	rows := s.content.practiceGifts(activity)
	if len(rows) == 0 {
		return s.practiceFallbackList(ctx, c, &st)
	}
	levels := skillLevels(role)
	unlocked := st.Practice.Unlocked.has(activity) || st.Practice.Unlocked.has("unlocked")
	list := make([]map[string]any, 0, len(rows))
	for _, row := range rows {
		needLevel := int64(0)
		if len(row.ConditionNumber) > 1 {
			needLevel, _ = toInt64(row.ConditionNumber[1])
		}
		skillID := ""
		if len(row.ConditionNumber) > 0 {
			skillID = stringValue(row.ConditionNumber[0])
		}
		haveLevel := levels[skillID]
		key := practiceKey(activity, row.ID)
		status := int64(0)
		if st.Practice.Got.has(key) || st.Practice.Got.has(strconv.Itoa(row.ID)) {
			status = 2
		} else if haveLevel >= needLevel && s.practiceRewardUnlocked(&st, activity, row.JackpotID) {
			status = 1
		}
		rewards, err := s.keyRows(row.Rewards)
		if err != nil {
			return nil, err
		}
		list = append(list, map[string]any{
			"rid": row.ID, "state": status, "text": row.Text,
			"jackpotId": row.JackpotID, "jackpotName": row.JackpotName,
			"rewards": rewards, "giftText": row.GiftText,
		})
	}
	field, _ := s.content.practiceField(activity)
	payText := field.PayText
	if payText == "" {
		payText = "解锁进阶奖励"
	}
	payState := int64(1)
	if unlocked {
		payState = 2
	}
	return map[string]any{
		"act_name":    "武学校场",
		"detail_desc": []string{"提升对应武学等级可领取奖励。", "进阶奖励需购买解锁，领取状态按活动隔离。"},
		"detail_time": s.format(s.now().Unix()) + " ~ " + s.format(s.farFuture()),
		"list":        list,
		"unlock_info": map[string]any{
			"jackpotId": field.JackpotID, "payText": payText,
			"productKey": field.ProductKey, "payType": field.PayType,
			"payState": payState,
		},
		"end_time": s.farFuture(),
	}, nil
}

func (s *Service) practiceFallbackList(ctx context.Context, c *call, st *state) (any, error) {
	activity := s.practiceActivity(c)
	unlocked := st.Practice.Unlocked.has(activity) || st.Practice.Unlocked.has("unlocked")
	list := make([]map[string]any, 0, 8)
	for i := 1; i <= 8; i++ {
		entry := s.content.catalogGoods(130 + i)
		status := int64(0)
		if st.Practice.Got.has(strconv.Itoa(i)) {
			status = 2
		} else if i <= 2 || unlocked {
			status = 1
		}
		jackpot := int64(1 + i%2)
		name := "进阶奖励"
		if i%2 == 1 {
			name = "练功奖励"
		}
		list = append(list, map[string]any{
			"rid": i, "state": status, "text": "练功第" + strconv.Itoa(i) + "重",
			"jackpotId": jackpot, "jackpotName": name,
			"rewards":  []map[string]any{DisplayRow(entry, 1)},
			"giftText": entry.Name + "X1",
		})
	}
	payState := int64(1)
	if unlocked {
		payState = 2
	}
	return map[string]any{
		"act_name":    "武学练习",
		"detail_desc": []string{"提升武学等级可领取对应奖励。", "每档限领一次。"},
		"detail_time": s.format(s.now().Unix()) + " ~ " + s.format(s.farFuture()),
		"list":        list,
		"unlock_info": map[string]any{
			"jackpotId": 1, "payText": "解锁进阶奖励",
			"productKey": "com.mkjump.fzjha.product121", "payType": 1,
			"payState": payState,
		},
		"end_time": s.farFuture(),
	}, nil
}

func (s *Service) practiceClaim(ctx context.Context, c *call) (any, error) {
	rid := c.integer("rid", 0)
	if rid == 0 {
		return nil, fail("奖励参数错误")
	}
	activity := s.practiceActivity(c)
	unlock := s.lock(c.account, c.userID)
	defer unlock()

	role, st, err := s.load(ctx, c.account, c.userID)
	if err != nil {
		return nil, err
	}
	rows := s.content.practiceGifts(activity)
	if len(rows) == 0 {
		return s.practiceFallbackClaim(ctx, c, &st, int(rid))
	}
	var row *practiceGift
	for i := range rows {
		if rows[i].ID == int(rid) {
			row = &rows[i]
			break
		}
	}
	if row == nil {
		return nil, fail("奖励档位不存在")
	}
	key := practiceKey(activity, row.ID)
	if st.Practice.Got.has(key) {
		return nil, fail("该奖励已领取")
	}
	needLevel := int64(0)
	if len(row.ConditionNumber) > 1 {
		needLevel, _ = toInt64(row.ConditionNumber[1])
	}
	skillID := ""
	if len(row.ConditionNumber) > 0 {
		skillID = stringValue(row.ConditionNumber[0])
	}
	if levels := skillLevels(role); levels[skillID] < needLevel {
		return nil, fail("武学等级不足，无法领取。")
	}
	if !s.practiceRewardUnlocked(&st, activity, row.JackpotID) {
		return nil, fail("该档位需先解锁")
	}
	grants, err := s.resolveKeys(row.Rewards)
	if err != nil {
		return nil, err
	}
	if err := s.grant(ctx, c.account, c.userID, grants); err != nil {
		return nil, err
	}
	display, err := s.keyRows(row.Rewards)
	if err != nil {
		return nil, err
	}
	st.Practice.Got.mark(key)
	if err := s.storeState(ctx, c.account, c.userID, st); err != nil {
		return nil, err
	}
	return map[string]any{
		"rewards": display, "msg": "", "dataVer": s.dataVer(),
		"currencyVersion": currencyVersion(role),
	}, nil
}

func (s *Service) practiceFallbackClaim(ctx context.Context, c *call, st *state, rid int) (any, error) {
	if rid < 1 || rid > 8 {
		return nil, fail("奖励档位不存在")
	}
	activity := s.practiceActivity(c)
	if st.Practice.Got.has(strconv.Itoa(rid)) {
		return nil, fail("该奖励已领取")
	}
	if rid > 2 && !(st.Practice.Unlocked.has(activity) || st.Practice.Unlocked.has("unlocked")) {
		return nil, fail("该档位需先解锁")
	}
	entry := s.content.catalogGoods(130 + rid)
	if err := s.grant(ctx, c.account, c.userID, []grantRow{{Kind: grantItem, ItemID: entry.ItemID, Num: 1}}); err != nil {
		return nil, err
	}
	st.Practice.Got.mark(strconv.Itoa(rid))
	if err := s.storeState(ctx, c.account, c.userID, *st); err != nil {
		return nil, err
	}
	return map[string]any{
		"rewards": []map[string]any{KeyRow(entry, 1)}, "msg": "",
		"dataVer": s.dataVer(),
	}, nil
}

// practiceUnlock 复现官方 PracticeSkillReward::unlockTrainReward:
// 只允许 payType=3 的奖池用元宝解锁 (扣 payNumber 元宝), 每活动每奖池一次;
// payType=2 的充值商品 (如 product119) 必须在支付链路解锁, 这里直接回参数异常。
func (s *Service) practiceUnlock(ctx context.Context, c *call) (any, error) {
	activity := s.practiceActivity(c)
	jackpot := c.text("jackpotId", "")
	if activity == "" || jackpot == "" {
		return nil, fail("参数异常")
	}
	field, ok := s.practiceFieldFor(activity, jackpot)
	if !ok || field.Type != 2 || field.PayType != 3 {
		return nil, fail("参数异常")
	}
	unlock := s.lock(c.account, c.userID)
	defer unlock()

	_, st, err := s.load(ctx, c.account, c.userID)
	if err != nil {
		return nil, err
	}
	key := practiceUnlockKey(activity, jackpot)
	if st.Practice.Unlocked.has(key) {
		return nil, fail("已购买【精进不休】，不能重复购买")
	}
	if field.PayNumber <= 0 {
		return nil, fail("配置异常")
	}
	if err := s.spendCurrency(ctx, c.account, c.userID, "yuanbao", field.PayNumber); err != nil {
		return nil, fail("元宝不足，购买失败")
	}
	st.Practice.Unlocked.mark(key)
	if err := s.storeState(ctx, c.account, c.userID, st); err != nil {
		return nil, err
	}
	return map[string]any{"msg": "解锁成功"}, nil
}

// ---------------------------------------------------------------- 武门试炼

// wumenProgress 是拳脚真账的只读投影 (任务次数 / 任务类型 / 锻境等级)。
type wumenProgress struct {
	Counts map[string]int64
	Types  map[string]int
	Levels map[string]int64
}

// SetWumenProgress 注入拳脚账本读取函数; 未注入时所有任务都算未达标。
func (s *Service) SetWumenProgress(progress func(ctx context.Context, accountID string, userID int64) wumenProgress) {
	s.wumenProgress = progress
}

func (s *Service) wumenProgressFor(ctx context.Context, accountID string, userID int64) wumenProgress {
	if s.wumenProgress == nil {
		return wumenProgress{Counts: map[string]int64{}, Types: map[string]int{}, Levels: map[string]int64{}}
	}
	progress := s.wumenProgress(ctx, accountID, userID)
	if progress.Counts == nil {
		progress.Counts = map[string]int64{}
	}
	if progress.Types == nil {
		progress.Types = map[string]int{}
	}
	if progress.Levels == nil {
		progress.Levels = map[string]int64{}
	}
	return progress
}

func wumenMet(task wumenTask, progress wumenProgress) bool {
	for _, condition := range task.Conditions {
		if len(condition) < 3 {
			continue
		}
		kind, _ := toInt64(condition[0])
		arg := stringValue(condition[1])
		need, _ := toInt64(condition[2])
		var done int64
		switch kind {
		case 1:
			for id, count := range progress.Counts {
				switch progress.Types[id] {
				case 1, 2, 3, 4, 5:
					done += count
				}
			}
		case 2:
			done = progress.Levels[arg]
		case 3:
			want, _ := strconv.Atoi(arg)
			for id, count := range progress.Counts {
				if progress.Types[id] == want {
					done += count
				}
			}
		default:
			continue
		}
		if done >= need {
			return true
		}
	}
	return false
}

func wumenRewards(task wumenTask) []map[string]any {
	rows := make([]map[string]any, 0, len(task.Gift))
	for _, gift := range task.Gift {
		num := gift.Number
		if num <= 0 {
			num = 1
		}
		rewardType := gift.Type
		if rewardType == 0 {
			rewardType = 1
		}
		displayType := int64(1)
		if rewardType == 2 || rewardType == 4 {
			displayType = 2
		}
		name := gift.Name
		if name == "" {
			name = gift.ID
		}
		rows = append(rows, map[string]any{
			"id": gift.ID, "name": name, "number": num, "num": num, "type": displayType,
		})
	}
	return rows
}

func (s *Service) wumenTaskByID(raw string) (wumenTask, bool) {
	id := strings.TrimSpace(raw)
	if _, err := strconv.Atoi(id); err == nil {
		id = "task" + id
	}
	return s.content.wumenTask(id)
}

func (s *Service) wumenInfo(ctx context.Context, c *call) (any, error) {
	unlock := s.lock(c.account, c.userID)
	defer unlock()

	_, st, err := s.load(ctx, c.account, c.userID)
	if err != nil {
		return nil, err
	}
	progress := s.wumenProgressFor(ctx, c.account, c.userID)
	list := make([]map[string]any, 0, len(s.content.config.Wumen))
	for _, task := range s.content.config.Wumen {
		met := wumenMet(task, progress)
		claimed := st.Wumen.has(task.ID)
		rewards := []map[string]any{}
		if !claimed {
			rewards = wumenRewards(task)
		}
		status := int64(0)
		if claimed {
			status = 2
		} else if met {
			status = 1
		}
		list = append(list, map[string]any{
			"taskId": task.ID, "taskText": task.Text,
			"taskTypeId": task.GroupID, "taskTypeName": task.GroupName,
			"taskReward": rewards, "rewardText": task.GiftText,
			"taskState": status,
		})
	}
	return map[string]any{
		"act_name":    "武门试炼",
		"detail_desc": []string{"完成锻体/砺炼任务与锻境等级目标，领取对应奖励。", "每档限领一次。"},
		"detail_time": s.format(s.now().Unix()) + " ~ " + s.format(s.farFuture()),
		"list":        list,
		"end_time":    s.farFuture(),
	}, nil
}

func (s *Service) wumenClaim(ctx context.Context, c *call) (any, error) {
	raw := c.text("id", "")
	task, ok := s.wumenTaskByID(raw)
	if !ok {
		return nil, fail("奖励参数错误")
	}
	unlock := s.lock(c.account, c.userID)
	defer unlock()

	_, st, err := s.load(ctx, c.account, c.userID)
	if err != nil {
		return nil, err
	}
	if st.Wumen.has(task.ID) {
		return nil, fail("该奖励已领取")
	}
	if !wumenMet(task, s.wumenProgressFor(ctx, c.account, c.userID)) {
		return nil, fail("任务尚未完成，无法领取该奖励。")
	}
	rows := make([]grantRow, 0, len(task.Gift))
	for _, gift := range task.Gift {
		num := gift.Number
		if num <= 0 {
			num = 1
		}
		kind := grantItem
		if gift.Type == 2 || gift.Type == 4 {
			kind = grantAttribute
		}
		rows = append(rows, grantRow{Kind: kind, ItemID: gift.ID, Num: num})
	}
	if err := s.grant(ctx, c.account, c.userID, rows); err != nil {
		return nil, err
	}
	st.Wumen.mark(task.ID)
	if err := s.storeState(ctx, c.account, c.userID, st); err != nil {
		return nil, err
	}
	return map[string]any{
		"rewards": wumenRewards(task), "msg": "", "dataVer": s.dataVer(),
		"yashi_expired_time": 0,
	}, nil
}

// ---------------------------------------------------------------- 铁匠铺

func (s *Service) smithyInfo(ctx context.Context, c *call) (any, error) {
	unlock := s.lock(c.account, c.userID)
	defer unlock()

	_, st, err := s.load(ctx, c.account, c.userID)
	if err != nil {
		return nil, err
	}
	list := make([]map[string]any, 0, len(s.content.config.Smithy))
	for _, tier := range s.content.config.Smithy {
		status := int64(0)
		if st.Smithy.Got.has(strconv.Itoa(tier.ID)) {
			status = 2
		} else if st.Smithy.Count >= tier.Condition {
			status = 1
		}
		rewards := make([]map[string]any, 0, len(tier.Rewards))
		for _, reward := range tier.Rewards {
			num := reward.Number
			if num <= 0 {
				num = 1
			}
			rewards = append(rewards, map[string]any{
				"id": reward.ID, "name": reward.Name, "number": num, "num": num,
				"type": 1, "itype": reward.IType,
			})
		}
		text := tier.Text
		if text == "" {
			text = "第" + strconv.Itoa(tier.ID) + "次淬炼"
		}
		list = append(list, map[string]any{
			"rid": tier.ID, "state": status, "rewards": rewards, "text": text,
		})
	}
	return map[string]any{
		"act_name":     "铁匠铺",
		"detail_time":  "长期开放",
		"detail_desc":  []string{"淬炼武器达到次数即可领取奖励。", "每档限领一次。"},
		"list":         list,
		"quench_count": st.Smithy.Count,
		"end_time":     s.farFuture(),
	}, nil
}

func (s *Service) smithyClaim(ctx context.Context, c *call) (any, error) {
	rid := c.integer("rid", 0)
	if rid == 0 {
		return nil, fail("奖励参数错误")
	}
	unlock := s.lock(c.account, c.userID)
	defer unlock()

	_, st, err := s.load(ctx, c.account, c.userID)
	if err != nil {
		return nil, err
	}
	if st.Smithy.Got.has(strconv.FormatInt(rid, 10)) {
		return nil, fail("该奖励已领取")
	}
	tier, ok := s.content.smithyTier(int(rid))
	if ok && st.Smithy.Count < tier.Condition {
		return nil, fail("淬炼次数不足，无法领取该档")
	}
	rows := make([]map[string]any, 0, 4)
	grants := make([]grantRow, 0, 4)
	if ok {
		for _, reward := range tier.Rewards {
			num := reward.Number
			if num <= 0 {
				num = 1
			}
			rows = append(rows, map[string]any{
				"id": reward.ID, "name": reward.Name, "number": num, "num": num,
				"type": 1, "itype": reward.IType,
			})
			row := grantRow{Kind: grantItem, ItemID: reward.ID, Num: num}
			switch {
			case reward.IType == 3:
				row.Kind = grantCurrency
			case reward.IType == 4 || reward.ID == "yxjianghuling1":
				row.Kind = grantCurrency
				row.ItemID = "jianghuling"
			case reward.ID == "400017":
				row.Kind = grantCurrency
				row.ItemID = "jianghuling"
			}
			grants = append(grants, row)
		}
	}
	if len(grants) == 0 {
		return nil, fail("奖励数据缺失")
	}
	if err := s.grant(ctx, c.account, c.userID, grants); err != nil {
		return nil, err
	}
	st.Smithy.Got.mark(strconv.FormatInt(rid, 10))
	if err := s.storeState(ctx, c.account, c.userID, st); err != nil {
		return nil, err
	}
	return map[string]any{"rewards": rows, "msg": "", "dataVer": s.dataVer()}, nil
}

// ---------------------------------------------------------------- 江湖好运来

func (s *Service) luckyGoods(ctx context.Context, c *call) (any, error) {
	unlock := s.lock(c.account, c.userID)
	defer unlock()

	_, st, err := s.load(ctx, c.account, c.userID)
	if err != nil {
		return nil, err
	}
	if strings.EqualFold(c.text("is_refresh", "N"), "Y") {
		st.Lucky.Refresh++
	}
	yuanbao, err := s.balance(ctx, c.account, c.userID, "yuanbao")
	if err != nil {
		return nil, err
	}
	points, err := s.balance(ctx, c.account, c.userID, "haoyuntongbao")
	if err != nil {
		return nil, err
	}
	goods := s.content.luckyGoods()
	if err := s.storeState(ctx, c.account, c.userID, st); err != nil {
		return nil, err
	}
	return map[string]any{
		"luck_list": goods, "luck_goods": goods, "yuanbao": yuanbao,
		"total_point": points, "exchangeNum": st.Lucky.Exchange,
		"exchangeNumLimit": 100000, "refresh_times": st.Lucky.Refresh,
	}, nil
}

func (s *Service) luckyRow(itemID string, id int64) (map[string]any, bool) {
	for _, row := range s.content.luckyGoods() {
		entry, ok := row.(map[string]any)
		if !ok {
			continue
		}
		if itemID != "" && entry["itemId"] == itemID {
			return entry, true
		}
		if id != 0 {
			if value, _ := toInt64(entry["id"]); value == id {
				return entry, true
			}
		}
	}
	return nil, false
}

func (s *Service) luckyBuy(ctx context.Context, c *call) (any, error) {
	itemID := c.text("itemId", "")
	id := c.integer("id", 0)
	row, ok := s.luckyRow(itemID, id)
	if !ok {
		return nil, fail("商品不存在")
	}
	need, _ := toInt64(row["need"])
	if need < 0 {
		need = 0
	}
	unlock := s.lock(c.account, c.userID)
	defer unlock()

	if err := s.spendCurrency(ctx, c.account, c.userID, "haoyuntongbao", need); err != nil {
		return nil, fail("好运通宝不足")
	}
	left, err := s.balance(ctx, c.account, c.userID, "haoyuntongbao")
	if err != nil {
		return nil, err
	}
	return map[string]any{"total_point": left}, nil
}

func (s *Service) luckyExchange(ctx context.Context, c *call) (any, error) {
	itemID := c.text("itemId", "")
	if _, ok := s.luckyRow(itemID, 0); !ok {
		return nil, fail("该物品不能兑换")
	}
	unlock := s.lock(c.account, c.userID)
	defer unlock()

	row, _ := s.luckyRow(itemID, 0)
	coin, _ := toInt64(row["need"])
	const limit = int64(100000)
	current, err := s.balance(ctx, c.account, c.userID, "haoyuntongbao")
	if err != nil {
		return nil, err
	}
	getPoint := coin
	upper := false
	if current+coin > limit {
		getPoint = limit - current
		if getPoint < 0 {
			getPoint = 0
		}
		upper = true
	}
	if getPoint > 0 {
		if err := s.addCurrency(ctx, c.account, c.userID, "haoyuntongbao", getPoint); err != nil {
			return nil, err
		}
	}
	_, st, err := s.load(ctx, c.account, c.userID)
	if err != nil {
		return nil, err
	}
	st.Lucky.Exchange += getPoint
	if err := s.storeState(ctx, c.account, c.userID, st); err != nil {
		return nil, err
	}
	total, err := s.balance(ctx, c.account, c.userID, "haoyuntongbao")
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"get_point": getPoint, "upper": upper, "total_point": total,
		"exchangeNum": st.Lucky.Exchange,
	}, nil
}
