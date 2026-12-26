package social

import (
	"context"
	"errors"
	"strconv"
	"strings"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
	"aliveranme.io/ff-go-backend/internal/modules/wallet"
)

// 师门建设的启动资源: 本服没有账号存档迁移, 首次触碰某角色时给一笔启动值。
//
// 出处 (与 Python teacher_build 的 START_* 一致, 不是凭空造):
//   - gbpoint 71950 对应官方 sectLevel 最高 10 级师门昌盛度门槛; diligent 10;
//   - 建材 360/种 = sectBuildInfo 1 级储宝库说明的"建筑材料储存上限到360个"(6 种 × 60);
//   - sgbpoint 60 让 sectBuildInfo 里门槛最低的几个名位 (恩义祠 12 / 叙功堂 15 …) 现在即可升。
const (
	startGBPoint          int64 = 71950
	startSGBPoint         int64 = 60
	startRenownLimit      int64 = 100
	startDiligent         int64 = 10
	startDiligentLimit    int64 = 100
	startBMaterial        int64 = 360
	speedUpSecondsPerCost int64 = 300
	// donateDailyLimit 是官方 SectBuilding::DAILY_DONATE_LIMIT (daydonate 效果未随
	// 快照导出, 按基础值 3 显示)。
	donateDailyLimit int64 = 3
)

// teacherCurrencies 是住在钱包的"师门属性" (Role.lua:getCHAttrName 的键)。
// diligent / featscount 不是币种, 留在角色档的 _teacherBuild 里。
var teacherCurrencies = []string{
	"gbpoint", "sgbpoint", "reputation", "renown", "donate",
	"bmaterials1", "bmaterials2", "bmaterials3",
	"bmaterials4", "bmaterials5", "bmaterials6",
}

// prepareTeacher 建档 / 补齐建筑 / 跨天重置 (幂等)。
func (s *Service) prepareTeacher(ctx context.Context, accountID string, userID int64, st *teacherState, familyID string) error {
	if familyID == "" {
		familyID = "1"
	}
	if !st.Seeded {
		st.Seeded = true
		st.Diligent = startDiligent
		st.DiligentLimit = startDiligentLimit
		st.RenownLimit = startRenownLimit
		for _, currency := range teacherCurrencies {
			amount := startBMaterial
			switch currency {
			case "gbpoint":
				amount = startGBPoint
			case "sgbpoint":
				amount = startSGBPoint
			case "reputation", "renown", "donate":
				continue
			}
			if err := s.credit(ctx, idKey("teacherbuild", "seed", familyID), accountID, userID, currency, amount, "teacherbuild seed"); err != nil {
				return err
			}
		}
	}
	for _, id := range s.content.buildingIDs {
		if _, ok := st.Builds[id]; !ok {
			st.Builds[id] = &buildState{}
		}
	}
	// 单机师门建设默认满级：首次进入师门时把全部建筑置为最高名位并补满
	// 对应修筑度，让客户端按官方 sectBuildEffect 计算满级建筑效果。
	if !st.DefaultMaxApplied {
		for _, id := range s.content.buildingIDs {
			build := st.Builds[id]
			if build == nil {
				build = &buildState{}
				st.Builds[id] = build
			}
			building, ok := s.content.building(id)
			if !ok || len(building.Levels) == 0 {
				continue
			}
			top := building.Levels[len(building.Levels)-1]
			build.Lv = top.Level
			build.Exp = top.MaxExp
			build.State = 0
			build.TargetLv = 0
			build.NeedExp = 0
		}
		st.DefaultMaxApplied = true
	}
	// 老存档可能已有 Seeded/DefaultMaxApplied 标记但 gbpoint 仍是旧启动值；
	// 这里把师门昌盛度补到官方最高师门等级门槛，保证默认满级师门在所有存档生效。
	if balances, err := s.teacherBalances(ctx, accountID, userID); err != nil {
		return err
	} else if balances["gbpoint"] < startGBPoint {
		if err := s.credit(ctx, idKey("teacherbuild", "sectlevel", familyID), accountID, userID, "gbpoint", startGBPoint-balances["gbpoint"], "teacherbuild default max sect level"); err != nil {
			return err
		}
	}
	if st.DiligentLimit <= 0 {
		st.DiligentLimit = startDiligentLimit
	}
	if st.RenownLimit <= 0 {
		st.RenownLimit = startRenownLimit
	}
	today := s.day()
	if st.Day != today {
		st.Day = today
		st.TaskNumDay = 0
		st.DonateNumDay = 0
	}
	st.FamilyID = familyID
	return nil
}

