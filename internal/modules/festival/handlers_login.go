package festival

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
)

// farFuture 对应 Python 的 FAR_FUTURE: 客户端把 0/过去时间判为"活动已结束"。
func (s *Service) farFuture() int64 { return s.now().Unix() + 400*86400 }

func (s *Service) todayStart() string {
	return s.now().Format("2006-01-02 00:00:00")
}

func (s *Service) stamp(label string) int64 {
	parts := strings.Split(label, ";")
	if len(parts) == 0 || strings.TrimSpace(parts[0]) == "" {
		return 0
	}
	hour, minute := 0, 0
	if len(parts) > 1 {
		hour, _ = strconv.Atoi(strings.TrimSpace(parts[1]))
	}
	if len(parts) > 2 {
		minute, _ = strconv.Atoi(strings.TrimSpace(parts[2]))
	}
	value, err := time.ParseInLocation("20060102 15:04", fmt.Sprintf("%s %02d:%02d", strings.TrimSpace(parts[0]), hour, minute), s.now().Location())
	if err != nil {
		return 0
	}
	return value.Unix()
}

func (s *Service) format(unix int64) string {
	if unix <= 0 {
		return ""
	}
	return time.Unix(unix, 0).In(s.now().Location()).Format("2006-01-02 15:04:05")
}

// yuekaActive 读名士特权到期时间。
//
// 与 Python 的 shop_store.privilege_expired 同义: 特权账本归商店模块, 写在
// 角色档 `_shop.privilege.yueka_expired_time`; 这里只读, 不写。
func (s *Service) yuekaActive(role *roledata.Role) bool {
	shop, _ := role.Doc["_shop"].(map[string]any)
	privilege, _ := shop["privilege"].(map[string]any)
	until, ok := toInt64(privilege["yueka_expired_time"])
	if !ok {
		return false
	}
	return until > s.now().Unix()
}

// currencyVersion 回显角色档的货币版本。
func currencyVersion(role *roledata.Role) int64 { return role.Int("currencyVersion") }

// storeState 把流程内算好的状态整份写回 (纯状态字段, 不触碰客户端数据)。
func (s *Service) storeState(ctx context.Context, accountID string, userID int64, st state) error {
	return s.mutate(ctx, accountID, userID, func(dst *state) error {
		*dst = st
		return nil
	})
}

// ---------------------------------------------------------------- 登录面板

var loginTitles = map[string]string{
	"mingshidenglu":  "名士之约",
	"mingshidenglu1": "名士之约",
	"mianxianlogin":  "朝源七日录",
}

func loginPageKey(activityID string, rid int64) string {
	return fmt.Sprintf("%s:%d", activityID, rid)
}

// loginPages 生成 get_login_reward_list 的页面: 官方 8 个 MingShiLogin
// activityId 之外不再回退硬编码三页, 按官方直接回 "活动未开启或者已结束"。
func (s *Service) loginPages(role *roledata.Role, st *state, activity string) ([]map[string]any, error) {
	window, ok := s.content.mingshiWindow(activity)
	if !ok {
		return nil, fail("活动未开启或者已结束")
	}
	pages := s.officialLoginPages(role, st, activity, window)
	if len(pages) == 0 {
		return nil, fail("服务器配置异常")
	}
	return pages, nil
}

