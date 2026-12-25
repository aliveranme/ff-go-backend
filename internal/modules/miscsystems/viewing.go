package miscsystems

import (
	"context"
	"strconv"

	"aliveranme.io/ff-go-backend/internal/modules/economy"
	"aliveranme.io/ff-go-backend/internal/modules/mailbox"
	"aliveranme.io/ff-go-backend/internal/modules/roledata"
)

const (
	// privilegeDailyWatches 对应官方 ViewingPrivileges::PRIVILEGE_LIMIT。
	privilegeDailyWatches int64 = 8
)

// ViewingHall 实现 get_viewing_hall。
func (s *Service) ViewingHall(ctx context.Context, accountID string, userID int64) (map[string]any, error) {
	_, st, err := s.loadRoleState(ctx, accountID, userID)
	if err != nil {
		return nil, err
	}
	now := s.nowTime()
	guan, err := s.currency(ctx, accountID, userID, "guanyingquan")
	if err != nil {
		return nil, err
	}
	rewards := make([]map[string]any, 0, len(s.content.ViewRewards))
	for _, reward := range s.content.ViewRewards {
		// 官方抓包对 awardType=1 的档位给空字符串；限时档位才是 unix 秒。
		start, end := any(""), any("")
		rewards = append(rewards, map[string]any{
			"id":        reward.ID,
			"itemId":    reward.ItemID,
			"name":      reward.Name,
			"number":    reward.Number,
			"icon":      reward.Icon,
			"itemType":  reward.ItemType,
			"awardType": reward.AwardType,
			"getTimes":  st.Viewing.GetTimes[strconv.FormatInt(reward.ID, 10)],
			"maxTimes":  reward.MaxTimes,
			"startTime": start,
			"endTime":   end,
		})
	}
	privilegeExpired := st.Viewing.PrivilegeExpired
	if privilegeExpired <= now.Unix() {
		privilegeExpired = 0
	}
	remaining := int64(0)
	if privilegeExpired > 0 {
		remaining = privilegeDailyWatches - st.Viewing.PrivilegeUsed
		if remaining < 0 {
			remaining = 0
		}
	}
	return map[string]any{
		"guanyingquan":                guan,
		"rewards":                     rewards,
		"lastViewTime":                st.Viewing.LastViewTime,
		"coolDown":                    s.content.CoolDown,
		"isReachLimit":                false,
		"ruleDesc":                    s.content.ViewRules,
		"isPromotionActive":           1,
		"privilege_expired_time":      privilegeExpired,
		"privilege_remaining_watches": remaining,
	}, nil
}

