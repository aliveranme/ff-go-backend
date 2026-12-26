package tasksystem

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"aliveranme.io/ff-go-backend/internal/modules/economy"
	"aliveranme.io/ff-go-backend/internal/modules/roledata"
	"aliveranme.io/ff-go-backend/internal/modules/wallet"
)

// teacherRecordLimit 是官方 task_conf.find_record_limit。
const teacherRecordLimit = 15

// handleAddZhipaiRecord 实现 POST /api/v5/add_zhipai_task_record。
//
// 官方 PublishTask::addPublishTaskRecord 只收 hire_userid/my_lv, 从当日的
// 可指派列表里找该同门, 按其 reward (碎银或元宝) 扣费并生成 trans_id。
// 记录写入唯一 _tasksystem.zhipai.records, 同时镜像到被指派人角色档, 使
// get_zhipai_task_record / get_zhipai_task_reward 共用同一账本。
func (m *Module) handleAddZhipaiRecord(r *http.Request, params map[string]any) (map[string]any, error) {
	accountID, userID, err := m.user(r)
	if err != nil {
		return nil, err
	}
	hireText := textParam(params, "hire_userid")
	if hireText == "" {
		hireText = textParam(params, "userid")
	}
	if hireText == "" {
		return nil, fail(1, "valid param")
	}
	hireID, convErr := strconv.ParseInt(strings.TrimSpace(hireText), 10, 64)
	if convErr != nil || hireID <= 0 || hireID == userID {
		return nil, fail(1, "无效的指派角色")
	}
	myLv, _ := intParam(params, "my_lv")
	requestedID := strings.TrimSpace(textParam(params, "record_id"))

	now := m.now()
	day := businessDay(now)
	// 预检查: 候选、每日上限、元宝余额。
	previewRole, err := m.roles.Load(r.Context(), accountID, userID)
	if err != nil {
		return nil, err
	}
	preview := loadState(previewRole)
	if requestedID != "" {
		if existing := preview.Zhipai.Records[requestedID]; existing != nil &&
			existing.UserID == hireID && existing.FromUserID == userID {
			return map[string]any{"record_id": requestedID, "dataVer": m.nextDataVer()}, nil
		}
	}
	candidate, ok := findMenpaiCandidate(preview.Menpai, day, hireID)
	if !ok {
		return nil, fail(1, "当前指派列表已过期，请重新进入当前页面")
	}
	level := myLv
	if level <= 0 {
		level = previewRole.Int("lv")
	}
	if preview.Zhipai.Day == day && preview.Zhipai.PublishCount >= publishTimes(level) {
		return nil, fail(4, "已达今日指派上限")
	}
	if candidate.RewardNum <= 0 || (candidate.RewardKey != "money" && candidate.RewardKey != wallet.AccountCurrency) {
		return nil, fail(1, "wrong type")
	}
	if candidate.RewardKey == "money" && previewRole.Currency("money") < candidate.RewardNum {
		return nil, fail(1, "碎银不足")
	}
	// 元宝是账号级钱包, 无法与角色档共用同一 SQLite 事务; 先扣, 角色事务失败时退款。
	yuanbaoCharged := int64(0)
	if candidate.RewardKey == wallet.AccountCurrency {
		if _, err := m.economy.UpdateCurrencies(r.Context(), accountID, userID, "remove",
			[]economy.CurrencyDelta{{Currency: wallet.AccountCurrency, Amount: candidate.RewardNum}}, ""); err != nil {
			return nil, fail(1, "元宝不足")
		}
		yuanbaoCharged = candidate.RewardNum
	}
	refund := func() {
		if yuanbaoCharged <= 0 {
			return
		}
		if _, err := m.economy.GrantCurrencies(context.WithoutCancel(r.Context()), accountID, userID,
			[]economy.CurrencyDelta{{Currency: wallet.AccountCurrency, Amount: yuanbaoCharged}}); err != nil {
			m.log.Error("refunding zhipai yuanbao", "user", userID, "amount", yuanbaoCharged, "err", err)
		}
	}

	senderID := roledata.Identity{AccountID: accountID, UserID: userID}
	var peerIdentity *roledata.Identity
	if candidate.AccountID != "" {
		id := roledata.Identity{AccountID: candidate.AccountID, UserID: hireID}
		if id != senderID {
			peerIdentity = &id
		}
	}
	writers := []roledata.Identity{senderID}
	if peerIdentity != nil {
		writers = append(writers, *peerIdentity)
	}

	var recordID string
	err = m.roles.InTransaction(r.Context(), writers, func(tx *roledata.Transaction) error {
		sender, err := tx.Load(r.Context(), senderID)
		if err != nil {
			return err
		}
		st := loadState(sender)
		cand, ok := findMenpaiCandidate(st.Menpai, day, hireID)
		if !ok {
			return fail(1, "当前指派列表已过期，请重新进入当前页面")
		}
		level := myLv
		if level <= 0 {
			level = sender.Int("lv")
		}
		if st.Zhipai.Day != day {
			st.Zhipai.Day = day
			st.Zhipai.PublishCount = 0
			st.Zhipai.ClaimCount = 0
		}
		if st.Zhipai.PublishCount >= publishTimes(level) {
			return fail(4, "已达今日指派上限")
		}
		if st.Zhipai.Records == nil {
			st.Zhipai.Records = map[string]*zhipaiRecord{}
		}
		if requestedID != "" {
			if existing := st.Zhipai.Records[requestedID]; existing != nil {
				if existing.UserID == hireID && existing.FromUserID == userID {
					recordID = requestedID
					return nil // 幂等重发
				}
				return fail(1, "任务编号冲突")
			}
			recordID = requestedID
		} else {
			st.Zhipai.Seq++
			recordID = fmt.Sprintf("%d-%d", now.Unix(), st.Zhipai.Seq)
		}
		reward := map[string]int64{cand.RewardKey: cand.RewardNum}
		record := &zhipaiRecord{
			RewardID:     recordID,
			UserID:       hireID,
			Username:     cand.Username,
			TaskID:       cand.TaskID,
			TaskName:     cand.TaskName,
			FromUserID:   userID,
			FromUsername: roleDisplayName(sender, userID),
			Reward:       reward,
			IsDone:       true,
			IsGet:        false,
			UpdateTime:   now.Unix(),
			CreateTime:   now.Unix(),
		}
		if cand.RewardKey == "money" {
			if _, err := sender.SpendCurrency("money", cand.RewardNum); err != nil {
				return fail(1, "碎银不足")
			}
		}
		st.Zhipai.Records[recordID] = record
		if err := saveState(sender, st); err != nil {
			return err
		}
		if err := tx.Save(r.Context(), sender); err != nil {
			return err
		}
		// 镜像给被指派人, 让其在同一 _tasksystem.zhipai 账里能看到并领取奖励。
		if peerIdentity != nil {
			peer, peerErr := tx.Load(r.Context(), *peerIdentity)
			if peerErr == nil {
				peerState := loadState(peer)
				if peerState.Zhipai.Records == nil {
					peerState.Zhipai.Records = map[string]*zhipaiRecord{}
				}
				copied := *record
				copied.Reward = cloneReward(reward)
				peerState.Zhipai.Records[recordID] = &copied
				if err := saveState(peer, peerState); err != nil {
					return err
				}
				if err := tx.Save(r.Context(), peer); err != nil {
					return err
				}
			} else if !errors.Is(peerErr, roledata.ErrNotFound) {
				return peerErr
			}
		}
		// 更新 assigner 的当日指派计数与候选列表 (移除被指派人)。
		st.Menpai.Users = removeMenpaiUser(st.Menpai.Users, hireID)
		st.Zhipai.PublishCount++
		if err := saveState(sender, st); err != nil {
			return err
		}
		return tx.Save(r.Context(), sender)
	})
	if err != nil {
		refund()
		return nil, err
	}
	return map[string]any{"record_id": recordID, "dataVer": m.nextDataVer()}, nil
}

