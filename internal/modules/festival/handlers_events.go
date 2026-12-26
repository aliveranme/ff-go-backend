package festival

import (
	"context"
	"math/rand/v2"
	"sort"
	"strconv"
)

// ---------------------------------------------------------------- 周年庆

func (s *Service) annivLoginList(ctx context.Context, c *call) (any, error) {
	unlock := s.lock(c.account, c.userID)
	defer unlock()

	_, st, err := s.load(ctx, c.account, c.userID)
	if err != nil {
		return nil, err
	}
	list := make([]map[string]any, 0, 7)
	for day := 1; day <= 7; day++ {
		entry := s.content.catalogGoods(170 + day)
		status := int64(0)
		if st.Anniv.LoginGot.has(strconv.Itoa(day)) {
			status = 2
		} else if day <= 2 {
			status = 1
		}
		list = append(list, map[string]any{
			"state": status, "rid": day, "day": day,
			"rewards": []map[string]any{{
				"name": entry.Name, "num": 1, "id": entry.ID,
				"itemId": entry.ItemID, "number": 1,
			}},
		})
	}
	yuanbaoState := int64(0)
	if st.Anniv.LoginGot.has("0") {
		yuanbaoState = 2
	}
	return map[string]any{
		"act_name":    "周年庆·登录有礼",
		"detail_desc": []string{"周年庆期间每日登录可领取一份礼物。", "累计登录七天可领全部奖励。"},
		"start_time":  s.format(s.now().Unix() - 86400),
		"yuanbao_data": map[string]any{
			"num": 100, "state": yuanbaoState, "rid": 0,
		},
		"list":     list,
		"end_time": s.farFuture(),
	}, nil
}

func (s *Service) annivLoginClaim(ctx context.Context, c *call) (any, error) {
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
	key := strconv.FormatInt(rid, 10)
	if st.Anniv.LoginGot.has(key) {
		return nil, fail("该奖励已领取")
	}
	entry := s.content.catalogGoods(170 + int(rid))
	if err := s.grant(ctx, c.account, c.userID, []grantRow{{Kind: grantItem, ItemID: entry.ItemID, Num: 1}}); err != nil {
		return nil, err
	}
	st.Anniv.LoginGot.mark(key)
	if err := s.storeState(ctx, c.account, c.userID, st); err != nil {
		return nil, err
	}
	return map[string]any{
		"reward": []map[string]any{ItemRow(entry, 1)}, "msg": "",
		"dataVer": s.dataVer(),
	}, nil
}

func (s *Service) annivRewardRows(st *state) []map[string]any {
	rows := make([]map[string]any, 0, 15)
	for i := 1; i <= 15; i++ {
		entry := s.content.catalogGoods(180 + i)
		date := s.now().AddDate(0, 0, -(15 - i)).Format("20060102")
		status := int64(0)
		if st.Anniv.Got.has(date) {
			status = 2
		} else if i <= 2 {
			status = 1
		}
		rows = append(rows, map[string]any{
			"date":        int64(mustAtoi(date)),
			"is_received": status,
			"reward": []map[string]any{{
				"itemId": entry.ItemID, "id": entry.ID, "number": 1,
				"num": 1, "name": entry.Name, "type": 1,
			}},
		})
	}
	return rows
}

func mustAtoi(text string) int {
	value, err := strconv.Atoi(text)
	if err != nil {
		return 0
	}
	return value
}

func (s *Service) annivRewardList(ctx context.Context, c *call) (any, error) {
	unlock := s.lock(c.account, c.userID)
	defer unlock()

	_, st, err := s.load(ctx, c.account, c.userID)
	if err != nil {
		return nil, err
	}
	return s.annivRewardRows(&st), nil
}

