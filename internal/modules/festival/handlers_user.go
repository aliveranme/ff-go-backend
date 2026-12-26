package festival

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
)

// userInfoAliases 把客户端存档里的属性字段名补齐成两侧都能读的别名。
var userInfoAliases = map[string]string{
	"liliang": "str", "gengu": "con", "shenfa": "dex", "wuxing": "int", "fuyuan": "luck",
}

func cloneDoc(doc map[string]any) map[string]any {
	raw, err := json.Marshal(doc)
	if err != nil {
		return map[string]any{}
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		return map[string]any{}
	}
	return out
}

func ensureList(doc map[string]any, key string) {
	if value, ok := doc[key]; ok {
		switch value.(type) {
		case []any, []map[string]any:
		default:
			doc[key] = []any{}
		}
	}
}

// userInfo 实现 get_user_info: 返回完整角色档 (RoleInfoLayer:setRoleInfo)。
func (s *Service) userInfo(ctx context.Context, c *call) (any, error) {
	targetID := c.integer("userid", c.integer("userID", 0))
	if targetID <= 0 {
		targetID = c.userID
	}
	role, err := s.roles.Load(ctx, c.account, targetID)
	if err != nil && targetID != c.userID {
		// 被点角色没有存档时回退到自己的角色档 (Python: _target or _role_archive)。
		targetID = c.userID
		role, err = s.roles.Load(ctx, c.account, targetID)
	}
	if err != nil {
		return nil, fail("角色资料不存在")
	}
	doc := cloneDoc(role.Doc)
	for alias, source := range userInfoAliases {
		if _, exists := doc[alias]; exists {
			continue
		}
		if value, ok := doc[source]; ok {
			doc[alias] = value
		}
	}
	if family, ok := doc["family"].(map[string]any); ok {
		if _, exists := family["level"]; !exists {
			family["level"] = 3
		}
	}
	if _, ok := doc["equips"].(map[string]any); !ok {
		doc["equips"] = map[string]any{}
	}
	doc["userid"] = targetID
	defaults := map[string]any{
		"name": "无名侠客", "sex": "男", "looks": 20, "lv": 100,
	}
	for key, value := range defaults {
		if _, exists := doc[key]; !exists {
			doc[key] = value
		}
	}
	if _, exists := doc["family"]; !exists {
		doc["family"] = map[string]any{"name": "youxia", "level": 3}
	}
	for _, key := range []string{"shenBingItems", "literaryBox", "seeSkills", "bookList",
		"shenBingList", "collections", "inheritHistory"} {
		ensureList(doc, key)
	}
	if portrait, ok := doc["portrait"].(map[string]any); !ok || portrait["id"] == nil || portrait["id"] == "" {
		doc["portrait"] = ""
	}
	if _, exists := doc["items"]; !exists {
		doc["items"] = []any{}
	}
	if _, exists := doc["borderVer"]; !exists {
		doc["borderVer"] = 1
	}
	if _, exists := doc["borderShowList"]; !exists {
		doc["borderShowList"] = []any{}
	}
	if _, exists := doc["basicTitleData"]; !exists {
		doc["basicTitleData"] = map[string]any{"titleList": []any{}, "titleId": ""}
	}
	if _, exists := doc["titles"]; !exists {
		doc["titles"] = map[string]any{"extraTitle": []any{}}
	}

	// 钱包/特权投影: 只覆盖货币与名士到期时间, 其余字段原样回给客户端。
	yuanbao, err := s.balance(ctx, c.account, targetID, "yuanbao")
	if err == nil {
		doc["yuanbao"] = yuanbao
	}
	if shop, ok := role.Doc["_shop"].(map[string]any); ok {
		if privilege, ok := shop["privilege"].(map[string]any); ok {
			if until, ok := toInt64(privilege["yueka_expired_time"]); ok && until > s.now().Unix() {
				doc["yueka_expired_time"] = until
			}
		}
	}
	return doc, nil
}

// saveUserInfo 实现 save_user_info: 收集实体抽奖的收货信息。
func (s *Service) saveUserInfo(ctx context.Context, c *call) (any, error) {
	info := map[string]string{
		"phone":   c.text("phone", ""),
		"address": c.text("address", ""),
		"name":    c.text("name", ""),
		"qq":      c.text("qq", ""),
		"email":   c.text("email", ""),
	}
	unlock := s.lock(c.account, c.userID)
	defer unlock()

	_, st, err := s.load(ctx, c.account, c.userID)
	if err != nil {
		return nil, err
	}
	st.Upload.Info = info
	if err := s.storeState(ctx, c.account, c.userID, st); err != nil {
		return nil, err
	}
	return info, nil
}

// userUploadInfo 实现 get_user_upload_info: info=false 表示没填过。
func (s *Service) userUploadInfo(ctx context.Context, c *call) (any, error) {
	unlock := s.lock(c.account, c.userID)
	defer unlock()

	_, st, err := s.load(ctx, c.account, c.userID)
	if err != nil {
		return nil, err
	}
	if len(st.Upload.Info) == 0 {
		return map[string]any{"count": st.Upload.Count, "info": false}, nil
	}
	return map[string]any{"count": st.Upload.Count, "info": st.Upload.Info}, nil
}

// ---------------------------------------------------------------- 活动商店

var shopNames = map[string][2]string{
	"zhounianqin_jf": {"新春礼券", "新春礼券"},
	"zhounianqin_cz": {"充值积分", "充值积分"},
	"wudaoshop":      {"武道值", "武道值"},
}