func (s *Service) officialLoginPages(role *roledata.Role, st *state, activity string, window mingshiWindow) []map[string]any {
	hasYueka := s.yuekaActive(role)
	pages := make([]map[string]any, 0, len(window.PoolList))
	for index, poolID := range window.PoolList {
		pool, ok := s.content.mingshiPoolByID(poolID)
		if !ok {
			continue
		}
		unlock := 1
		if len(pool.Lock) > 0 {
			if value, ok := toInt64(pool.Lock[0]); ok && value != 0 {
				unlock = int(value)
			}
		}
		productKey := ""
		if unlock == 2 && len(pool.Lock) > 1 {
			productKey = stringValue(pool.Lock[1])
		}
		unlocked := false
		switch unlock {
		case 1:
			unlocked = true
		case 3:
			unlocked = hasYueka
		default:
			unlocked = st.Login.PaidPages.has(fmt.Sprintf("%s:%d", activity, pool.ID))
		}

		daily := make([]map[string]any, 0, len(pool.DailyReward))
		merged := make([]map[string]any, 0, len(pool.DailyReward))
		for pos, pair := range pool.DailyReward {
			reward := make([]map[string]any, 0, 2)
			for _, gift := range s.content.config.Mingshi.Gifts[strconv.Itoa(pair[1])] {
				entry, ok := s.content.storeGoods(gift.ID)
				if !ok || entry.ItemID == "" {
					continue
				}
				num := gift.Num
				if num <= 0 {
					num = 1
				}
				reward = append(reward, KeyRow(entry, num))
				merged = append(merged, DisplayRow(entry, num))
			}
			if len(reward) == 0 {
				continue
			}
			rid := int64(index+1)*100 + int64(pos+1)
			stateValue := int64(0)
			if st.Login.Got.has(loginPageKey(activity, rid)) {
				stateValue = 2
			} else if unlocked {
				stateValue = 1
			}
			daily = append(daily, map[string]any{"rid": rid, "reward": reward, "state": stateValue})
		}
		if len(daily) == 0 {
			continue
		}
		pages = append(pages, map[string]any{
			"rid":          index + 1,
			"name":         fmt.Sprintf("%s（%d日）", pool.Name, len(daily)),
			"desc":         describeRows(merged),
			"reward":       merged,
			"state":        boolInt(unlocked),
			"tag_name":     pool.Name,
			"unlock_type":  unlock,
			"lock_desc":    pool.LockDesc,
			"product_key":  productKey,
			"daily_reward": daily,
		})
	}
	return pages
}

func describeRows(rows []map[string]any) string {
	parts := make([]string, 0, 4)
	for _, row := range rows {
		if len(parts) == 4 {
			break
		}
		parts = append(parts, fmt.Sprintf("%vX%v", row["name"], row["number"]))
	}
	return strings.Join(parts, ";")
}

func boolInt(value bool) int64 {
	if value {
		return 1
	}
	return 0
}

// loginRewardList 实现 get_login_reward_list/<activity_id>。
func (s *Service) loginRewardList(ctx context.Context, c *call) (any, error) {
	unlock := s.lock(c.account, c.userID)
	defer unlock()

	activity := c.text("activity_id", "")
	role, st, err := s.load(ctx, c.account, c.userID)
	if err != nil {
		return nil, err
	}
	pages, err := s.loginPages(role, &st, activity)
	if err != nil {
		return nil, err
	}
	title := loginTitles[activity]
	if title == "" {
		title = "百段阁·每日登录福利"
	}
	return map[string]any{
		"act_name":    title,
		"detail_desc": []string{"每日登录即可领取当日奖励，漏领的可以补领。", "名士之约页需开通月卡，按官方 poollock 显示解锁条件。"},
		"list":        pages,
		"unlock_condition": map[string]any{
			"state": 1, "desc": "购买名士之约", "product_key": "com.mkjump.fzjha.product119",
		},
	}, nil
}