func (s *Service) annivRewardClaim(ctx context.Context, c *call) (any, error) {
	dates := make([]string, 0, 4)
	if raw, ok := c.params["list"]; ok {
		switch typed := raw.(type) {
		case []any:
			for _, value := range typed {
				if number, ok := toInt64(value); ok {
					dates = append(dates, strconv.FormatInt(number, 10))
				}
			}
		case map[string]any:
			for _, value := range typed {
				if number, ok := toInt64(value); ok {
					dates = append(dates, strconv.FormatInt(number, 10))
				}
			}
		}
	}
	if len(dates) == 0 {
		dates = append(dates, s.now().Format("20060102"))
	}
	unlock := s.lock(c.account, c.userID)
	defer unlock()

	_, st, err := s.load(ctx, c.account, c.userID)
	if err != nil {
		return nil, err
	}
	out := make(map[string]any, len(dates))
	for _, date := range dates {
		out[date] = 0
		st.Anniv.Got.mark(date)
	}
	if err := s.storeState(ctx, c.account, c.userID, st); err != nil {
		return nil, err
	}
	return out, nil
}

// ---------------------------------------------------------------- 七夕

func qixiGrade(index int) string {
	const grades = "壹贰叁肆伍陆柒捌玖拾"
	runes := []rune(grades)
	if index < len(runes) {
		return string(runes[index])
	}
	return strconv.Itoa(index + 1)
}

// qixiRollover 按 05:00 游戏日重置七夕当日接取次数 (官方 day_limit_key 按日过期)。
func (s *Service) qixiRollover(st *state) {
	day := s.today()
	if st.Qixi.DayKey == day {
		return
	}
	st.Qixi.DayKey = day
	st.Qixi.Day = 0
}

func (s *Service) qixiInfo(ctx context.Context, c *call) (any, error) {
	unlock := s.lock(c.account, c.userID)
	defer unlock()

	_, st, err := s.load(ctx, c.account, c.userID)
	if err != nil {
		return nil, err
	}
	s.qixiRollover(&st)
	return map[string]any{
		"day_times": st.Qixi.Day, "day_limit": 3,
		"finish_days": st.Qixi.Finish, "full_days": 7,
		"state":       st.Qixi.State,
		"detail_desc": []string{"每日可接取三次七夕情书任务。", "连续完成七天可领全勤奖。"},
	}, nil
}

func (s *Service) qixiTake(ctx context.Context, c *call) (any, error) {
	unlock := s.lock(c.account, c.userID)
	defer unlock()

	_, st, err := s.load(ctx, c.account, c.userID)
	if err != nil {
		return nil, err
	}
	s.qixiRollover(&st)
	if st.Qixi.State == 1 {
		return nil, fail("当前正在任务中！")
	}
	if st.Qixi.Day >= 3 {
		return nil, fail("你已经达到了每日的活动上限！")
	}
	st.Qixi.Day++
	st.Qixi.State = 1
	if err := s.storeState(ctx, c.account, c.userID, st); err != nil {
		return nil, err
	}
	return map[string]any{"state": 1}, nil
}

func (s *Service) qixiFinish(ctx context.Context, c *call) (any, error) {
	times := c.integer("times", 60)
	if times < 1 {
		times = 1
	}
	unlock := s.lock(c.account, c.userID)
	defer unlock()

	_, st, err := s.load(ctx, c.account, c.userID)
	if err != nil {
		return nil, err
	}
	s.qixiRollover(&st)
	if st.Qixi.State != 1 {
		return nil, fail("当前没有进行中的任务！")
	}
	st.Qixi.State = 0
	// 全勤天数按日去重: 同一天完成多次只记 1 天。
	if st.Qixi.FinishDay != st.Qixi.DayKey {
		st.Qixi.FinishDay = st.Qixi.DayKey
		st.Qixi.Finish++
	}
	entry := s.content.catalogGoods(200 + int(max64(1, st.Qixi.Finish)))
	if err := s.storeState(ctx, c.account, c.userID, st); err != nil {
		return nil, err
	}
	return map[string]any{
		"times": times,
		"currency": map[string]any{
			"pot":     map[string]any{"value": 4000, "count": 4000, "desc": "获得潜能 4000"},
			"exp":     map[string]any{"value": 6000, "count": 6000, "desc": "获得经验 6000"},
			"yuanbao": map[string]any{"value": 0, "count": 0, "desc": entry.Name},
		},
		"rewards": []map[string]any{DisplayRow(entry, 1)},
	}, nil
}