func (s *Service) shopInfo(ctx context.Context, c *call) (any, error) {
	shopID := c.text("shop_id", "")
	label := "活动商店"
	unit := "积分"
	if names, ok := shopNames[shopID]; ok {
		label, unit = names[0], names[1]
	}
	classes := []string{"tuijian", "wupin", "attr"}
	classNames := []string{"推荐", "物品", "属性"}
	groups := make(map[string]any, len(classes))
	// 官方 ShopBase::getShopInfo: typeName 是以分组键为键的对象
	// {"tuijian":{"name":"推荐","index":1},...}, 客户端按 allGoods[key] 取值。
	types := make(map[string]any, len(classes))
	for index, key := range classes {
		rows := make(map[string]any, 6)
		for i := 1; i <= 6; i++ {
			entry := s.content.catalogGoods(260 + index*7 + i)
			rows[strconv.Itoa(i)] = map[string]any{
				"itemId": entry.ItemID, "id": entry.ID, "gid": entry.ID, "inde": i,
				"dsc": entry.Dsc, "name": entry.Name, "itype": 1,
				"price": 100 * i, "score": 100 * i, "number": 1,
				"is_again": "Y", "times": 99,
			}
		}
		groups[key] = rows
		types[key] = map[string]any{"name": classNames[index], "index": index + 1}
	}
	points := int64(0)
	currency := "zhounianqin_jf"
	if shopID == "zhounianqin_cz" {
		currency = "zhounianqin_cz"
	}
	if value, err := s.balance(ctx, c.account, c.userID, currency); err == nil {
		points = value
	}
	return map[string]any{
		"shop_info": map[string]any{
			"goods": groups, "typeName": types, "name": label,
			"unit": unit, "shop_id": shopID,
		},
		"total_points": points,
	}, nil
}

// ---------------------------------------------------------------- 答题

// answerRollover 按 05:00 游戏日重置答题状态 (官方 daily_answer.time 比较日期)。
func (s *Service) answerRollover(st *state) {
	day := s.today()
	if st.Answer.Day == day {
		return
	}
	st.Answer.Day = day
	st.Answer.RewardNum = 1
	st.Answer.IsPass = 0
	st.Answer.Pass = 0
	st.Answer.Status = 0
}

func (s *Service) answerStatus(ctx context.Context, c *call) (any, error) {
	unlock := s.lock(c.account, c.userID)
	defer unlock()

	_, st, err := s.load(ctx, c.account, c.userID)
	if err != nil {
		return nil, err
	}
	s.answerRollover(&st)
	if err := s.storeState(ctx, c.account, c.userID, st); err != nil {
		return nil, err
	}
	// 官方 getAnswerStatus: is_pass=1 → 可领 (status=1); 未通过且还有次数 → 0;
	// 今日奖励已领完 → errcode 1 + status=2 文案。
	if st.Answer.IsPass == 1 {
		return map[string]any{"status": int64(1), "pass_num": st.Answer.Pass}, nil
	}
	if st.Answer.RewardNum > 0 {
		return map[string]any{"status": int64(0), "pass_num": st.Answer.Pass}, nil
	}
	return nil, fail("本日已参加过答题，请明天再次挑战")
}

func (s *Service) answerSet(ctx context.Context, c *call) (any, error) {
	answerType := c.integer("type", 0)
	passNum := c.integer("pass_num", 0)
	unlock := s.lock(c.account, c.userID)
	defer unlock()

	_, st, err := s.load(ctx, c.account, c.userID)
	if err != nil {
		return nil, err
	}
	s.answerRollover(&st)
	switch answerType {
	case 1:
		// 通过答题: 记录过关数并标记可领奖。
		st.Answer.IsPass = 1
		st.Answer.Status = 1
		st.Answer.Pass = passNum
	case 2:
		// 领取奖励: 必须已通过且今日仍有奖励次数; 官方一次消耗 reward_num 并清 is_pass。
		if st.Answer.RewardNum <= 0 || st.Answer.IsPass != 1 {
			return nil, fail("本日奖励已领取，请明天再次参加")
		}
		st.Answer.RewardNum--
		st.Answer.IsPass = 0
		st.Answer.Status = 2
	default:
		return nil, fail("参数错误")
	}
	if err := s.storeState(ctx, c.account, c.userID, st); err != nil {
		return nil, err
	}
	return map[string]any{
		"num": 0, "status": st.Answer.Status, "pass_num": st.Answer.Pass, "msg": "",
	}, nil
}

// handleTestDeleteAnswerData 实现官方 AnswerSystemController 测试路由。
func (m *Module) handleTestDeleteAnswerData(w http.ResponseWriter, r *http.Request) {
	if m.production && !strings.Contains(r.Header.Get("uuid"), "fzjhtest") {
		http.NotFound(w, r)
		return
	}
	m.invoke(w, r, func(c *call) (any, error) {
		activityID := c.text("activity_id", "")
		if activityID == "" {
			return nil, fail("参数错误")
		}
		return m.service.answerDeleteTest(c.request.Context(), c)
	})
}

func (s *Service) answerDeleteTest(ctx context.Context, c *call) (any, error) {
	unlock := s.lock(c.account, c.userID)
	defer unlock()
	_, st, err := s.load(ctx, c.account, c.userID)
	if err != nil {
		return nil, err
	}
	st.Answer = answerState{}
	if err := s.storeState(ctx, c.account, c.userID, st); err != nil {
		return nil, err
	}
	return map[string]any{"msg": ""}, nil
}