// teacherBalances 读师门属性余额 (钱包快照, 缺省 0)。
//
// 返回整张快照而不是 teacherCurrencies 子集: 捐献条件里还有 amartial/dmartial/bmartial
// 这类官方语汇, 按快照取值才不会把"已到账的建材"当成 0。
func (s *Service) teacherBalances(ctx context.Context, accountID string, userID int64) (map[string]int64, error) {
	snapshot, err := s.ledger.Snapshot(ctx, accountID, roleBucket(userID))
	if err != nil {
		return nil, err
	}
	if snapshot == nil {
		snapshot = map[string]int64{}
	}
	return snapshot, nil
}

// buildLevels 返回各建筑当前名位等级 (taskul 效果按名位计算)。
func (s *Service) buildLevels(st *teacherState) map[string]int64 {
	levels := make(map[string]int64, len(st.Builds))
	for id, build := range st.Builds {
		if build != nil {
			levels[id] = build.Lv
		}
	}
	return levels
}

// taskLimit 是当日师门日常次数上限 (勤务阁 taskul 效果)。
func (s *Service) taskLimit(st *teacherState) int64 {
	return s.content.taskUpperLimit(s.buildLevels(st))
}

// buildViews 是 get_teacherBuild_list 的元素 (TeacherBuildSystem.lua:25-32 的注释即契约)。
func (s *Service) buildViews(st *teacherState) []any {
	rows := make([]any, 0, len(s.content.buildingIDs))
	for _, id := range s.content.buildingIDs {
		build := st.Builds[id]
		if build == nil {
			build = &buildState{}
		}
		rows = append(rows, map[string]any{
			"buildTypeId":     id,
			"buildTeacherExp": build.Exp,
			"buildLv":         build.Lv,
			"state":           build.State,
		})
	}
	return rows
}

// teacherInfo 组装 get_teacherBuild_info 的应答 (TeacherBuildSystem:__initData:96-122)。
func (s *Service) teacherInfo(st *teacherState, balances map[string]int64) map[string]any {
	guaji := map[string]any{}
	if st.Task != nil {
		guaji = map[string]any{
			"taskId":      st.Task.TaskID,
			"startTime":   st.Task.StartTime,
			"speedUpTime": st.Task.SpeedUpTime,
		}
	}
	info := map[string]any{
		"gbpoint":       balances["gbpoint"],
		"sgbpoint":      balances["sgbpoint"],
		"reputation":    balances["reputation"],
		"renown":        balances["renown"],
		"renownLimit":   st.RenownLimit,
		"diligent":      st.Diligent,
		"diligentLimit": st.DiligentLimit,
		"donate":        balances["donate"],
		"featscount":    st.Featscount,
		"taskNumDay":    st.TaskNumDay,
		"taskNumLimit":  s.taskLimit(st),
		"guajiInfo":     guaji,
		"familyStates":  []any{},
		// sectLevel 是面板的师门等级投影 (sectLevel.lua 门槛), 客户端按 gbpoint 也会自算;
		// 这里给服务端口径, 多出来的字段不影响既有回调。
		"sectLevel": s.content.sectLevelFor(balances["gbpoint"]),
	}
	for _, currency := range teacherCurrencies {
		if strings.HasPrefix(currency, "bmaterials") {
			info[currency] = balances[currency]
		}
	}
	return info
}