func (s *Service) qixiPages(st *state) []map[string]any {
	menpai := s.content.menpai()
	pages := make([]map[string]any, 0, 2)
	for pageType := 1; pageType <= 2; pageType++ {
		rows := make([]map[string]any, 0, 10)
		for i := 0; i < len(menpai) && i < 10; i++ {
			name := menpai[i].Name
			if name == "" {
				name = menpai[i].NoName
			}
			if name == "" {
				name = "侠客"
			}
			rows = append(rows, map[string]any{
				"sort": i + 1, "grade": qixiGrade(i),
				"userid": 900000000 + i, "portrait": 1, "title_type": 0, "title_id": "",
				"name": name, "score": 100 - i*7, "menpai": menpai[i].NoName,
				"yueka": "NO", "head": 1, "daily_point": 50 - i*3,
			})
		}
		entry := s.content.catalogGoods(200 + pageType)
		isGet := "N"
		if st.Qixi.Got.has(strconv.Itoa(pageType)) {
			isGet = "Y"
		}
		pages = append(pages, map[string]any{
			"type": pageType,
			"body": map[string]any{
				"list": rows, "my_score": 0, "is_get": isGet,
				"jiangli": map[string]any{
					"daoju":   map[string]any{entry.ItemID: 1},
					"shuxing": map[string]any{"pot": 1000},
				},
			},
		})
	}
	return pages
}

func (s *Service) qixiBoard(ctx context.Context, c *call) (any, error) {
	unlock := s.lock(c.account, c.userID)
	defer unlock()

	_, st, err := s.load(ctx, c.account, c.userID)
	if err != nil {
		return nil, err
	}
	return s.qixiPages(&st), nil
}

func (s *Service) qixiReward(ctx context.Context, c *call) (any, error) {
	pageType := c.integer("type", 1)
	if pageType < 1 || pageType > 2 {
		pageType = 1
	}
	if c.text("trans_id", "") == "" {
		return nil, fail("缺少流水号")
	}
	unlock := s.lock(c.account, c.userID)
	defer unlock()

	_, st, err := s.load(ctx, c.account, c.userID)
	if err != nil {
		return nil, err
	}
	gotKey := strconv.FormatInt(pageType, 10)
	if st.Qixi.Got.has(gotKey) {
		return nil, fail("该奖励已经领取")
	}
	entry := s.content.catalogGoods(200 + int(pageType))
	if err := s.grant(ctx, c.account, c.userID, []grantRow{{Kind: grantItem, ItemID: entry.ItemID, Num: 1}}); err != nil {
		return nil, err
	}
	st.Qixi.Got.mark(gotKey)
	if err := s.storeState(ctx, c.account, c.userID, st); err != nil {
		return nil, err
	}
	pages := s.qixiPages(&st)
	page := pages[pageType-1]
	page[entry.ItemID] = 1
	return page, nil
}

// ---------------------------------------------------------------- 龙舟/端午

func (s *Service) boatPoints() map[string]any {
	total := int64(len(s.content.menpai()))
	if total == 0 {
		total = 1
	}
	return map[string]any{
		"today_point": 0, "total_point": 0, "rank": total, "personal_rank": total,
		"yestoday_point": 0, "ffz_max_point": 0, "q_point": 0,
	}
}

func (s *Service) allTypePoint(ctx context.Context, c *call) (any, error) {
	return s.boatPoints(), nil
}

func (s *Service) personalBoat(ctx context.Context, c *call) (any, error) {
	return s.boatPoints(), nil
}

