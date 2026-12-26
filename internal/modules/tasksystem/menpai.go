package tasksystem

import (
	"context"
	"fmt"
	"math"
	"net/http"

	"aliveranme.io/ff-go-backend/internal/modules/economy"
	"aliveranme.io/ff-go-backend/internal/modules/roledata"
	"aliveranme.io/ff-go-backend/internal/modules/wallet"
)

// menpaiTaskConf 是官方 task_conf.task_level: 品级 → 碎银/元宝基础值与基础耗时。
var menpaiTaskConf = map[int64]struct {
	money   int64
	yuanbao int64
	spend   int64
}{
	1: {money: 1000, yuanbao: 5, spend: 5},
	2: {money: 1500, yuanbao: 5, spend: 6},
	3: {money: 2000, yuanbao: 5, spend: 8},
	4: {money: 3000, yuanbao: 10, spend: 10},
}

// 官方 task_conf 的随机效率档。
var menpaiSpendEff = []float64{0.1, 0.2, 0.5}

// menpaiRequest 是一次指派列表请求的落库部分。
type menpaiRequest struct {
	Menpai    string
	TaskLevel int64
	TaskName  string
	TaskID    string
}

// handleSameMenpaiList 实现 POST /api/v5/get_same_menpai_user_list。
func (m *Module) handleSameMenpaiList(r *http.Request, params map[string]any) (map[string]any, error) {
	accountID, userID, err := m.user(r)
	if err != nil {
		return nil, err
	}
	kind, ok := intParam(params, "type")
	if !ok {
		return nil, fail(1, "valid param")
	}
	menpai := textParam(params, "menpai")
	if menpai == "" {
		menpai = "youxia"
	}
	taskLevel, levelOK := intParam(params, "task_level")
	taskName := textParam(params, "task_name")
	taskID := textParam(params, "task_id")
	if !levelOK || taskName == "" || taskID == "" {
		return nil, fail(1, "valid param")
	}
	req := menpaiRequest{Menpai: menpai, TaskLevel: taskLevel, TaskName: taskName, TaskID: taskID}
	switch kind {
	case 0:
		return m.sameMenpaiList(r.Context(), accountID, userID, req)
	case 1:
		return m.refreshSameMenpaiList(r.Context(), accountID, userID, req)
	default:
		return nil, fail(2, "wrong request type")
	}
}

// sameMenpaiList 返回当日可指派列表 (官方 type=0)。
func (m *Module) sameMenpaiList(ctx context.Context, accountID string, userID int64, req menpaiRequest) (map[string]any, error) {
	now := m.now()
	day := businessDay(now)
	var users []menpaiUser
	var refreshCount int64
	err := m.roles.Update(ctx, accountID, userID, func(role *roledata.Role) error {
		st := loadState(role)
		if st.Menpai.Day != day {
			st.Menpai.Day = day
			st.Menpai.RefreshCount = 0
			st.Menpai.Users = nil
		}
		peers, err := m.peers.SameMenpai(ctx, req.Menpai, userID, 500)
		if err != nil {
			return err
		}
		switch {
		case len(st.Menpai.Users) == 0:
			st.Menpai.Users = m.rollMenpaiUsers(peers, userID, req, day, st.Menpai.RefreshCount)
		case menpaiStale(st.Menpai.Users, req):
			st.Menpai.Users = m.rerollMenpaiRewards(st.Menpai.Users, req, day, st.Menpai.RefreshCount)
		}
		users = cloneMenpaiUsers(st.Menpai.Users)
		refreshCount = st.Menpai.RefreshCount
		return saveState(role, st)
	})
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"user_list":    menpaiRows(users),
		"yuanbao":      refreshYuanbaoCost(refreshCount + 1),
		"refreshCount": refreshCount,
	}, nil
}

// refreshSameMenpaiList 刷新当日可指派列表 (官方 type=1)。
func (m *Module) refreshSameMenpaiList(ctx context.Context, accountID string, userID int64, req menpaiRequest) (map[string]any, error) {
	now := m.now()
	peers, err := m.peers.SameMenpai(ctx, req.Menpai, userID, 500)
	if err != nil {
		return nil, err
	}
	// 官方 TaskController: 同门不足 5 人时提示无法刷新 (列表本身最多 3 人)。
	if len(peers) <= 4 {
		return nil, fail(1, "目前没有同门玩家可供指派，无法刷新")
	}
	day := businessDay(now)

	var refreshCount int64
	err = m.roles.Update(ctx, accountID, userID, func(role *roledata.Role) error {
		st := loadState(role)
		if st.Menpai.Day != day {
			st.Menpai.Day = day
			st.Menpai.RefreshCount = 0
			st.Menpai.Users = nil
		}
		refreshCount = st.Menpai.RefreshCount
		return nil
	})
	if err != nil {
		return nil, err
	}
	cost := refreshYuanbaoCost(refreshCount + 1)
	if cost > 0 {
		if _, err := m.economy.UpdateCurrencies(ctx, accountID, userID, "remove",
			[]economy.CurrencyDelta{{Currency: wallet.AccountCurrency, Amount: cost}}, ""); err != nil {
			return nil, fail(1, "元宝不足")
		}
	}

	var users []menpaiUser
	err = m.roles.Update(ctx, accountID, userID, func(role *roledata.Role) error {
		st := loadState(role)
		if st.Menpai.Day != day {
			st.Menpai.Day = day
			st.Menpai.RefreshCount = 0
			st.Menpai.Users = nil
		}
		st.Menpai.RefreshCount++
		st.Menpai.Users = m.rollMenpaiUsers(peers, userID, req, day, st.Menpai.RefreshCount)
		users = cloneMenpaiUsers(st.Menpai.Users)
		return saveState(role, st)
	})
	if err != nil {
		if cost > 0 {
			m.refundYuanbao(ctx, accountID, userID, cost)
		}
		return nil, err
	}
	return map[string]any{
		"user_list":    menpaiRows(users),
		"yuanbao":      refreshYuanbaoCost(refreshCount + 2),
		"refreshCount": refreshCount + 1,
	}, nil
}