// loginRewardClaim 实现 get_login_reward。
func (s *Service) loginRewardClaim(ctx context.Context, c *call) (any, error) {
	unlock := s.lock(c.account, c.userID)
	defer unlock()

	rid := c.integer("rid", 0)
	if rid == 0 {
		return nil, fail("奖励参数错误")
	}
	activity := c.text("activityId", c.text("activity_id", ""))
	role, st, err := s.load(ctx, c.account, c.userID)
	if err != nil {
		return nil, err
	}
	pages, err := s.loginPages(role, &st, activity)
	if err != nil {
		return nil, err
	}
	pageIndex := int(rid) - 1
	if rid >= 100 {
		pageIndex = int(rid/100) - 1
	}
	if pageIndex < 0 || pageIndex >= len(pages) {
		return nil, fail("奖励参数错误")
	}
	page := pages[pageIndex]
	if stateInt(page["state"]) != 1 {
		return nil, fail("该页奖励尚未解锁")
	}
	key := loginPageKey(activity, rid)
	if st.Login.Got.has(key) || st.Login.Got.has(strconv.FormatInt(rid, 10)) {
		return nil, fail("该奖励已经领取")
	}

	var rewards []map[string]any
	if rid >= 100 {
		for _, day := range page["daily_reward"].([]map[string]any) {
			if stateInt(day["rid"]) != rid {
				continue
			}
			if stateInt(day["state"]) == 2 {
				return nil, fail("该奖励已经领取")
			}
			rewards = day["reward"].([]map[string]any)
			break
		}
		if rewards == nil {
			return nil, fail("奖励参数错误")
		}
	} else {
		all := page["reward"].([]map[string]any)
		if len(all) > 2 {
			all = all[:2]
		}
		rewards = all
	}

	rows, err := s.resolveKeys(displayPairs(rewards))
	if err != nil {
		return nil, err
	}
	if err := s.grant(ctx, c.account, c.userID, rows); err != nil {
		return nil, err
	}
	st.Login.Got.mark(key)
	if err := s.storeState(ctx, c.account, c.userID, st); err != nil {
		return nil, err
	}
	return map[string]any{
		"reward":             rewards,
		"msg":                "",
		"dataVer":            s.dataVer(),
		"currencyVersion":    currencyVersion(role),
		"yashi_expired_time": 0,
	}, nil
}

func displayPairs(rows []map[string]any) []itemPair {
	out := make([]itemPair, 0, len(rows))
	for _, row := range rows {
		id, _ := row["id"].(string)
		num, _ := toInt64(row["num"])
		if num <= 0 {
			num, _ = toInt64(row["number"])
		}
		out = append(out, itemPair{ID: id, Num: num})
	}
	return out
}

func stateInt(value any) int64 {
	number, _ := toInt64(value)
	return number
}

// ---------------------------------------------------------------- 元旦登录

var yuandanItems = []string{
	"qiannengdan", "xinggongsan", "liuyunganlu", "jingxinwan",
	"jingmai101", "jingmai103", "sancaidan",
}

func (s *Service) yuandanGoods(day int) goods {
	if day < 1 {
		day = 1
	}
	itemID := yuandanItems[(day-1)%len(yuandanItems)]
	if entry, ok := s.content.catalogByItemID(itemID); ok {
		return entry
	}
	return s.content.catalogGoods(20 + day)
}

func yuandanRow(entry goods, num int64) map[string]any {
	return map[string]any{
		"type": 3, "key": entry.ItemID, "value": num, "id": entry.ItemID,
		"name": entry.Name, "num": num, "number": num,
	}
}

func (s *Service) yuandanInfo(ctx context.Context, c *call) (any, error) {
	unlock := s.lock(c.account, c.userID)
	defer unlock()

	_, st, err := s.load(ctx, c.account, c.userID)
	if err != nil {
		return nil, err
	}
	relist := make([]map[string]any, 0, 7)
	for day := 1; day <= 7; day++ {
		entry := s.yuandanGoods(day)
		stateValue := int64(1)
		if day <= 3 {
			stateValue = 2
		}
		if st.Yuandan.has(strconv.Itoa(day)) {
			stateValue = 5
		}
		relist = append(relist, map[string]any{
			"rid": day, "rewardId": day,
			"times": fmt.Sprintf("元旦第%d天", day),
			"dsc":   fmt.Sprintf("%s X1", entry.Name),
			"state": stateValue,
			"rewards": []map[string]any{
				{"type": 3, "key": entry.ItemID, "value": 1, "id": entry.ItemID,
					"num": 1, "name": entry.Name, "number": 1},
			},
		})
	}
	return map[string]any{
		"name":          "元旦登录礼",
		"dsc":           "元旦期间每日登录即可领取一份贺礼，共七日。",
		"activity_time": fmt.Sprintf("%s ~ %s", s.format(s.now().Unix()-86400*3), s.format(s.farFuture())),
		"relist":        relist,
	}, nil
}