func (s *Service) boatBoard(ctx context.Context, c *call) (any, error) {
	pageType := c.integer("type", 1)
	if pageType < 1 {
		pageType = 1
	}
	unlock := s.lock(c.account, c.userID)
	defer unlock()

	_, st, err := s.load(ctx, c.account, c.userID)
	if err != nil {
		return nil, err
	}
	menpai := s.content.menpai()
	boats := s.content.lua.Boats
	rows := make([]map[string]any, 0, 20)
	for i := 0; i < len(menpai) && i < 20; i++ {
		name := menpai[i].Name
		if name == "" {
			name = menpai[i].NoName
		}
		if name == "" {
			name = "侠客"
		}
		score := int64(1000 - i*10)
		if i < len(boats) {
			score = boats[i].Far
		}
		rows = append(rows, map[string]any{
			"sort": i + 1, "grade": qixiGrade(i),
			"userid": 900000000 + i, "portrait": 1, "title_type": 0, "title_id": "",
			"name": name, "score": score, "menpai": menpai[i].NoName,
			"yueka": "NO", "head": 1,
		})
	}
	entry := s.content.catalogGoods(210 + int(pageType))
	isGet := "N"
	if st.Boat.has(strconv.FormatInt(pageType, 10)) {
		isGet = "Y"
	}
	return map[string]any{
		"body": map[string]any{
			"list": rows, "is_get": isGet, "my_score": 0,
			"jiangli": map[string]any{
				"daoju":    map[string]any{entry.ItemID: 1},
				"shuxing":  map[string]any{"pot": 1000},
				"currency": map[string]any{"yuanbao": 100},
			},
		},
		"type": pageType,
	}, nil
}

func (s *Service) boatReward(ctx context.Context, c *call) (any, error) {
	pageType := c.integer("itype", 1)
	if pageType < 1 {
		pageType = 1
	}
	if c.text("trans_id", "") == "" {
		return nil, fail("缺少流水号")
	}
	unlock := s.lock(c.account, c.userID)
	defer unlock()

	_, st, err := s.load(ctx, c.account, c.userID)
	if err != nil {
		return nil, err
	}
	key := strconv.FormatInt(pageType, 10)
	if st.Boat.has(key) {
		return nil, fail("奖励已领取")
	}
	entry := s.content.catalogGoods(210 + int(pageType))
	if err := s.grant(ctx, c.account, c.userID, []grantRow{{Kind: grantItem, ItemID: entry.ItemID, Num: 1}}); err != nil {
		return nil, err
	}
	st.Boat.mark(key)
	if err := s.storeState(ctx, c.account, c.userID, st); err != nil {
		return nil, err
	}
	return map[string]any{
		"daoju":    map[string]any{entry.ItemID: 1},
		"shuxing":  map[string]any{"pot": 1000},
		"currency": map[string]any{"yuanbao": 100},
		"msg":      "",
	}, nil
}

func (s *Service) duanwuNotice(ctx context.Context, c *call) (any, error) {
	pageType := c.integer("type", 1)
	if pageType < 1 {
		pageType = 1
	}
	unlock := s.lock(c.account, c.userID)
	defer unlock()

	_, st, err := s.load(ctx, c.account, c.userID)
	if err != nil {
		return nil, err
	}
	entry := s.content.catalogGoods(211 + int(pageType))
	personal := s.content.catalogGoods(213 + int(pageType))
	total := len(s.content.menpai())
	if total == 0 {
		total = 1
	}
	content := "NOR龙舟大赛奖励预览?" +
		"HIG门派积分第1名NOR：" + entry.Name + " X1、潜能 1000?" +
		"HIG门派积分第2-3名NOR：潜能 800?" +
		"HIG门派积分第4-10名NOR：潜能 500?" +
		"HIG个人积分前10名NOR：" + personal.Name + " X1?" +
		"参赛门派共 " + strconv.Itoa(total) + " 个，奖励于活动结束后统一发放。"
	isGet := "N"
	if st.Boat.has(strconv.FormatInt(pageType, 10)) {
		isGet = "Y"
	}
	return map[string]any{
		"content": content,
		"jiangli": map[string]any{
			"daoju":   map[string]any{entry.ItemID: 1},
			"shuxing": map[string]any{"pot": 1000},
		},
		"is_get": isGet,
	}, nil
}

// ---------------------------------------------------------------- 年兽