// ViewingReward 实现 get_viewing_reward。
func (s *Service) ViewingReward(ctx context.Context, accountID string, userID int64, body map[string]any) (map[string]any, error) {
	id, idPresent, err := intParam(body, "id")
	if err != nil || !idPresent || id <= 0 {
		return nil, failMessage(1, "参数异常")
	}
	isFree, freePresent, err := intParam(body, "is_free")
	if err != nil || !freePresent || (isFree != 0 && isFree != 1 && isFree != 2) {
		return nil, failMessage(1, "参数异常")
	}
	isEmail, emailPresent, err := intParam(body, "is_email")
	if err != nil || !emailPresent || (isEmail != 0 && isEmail != 1) {
		return nil, failMessage(1, "参数异常")
	}
	reward, ok := s.content.ViewReward(id)
	if !ok {
		return nil, failMessage(1, "参数异常")
	}
	if isEmail == 1 && s.mailer == nil {
		return nil, failMessage(3, "邮箱服务未配置")
	}
	_, st, err := s.loadRoleState(ctx, accountID, userID)
	if err != nil {
		return nil, err
	}
	key := strconv.FormatInt(id, 10)
	if reward.MaxTimes > 0 && st.Viewing.GetTimes[key] >= reward.MaxTimes {
		return nil, failMessage(1, "此奖励本日已兑换完毕，请明天再来")
	}
	now := s.nowTime()
	privilegeActive := st.Viewing.PrivilegeExpired > now.Unix()
	if isFree == 2 {
		if !privilegeActive {
			return nil, failMessage(2, "当前没有观影堂特权，无法使用跳过次数！")
		}
		if st.Viewing.PrivilegeUsed >= privilegeDailyWatches {
			return nil, failMessage(2, "本日跳过次数已用尽！")
		}
	}
	spent := []economy.CurrencyDelta(nil)
	if isFree == 0 {
		need := reward.NeedSecurities
		if need <= 0 {
			need = 1
		}
		have, err := s.currency(ctx, accountID, userID, "guanyingquan")
		if err != nil {
			return nil, err
		}
		if have < need {
			return nil, failMessage(1, "观影劵不足，使用失败")
		}
		spent = append(spent, economy.CurrencyDelta{Currency: "guanyingquan", Amount: need})
		if _, err := s.spendCurrencies(ctx, accountID, userID, spent); err != nil {
			return nil, err
		}
	}
	refund := func() {
		if len(spent) > 0 {
			_, _ = s.addCurrencies(context.WithoutCancel(ctx), accountID, userID, spent)
		}
	}
	if isEmail == 1 {
		if err := s.mailViewingReward(ctx, accountID, userID, reward); err != nil {
			refund()
			return nil, err
		}
	}
	rollbackState := func() {
		_ = s.updateState(context.WithoutCancel(ctx), accountID, userID, func(st *state, _ *roledata.Role) error {
			if st.Viewing.GetTimes[key] > 0 {
				st.Viewing.GetTimes[key]--
			}
			if isFree == 2 && st.Viewing.PrivilegeUsed > 0 {
				st.Viewing.PrivilegeUsed--
			}
			return nil
		})
	}
	if err := s.updateState(ctx, accountID, userID, func(st *state, _ *roledata.Role) error {
		st.Viewing.GetTimes[key]++
		st.Viewing.LastViewTime = now.Unix()
		if isFree == 2 {
			st.Viewing.PrivilegeUsed++
		}
		return nil
	}); err != nil {
		refund()
		return nil, err
	}
	if isEmail == 0 {
		if err := s.grantViewingReward(ctx, accountID, userID, reward); err != nil {
			rollbackState()
			refund()
			return nil, err
		}
	}
	data := map[string]any{
		"reward": map[string]any{},
		"msg":    "",
	}
	if isEmail == 1 {
		data["msg"] = "背包空间不足，已发放至邮箱，请及时领取。"
	} else {
		data["reward"] = map[string]any{
			"id":       reward.ItemID,
			"itemType": reward.ItemType,
			"name":     reward.Name,
			"number":   reward.Number,
		}
	}
	return data, nil
}

// mailViewingReward 按官方 is_email=1 分支投递观影堂奖励。
func (s *Service) mailViewingReward(ctx context.Context, accountID string, userID int64, reward ViewReward) error {
	item := mailbox.SystemItem{ID: reward.ItemID, Num: reward.Number}
	switch reward.ItemType {
	case 3:
		item.Currency = true
	case 4:
		if reward.ItemID == "yxjianghuling1" {
			item.ID = "jianghuling"
		}
		item.Currency = true
	}
	return s.deliverMail(ctx, accountID, userID, "观影堂", "", []mailbox.SystemItem{item})
}

// grantViewingReward 落账服务端必须发放的部分：货币/江湖令。
// itemType 1/2 由客户端本地 addItemCount/addAttr 后随存档上传，服务端重复发放
// 会在下一次整档上传时被覆盖，因此不在这里写物品账（与官方 handleSpecialItem
// 对普通物品直接 return true 一致）。
func (s *Service) grantViewingReward(ctx context.Context, accountID string, userID int64, reward ViewReward) error {
	switch reward.ItemType {
	case 3:
		_, err := s.addCurrencies(ctx, accountID, userID,
			[]economy.CurrencyDelta{{Currency: reward.ItemID, Amount: reward.Number}})
		return err
	case 4:
		if reward.ItemID != "yxjianghuling1" {
			return nil
		}
		_, err := s.addCurrencies(ctx, accountID, userID,
			[]economy.CurrencyDelta{{Currency: "jianghuling", Amount: reward.Number}})
		return err
	default:
		return nil
	}
}