func (s *Service) yuandanClaim(ctx context.Context, c *call) (any, error) {
	unlock := s.lock(c.account, c.userID)
	defer unlock()

	core, st, err := s.load(ctx, c.account, c.userID)
	if err != nil {
		return nil, err
	}
	_ = core
	rid := c.integer("rewardId", 0)
	if rid == 0 {
		for day := int64(1); day <= 7; day++ {
			if !st.Yuandan.has(strconv.FormatInt(day, 10)) {
				rid = day
				break
			}
		}
	}
	if rid < 1 || rid > 7 {
		rid = 1
	}
	entry := s.yuandanGoods(int(rid))
	if err := s.grant(ctx, c.account, c.userID, []grantRow{{Kind: grantItem, ItemID: entry.ItemID, Num: 1}}); err != nil {
		return nil, err
	}
	st.Yuandan.mark(strconv.FormatInt(rid, 10))
	if err := s.storeState(ctx, c.account, c.userID, st); err != nil {
		return nil, err
	}
	return map[string]any{"reward": []map[string]any{yuandanRow(entry, 1)}}, nil
}

// ---------------------------------------------------------------- 新春首充

func (s *Service) springRows(ctx context.Context, c *call, st *state) []map[string]any {
	recharge := s.recharge(ctx, c.account, c.userID)
	rows := make([]map[string]any, 0, 7)
	for day := 1; day <= 7; day++ {
		entry := s.content.catalogGoods(30 + day)
		num := int64(1 + day%2)
		status := int64(0)
		if st.Spring.has(strconv.Itoa(day)) {
			status = 2
		} else if day == 1 && recharge > 0 {
			status = 1
		}
		rows = append(rows, map[string]any{
			"day": day, "rid": day,
			"desc":      fmt.Sprintf("%s X%d", entry.Name, num),
			"status":    status,
			"state":     status,
			"imagePath": entry.Icon,
			"reward": []map[string]any{{
				"itemId": entry.ItemID, "id": entry.ID, "num": num, "number": num,
				"name": entry.Name, "type": 1,
			}},
		})
	}
	return rows
}

func (s *Service) springInfo(ctx context.Context, c *call) (any, error) {
	unlock := s.lock(c.account, c.userID)
	defer unlock()

	_, st, err := s.load(ctx, c.account, c.userID)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"name":        "新春首充礼",
		"detail_desc": []string{"活动期间首次充值即可领取第一份贺礼。", "累计充值天数越多，可领取的贺礼越多。"},
		"detail_time": fmt.Sprintf("%s ~ %s", s.format(s.now().Unix()), s.format(s.farFuture())),
		"hasup":       boolInt(s.recharge(ctx, c.account, c.userID) > 0),
		"base":        s.springRows(ctx, c, &st),
		"end_time":    s.farFuture(),
	}, nil
}

func (s *Service) springClaim(ctx context.Context, c *call) (any, error) {
	unlock := s.lock(c.account, c.userID)
	defer unlock()

	rid := c.integer("day", c.integer("rid", 0))
	if rid == 0 {
		return nil, fail("奖励参数错误")
	}
	_, st, err := s.load(ctx, c.account, c.userID)
	if err != nil {
		return nil, err
	}
	var row map[string]any
	for _, candidate := range s.springRows(ctx, c, &st) {
		if stateInt(candidate["rid"]) == rid {
			row = candidate
			break
		}
	}
	if row == nil {
		return nil, fail("奖励参数错误")
	}
	switch stateInt(row["status"]) {
	case 2:
		return nil, fail("该奖励已领取")
	case 1:
	default:
		return nil, fail("不满足领取条件")
	}
	entry := s.content.catalogGoods(30 + int(rid))
	if err := s.grant(ctx, c.account, c.userID, []grantRow{{Kind: grantItem, ItemID: entry.ItemID, Num: 1}}); err != nil {
		return nil, err
	}
	st.Spring.mark(strconv.FormatInt(rid, 10))
	if err := s.storeState(ctx, c.account, c.userID, st); err != nil {
		return nil, err
	}
	return map[string]any{"reward": []map[string]any{{
		"itemId": entry.ItemID, "id": entry.ID, "num": 1, "number": 1,
		"name": entry.Name, "type": 1,
	}}}, nil
}