// TeacherInfo 实现 get_teacherBuild_info。
func (s *Service) TeacherInfo(ctx context.Context, accountID string, userID int64, familyID string) (map[string]any, error) {
	var data map[string]any
	if err := s.mutateTeacher(ctx, accountID, userID, func(_ *roledata.Role, st *teacherState) error {
		if err := s.prepareTeacher(ctx, accountID, userID, st, familyID); err != nil {
			return err
		}
		balances, err := s.teacherBalances(ctx, accountID, userID)
		if err != nil {
			return err
		}
		data = s.teacherInfo(st, balances)
		return nil
	}); err != nil {
		return nil, err
	}
	return data, nil
}

// TeacherList 实现 get_teacherBuild_list: 应答必须是裸数组 (Presenter 用 ipairs)。
func (s *Service) TeacherList(ctx context.Context, accountID string, userID int64, familyID string) ([]any, error) {
	var rows []any
	if err := s.mutateTeacher(ctx, accountID, userID, func(_ *roledata.Role, st *teacherState) error {
		if err := s.prepareTeacher(ctx, accountID, userID, st, familyID); err != nil {
			return err
		}
		rows = s.buildViews(st)
		return nil
	}); err != nil {
		return nil, err
	}
	return rows, nil
}

// TeacherDonateInfo 实现 get_teacherBuild_donateInfo (donateNum/donateMax/donateList)。
func (s *Service) TeacherDonateInfo(ctx context.Context, accountID string, userID int64, familyID, buildTypeID string) (map[string]any, error) {
	var data map[string]any
	if err := s.mutateTeacher(ctx, accountID, userID, func(_ *roledata.Role, st *teacherState) error {
		if err := s.prepareTeacher(ctx, accountID, userID, st, familyID); err != nil {
			return err
		}
		build, ok := s.content.building(buildTypeID)
		if !ok {
			return fail("建筑不存在（buildTypeId=%s）", buildTypeID)
		}
		state := st.Builds[buildTypeID]
		if state == nil {
			state = &buildState{}
		}
		allowed := map[string]struct{}{}
		level := levelByExp(build.Levels, state.Exp)
		if entry, ok := entryByLevel(build.Levels, level); ok {
			for _, id := range entry.DonateIDs {
				allowed[id] = struct{}{}
			}
		}
		rows := []any{}
		for _, id := range s.content.donationIDs() {
			if len(allowed) > 0 {
				if _, ok := allowed[id]; !ok {
					continue
				}
			}
			// 官方 getBuildingDonateInfo 对已列出的档位给 state=1 (未解锁才 0);
			// 快照未携带 unlockcondition, 列出的档位即可捐献。
			rows = append(rows, map[string]any{"donateId": id, "state": 1})
		}
		data = map[string]any{
			"buildTeacherExp": state.Exp,
			"donateNum":       st.DonateNumDay,
			"donateNumDay":    st.DonateNumDay,
			"donateMax":       donateDailyLimit,
			"donateList":      rows,
		}
		return nil
	}); err != nil {
		return nil, err
	}
	return data, nil
}

// TeacherTasks 实现 get_teacherBuild_tasks。
func (s *Service) TeacherTasks(ctx context.Context, accountID string, userID int64, familyID string) (map[string]any, error) {
	var data map[string]any
	if err := s.mutateTeacher(ctx, accountID, userID, func(_ *roledata.Role, st *teacherState) error {
		if err := s.prepareTeacher(ctx, accountID, userID, st, familyID); err != nil {
			return err
		}
		flags := map[string]struct{}{}
		for _, flag := range st.Flags {
			flags[flag] = struct{}{}
		}
		balances, err := s.teacherBalances(ctx, accountID, userID)
		if err != nil {
			return err
		}
		rows := []any{}
		for _, id := range s.content.taskIDs {
			task, ok := s.content.task(id)
			if !ok {
				continue
			}
			// 官方 getSectTasks: sign 不满足直接剔除 (continue), 不返回 state=0。
			if len(task.Sign) > 0 {
				signed := true
				for _, sign := range task.Sign {
					if _, ok := flags[sign]; !ok {
						signed = false
						break
					}
				}
				if !signed {
					continue
				}
			}
			state := int64(1)
			for _, condition := range task.Unlock {
				if balances[condition.Currency] < condition.Amount {
					state = 0
					break
				}
			}
			rows = append(rows, map[string]any{"taskId": id, "state": state, "cdTime": 0})
		}
		data = map[string]any{
			"taskNumDay":   st.TaskNumDay,
			"taskNumLimit": s.taskLimit(st),
			"list":         rows,
		}
		return nil
	}); err != nil {
		return nil, err
	}
	return data, nil
}