// nianJackpot 按 expel_jack_config 的 prob 权重抽 times 次并合并同类奖励
// (官方 ExpelNian::expelNian 每点一次鞭炮跑一次 Lottery).
func (s *Service) nianJackpot(times int64) ([]map[string]any, []itemPair) {
	entries := s.content.config.Nian.Jackpot
	if len(entries) == 0 || times <= 0 {
		return nil, nil
	}
	total := 0
	for _, entry := range entries {
		if entry.Prob > 0 {
			total += entry.Prob
		}
	}
	if total <= 0 {
		return nil, nil
	}
	order := make([]string, 0, len(entries))
	counts := map[string]int64{}
	nums := map[string]int64{}
	for range times {
		draw := rand.IntN(total)
		acc := 0
		for _, entry := range entries {
			if entry.Prob <= 0 {
				continue
			}
			acc += entry.Prob
			if draw < acc {
				if _, seen := counts[entry.GoodsID]; !seen {
					order = append(order, entry.GoodsID)
					nums[entry.GoodsID] = max64(1, entry.Number)
				}
				counts[entry.GoodsID]++
				break
			}
		}
	}
	rows := make([]map[string]any, 0, len(order))
	pairs := make([]itemPair, 0, len(order))
	for _, id := range order {
		num := counts[id] * nums[id]
		rows = append(rows, map[string]any{"id": id, "num": num, "number": num})
		pairs = append(pairs, itemPair{ID: id, Num: num})
	}
	return rows, pairs
}

func (s *Service) expelNian(ctx context.Context, c *call) (any, error) {
	times := c.integer("times", 1)
	if times < 1 {
		times = 1
	}
	unlock := s.lock(c.account, c.userID)
	defer unlock()

	if err := s.spendCurrency(ctx, c.account, c.userID, "bianpao", times); err != nil {
		return nil, fail("鞭炮不足。")
	}
	_, st, err := s.load(ctx, c.account, c.userID)
	if err != nil {
		return nil, err
	}
	st.Nian.Count += times
	st.Nian.Drive += times
	rows, pairs := s.nianJackpot(times)
	if len(pairs) == 0 {
		return nil, fail("驱赶失败！")
	}
	grants, err := s.resolveKeys(pairs)
	if err != nil {
		return nil, err
	}
	if err := s.grant(ctx, c.account, c.userID, grants); err != nil {
		return nil, err
	}
	st.Nian.Bianpao, err = s.balance(ctx, c.account, c.userID, "bianpao")
	if err != nil {
		return nil, err
	}
	if err := s.storeState(ctx, c.account, c.userID, st); err != nil {
		return nil, err
	}
	return map[string]any{
		"bianpao": st.Nian.Bianpao, "rewards": rows, "msg": "",
		"dataVer": s.dataVer(), "currencyVersion": 0,
	}, nil
}

// nianTierClaimed 兼容旧档按 "rid_giftId" 记账: 任一 giftId 已领即视为该档已领。
func nianTierClaimed(got counters, rid int64) bool {
	if got.has(strconv.FormatInt(rid, 10)) {
		return true
	}
	prefix := strconv.FormatInt(rid, 10) + "_"
	for key := range got {
		if len(key) > len(prefix) && key[:len(prefix)] == prefix {
			return true
		}
	}
	return false
}