// ---------------------------------------------------------------- 充值抽奖

func (s *Service) lotteryBody(role *roledata.Role, st *state) map[string]any {
	lottery := st.PayLottery
	rows := make([]map[string]any, 0, 8)
	for i := 0; i < 8; i++ {
		entry := s.content.catalogGoods(40 + i)
		rows = append(rows, map[string]any{
			"rid": entry.ID, "id": entry.ID, "itemId": entry.ItemID, "name": entry.Name,
			"icon": entry.Icon, "number": 1, "num": 1, "showType": boolInt(i < 6),
		})
	}
	items := make([]map[string]any, 0, 8)
	for _, entry := range s.content.catalogGoodsN(40, 8) {
		items = append(items, map[string]any{
			"name": entry.Name, "number": 1, "id": entry.ID,
			"itemId": entry.ItemID, "icon": entry.Icon,
		})
	}
	limit := int64(1)
	if lottery.Valid+lottery.Times > 0 {
		limit = lottery.Valid + lottery.Times
	}
	valid := lottery.Valid - lottery.Used
	if valid < 0 {
		valid = 0
	}
	return map[string]any{
		"lottery_times":       lottery.Times,
		"lottery_limit":       limit,
		"lottery_valid_times": valid,
		"order_id":            fmt.Sprintf("order_%d_%s", lottery.Times, s.now().Format("20060102")),
		"list":                rows,
		"lottery_items":       items,
		"removeYb":            100,
		"costYb":              lottery.Cost,
		"lottery_total_times": lottery.Times,
	}
}

func (s *Service) lotteryList(ctx context.Context, c *call) (any, error) {
	unlock := s.lock(c.account, c.userID)
	defer unlock()

	role, st, err := s.load(ctx, c.account, c.userID)
	if err != nil {
		return nil, err
	}
	if st.PayLottery.Valid == 0 {
		st.PayLottery.Valid = 3
	}
	return s.lotteryBody(role, &st), nil
}

func (s *Service) lotteryDraw(ctx context.Context, c *call) (any, error) {
	unlock := s.lock(c.account, c.userID)
	defer unlock()

	_, st, err := s.load(ctx, c.account, c.userID)
	if err != nil {
		return nil, err
	}
	if st.PayLottery.Valid == 0 {
		st.PayLottery.Valid = 3
	}
	if st.PayLottery.Valid-st.PayLottery.Used <= 0 {
		return nil, fail("抽奖次数不足")
	}
	st.PayLottery.Used++
	st.PayLottery.Times++
	entry := s.content.catalogGoods(40 + int(st.PayLottery.Times))
	if err := s.grant(ctx, c.account, c.userID, []grantRow{{Kind: grantItem, ItemID: entry.ItemID, Num: 1}}); err != nil {
		return nil, err
	}
	if err := s.storeState(ctx, c.account, c.userID, st); err != nil {
		return nil, err
	}
	return []map[string]any{{
		"itemId": entry.ItemID, "id": entry.ID, "name": entry.Name,
		"number": 1, "num": 1,
	}}, nil
}

// ---------------------------------------------------------------- 元宝抽奖

// ybLotteryRollover 按 05:00 游戏日重置每日抽奖次数。
func (s *Service) ybLotteryRollover(st *state) {
	day := s.today()
	if st.YBLottery.Day == day {
		return
	}
	st.YBLottery.Day = day
	st.YBLottery.Daily = 0
}