// refreshYuanbaoCost 是官方第 N 次刷新价格: N<3 免费, 之后每次 +10, 上限 100。
func refreshYuanbaoCost(n int64) int64 {
	if n < 3 {
		return 0
	}
	cost := (n - 3) * 10
	if cost > 100 {
		return 100
	}
	return cost
}

// rollMenpaiUsers 生成最多 3 名同门, 并计算奖励与耗时。
func (m *Module) rollMenpaiUsers(peers []Peer, userID int64, req menpaiRequest, day string, refresh int64) []menpaiUser {
	out := make([]menpaiUser, 0, 3)
	if len(peers) == 0 {
		return out
	}
	order := make([]int, len(peers))
	for i := range order {
		order[i] = i
	}
	seed := fmt.Sprintf("%d|%s|%s|%d|%s|%d", userID, req.Menpai, day, refresh, req.TaskID, req.TaskLevel)
	rng := newDetRNG(seed)
	for i := len(order) - 1; i > 0; i-- {
		j := rng.intN(i + 1)
		order[i], order[j] = order[j], order[i]
	}
	for _, index := range order {
		if len(out) >= 3 {
			break
		}
		peer := peers[index]
		if peer.UserID == userID {
			continue
		}
		row, ok := m.menpaiReward(peer, req, day, refresh)
		if !ok {
			continue
		}
		out = append(out, row)
	}
	return out
}

// rerollMenpaiRewards 在任务品级/任务名变化后重算每个人的奖励与耗时
// (官方 updateUserListByTaskLevel 保留名单, 只换任务参数)。
func (m *Module) rerollMenpaiRewards(users []menpaiUser, req menpaiRequest, day string, refresh int64) []menpaiUser {
	out := make([]menpaiUser, 0, len(users))
	for _, old := range users {
		peer := Peer{
			UserID:      old.UserID,
			AccountID:   old.AccountID,
			Name:        old.Username,
			FamilyLevel: old.DSC,
			Level:       old.Level,
			Menpai:      old.FamilyName,
		}
		row, ok := m.menpaiReward(peer, req, day, refresh)
		if !ok {
			continue
		}
		out = append(out, row)
	}
	return out
}

// menpaiReward 按官方 generateTaskRewardAndSpendTime 计算一条可指派玩家。
func (m *Module) menpaiReward(peer Peer, req menpaiRequest, day string, refresh int64) (menpaiUser, bool) {
	conf, ok := menpaiTaskConf[req.TaskLevel]
	if !ok {
		return menpaiUser{}, false
	}
	if peer.Level <= 0 {
		peer.Level = 1
	}
	seed := fmt.Sprintf("%d|%s|%d|%s|%d", peer.UserID, req.Menpai, req.TaskLevel, day, refresh)
	rng := newDetRNG(seed)
	resource := "money"
	if rng.intN(2) == 1 {
		resource = "yuanbao"
	}
	eff := menpaiSpendEff[rng.intN(len(menpaiSpendEff))]
	if resource == "yuanbao" {
		eff = 0.5
	}
	base := conf.money
	if resource == "yuanbao" {
		base = conf.yuanbao
	}
	amount := int64(math.Floor(float64(base) * (float64(peer.Level)/1000 + 1)))
	if amount <= 0 {
		amount = 1
	}
	return menpaiUser{
		UserID:     peer.UserID,
		AccountID:  peer.AccountID,
		Username:   peer.Name,
		DSC:        peer.FamilyLevel,
		Level:      peer.Level,
		RewardKey:  resource,
		RewardNum:  amount,
		SpendTime:  float64(conf.spend) * (1 - eff),
		TaskLevel:  req.TaskLevel,
		TaskName:   req.TaskName,
		TaskID:     req.TaskID,
		FamilyName: peer.Menpai,
	}, true
}

// menpaiStale 判断缓存列表是否还对应本次任务参数。
func menpaiStale(users []menpaiUser, req menpaiRequest) bool {
	if len(users) == 0 {
		return true
	}
	for _, user := range users {
		if user.TaskLevel != req.TaskLevel || user.TaskID != req.TaskID {
			return true
		}
	}
	return false
}

// menpaiRows 生成官方 user_list 行。
func menpaiRows(users []menpaiUser) []any {
	rows := make([]any, 0, len(users))
	for _, user := range users {
		rows = append(rows, map[string]any{
			"userid":     user.UserID,
			"username":   user.Username,
			"dsc":        user.DSC,
			"lv":         user.Level,
			"reward":     map[string]any{user.RewardKey: user.RewardNum},
			"spend_time": user.SpendTime,
			"task_level": user.TaskLevel,
			"task_name":  user.TaskName,
			"task_id":    user.TaskID,
		})
	}
	return rows
}

func cloneMenpaiUsers(users []menpaiUser) []menpaiUser {
	out := make([]menpaiUser, len(users))
	copy(out, users)
	return out
}

// publishTimes 复刻官方 task_conf.publish_times: 角色等级 → 每日指派次数。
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