func (s *Service) expelReward(ctx context.Context, c *call) (any, error) {
	rid := c.integer("rid", 0)
	giftID := c.integer("giftId", 1)
	if rid == 0 {
		return nil, fail("奖励参数错误")
	}
	tier, ok := s.content.nianTier(int(rid))
	if !ok {
		return nil, fail("奖励档位不存在")
	}
	unlock := s.lock(c.account, c.userID)
	defer unlock()

	_, st, err := s.load(ctx, c.account, c.userID)
	if err != nil {
		return nil, err
	}
	// 官方 ExpelNian::getExpelReward: 每档只能选一份 (state[rid] 记 giftId),
	// giftId 必须在 gift_ids 白名单内, 非法参数回 "参数异常".
	key := strconv.FormatInt(rid, 10)
	if nianTierClaimed(st.Nian.Got, rid) {
		return nil, fail("此奖励已领取")
	}
	if st.Nian.Count < tier.AwardLimit {
		return nil, fail("未达到领取标准，无法领取")
	}
	allowed := false
	for _, id := range tier.GiftIDs {
		if int64(id) == giftID {
			allowed = true
			break
		}
	}
	if !allowed {
		return nil, fail("参数异常")
	}
	pairs := s.content.nianGifts(int(giftID))
	grants, err := s.resolveKeys(pairs)
	if err != nil {
		return nil, err
	}
	if err := s.grant(ctx, c.account, c.userID, grants); err != nil {
		return nil, err
	}
	display := make([]map[string]any, 0, len(pairs))
	for _, pair := range pairs {
		num := pair.Num
		if num <= 0 {
			num = 1
		}
		display = append(display, map[string]any{"id": pair.ID, "num": num, "number": num})
	}
	st.Nian.Got.mark(key)
	if err := s.storeState(ctx, c.account, c.userID, st); err != nil {
		return nil, err
	}
	return map[string]any{
		"rewards": display, "msg": "", "dataVer": s.dataVer(),
		"currencyVersion": 0,
	}, nil
}

// ---------------------------------------------------------------- 彩蛋

func (s *Service) eggInfo(ctx context.Context, c *call) (any, error) {
	unlock := s.lock(c.account, c.userID)
	defer unlock()

	_, st, err := s.load(ctx, c.account, c.userID)
	if err != nil {
		return nil, err
	}
	counts := map[string]any{}
	for npc, count := range st.Egg.Counts {
		counts[npc] = count
	}
	return map[string]any{
		"endTime": s.farFuture(), "npcChallengeAllCountList": counts,
		"number": st.Egg.Number, "dayChallengeTimes": st.Egg.Number,
	}, nil
}

func (s *Service) eggAdd(ctx context.Context, c *call) (any, error) {
	npc := c.text("npc_id", "")
	if npc == "" {
		return nil, fail("参数错误")
	}
	unlock := s.lock(c.account, c.userID)
	defer unlock()

	_, st, err := s.load(ctx, c.account, c.userID)
	if err != nil {
		return nil, err
	}
	st.Egg.Counts.add(npc, 1)
	st.Egg.Number++
	counts := map[string]any{}
	for id, count := range st.Egg.Counts {
		counts[id] = count
	}
	if err := s.storeState(ctx, c.account, c.userID, st); err != nil {
		return nil, err
	}
	return map[string]any{
		"npcChallengeAllCountList": counts, "number": st.Egg.Number, "currency_num": int64(0),
	}, nil
}

// ---------------------------------------------------------------- 活动日历

type calendarRow struct {
	row    map[string]any
	status int64
	start  string
}

func (s *Service) calendar(ctx context.Context, c *call) (any, error) {
	unlock := s.lock(c.account, c.userID)
	defer unlock()

	_, st, err := s.load(ctx, c.account, c.userID)
	if err != nil {
		return nil, err
	}
	now := s.now().Unix()
	rows := make([]calendarRow, 0, len(s.content.lua.Weeks))
	for _, week := range s.content.lua.Weeks {
		start := s.stamp(week.StartValidTime)
		end := s.stamp(week.EndValidTime)
		if end > 0 && end <= start {
			end = start + 7*86400
		}
		status := int64(0)
		if start > 0 && end > 0 {
			switch {
			case now < start:
				status = 0
			case now <= end:
				status = 1
			default:
				status = 3
			}
		}
		startText := s.format(start)
		if start == 0 {
			startText = s.todayStart()
		}
		endText := s.format(end)
		if end == 0 {
			endText = s.format(s.farFuture())
		}
		id, _ := week.ID.(string)
		if id == "" {
			id = week.Key
		}
		rows = append(rows, calendarRow{
			status: status,
			start:  startText,
			row: map[string]any{
				"name":       s.content.calendarName(id),
				"start_time": startText,
				"end_time":   endText,
				"gift":       "每日参与可获游字令与称号奖励",
				"status":     status,
				"id":         id,
				"launchId":   week.LaunchID,
			},
		})
	}
	sort.SliceStable(rows, func(i, j int) bool {
		if (rows[i].status == 1) != (rows[j].status == 1) {
			return rows[i].status == 1
		}
		return rows[i].start < rows[j].start
	})
	list := make([]map[string]any, 0, len(rows))
	for _, row := range rows {
		list = append(list, row.row)
	}
	return map[string]any{"point": st.Calendar.Point, "list": list}, nil
}