func (s *Service) yuanbaoList(ctx context.Context, c *call) (any, error) {
	unlock := s.lock(c.account, c.userID)
	defer unlock()

	_, st, err := s.load(ctx, c.account, c.userID)
	if err != nil {
		return nil, err
	}
	s.ybLotteryRollover(&st)
	if err := s.storeState(ctx, c.account, c.userID, st); err != nil {
		return nil, err
	}
	balance, err := s.balance(ctx, c.account, c.userID, "yuanbao")
	if err != nil {
		return nil, err
	}
	rows := make([]map[string]any, 0, 8)
	items := make([]map[string]any, 0, 8)
	for i := 0; i < 8; i++ {
		entry := s.content.catalogGoods(48 + i)
		rows = append(rows, map[string]any{
			"rid": entry.ID, "id": entry.ID, "itemId": entry.ItemID, "name": entry.Name,
			"icon": entry.Icon, "number": 1, "num": 1, "showType": 1,
		})
		items = append(items, map[string]any{
			"name": entry.Name, "number": 1, "id": entry.ID,
			"itemId": entry.ItemID, "icon": entry.Icon,
		})
	}
	return map[string]any{
		"lottery_daily_times": st.YBLottery.Daily,
		"lottery_total_times": st.YBLottery.Total,
		"lottery_limit":       10,
		"removeYb":            50,
		"yuanbao":             balance,
		"list":                rows,
		"lottery_items":       items,
	}, nil
}

func (s *Service) yuanbaoDraw(ctx context.Context, c *call) (any, error) {
	unlock := s.lock(c.account, c.userID)
	defer unlock()

	_, st, err := s.load(ctx, c.account, c.userID)
	if err != nil {
		return nil, err
	}
	s.ybLotteryRollover(&st)
	if st.YBLottery.Daily >= 10 {
		return nil, fail("今日抽奖次数已用完")
	}
	if err := s.spendCurrency(ctx, c.account, c.userID, "yuanbao", 50); err != nil {
		return nil, fail("元宝不足")
	}
	st.YBLottery.Daily++
	st.YBLottery.Total++
	entry := s.content.catalogGoods(48 + int(st.YBLottery.Total))
	if err := s.grant(ctx, c.account, c.userID, []grantRow{{Kind: grantItem, ItemID: entry.ItemID, Num: 1}}); err != nil {
		return nil, err
	}
	if err := s.storeState(ctx, c.account, c.userID, st); err != nil {
		return nil, err
	}
	balance, err := s.balance(ctx, c.account, c.userID, "yuanbao")
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"lottery_daily_times": st.YBLottery.Daily,
		"lottery_total_times": st.YBLottery.Total,
		"lottery_limit":       10,
		"removeYb":            50,
		"yuanbao":             balance,
		"list": []map[string]any{{
			"rid": entry.ID, "id": entry.ID, "itemId": entry.ItemID, "name": entry.Name,
			"icon": entry.Icon, "number": 1, "num": 1, "showType": 1,
		}},
		"lottery_items": []map[string]any{},
	}, nil
}

// ---------------------------------------------------------------- 名帖换特殊帖