// TeacherFlag 实现 updata_teacherBuild_flag (官方 SectTask::updataSectFlag)。
func (s *Service) TeacherFlag(ctx context.Context, accountID string, userID int64, familyID string, add, remove []string) (map[string]any, error) {
	if familyID == "youxia" || familyID == "seclusion" {
		return nil, fail("参数异常")
	}
	var flags []string
	if err := s.mutateTeacher(ctx, accountID, userID, func(_ *roledata.Role, st *teacherState) error {
		if err := s.prepareTeacher(ctx, accountID, userID, st, familyID); err != nil {
			return err
		}
		current := make([]string, 0, len(st.Flags)+len(add))
		current = append(current, st.Flags...)
		for _, flag := range add {
			if !containsString(current, flag) {
				current = append(current, flag)
			}
		}
		if len(remove) > 0 {
			kept := current[:0]
			for _, flag := range current {
				if !containsString(remove, flag) {
					kept = append(kept, flag)
				}
			}
			current = kept
		}
		st.Flags = current
		flags = current
		return nil
	}); err != nil {
		return nil, err
	}
	return map[string]any{"flags": flags}, nil
}

// TeacherBuild 实现 build_teacherBuild: 记兴建, 其它建筑的施工状态清回 None(0)。
func (s *Service) TeacherBuild(ctx context.Context, accountID string, userID int64, familyID, buildTypeID string) (map[string]any, error) {
	var data map[string]any
	if err := s.mutateTeacher(ctx, accountID, userID, func(_ *roledata.Role, st *teacherState) error {
		if err := s.prepareTeacher(ctx, accountID, userID, st, familyID); err != nil {
			return err
		}
		build, ok := s.content.building(buildTypeID)
		if !ok {
			return fail("建筑不存在（buildTypeId=%s）", buildTypeID)
		}
		state := st.Builds[buildTypeID]
		if state == nil {
			state = &buildState{}
			st.Builds[buildTypeID] = state
		}
		need, ok := nextNeedExp(build.Levels, state.Exp)
		if !ok {
			return fail("该建筑已达到最高等级")
		}
		for _, other := range st.Builds {
			if other != nil {
				other.State = 0
			}
		}
		now := s.now().Unix()
		state.State = 1
		state.StartTime = now
		state.TargetLv = levelByExp(build.Levels, state.Exp) + 1
		state.NeedExp = need
		data = map[string]any{
			"buildTypeId":     buildTypeID,
			"state":           state.State,
			"buildTeacherExp": state.Exp,
			"buildLv":         state.Lv,
			"buildStartTime":  now,
			"needExp":         need,
			"msg":             "开始兴建" + build.Name,
		}
		return nil
	}); err != nil {
		return nil, err
	}
	return data, nil
}