func (s *Service) gameActivity(ctx context.Context, c *call) (any, error) {
	id := c.text("id", "")
	start := int64(0)
	end := int64(0)
	name := "活动"
	for _, week := range s.content.lua.Weeks {
		key, _ := week.ID.(string)
		if key == "" {
			key = week.Key
		}
		if key != id && week.Key != id {
			continue
		}
		start = s.stamp(week.StartValidTime)
		end = s.stamp(week.EndValidTime)
		name = s.content.calendarName(key)
		break
	}
	if start == 0 {
		start = s.now().Unix() - 86400
	}
	if end == 0 || end <= start {
		end = s.farFuture()
	}
	return map[string]any{
		"is_open": 1, "status": 1, "activity_id": id, "name": name,
		"detail_desc": []string{"活动期间前往平安小镇寻找活动使者即可参与。", "活动每周一 0 点更新，请注意活动时间。"},
		"start":       start, "end": end, "extra": "", "desc": "",
	}, nil
}

// ---------------------------------------------------------------- 限时礼包积分

func (s *Service) xianshiPoints(ctx context.Context, c *call) (any, error) {
	unlock := s.lock(c.account, c.userID)
	defer unlock()

	_, st, err := s.load(ctx, c.account, c.userID)
	if err != nil {
		return nil, err
	}
	points := []int64{2, 3, 5, 10}
	list := make([]map[string]any, 0, len(points))
	for i, point := range points {
		entry := s.content.catalogGoods(240 + i)
		list = append(list, map[string]any{
			"item_id": entry.ItemID, "points": point,
			"id": entry.ID, "name": entry.Name,
		})
	}
	return map[string]any{"total": st.Calendar.Point, "list": list}, nil
}

// ---------------------------------------------------------------- 新日常

func (s *Service) newDailyGoods() map[string][]map[string]any {
	base := make(map[string][]map[string]any, 8)
	for k := 1; k <= 8; k++ {
		rows := make([]map[string]any, 0, 3)
		for j := 0; j < 3; j++ {
			entry := s.content.catalogGoods(250 + k + j)
			rows = append(rows, map[string]any{
				"itemId": entry.ItemID, "id": entry.ID, "name": entry.Name,
				"number": 1, "num": 1, "imagePath": entry.Icon,
				"showType": 1, "nameDes": "",
			})
		}
		base["goods_"+strconv.Itoa(k)] = rows
	}
	return base
}

func (s *Service) newDailyBody(st *state) map[string]any {
	base := s.newDailyGoods()
	times := make(map[string]any, 8)
	list := make([]map[string]any, 0, 8)
	for i := 1; i <= 8; i++ {
		status := int64(0)
		if st.NewDaily.has(strconv.Itoa(i)) {
			status = 2
		} else if i == 1 {
			status = 1
		}
		times[strconv.Itoa(i)] = map[string]any{"istrd": status}
		list = append(list, map[string]any{
			"rid": i, "state": status, "rewards": base["goods_"+strconv.Itoa(i)],
		})
	}
	return map[string]any{
		"config":         map[string]any{"base": base, "strategy_id": 1},
		"times":          times,
		"shopping_money": 0,
		"list":           list,
	}
}

func (s *Service) newDailyList(ctx context.Context, c *call) (any, error) {
	unlock := s.lock(c.account, c.userID)
	defer unlock()

	_, st, err := s.load(ctx, c.account, c.userID)
	if err != nil {
		return nil, err
	}
	return s.newDailyBody(&st), nil
}