// handleGetZhipaiRecord 实现 GET /api/v5/get_zhipai_task_record。
//
// 官方 getTaskRecordByUserid: 返回今日 (05:00 起) 我方收到与我方发出的记录,
// 最多 15 条按更新时间倒序; 我方发出的记录 reward=[] 且 is_get=null,
// 我方收到的记录回真实 reward 与 is_get ("Y"/"N")。
func (m *Module) handleGetZhipaiRecord(r *http.Request, params map[string]any) (any, error) {
	accountID, userID, err := m.user(r)
	if err != nil {
		return nil, err
	}
	role, err := m.roles.Load(r.Context(), accountID, userID)
	if err != nil {
		return nil, err
	}
	st := loadState(role)
	now := m.now()
	start := businessStart(now).Unix()
	end := now.Unix()
	rows := make([]*zhipaiRecord, 0, len(st.Zhipai.Records))
	for _, record := range st.Zhipai.Records {
		if record == nil || !record.IsDone {
			continue
		}
		if record.UpdateTime < start || record.UpdateTime > end {
			continue
		}
		if record.UserID != userID && record.FromUserID != userID {
			continue
		}
		rows = append(rows, record)
	}
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].UpdateTime != rows[j].UpdateTime {
			return rows[i].UpdateTime > rows[j].UpdateTime
		}
		return rows[i].RewardID > rows[j].RewardID
	})
	if len(rows) > teacherRecordLimit {
		rows = rows[:teacherRecordLimit]
	}
	out := make([]any, 0, len(rows))
	for _, record := range rows {
		own := record.UserID == userID
		var reward any = []any{}
		var isGet any
		if own {
			reward = map[string]any{}
			if record.Reward != nil {
				reward = cloneReward(record.Reward)
			}
			if record.IsGet {
				isGet = "Y"
			} else {
				isGet = "N"
			}
		}
		out = append(out, map[string]any{
			"reward_id":     record.RewardID,
			"record_id":     record.RewardID,
			"userid":        strconv.FormatInt(record.UserID, 10),
			"username":      record.Username,
			"task_name":     record.TaskName,
			"task_id":       record.TaskID,
			"from_userid":   strconv.FormatInt(record.FromUserID, 10),
			"from_username": record.FromUsername,
			"reward":        reward,
			"is_get":        isGet,
			"update_time":   time.Unix(record.UpdateTime, 0).Format("2006-01-02 15:04:05"),
		})
	}
	return out, nil
}

// findMenpaiCandidate 从当日的可指派列表里按 userid 找到候选。
func findMenpaiCandidate(menpai menpaiState, day string, hireID int64) (menpaiUser, bool) {
	if menpai.Day != day {
		return menpaiUser{}, false
	}
	for _, candidate := range menpai.Users {
		if candidate.UserID == hireID {
			return candidate, true
		}
	}
	return menpaiUser{}, false
}

func removeMenpaiUser(users []menpaiUser, hireID int64) []menpaiUser {
	out := make([]menpaiUser, 0, len(users))
	for _, user := range users {
		if user.UserID == hireID {
			continue
		}
		out = append(out, user)
	}
	return out
}

func cloneReward(source map[string]int64) map[string]int64 {
	out := make(map[string]int64, len(source))
	for key, value := range source {
		out[key] = value
	}
	return out
}

func roleDisplayName(role *roledata.Role, userID int64) string {
	if role != nil {
		if name := strings.TrimSpace(role.String("name")); name != "" {
			return name
		}
	}
	return "侠客" + strconv.FormatInt(userID, 10)
}