// TeacherDonate 实现 donate_teacherBuild: 扣建材 → 加修筑度/资历/佳绩。
func (s *Service) TeacherDonate(ctx context.Context, accountID string, userID int64, familyID, buildTypeID, donateID string, currencyVersion int64) (map[string]any, error) {
	var data map[string]any
	if err := s.mutateTeacher(ctx, accountID, userID, func(_ *roledata.Role, st *teacherState) error {
		if err := s.prepareTeacher(ctx, accountID, userID, st, familyID); err != nil {
			return err
		}
		build, ok := s.content.building(buildTypeID)
		if !ok {
			return fail("建筑不存在（buildTypeId=%s）", buildTypeID)
		}
		donation, ok := s.content.donation(donateID)
		if !ok {
			return fail("捐献档位不存在（donateId=%s）", donateID)
		}
		state := st.Builds[buildTypeID]
		if state == nil {
			state = &buildState{}
			st.Builds[buildTypeID] = state
		}
		if _, ok := nextNeedExp(build.Levels, state.Exp); !ok {
			return failData(4, map[string]any{
				"buildTeacherExp": state.Exp,
				"buildLv":         state.Lv,
				"state":           state.State,
			}, "该建筑已达到最高等级")
		}
		balances, err := s.teacherBalances(ctx, accountID, userID)
		if err != nil {
			return err
		}
		var lack []string
		for _, condition := range donation.Conditions {
			currency := condition.Currency
			amount := condition.Amount
			if currency == "" || amount <= 0 {
				continue
			}
			if balances[currency] < amount {
				lack = append(lack, currencyLabel(currency)+" 需"+strconv.FormatInt(amount, 10))
			}
		}
		if len(lack) > 0 {
			return fail("建筑材料不足：%s", strings.Join(lack, "、"))
		}
		// 修筑度先记账在键里, 让"同一档位同一修筑度"的重复请求得到同一幂等键。
		expBefore := state.Exp
		for _, condition := range donation.Conditions {
			currency := condition.Currency
			amount := condition.Amount
			if currency == "" || amount <= 0 {
				continue
			}
			if err := s.debit(ctx, idKey("tb", "donate", familyID, buildTypeID, donateID, expBefore), accountID, userID, currency, amount, "teacherbuild donate"); err != nil {
				return err
			}
		}
		if err := s.credit(ctx, idKey("tb", "donate", "renown", familyID, buildTypeID, donateID, expBefore), accountID, userID, "renown", donation.Renown, "teacherbuild donate"); err != nil {
			return err
		}
		if err := s.credit(ctx, idKey("tb", "donate", "gain", familyID, buildTypeID, donateID, expBefore), accountID, userID, "donate", donation.Donate, "teacherbuild donate"); err != nil {
			return err
		}
		state.Exp = expBefore + donation.UpResources
		if state.State == 1 && state.NeedExp > 0 && state.Exp >= state.NeedExp {
			state.State = 0
			state.TargetLv = 0
			state.NeedExp = 0
		}
		st.DonateNumDay++
		fresh, err := s.teacherBalances(ctx, accountID, userID)
		if err != nil {
			return err
		}
		data = map[string]any{
			"renown":          fresh["renown"],
			"donate":          fresh["donate"],
			"buildTeacherExp": state.Exp,
			"buildLv":         state.Lv,
			"state":           state.State,
			"sgbpoint":        fresh["sgbpoint"],
			"currencyVersion": currencyVersion,
			"reward": map[string]any{
				"upresources": donation.UpResources,
				"addRenown":   donation.Renown,
				"addDonate":   donation.Donate,
			},
			"msg":       donation.TitleText + "：修筑度+" + strconv.FormatInt(donation.UpResources, 10),
			"donateNum": st.DonateNumDay,
			"donateMax": donateDailyLimit,
		}
		return nil
	}); err != nil {
		return nil, err
	}
	return data, nil
}