func (s *Service) newDailyClaim(ctx context.Context, c *call) (any, error) {
	claimType := c.integer("type", 0)
	if claimType == 0 {
		return nil, fail("奖励参数错误")
	}
	unlock := s.lock(c.account, c.userID)
	defer unlock()

	_, st, err := s.load(ctx, c.account, c.userID)
	if err != nil {
		return nil, err
	}
	if st.NewDaily.has(strconv.FormatInt(claimType, 10)) {
		return nil, fail("该奖励已领取")
	}
	entry := s.content.catalogGoods(250 + int(claimType))
	if err := s.grant(ctx, c.account, c.userID, []grantRow{{Kind: grantItem, ItemID: entry.ItemID, Num: 1}}); err != nil {
		return nil, err
	}
	st.NewDaily.mark(strconv.FormatInt(claimType, 10))
	if err := s.storeState(ctx, c.account, c.userID, st); err != nil {
		return nil, err
	}
	body := s.newDailyBody(&st)
	config, _ := body["config"].(map[string]any)
	base, _ := config["base"].(map[string][]map[string]any)
	return map[string]any{
		"reward": []map[string]any{DisplayRow(entry, 1)},
		"list":   base["goods_"+strconv.FormatInt(claimType, 10)],
	}, nil
}

// ---------------------------------------------------------------- 分享

func (s *Service) shareLink(ctx context.Context, c *call) (any, error) {
	host := c.request.Host
	if host == "" {
		host = "127.0.0.1:7900"
	}
	return map[string]any{"url": "http://" + host + "/share/" + strconv.FormatInt(c.userID, 10)}, nil
}

// shareConstItem / shareItemNum 来自官方 FileShareController 常量:
// SHARE_PRIZE_ITEM_ID=gouniandaoju1、SHARE_ITEM_NUM=1。
const (
	shareConstItem = "gouniandaoju1"
	shareItemNum   = int64(1)
)

func (s *Service) share(ctx context.Context, c *call) (any, error) {
	unlock := s.lock(c.account, c.userID)
	defer unlock()

	_, st, err := s.load(ctx, c.account, c.userID)
	if err != nil {
		return nil, err
	}
	// 官方 hasSendBefore 按 userid 记一次 (活动期间不可重复领)。
	if st.Share.Times > 0 {
		return nil, fail("你已经分享并获取了奖励，请去商城领取")
	}
	rows := []grantRow{{Kind: grantItem, ItemID: shareConstItem, Num: shareItemNum}}
	if err := s.grant(ctx, c.account, c.userID, rows); err != nil {
		return nil, err
	}
	st.Share.Times++
	st.Share.Day = s.today()
	if err := s.storeState(ctx, c.account, c.userID, st); err != nil {
		return nil, err
	}
	// 官方配置里的元宝数 (fzjh.share.option items.yuanbao) 不在仓库,
	// 未取得官方值前只发常量物品, 不凭空写死元宝数。
	return map[string]any{
		"items": map[string]any{shareConstItem: shareItemNum},
		"msg":   "",
	}, nil
}

// ---------------------------------------------------------------- 月卡加送

func (s *Service) yuekaTimes(ctx context.Context, c *call) (any, error) {
	unlock := s.lock(c.account, c.userID)
	defer unlock()

	_, st, err := s.load(ctx, c.account, c.userID)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"num": st.Yueka.Num, "ctime": s.farFuture(), "days": st.Yueka.Days,
	}, nil
}

func (s *Service) yuekaGive(ctx context.Context, c *call) (any, error) {
	unlock := s.lock(c.account, c.userID)
	defer unlock()

	_, st, err := s.load(ctx, c.account, c.userID)
	if err != nil {
		return nil, err
	}
	st.Yueka.Days += 30
	if err := s.storeState(ctx, c.account, c.userID, st); err != nil {
		return nil, err
	}
	return map[string]any{"days": st.Yueka.Days}, nil
}

func max64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}