// ViewingPrivilegeInfo 实现 get_viewing_privilege_info。
func (s *Service) ViewingPrivilegeInfo(ctx context.Context, accountID string, userID int64) (map[string]any, error) {
	_, st, err := s.loadRoleState(ctx, accountID, userID)
	if err != nil {
		return nil, err
	}
	now := s.nowTime()
	threshold := s.content.Privilege.Threshold
	if threshold <= 0 {
		threshold = 10
	}
	status := int64(0)
	switch {
	case st.Viewing.PrivilegeGot > 0:
		status = 2
	case st.Viewing.BuyTimes >= threshold:
		status = 1
	}
	expired := st.Viewing.PrivilegeExpired
	if expired <= now.Unix() {
		expired = 0
	}
	days := s.content.Privilege.Days
	if days <= 0 {
		days = 42
	}
	return map[string]any{
		"act_name":               "观影堂特权加送",
		"rule_desc":              s.privilegeRules(threshold, days),
		"detail_time":            "长期有效",
		"detail_desc":            s.privilegeDetails(threshold, days),
		"privilege_expired_time": expired,
		"buy_times":              st.Viewing.BuyTimes,
		"status":                 status,
	}, nil
}

func (s *Service) privilegeRules(threshold, days int64) []string {
	return []string{
		"活动期间，本角色每购买 1 次「观影堂特权」即可记 1 次购买次数",
		"购买次数达到 " + strconv.FormatInt(threshold, 10) + " 次后，可在此领取 " + strconv.FormatInt(days, 10) + " 天观影堂特权加送",
		"特权期间每日额外 8 次广告直接领取奖励",
		"每档加送活动期间仅可领取一次",
	}
}

func (s *Service) privilegeDetails(threshold, days int64) []string {
	return []string{
		"1.每日8次跳过广告直接领取奖励次数",
		"2.每购买一次，持续时间加14天",
		"3.本角色活动期间内购买次数达到" + strconv.FormatInt(threshold, 10) + "次即可领取加送",
		"4.加送的天数直接累加到当前特权到期时间上（本次 " + strconv.FormatInt(days, 10) + " 天）",
	}
}

// ViewingPrivilegeReward 实现 get_viewing_privilege_reward。
func (s *Service) ViewingPrivilegeReward(ctx context.Context, accountID string, userID int64) (map[string]any, error) {
	_, st, err := s.loadRoleState(ctx, accountID, userID)
	if err != nil {
		return nil, err
	}
	now := s.nowTime()
	threshold := s.content.Privilege.Threshold
	if threshold <= 0 {
		threshold = 10
	}
	days := s.content.Privilege.Days
	if days <= 0 {
		days = 42
	}
	if st.Viewing.PrivilegeGot > 0 {
		return nil, failMessage(1, "已领取加送天数，领取失败")
	}
	if st.Viewing.BuyTimes < threshold {
		return nil, failMessage(1, "未达到领取条件，领取失败")
	}
	if st.Viewing.PrivilegeExpired <= now.Unix() {
		return nil, failMessage(1, "玩家未拥有观影堂特权，领取失败")
	}
	var expired int64
	if err := s.updateState(ctx, accountID, userID, func(st *state, _ *roledata.Role) error {
		expired = st.Viewing.PrivilegeExpired + days*86400
		st.Viewing.PrivilegeExpired = expired
		st.Viewing.PrivilegeGot = 1
		return nil
	}); err != nil {
		return nil, err
	}
	return map[string]any{
		"privilege_expired_time": expired,
		"status":                 2,
	}, nil
}

// CheckHasYashi 实现 check_has_yashi：雅士到期时间在 _shop.privilege 里。
func (s *Service) CheckHasYashi(ctx context.Context, accountID string, userID int64) (map[string]any, error) {
	role, _, err := s.loadRoleState(ctx, accountID, userID)
	if err != nil {
		return nil, err
	}
	expired := int64(0)
	if shop, ok := role.Doc["_shop"].(map[string]any); ok {
		if privilege, ok := shop["privilege"].(map[string]any); ok {
			if value, ok := numberToInt64(privilege["yashi_expired_time"]); ok {
				expired = value
			}
		}
	}
	if expired <= s.nowTime().Unix() {
		expired = 0
	}
	return map[string]any{"yashi": expired}, nil
}