// TeacherUpgrade 实现 upgrade_teacherBuild: 消耗资历升名位, 受建筑等级/昌盛度门槛约束。
func (s *Service) TeacherUpgrade(ctx context.Context, accountID string, userID int64, familyID, buildTypeID string) (map[string]any, error) {
	var data map[string]any
	if err := s.mutateTeacher(ctx, accountID, userID, func(_ *roledata.Role, st *teacherState) error {
		if err := s.prepareTeacher(ctx, accountID, userID, st, familyID); err != nil {
			return err
		}
		build, ok := s.content.building(buildTypeID)
		if !ok {
			return fail("建筑不存在（buildTypeId=%s）", buildTypeID)
		}
		state := st.Builds[buildTypeID]
		if state == nil {
			state = &buildState{}
			st.Builds[buildTypeID] = state
		}
		expLevel := levelByExp(build.Levels, state.Exp)
		next, ok := entryByLevel(build.Levels, state.Lv+1)
		if !ok {
			return fail("当前名位等级已是最高级")
		}
		if state.Lv+1 > expLevel {
			return fail("建筑等级不足（建筑%d级，需%d级才能开放该名位）", expLevel, state.Lv+1)
		}
		balances, err := s.teacherBalances(ctx, accountID, userID)
		if err != nil {
			return err
		}
		if balances["sgbpoint"] < next.Sgbpoint {
			return fail("贡献昌盛度不足（需%d，现有%d）", next.Sgbpoint, balances["sgbpoint"])
		}
		if balances["renown"] < next.Cescalation {
			return fail("资历不足（需%d，现有%d）", next.Cescalation, balances["renown"])
		}
		if err := s.debit(ctx, idKey("tb", "upgrade", familyID, buildTypeID, state.Lv), accountID, userID, "renown", next.Cescalation, "teacherbuild upgrade"); err != nil {
			return err
		}
		state.Lv++
		fresh, err := s.teacherBalances(ctx, accountID, userID)
		if err != nil {
			return err
		}
		data = map[string]any{
			"buildLv":         state.Lv,
			"renown":          fresh["renown"],
			"cost":            next.Cescalation,
			"buildTypeId":     buildTypeID,
			"buildTeacherExp": state.Exp,
			"sgbpoint":        fresh["sgbpoint"],
			"msg":             "名位升级成功",
		}
		return nil
	}); err != nil {
		return nil, err
	}
	return data, nil
}

// TeacherStart 实现 start_teacherBuild_task。
func (s *Service) TeacherStart(ctx context.Context, accountID string, userID int64, familyID, taskID string) (map[string]any, error) {
	var data map[string]any
	if err := s.mutateTeacher(ctx, accountID, userID, func(_ *roledata.Role, st *teacherState) error {
		if err := s.prepareTeacher(ctx, accountID, userID, st, familyID); err != nil {
			return err
		}
		task, ok := s.content.task(taskID)
		if !ok {
			return fail("任务不存在（taskId=%s）", taskID)
		}
		if st.Task != nil && st.Task.TaskID != "" {
			return fail("已有进行中的师门日常")
		}
		limit := s.taskLimit(st)
		if st.TaskNumDay >= limit {
			return fail("本日师门日常已完成上限（%d/%d）", st.TaskNumDay, limit)
		}
		now := s.now().Unix()
		end := now + task.Hours*3600
		st.Task = &teacherTask{
			TaskID: taskID, StartTime: now, EndTime: end,
			Name: task.Name, Type: task.Type,
		}
		data = map[string]any{
			"startTime": now, "endTime": end, "taskId": taskID,
			"speedUpTime": 0, "taskNumDay": st.TaskNumDay, "taskNumLimit": limit,
		}
		return nil
	}); err != nil {
		return nil, err
	}
	return data, nil
}