func (s *Service) mingtieExchange(ctx context.Context, c *call) (any, error) {
	unlock := s.lock(c.account, c.userID)
	defer unlock()

	var out map[string]any
	err := s.roles.Update(ctx, c.account, c.userID, func(role *roledata.Role) error {
		st := loadState(role)
		// 拜会名帖与 spcl 都是角色档货币 (activity/抽奖同账), 不再用本地影子计数。
		if _, exists := role.Doc["baifangmingtie"]; !exists && st.Sachet.BFMT > 0 {
			// 旧档/新角色迁移: 把本地默认 21 张写入角色档统一货币账, 再走同一扣减。
			role.SetInt("baifangmingtie", st.Sachet.BFMT)
		}
		if role.Currency("baifangmingtie") < 2 {
			return fail("拜会名帖不足")
		}
		left, err := role.AddCurrency("baifangmingtie", -2, 0)
		if err != nil {
			return fail("拜会名帖不足")
		}
		spcl, err := role.AddCurrency("spcl", 333, 0)
		if err != nil {
			return err
		}
		st.Sachet.BFMT = left
		st.Sachet.SPCL = spcl
		if err := saveState(role, st); err != nil {
			return err
		}
		out = map[string]any{
			"baifangmingtie": left, "removebfmt": 2,
			"addspcl": 333, "spcl": spcl,
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// ---------------------------------------------------------------- DIY 礼包

func (s *Service) diyRows(st *state) []map[string]any {
	offset := 64 + 3*int(st.DIY.Refresh)
	rows := make([]map[string]any, 0, 6)
	for i := 0; i < 6; i++ {
		entry := s.content.catalogGoods(offset + i)
		num := int64(1 + i%3)
		rows = append(rows, map[string]any{
			"name": entry.Name, "number": num, "num": num,
			"itemId": entry.ItemID, "id": entry.ID, "icon": entry.Icon,
		})
	}
	return rows
}

func (s *Service) diyBody(st *state, bought int64) map[string]any {
	rows := s.diyRows(st)
	var total int64
	for _, row := range rows {
		total += stateInt(row["number"])
	}
	return map[string]any{
		"list": rows, "diygift_times": st.DIY.Bought,
		"refresh_times": st.DIY.Refresh, "refresh_yuanbao": 50,
		"discount": 0, "discountYb": 0, "totalYb": total * 100, "bought": bought,
	}
}

func (s *Service) diyGoods(ctx context.Context, c *call) (any, error) {
	unlock := s.lock(c.account, c.userID)
	defer unlock()

	_, st, err := s.load(ctx, c.account, c.userID)
	if err != nil {
		return nil, err
	}
	if strings.EqualFold(c.text("is_refresh", "N"), "Y") {
		st.DIY.Refresh++
	}
	body := s.diyBody(&st, boolInt(st.DIY.Bought > 0))
	body["discount"] = 80
	body["discountYb"] = 300
	rows := s.diyRows(&st)
	var total int64
	for _, row := range rows {
		total += stateInt(row["number"])
	}
	body["totalYb"] = total * 100
	list := make([]string, 0, len(rows))
	for _, row := range rows {
		list = append(list, row["itemId"].(string))
	}
	st.DIY.List = list
	if err := s.storeState(ctx, c.account, c.userID, st); err != nil {
		return nil, err
	}
	return body, nil
}

func (s *Service) diyInfos(ctx context.Context, c *call) (any, error) {
	unlock := s.lock(c.account, c.userID)
	defer unlock()

	_, st, err := s.load(ctx, c.account, c.userID)
	if err != nil {
		return nil, err
	}
	list := st.DIY.List
	if len(list) == 0 {
		for _, row := range s.diyRows(&st) {
			list = append(list, row["itemId"].(string))
		}
	}
	rows := make([]map[string]any, 0, len(list))
	for _, itemID := range list {
		entry, ok := s.content.catalogByItemID(itemID)
		if !ok {
			continue
		}
		rows = append(rows, map[string]any{
			"itemId": entry.ItemID, "number": 1, "name": entry.Name,
			"id": entry.ID, "icon": entry.Icon,
		})
	}
	return rows, nil
}

func (s *Service) diyBuy(ctx context.Context, c *call) (any, error) {
	unlock := s.lock(c.account, c.userID)
	defer unlock()

	_, st, err := s.load(ctx, c.account, c.userID)
	if err != nil {
		return nil, err
	}
	if st.DIY.Bought > 0 {
		return s.diyBody(&st, 1), nil
	}
	rows := s.diyRows(&st)
	grants := make([]grantRow, 0, len(rows))
	for _, row := range rows {
		entry, ok := s.content.catalogByItemID(row["itemId"].(string))
		if !ok {
			return nil, fail("奖励商品不存在（%v）", row["itemId"])
		}
		grants = append(grants, grantRow{Kind: grantItem, ItemID: entry.ItemID, Num: stateInt(row["number"])})
	}
	if err := s.grant(ctx, c.account, c.userID, grants); err != nil {
		return nil, err
	}
	st.DIY.Bought++
	if err := s.storeState(ctx, c.account, c.userID, st); err != nil {
		return nil, err
	}
	return s.diyBody(&st, 0), nil
}

// ---------------------------------------------------------------- 兑换券

func (s *Service) voucher(ctx context.Context, c *call) (any, error) {
	unlock := s.lock(c.account, c.userID)
	defer unlock()

	voucher := strings.TrimSpace(c.text("voucher", ""))
	if voucher == "" {
		return nil, fail("兑换券参数错误")
	}
	// 官方 Voucher::check: 券码必须命中 tbl_voucher_list, 否则 errcode 9。
	reward, ok := s.vouchers[voucher]
	if !ok {
		return nil, failCode(9, "兑换券不存在")
	}
	_, st, err := s.load(ctx, c.account, c.userID)
	if err != nil {
		return nil, err
	}
	if st.Voucher.has(voucher) {
		return nil, fail("该兑换券已使用")
	}
	out := map[string]any{}
	if reward.Yuanbao > 0 {
		if err := s.addCurrency(ctx, c.account, c.userID, "yuanbao", reward.Yuanbao); err != nil {
			return nil, err
		}
		out["yuanbao"] = reward.Yuanbao
	}
	if item := strings.TrimSpace(reward.ItemID); item != "" {
		if err := s.grant(ctx, c.account, c.userID, []grantRow{{Kind: grantItem, ItemID: item, Num: 1}}); err != nil {
			return nil, err
		}
		out["itemId"] = item
	}
	if reward.Day > 0 {
		out["day"] = reward.Day
	}
	st.Voucher.mark(voucher)
	if err := s.storeState(ctx, c.account, c.userID, st); err != nil {
		return nil, err
	}
	return out, nil
}

// cleanVoucherRecord 复现 VoucherController::cleanVoucher / cleanVoucher2:
// 清空本角色的兑换券使用账。官方两个入口分别操作旧表 (tbl_voucher_record)
// 与赛季表, 本服只有 _festivalState.voucher 一本账, 两者都清同一本。
func (s *Service) cleanVoucherRecord(ctx context.Context, c *call) (any, error) {
	unlock := s.lock(c.account, c.userID)
	defer unlock()

	if err := s.mutate(ctx, c.account, c.userID, func(st *state) error {
		st.Voucher = counters{}
		return nil
	}); err != nil {
		return nil, err
	}
	// 官方 withJson(['errcode'=>0]) 不带 data。
	return map[string]any{}, nil
}

// UnlockPaidProduct 把活动人民币页的产品键记入本角色活动账本，返回被解锁的页。
// 仅处理 MingShiLoginPZ 中 poollock[0]==2 的宝物页（product109/123 等）与
// 醒梦付费奖池；单机没有 IAP 回调，check_pay_sign/本地充值在这一步完成解锁（G7-52/G7-172）。
func (s *Service) UnlockPaidProduct(ctx context.Context, accountID string, userID int64, productKey string) (map[string]any, error) {
	productKey = strings.TrimSpace(productKey)
	if productKey == "" {
		return nil, fail("商品参数缺失")
	}
	unlockedPages := make([]map[string]any, 0)
	waking := false
	err := s.mutate(ctx, accountID, userID, func(st *state) error {
		for _, window := range s.content.config.Mingshi.Windows {
			for index, poolID := range window.PoolList {
				pool, ok := s.content.mingshiPoolByID(poolID)
				if !ok || len(pool.Lock) < 2 {
					continue
				}
				lockType, ok := toInt64(pool.Lock[0])
				if !ok || lockType != 2 || stringValue(pool.Lock[1]) != productKey {
					continue
				}
				pageKey := fmt.Sprintf("%s:%d", window.ActivityID, pool.ID)
				if st.Login.PaidPages == nil {
					st.Login.PaidPages = counters{}
				}
				st.Login.PaidPages.mark(pageKey)
				if st.Login.PaidProducts == nil {
					st.Login.PaidProducts = map[string]string{}
				}
				st.Login.PaidProducts[productKey] = window.ActivityID
				unlockedPages = append(unlockedPages, map[string]any{
					"activity_id": window.ActivityID,
					"page":        pool.ID,
					"rid":         (index + 1) * 100,
					"name":        pool.Name,
					"key":         productKey,
				})
			}
		}
		if paid, ok := s.content.wakingPaidPool(); ok && paid.ProductKey == productKey && st.Waking.Unlocked == 0 {
			st.Waking.Unlocked = 1
			waking = true
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"product_key":     productKey,
		"unlocked_pages":  unlockedPages,
		"waking_unlocked": waking,
	}, nil
}