// TeacherFinish 实现 finish_teacherBuild_task: 结算 tasks.lua 的 awards 并清空挂机。
func (s *Service) TeacherFinish(ctx context.Context, accountID string, userID int64, familyID string) (map[string]any, error) {
	var data map[string]any
	if err := s.mutateTeacher(ctx, accountID, userID, func(_ *roledata.Role, st *teacherState) error {
		if err := s.prepareTeacher(ctx, accountID, userID, st, familyID); err != nil {
			return err
		}
		task := st.Task
		if task == nil || task.TaskID == "" {
			return fail("没有进行中的师门日常")
		}
		now := s.now().Unix()
		if now+5 < task.EndTime {
			left := task.EndTime - now
			return fail("师门日常尚未完成（还剩%d分%d秒）", left/60, left%60)
		}
		config, ok := s.content.task(task.TaskID)
		if !ok {
			return fail("任务不存在（taskId=%s）", task.TaskID)
		}
		rewards := make([]any, 0, len(config.Awards))
		for _, award := range config.Awards {
			currency := award.Currency
			amount := award.Amount
			if currency == "" || amount <= 0 {
				continue
			}
			rewards = append(rewards, []any{currency, strconv.FormatInt(amount, 10)})
			if err := s.applyAward(ctx, accountID, userID, st, familyID, task, currency, amount); err != nil {
				return err
			}
		}
		limit := s.taskLimit(st)
		st.TaskNumDay++
		if st.TaskNumDay > limit {
			st.TaskNumDay = limit
		}
		st.Task = nil
		balances, err := s.teacherBalances(ctx, accountID, userID)
		if err != nil {
			return err
		}
		data = map[string]any{
			"reward": rewards, "taskNumDay": st.TaskNumDay, "taskNumLimit": limit,
			"reputation": balances["reputation"], "sgbpoint": balances["sgbpoint"],
			"renown": balances["renown"], "gbpoint": balances["gbpoint"],
			"msg": "完成师门日常：" + config.Name,
		}
		return nil
	}); err != nil {
		return nil, err
	}
	return data, nil
}

// applyAward 落一条 tasks.lua 奖励: 币种走钱包, diligent/featscount 走角色档。
func (s *Service) applyAward(ctx context.Context, accountID string, userID int64, st *teacherState, familyID string, task *teacherTask, key string, amount int64) error {
	switch key {
	case "diligent":
		st.Diligent += amount
		return nil
	case "featscount":
		st.Featscount += amount
		return nil
	}
	creditKey := idKey("tb", "finish", familyID, task.TaskID, task.StartTime, key)
	err := s.credit(ctx, creditKey, accountID, userID, key, amount, "teacherbuild task")
	if err != nil {
		if errors.Is(err, wallet.ErrUnknownCurrency) {
			// 未登记的奖池键 (拳脚属性等) 不落账, 见 doc.go 的缺口清单。
			s.log.Warn("social: unknown teacher task award", "award", key, "task", task.TaskID)
			return nil
		}
		return err
	}
	return nil
}

// TeacherStop 实现 stop_teacherBuild_task。
func (s *Service) TeacherStop(ctx context.Context, accountID string, userID int64, familyID string) (map[string]any, error) {
	var data map[string]any
	if err := s.mutateTeacher(ctx, accountID, userID, func(_ *roledata.Role, st *teacherState) error {
		if err := s.prepareTeacher(ctx, accountID, userID, st, familyID); err != nil {
			return err
		}
		st.Task = nil
		data = map[string]any{
			"taskNumDay":   st.TaskNumDay,
			"taskNumLimit": s.taskLimit(st),
			"msg":          "已终止师门日常",
		}
		return nil
	}); err != nil {
		return nil, err
	}
	return data, nil
}

// TeacherSpeedUp 实现 speedUp_teacherBuild_task: 1 点勤建之志 = 5 分钟 (Presenter:84-87)。
func (s *Service) TeacherSpeedUp(ctx context.Context, accountID string, userID int64, familyID string, cost int64) (map[string]any, error) {
	var data map[string]any
	if err := s.mutateTeacher(ctx, accountID, userID, func(_ *roledata.Role, st *teacherState) error {
		if err := s.prepareTeacher(ctx, accountID, userID, st, familyID); err != nil {
			return err
		}
		if st.Task == nil || st.Task.TaskID == "" {
			return fail("没有进行中的师门日常")
		}
		if cost <= 0 {
			cost = 1
		}
		if st.Diligent < cost {
			return fail("勤建之志不足（需%d，现有%d）", cost, st.Diligent)
		}
		seconds := cost * speedUpSecondsPerCost
		st.Diligent -= cost
		st.Task.SpeedUpTime += seconds
		st.Task.EndTime -= seconds
		data = map[string]any{
			"cost": cost, "speedUpTime": seconds, "diligent": st.Diligent,
			"endTime": st.Task.EndTime, "msg": "加速成功",
		}
		return nil
	}); err != nil {
		return nil, err
	}
	return data, nil
}
