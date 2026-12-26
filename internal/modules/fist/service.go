package fist

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"strconv"
	"time"

	"aliveranme.io/ff-go-backend/internal/modules/mailbox"
	"aliveranme.io/ff-go-backend/internal/modules/roledata"
	"aliveranme.io/ff-go-backend/internal/modules/wallet"
)

const speedUpSecondsPerPoint int64 = 300

// Service 是拳脚/练功/心身领域的领域入口。
//
// 状态全部写在角色档 (_fist) 里, 通过 roledata.Update 串行化;
// 元宝走钱包账本 (账号级), 物品走角色档物品容器。
type Service struct {
	roles     *roledata.Service
	ledger    *wallet.Ledger
	content   *content
	now       func() time.Time
	randFloat func() float64
	mailer    Mailer
}

// NewService 构造领域服务; roles/content 必须非空, ledger 为空时元宝消费会失败。
func NewService(roles *roledata.Service, ledger *wallet.Ledger, content *content, opts ...Option) *Service {
	o := options{now: time.Now, randFloat: rand.Float64}
	for _, opt := range opts {
		opt(&o)
	}
	return &Service{
		roles:     roles,
		ledger:    ledger,
		content:   content,
		now:       o.now,
		randFloat: o.randFloat,
		mailer:    o.mailer,
	}
}

// WithServiceMailer 供 NewService 直接注入邮箱（模块 New 通过 WithMailer 透传）。
func WithServiceMailer(mailer Mailer) Option {
	return func(o *options) {
		if mailer != nil {
			o.mailer = mailer
		}
	}
}

func (s *Service) nowUnix() int64 { return s.now().Unix() }

// mutate 在一次 roledata.Update 中加载、变更并保存状态。
func (s *Service) mutate(ctx context.Context, accountID string, userID int64, fn func(*roledata.Role, *state) error) error {
	if s == nil || s.roles == nil || s.content == nil {
		return failf(codeInternal, ErrConfig, "拳脚服务未初始化")
	}
	return s.roles.Update(ctx, accountID, userID, func(role *roledata.Role) error {
		st, err := loadState(role)
		if err != nil {
			return err
		}
		if err := fn(role, &st); err != nil {
			return err
		}
		return saveState(role, st)
	})
}

// inspect 只读加载状态; 调用方不得写入。
func (s *Service) inspect(ctx context.Context, accountID string, userID int64, fn func(*roledata.Role, *state) error) error {
	if s == nil || s.roles == nil || s.content == nil {
		return failf(codeInternal, ErrConfig, "拳脚服务未初始化")
	}
	role, err := s.roles.Load(ctx, accountID, userID)
	if err != nil {
		if errors.Is(err, roledata.ErrNotFound) {
			return failf(codeBusiness, roledata.ErrNotFound, "角色存档不存在")
		}
		return err
	}
	st, err := loadState(role)
	if err != nil {
		return err
	}
	return fn(role, &st)
}

func requireUnlocked(st *state) error {
	if !st.Unlocked {
		return failf(codeNotUnlocked, ErrNotUnlocked, "拳脚系统还未开启")
	}
	return nil
}

// ensureUnlocked 是 GM 写拳脚数据前的门禁开启, 与 Python gm_ensure_unlocked 一致。
func ensureUnlocked(st *state) {
	if st.Unlocked {
		return
	}
	st.Unlocked = true
	for _, branch := range branchTypes {
		if st.BranchExp[branch] < 1 {
			st.BranchExp[branch] = 1
		}
	}
	st.StarterExpGranted = true
}

// ---------------------------------------------------------------------------
// 拳脚面板
// ---------------------------------------------------------------------------

// CreateFistInfo 实现 create_fist_info: 首次开启系统并下发完整面板。
func (s *Service) CreateFistInfo(ctx context.Context, accountID string, userID int64) (map[string]any, error) {
	var data map[string]any
	err := s.mutate(ctx, accountID, userID, func(_ *roledata.Role, st *state) error {
		first := !st.Unlocked
		st.Unlocked = true
		for _, branch := range branchTypes {
			if _, ok := st.BranchExp[branch]; !ok {
				st.BranchExp[branch] = 0
			}
		}
		starter := !st.StarterExpGranted && (first || s.allBranchExpZero(st))
		if starter {
			for _, branch := range branchTypes {
				if st.BranchExp[branch] < 1 {
					st.BranchExp[branch] = 1
				}
			}
		}
		st.StarterExpGranted = true
		data = s.fistInfo(*st)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return data, nil
}

func (s *Service) allBranchExpZero(st *state) bool {
	for _, branch := range branchTypes {
		if st.BranchExp[branch] != 0 {
			return false
		}
	}
	return true
}

// FistInfo 实现 get_fist_info。
func (s *Service) FistInfo(ctx context.Context, accountID string, userID int64) (map[string]any, error) {
	var data map[string]any
	err := s.inspect(ctx, accountID, userID, func(_ *roledata.Role, st *state) error {
		if err := requireUnlocked(st); err != nil {
			return err
		}
		data = s.fistInfo(*st)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return data, nil
}

func (s *Service) fistInfo(st state) map[string]any {
	guaji := map[string]any{}
	if st.Guaji != nil && st.Guaji.TaskID != "" {
		guaji = map[string]any{
			"taskId":      st.Guaji.TaskID,
			"startTime":   st.Guaji.StartTime,
			"speedUpTime": st.Guaji.SpeedUpTime,
		}
	}
	return map[string]any{
		"accpoint":       st.AccPoint,
		"reflectExp":     st.ReflectExp,
		"feelPoint":      st.FeelPoint,
		"characterPoint": st.CharacterPoint,
		"branchInfo":     s.branchInfo(st, true),
		"guajiInfo":      guaji,
	}
}

// branchInfo 构造 5 个分支的 techniqueList / characterInUse / characterUnused。
// effects=false 时只给空特性列表 (非当前心得页), 与客户端 BasicTalentPage 对齐。
func (s *Service) branchInfo(st state, effects bool) map[string]any {
	out := make(map[string]any, len(branchTypes))
	for _, branch := range branchTypes {
		levels := make(map[string]int64)
		for id, lv := range st.TechLv {
			tech, ok := s.content.technique(id)
			if !ok || tech.Type != branch || !tech.validLevel(lv) {
				continue
			}
			levels[id] = lv
		}
		// 已领悟特性引用的技巧即使没有 techLv 也要进 techniqueList,
		// 否则客户端按分支查技巧会 nil 崩。
		for _, bucket := range []map[string][]string{st.CharInUse, st.CharUnused} {
			for id := range bucket {
				if _, exists := levels[id]; exists {
					continue
				}
				tech, ok := s.content.technique(id)
				if !ok || tech.Type != branch {
					continue
				}
				lv := st.TechLv[id]
				if lv <= 0 {
					lv = 1
				}
				if !tech.validLevel(lv) {
					continue
				}
				levels[id] = lv
			}
		}

		techList := make(map[string]any, len(levels))
		cost := int64(0)
		for id, lv := range levels {
			techList[id] = map[string]any{"id": id, "lv": lv, "branchId": branch}
			for level := int64(2); level <= lv; level++ {
				cost += s.content.techniques[id].levelCost(level)
			}
		}
		inUse := []any{}
		unused := []any{}
		if effects {
			inUse = s.effectList(st.CharInUse, levels)
			unused = s.effectList(st.CharUnused, levels)
		}
		out[branch] = map[string]any{
			"exp":             st.BranchExp[branch],
			"costTechnique":   cost,
			"techniqueList":   techList,
			"characterInUse":  inUse,
			"characterUnused": unused,
		}
	}
	return out
}

func (s *Service) effectList(bucket map[string][]string, levels map[string]int64) []any {
	techniques := make([]string, 0, len(bucket))
	for id := range bucket {
		if _, ok := levels[id]; ok {
			techniques = append(techniques, id)
		}
	}
	sortStrings(techniques)
	out := []any{}
	for _, id := range techniques {
		characters := append([]string(nil), bucket[id]...)
		sortStrings(characters)
		for _, cid := range characters {
			if cid == "" {
				continue
			}
			out = append(out, map[string]any{"techniqueId": id, "characterId": cid})
		}
	}
	return out
}

// ---------------------------------------------------------------------------
// 修行任务
// ---------------------------------------------------------------------------

// FistTasks 实现 get_fist_tasks。
func (s *Service) FistTasks(ctx context.Context, accountID string, userID int64) (map[string]any, error) {
	var data map[string]any
	err := s.inspect(ctx, accountID, userID, func(_ *roledata.Role, st *state) error {
		if err := requireUnlocked(st); err != nil {
			return err
		}
		data = map[string]any{"list": s.taskList(st, s.nowUnix())}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return data, nil
}

func (s *Service) taskList(st *state, now int64) []any {
	out := make([]any, 0, len(s.content.tasks))
	for _, task := range s.content.tasks {
		item := map[string]any{"taskId": task.ID, "state": s.taskState(st, task, now)}
		if state, _ := item["state"].(int64); state == 2 {
			record := st.Tasks[task.ID]
			left := int64(0)
			if cfg, ok := fixedCDFor(task); ok {
				if _, end := fixedPeriod(cfg, time.Unix(now, 0)); end > now {
					left = end - now
				}
			} else if record != nil {
				left = record.CDEnd - now
			}
			if left < 0 {
				left = 0
			}
			item["cdTime"] = left
		}
		out = append(out, item)
	}
	return out
}

// taskState 复刻 Python: 0=Lock / 1=Unlock / 2=Cd。时间窗按老板指示不参与判定。
func (s *Service) taskState(st *state, task taskConfig, now int64) int64 {
	if task.Sign != "" && !st.hasFlag(task.Sign) {
		return 0
	}
	if task.ConBranch != "" && s.content.branchLevel(task.ConBranch, st.branchExp(task.ConBranch)) < task.ConLevel {
		return 0
	}
	switch task.CDType {
	case 2:
		if record := st.Tasks[task.ID]; record != nil && record.CDEnd > now {
			return 2
		}
	case 3:
		cfg, ok := fixedCDFor(task)
		if !ok {
			return 1
		}
		record := st.Tasks[task.ID]
		start, end := fixedPeriod(cfg, time.Unix(now, 0))
		if fixedFinishedInPeriod(record, start, end) >= cfg.Count {
			return 2
		}
	}
	return 1
}

// StartTask 实现 start_fist_task。
func (s *Service) StartTask(ctx context.Context, accountID string, userID int64, taskID string) (map[string]any, error) {
	var data map[string]any
	err := s.mutate(ctx, accountID, userID, func(_ *roledata.Role, st *state) error {
		if err := requireUnlocked(st); err != nil {
			return err
		}
		task, ok := s.content.task(taskID)
		if !ok {
			return failf(codeBusiness, ErrUnknownTask, "任务不存在")
		}
		if st.Guaji != nil && st.Guaji.TaskID != "" {
			if st.Guaji.TaskID == taskID {
				return failf(codeBusiness, ErrTaskSame, "该任务已在修行中")
			}
			return failf(codeBusiness, ErrTaskBusy, "已有任务在修行中，请先完成或终止")
		}
		switch s.taskState(st, task, s.nowUnix()) {
		case 0:
			return failf(codeBusiness, ErrTaskLocked, "任务还未解锁")
		case 2:
			return failf(codeBusiness, ErrTaskCooldown, "任务冷却中")
		}
		start := s.nowUnix()
		st.Guaji = &guajiState{TaskID: taskID, StartTime: start, SpeedUpTime: 0}
		data = map[string]any{"startTime": start}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return data, nil
}

// StopTask 实现 stop_fist_task: 中途终止, 不发奖励。
func (s *Service) StopTask(ctx context.Context, accountID string, userID int64, taskID string) (map[string]any, error) {
	err := s.mutate(ctx, accountID, userID, func(_ *roledata.Role, st *state) error {
		if err := requireUnlocked(st); err != nil {
			return err
		}
		if st.Guaji == nil || st.Guaji.TaskID == "" {
			return failf(codeBusiness, ErrNoTask, "当前没有修行中的任务")
		}
		if taskID != "" && st.Guaji.TaskID != taskID {
			return failf(codeBusiness, ErrTaskMismatch, "任务不匹配")
		}
		st.Guaji = nil
		return nil
	})
	if err != nil {
		return nil, err
	}
	return map[string]any{}, nil
}

// FinishTask 实现 finish_fist_task: 结算奖励并写入角色档。
func (s *Service) FinishTask(ctx context.Context, accountID string, userID int64, taskID string, bagEnough int64) (map[string]any, error) {
	var data map[string]any
	err := s.mutate(ctx, accountID, userID, func(role *roledata.Role, st *state) error {
		if err := requireUnlocked(st); err != nil {
			return err
		}
		task, ok := s.content.task(taskID)
		if !ok {
			return failf(codeBusiness, ErrUnknownTask, "任务不存在")
		}
		if st.Guaji == nil || st.Guaji.TaskID != taskID {
			return failf(codeBusiness, ErrNoTask, "没有在修行该任务")
		}
		now := s.nowUnix()
		doneAt, ok := s.taskDeadline(task, *st.Guaji)
		if !ok {
			return failf(codeBusiness, ErrInvalidTime, "修行时间数据无效")
		}
		if now < st.Guaji.StartTime || now < doneAt {
			return failf(codeBusiness, ErrTaskNotFinished, "修行还未完成")
		}
		// 背包满时官方仍允许完成：type=3 道具改为系统邮件投递（"修行任务"），
		// 回包 reward 照常带道具行（客户端 bagEnough!=1 时跳过本地 addItemCount）。
		mailItems := make([]mailbox.SystemItem, 0)
		for _, award := range task.Awards {
			if award.Type == 3 && bagEnough != 1 && award.Item != "" && award.Amount > 0 {
				mailItems = append(mailItems, mailbox.SystemItem{ID: award.Item, Num: award.Amount})
			}
		}
		if len(mailItems) > 0 {
			if s.mailer == nil {
				return failf(codeBusiness, ErrBagFull, "邮件服务未配置，暂时无法领取")
			}
			if _, mailErr := s.mailer.Deliver(ctx, accountID, userID, "修行任务", "", mailItems); mailErr != nil {
				return failf(codeBusiness, ErrBagFull, "邮件发送失败，请稍后重试")
			}
		}

		reward := make([]any, 0, len(task.Awards))
		for _, award := range task.Awards {
			switch award.Type {
			case 1:
				st.BranchExp[award.Branch] += award.Amount
				reward = append(reward, []any{int64(1), award.Branch, award.Amount})
			case 2:
				st.ReflectExp += award.Amount
				reward = append(reward, []any{int64(2), award.Amount})
			case 3:
				if bagEnough == 1 {
					role.AddItem(award.Item, award.Amount)
				}
				reward = append(reward, []any{int64(3), award.Item, award.Amount})
			case 4:
				switch award.Key {
				case "accpoint":
					st.AccPoint += award.Amount
				case "characterPoint":
					st.CharacterPoint += award.Amount
				}
				reward = append(reward, []any{int64(4), award.Key, award.Amount})
			}
		}

		record := st.Tasks[taskID]
		if record == nil {
			record = &taskRecord{}
			st.Tasks[taskID] = record
		}
		record.Finish = now
		record.Count++
		record.CDEnd = 0
		record.Finishes = trimFinishes(append(record.Finishes, now))
		switch task.CDType {
		case 2:
			if task.CDSeconds > 0 {
				record.CDEnd = now + task.CDSeconds
			}
		case 3:
			if cfg, ok := fixedCDFor(task); ok {
				start, end := fixedPeriod(cfg, time.Unix(now, 0))
				if fixedFinishedInPeriod(record, start, end) >= cfg.Count {
					record.CDEnd = end
				}
			}
		}
		st.Guaji = nil
		data = map[string]any{
			"reward":         reward,
			"feelPoint":      st.FeelPoint,
			"characterPoint": st.CharacterPoint,
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return data, nil
}

// ExpediteTask 实现 expedite_fist_task: 1 点固身元气 = 300 秒。
func (s *Service) ExpediteTask(ctx context.Context, accountID string, userID int64, taskID string, cost int64) (map[string]any, error) {
	var data map[string]any
	err := s.mutate(ctx, accountID, userID, func(_ *roledata.Role, st *state) error {
		if err := requireUnlocked(st); err != nil {
			return err
		}
		task, ok := s.content.task(taskID)
		if !ok {
			return failf(codeBusiness, ErrUnknownTask, "任务不存在")
		}
		if st.Guaji == nil || st.Guaji.TaskID != taskID {
			return failf(codeBusiness, ErrNoTask, "没有在修行该任务")
		}
		if cost <= 0 {
			return failf(codeBusiness, ErrInvalidRequest, "加速数量错误")
		}
		if cost > st.AccPoint {
			return failf(codeBusiness, ErrNoAccPoint, "固身元气不足")
		}
		reduce := cost * speedUpSecondsPerPoint
		doneAt, ok := s.taskDeadline(task, *st.Guaji)
		now := s.nowUnix()
		if !ok || now < st.Guaji.StartTime {
			return failf(codeBusiness, ErrInvalidTime, "修行时间数据无效")
		}
		left := doneAt - now
		if left <= 0 {
			return failf(codeBusiness, ErrTaskNotFinished, "修行已完成，无需加速")
		}
		if reduce > left {
			cost = (left + speedUpSecondsPerPoint - 1) / speedUpSecondsPerPoint
			if cost <= 0 {
				cost = 1
			}
			if cost > st.AccPoint {
				return failf(codeBusiness, ErrNoAccPoint, "固身元气不足")
			}
			reduce = cost * speedUpSecondsPerPoint
		}
		st.AccPoint -= cost
		st.Guaji.SpeedUpTime += reduce
		data = map[string]any{"cost": cost, "speedUpTime": reduce}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return data, nil
}

// taskDeadline 返回起修时间 + 时长 - 已加速。
func (s *Service) taskDeadline(task taskConfig, guaji guajiState) (int64, bool) {
	duration := task.Hours * 3600
	if guaji.StartTime <= 0 || duration <= 0 {
		return 0, false
	}
	speed := guaji.SpeedUpTime
	if speed < 0 {
		speed = 0
	}
	if speed > duration {
		speed = duration
	}
	return guaji.StartTime + duration - speed, true
}

// UpdateFlags 实现 updata_fist_flag。此接口不做 unlocked 门禁:
// 地图事件可能先于 create_fist_info 到达。
func (s *Service) UpdateFlags(ctx context.Context, accountID string, userID int64, add, remove []string) (map[string]any, error) {
	if len(add) == 0 && len(remove) == 0 {
		return nil, failf(codeBusiness, ErrInvalidRequest, "标记参数为空")
	}
	err := s.mutate(ctx, accountID, userID, func(_ *roledata.Role, st *state) error {
		st.addFlags(add)
		st.deleteFlags(remove)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return map[string]any{}, nil
}

// ---------------------------------------------------------------------------
// 技巧心得 / 特性
// ---------------------------------------------------------------------------

func (s *Service) talentPages(st *state) int64 {
	pages := st.TalentPage
	if pages < s.content.talentPages() {
		pages = s.content.talentPages()
	}
	return clamp(pages, defaultTalentPages, maxTalentPages)
}

// TalentInfo 实现 get_talent_info。
func (s *Service) TalentInfo(ctx context.Context, accountID string, userID int64) (map[string]any, error) {
	var data map[string]any
	err := s.inspect(ctx, accountID, userID, func(_ *roledata.Role, st *state) error {
		pages := s.talentPages(st)
		list := make([]any, 0, pages)
		for page := int64(1); page <= pages; page++ {
			list = append(list, s.pageData(*st, page))
		}
		data = map[string]any{
			"resetCount":    st.resetCount(),
			"currPageIndex": st.CurrPage,
			"list":          list,
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return data, nil
}

func (s *Service) pageData(st state, page int64) map[string]any {
	return map[string]any{
		"feelPoint":  st.FeelPoint,
		"branchInfo": s.branchInfo(st, page == st.CurrPage),
	}
}

// TalentPageCount 实现 get_talent_page_count。
func (s *Service) TalentPageCount(ctx context.Context, accountID string, userID int64) (map[string]any, error) {
	var data map[string]any
	err := s.inspect(ctx, accountID, userID, func(_ *roledata.Role, st *state) error {
		data = map[string]any{"count": s.talentPages(st)}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return data, nil
}

// SwitchTalentPage 实现 switch_talent_page。
func (s *Service) SwitchTalentPage(ctx context.Context, accountID string, userID int64, page int64) (map[string]any, error) {
	var data map[string]any
	err := s.mutate(ctx, accountID, userID, func(_ *roledata.Role, st *state) error {
		pages := s.talentPages(st)
		if page <= 0 || page > pages {
			return failf(codeBusiness, ErrInvalidPage, "页码错误")
		}
		st.CurrPage = page
		data = s.pageData(*st, page)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return data, nil
}

// CharacterPool 实现 get_characterPool_info。
func (s *Service) CharacterPool(ctx context.Context, accountID string, userID int64, poolID string) (map[string]any, error) {
	var data map[string]any
	err := s.inspect(ctx, accountID, userID, func(_ *roledata.Role, _ *state) error {
		list := []any{}
		for _, entry := range s.content.pool(poolID) {
			if _, ok := s.content.characters[entry.ID]; !ok {
				continue
			}
			list = append(list, map[string]any{"id": entry.ID, "state": int64(1)})
		}
		data = map[string]any{"characterList": list}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return data, nil
}

// UpgradeTechnique 实现 upgrade_technique。
func (s *Service) UpgradeTechnique(ctx context.Context, accountID string, userID int64, techniqueID string) (map[string]any, error) {
	if techniqueID == "" {
		return nil, failf(codeBusiness, ErrInvalidRequest, "技巧参数错误")
	}
	var data map[string]any
	err := s.mutate(ctx, accountID, userID, func(_ *roledata.Role, st *state) error {
		tech, ok := s.content.technique(techniqueID)
		if !ok {
			return failf(codeBusiness, ErrUnknownTechnique, "技巧不存在")
		}
		level := st.TechLv[techniqueID]
		if level <= 0 {
			level = 1
		}
		if !tech.validLevel(level) {
			return failf(codeBusiness, ErrUnknownTechnique, "技巧不存在")
		}
		if level >= tech.maxLevel() {
			return failf(codeBusiness, ErrTechniqueMax, "技巧已达最高等级")
		}
		cost := tech.levelCost(level + 1)
		if cost > st.FeelPoint {
			return failf(codeBusiness, ErrNoFeelPoint, "感悟点数不足")
		}
		st.TechLv[techniqueID] = level + 1
		st.FeelPoint -= cost
		data = map[string]any{"lv": level + 1, "feelPoint": st.FeelPoint, "cost": cost}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return data, nil
}

// GraspFeature 实现 grasp_technique_feature: 按 weight 从技巧的 papool 抽一个特性。
func (s *Service) GraspFeature(ctx context.Context, accountID string, userID int64, techniqueID string) (map[string]any, error) {
	if techniqueID == "" {
		return nil, failf(codeBusiness, ErrInvalidRequest, "技巧参数错误")
	}
	var data map[string]any
	err := s.mutate(ctx, accountID, userID, func(_ *roledata.Role, st *state) error {
		tech, ok := s.content.technique(techniqueID)
		if !ok {
			return failf(codeBusiness, ErrUnknownTechnique, "技巧不存在")
		}
		level := st.TechLv[techniqueID]
		if level <= 0 {
			level = 1
		}
		if !tech.validLevel(level) {
			return failf(codeBusiness, ErrUnknownTechnique, "技巧不存在")
		}
		if tech.Pool == "" || tech.Pool == "0" {
			return failf(codeBusiness, ErrNoFeaturePool, "该技巧没有可领悟的特性")
		}
		characterID, ok := s.pickCharacter(tech.Pool, level)
		if !ok {
			return failf(codeBusiness, ErrNoFeature, "特性池配置缺失")
		}
		if tech.Resource > st.CharacterPoint {
			return failf(codeBusiness, ErrNoCharacterPoint, "特性见解不足")
		}
		st.CharacterPoint -= tech.Resource
		if len(st.CharInUse[techniqueID]) == 0 {
			st.CharInUse[techniqueID] = []string{characterID}
		} else {
			st.CharUnused[techniqueID] = []string{characterID}
		}
		data = map[string]any{
			"characterInfo": map[string]any{
				techniqueID: map[string]any{"characterId": characterID},
			},
			"characterPoint": st.CharacterPoint,
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return data, nil
}

// pickCharacter 在特性池中只保留该等级有定义的特性, 按 weight 抽取。
func (s *Service) pickCharacter(poolID string, level int64) (string, bool) {
	type candidate struct {
		id     string
		weight int64
	}
	candidates := make([]candidate, 0, 8)
	for _, entry := range s.content.pool(poolID) {
		if !s.content.characterValid(entry.ID, level) {
			continue
		}
		weight := entry.Weight
		if weight < 0 {
			weight = 0
		}
		candidates = append(candidates, candidate{id: entry.ID, weight: weight})
	}
	if len(candidates) == 0 {
		return "", false
	}
	total := int64(0)
	for _, c := range candidates {
		total += c.weight
	}
	if total <= 0 {
		return candidates[0].id, true
	}
	roll := s.randFloat() * float64(total)
	acc := 0.0
	for _, c := range candidates {
		acc += float64(c.weight)
		if roll <= acc {
			return c.id, true
		}
	}
	return candidates[len(candidates)-1].id, true
}

// ReplaceFeature 实现 replace_technique_feature: 未装备槽的最新特性替换装备位。
func (s *Service) ReplaceFeature(ctx context.Context, accountID string, userID int64, techniqueID string) (map[string]any, error) {
	if techniqueID == "" {
		return nil, failf(codeBusiness, ErrInvalidRequest, "技巧参数错误")
	}
	var data map[string]any
	err := s.mutate(ctx, accountID, userID, func(_ *roledata.Role, st *state) error {
		unused := st.CharUnused[techniqueID]
		if len(unused) == 0 {
			return failf(codeBusiness, ErrNoFeature, "没有可替换的特性")
		}
		characterID := unused[0]
		remaining := append([]string(nil), unused[1:]...)
		st.CharInUse[techniqueID] = []string{characterID}
		if len(remaining) == 0 {
			delete(st.CharUnused, techniqueID)
		} else {
			st.CharUnused[techniqueID] = remaining
		}
		data = map[string]any{"techniqueId": techniqueID, "characterId": characterID}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return data, nil
}

// ResetTechnique 实现 reset_fist_technique: 清空一页技巧/特性, 退回感悟点, 扣元宝。
func (s *Service) ResetTechnique(ctx context.Context, accountID string, userID int64, page int64) (map[string]any, error) {
	var data map[string]any
	err := s.mutate(ctx, accountID, userID, func(_ *roledata.Role, st *state) error {
		if err := requireUnlocked(st); err != nil {
			return err
		}
		pages := s.talentPages(st)
		if page <= 0 || page > pages {
			return failf(codeBusiness, ErrInvalidPage, "页码错误")
		}
		techIDs := pageTechniques(s.content, st, page)
		refund := int64(0)
		for _, id := range techIDs {
			tech := s.content.techniques[id]
			level := st.TechLv[id]
			for lv := int64(2); lv <= level; lv++ {
				refund += tech.levelCost(lv)
			}
		}
		if len(techIDs) == 0 && refund <= 0 {
			return failf(codeNotUnlocked, ErrNothingToReset, "当前页未投入感悟点，无需重置")
		}

		recall := st.PageReset[strconv.FormatInt(page, 10)]
		next := recall + 1
		priceIndex := int64(1)
		for _, count := range st.PageReset {
			if count > 0 {
				priceIndex += count
			}
		}
		row, ok := s.content.resetCost(priceIndex)
		if !ok {
			return failf(codeBusiness, ErrConfig, "回溯配置缺失")
		}
		if row.Type != 0 && row.Type != 1 {
			return failf(codeBusiness, ErrConfig, "回溯货币类型未确认")
		}
		if row.Count > 0 {
			key := fmt.Sprintf("fist:reset:%s:%d:%d:%d", accountID, userID, page, next)
			if err := s.spendYuanbao(ctx, accountID, userID, row.Count, key); err != nil {
				return err
			}
		}

		for _, id := range techIDs {
			delete(st.TechLv, id)
			delete(st.CharInUse, id)
			delete(st.CharUnused, id)
		}
		st.PageReset[strconv.FormatInt(page, 10)] = next
		st.FeelPoint += refund
		data = map[string]any{
			"resetCount": st.resetCount(),
			"feelPoint":  st.FeelPoint,
			"branchInfo": s.branchInfo(*st, true),
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return data, nil
}

func (s *Service) spendYuanbao(ctx context.Context, accountID string, userID, amount int64, key string) error {
	if amount <= 0 {
		return nil
	}
	if s.ledger == nil {
		return failf(codeInternal, ErrNoYuanbao, "元宝账本未配置")
	}
	_, err := s.ledger.Debit(ctx, wallet.Entry{
		IdempotencyKey: key,
		AccountID:      accountID,
		RoleID:         roleBucket(userID),
		Currency:       wallet.AccountCurrency,
		Amount:         amount,
		Reference:      "fist",
	})
	if err != nil {
		if errors.Is(err, wallet.ErrInsufficientFunds) {
			return failf(codeBusiness, ErrNoYuanbao, "元宝不足")
		}
		if errors.Is(err, wallet.ErrIdempotencyConflict) {
			return failf(codeBusiness, ErrNoYuanbao, "回溯请求重复且金额不一致")
		}
		return fmt.Errorf("fist: spending yuanbao: %w", err)
	}
	return nil
}

// ---------------------------------------------------------------------------
// 笃志 (练功体力)
// ---------------------------------------------------------------------------

// Tili 实现 get_liangong_tili。
func (s *Service) Tili(ctx context.Context, accountID string, userID int64) (map[string]any, error) {
	var data map[string]any
	err := s.mutate(ctx, accountID, userID, func(role *roledata.Role, st *state) error {
		s.ensureTili(role, st)
		st.Tili = clamp(st.Tili, 0, st.TiliMax)
		data = map[string]any{"currTiLi": st.Tili, "maxTiLi": st.TiliMax}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return data, nil
}

func (s *Service) ensureTili(role *roledata.Role, st *state) {
	if st.TiliInit {
		return
	}
	maximum := int64(0)
	if value, ok := intValue(role, "lianGongTiLi"); ok && value > 0 {
		maximum = value
	}
	if maximum <= 0 {
		maximum = 100
	}
	st.TiliInit = true
	st.TiliMax = maximum
	st.Tili = maximum
}

// AddTili 实现 test_add_liangong_tili: 满值时抬高上限, 保证按钮真的加得进去。
func (s *Service) AddTili(ctx context.Context, accountID string, userID int64, delta int64) (map[string]any, error) {
	if delta < 0 {
		delta = 0
	}
	var data map[string]any
	err := s.mutate(ctx, accountID, userID, func(role *roledata.Role, st *state) error {
		ensureUnlocked(st)
		s.ensureTili(role, st)
		if st.Tili >= st.TiliMax {
			st.TiliMax = st.Tili + delta
		}
		st.Tili = clamp(st.Tili+delta, 0, st.TiliMax)
		data = map[string]any{"currTiLi": st.Tili, "maxTiLi": st.TiliMax}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return data, nil
}

// ---------------------------------------------------------------------------
// 心身
// ---------------------------------------------------------------------------

// XinShenValue 实现 getXinShenValue (同时结算心跳恢复)。
func (s *Service) XinShenValue(ctx context.Context, accountID string, userID int64) (map[string]any, error) {
	var data map[string]any
	err := s.mutate(ctx, accountID, userID, func(_ *roledata.Role, st *state) error {
		curr, maximum := s.syncXinShen(st)
		data = map[string]any{"curr": curr, "max": maximum}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return data, nil
}

// XinShenLevel 实现 getXinShenLevel。对外 level 是表里的 stage 号 (1 起)。
func (s *Service) XinShenLevel(ctx context.Context, accountID string, userID int64) (map[string]any, error) {
	var data map[string]any
	err := s.inspect(ctx, accountID, userID, func(_ *roledata.Role, st *state) error {
		level := st.XsLevel + 1
		if last := s.content.lastMindStage(); last > 0 {
			level = clamp(level, 1, last)
		}
		data = map[string]any{"level": level}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return data, nil
}

// XinShenRecoverStart 实现 getXinShenRecoverStartTime。
func (s *Service) XinShenRecoverStart(ctx context.Context, accountID string, userID int64) (map[string]any, error) {
	var data map[string]any
	err := s.mutate(ctx, accountID, userID, func(_ *roledata.Role, st *state) error {
		s.syncXinShen(st)
		data = map[string]any{"time": st.XsRecoverStart}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return data, nil
}

// RecoverXinShen 实现 recoverXinShenValue。
func (s *Service) RecoverXinShen(ctx context.Context, accountID string, userID, value int64) (map[string]any, error) {
	var data map[string]any
	err := s.mutate(ctx, accountID, userID, func(_ *roledata.Role, st *state) error {
		if value < 0 {
			value = 0
		}
		curr, maximum := s.syncXinShen(st)
		next := clamp(curr+value, 0, maximum)
		now := s.nowUnix()
		st.XsCurr = next
		st.XsLast = now
		if next < maximum && st.XsRecoverStart == 0 {
			st.XsRecoverStart = now
		}
		if next >= maximum {
			st.XsRecoverStart = 0
		}
		data = map[string]any{"curr": next, "max": maximum}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return data, nil
}

// UpgradeXinShenLevel 实现 upgradeXinShenLevel: 消耗精力提升上限。
func (s *Service) UpgradeXinShenLevel(ctx context.Context, accountID string, userID int64) (map[string]any, error) {
	var data map[string]any
	err := s.mutate(ctx, accountID, userID, func(role *roledata.Role, st *state) error {
		nextStage := st.XsLevel + 2
		row, ok := s.content.mindByStage[nextStage]
		if !ok {
			return failf(codeBusiness, ErrMaxXinShenLevel, "心神上限已达最高等级")
		}
		need := row.Deplete
		if maxJing := jingMax(role); maxJing > 0 && need > maxJing {
			need = maxJing
		}
		if need > 0 {
			have := s.jingNow(role, st)
			if have < need {
				return failf(codeBusiness, ErrNoJing, "心神上限升级资源不足：需要 %d，当前 %d", need, have)
			}
			st.JingSpent += need
		}
		st.XsLevel++
		maximum := s.content.xinShenMax(st.XsLevel)
		st.XsCurr = clamp(st.XsCurr, 0, maximum)
		st.XsInit = true
		if st.XsCurr < maximum && st.XsRecoverStart == 0 {
			st.XsRecoverStart = s.nowUnix()
			st.XsLast = s.nowUnix()
		}
		data = map[string]any{"curr": st.XsCurr, "max": maximum, "cost": need}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return data, nil
}

// syncXinShen 按 liangongParamsConf 把心神结算到当前时刻。
func (s *Service) syncXinShen(st *state) (curr, maximum int64) {
	maximum = s.content.xinShenMax(st.XsLevel)
	now := s.nowUnix()
	if !st.XsInit {
		st.XsInit = true
		st.XsCurr = maximum
		st.XsLast = now
		st.XsRecoverStart = 0
		return maximum, maximum
	}
	curr = clamp(st.XsCurr, 0, maximum)
	last := st.XsLast
	if last <= 0 {
		last = now
	}
	if curr < maximum && now > last {
		interval := s.content.params.RecoverInterval
		per := s.content.params.RecoverValue
		ticks := (now - last) / interval
		if ticks > 0 {
			curr += ticks * per
			if curr > maximum {
				curr = maximum
			}
			st.XsLast = last + ticks*interval
		}
	}
	if curr >= maximum {
		st.XsRecoverStart = 0
	} else if st.XsRecoverStart == 0 {
		st.XsRecoverStart = now
		st.XsLast = now
	}
	st.XsCurr = curr
	return curr, maximum
}

// jingNow 返回当前精力: 角色档 jing 减去本对账周期已记的消耗。
// 观察到的 jing 变化时清零旧账 (客户端已把消耗写进存档)。
func (s *Service) jingNow(role *roledata.Role, st *state) int64 {
	observed, ok := intValue(role, "jing")
	if !ok {
		observed = 100
	}
	if !st.JingInit || observed != st.JingSeen {
		st.JingInit = true
		st.JingSeen = observed
		st.JingSpent = 0
	}
	have := observed - st.JingSpent
	if have < 0 {
		have = 0
	}
	return have
}

func jingMax(role *roledata.Role) int64 {
	if value, ok := intValue(role, "jingMax"); ok && value > 0 {
		return value
	}
	return 100
}

// ---------------------------------------------------------------------------
// GM / 测试接口
// ---------------------------------------------------------------------------

// AddFeelPoint 实现 test_add_fist_feel_point。
func (s *Service) AddFeelPoint(ctx context.Context, accountID string, userID, delta int64) (map[string]any, error) {
	var data map[string]any
	err := s.mutate(ctx, accountID, userID, func(_ *roledata.Role, st *state) error {
		ensureUnlocked(st)
		st.FeelPoint += delta
		if st.FeelPoint < 0 {
			st.FeelPoint = 0
		}
		data = map[string]any{"feelPoint": st.FeelPoint}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return data, nil
}

// AddTalentPage 实现 test_add_talent_page。
func (s *Service) AddTalentPage(ctx context.Context, accountID string, userID, delta int64) (map[string]any, error) {
	if delta < 0 {
		delta = 0
	}
	var data map[string]any
	err := s.mutate(ctx, accountID, userID, func(_ *roledata.Role, st *state) error {
		ensureUnlocked(st)
		current := s.talentPages(st)
		if current >= maxTalentPages {
			return failf(codeBusiness, ErrNoTalentPage, "技巧心得页已达上限")
		}
		next := clamp(current+delta, current, maxTalentPages)
		st.TalentPage = next
		data = map[string]any{"count": next, "talentPage": next}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return data, nil
}

// SetBranchExp 实现 test_set_fist_branch_level。
func (s *Service) SetBranchExp(ctx context.Context, accountID string, userID int64, branch string, exp int64) (map[string]any, error) {
	if exp < 0 {
		return nil, failf(codeBusiness, ErrInvalidRequest, "参数异常")
	}
	var data map[string]any
	err := s.mutate(ctx, accountID, userID, func(_ *roledata.Role, st *state) error {
		ensureUnlocked(st)
		if _, ok := s.content.branches[branch]; !ok {
			return failf(codeBusiness, ErrInvalidRequest, "参数异常")
		}
		st.BranchExp[branch] = exp
		data = map[string]any{"branchId": branch, "branchExp": exp}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return data, nil
}

// SetReflectExp 实现 test_set_fist_reflect_level。
func (s *Service) SetReflectExp(ctx context.Context, accountID string, userID, exp int64) (map[string]any, error) {
	if exp < 0 {
		return nil, failf(codeBusiness, ErrInvalidRequest, "参数异常")
	}
	var data map[string]any
	err := s.mutate(ctx, accountID, userID, func(_ *roledata.Role, st *state) error {
		ensureUnlocked(st)
		st.ReflectExp = exp
		data = map[string]any{"reflectExp": exp}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return data, nil
}

// SetTechniqueLevel 实现 test_set_fist_technique_level。
func (s *Service) SetTechniqueLevel(ctx context.Context, accountID string, userID int64, techniqueID string, level int64) (map[string]any, error) {
	if techniqueID == "" {
		return nil, failf(codeBusiness, ErrInvalidRequest, "技巧 id 为空")
	}
	var data map[string]any
	err := s.mutate(ctx, accountID, userID, func(_ *roledata.Role, st *state) error {
		ensureUnlocked(st)
		tech, ok := s.content.technique(techniqueID)
		if !ok {
			return failf(codeBusiness, ErrUnknownTechnique, "技巧 %s 不在 techniqueLevel.lua 里", techniqueID)
		}
		level = clamp(level, 1, tech.maxLevel())
		st.TechLv[techniqueID] = level
		s.filterFeatures(st, techniqueID, level)
		data = map[string]any{"techniqueId": techniqueID, "level": level}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return data, nil
}

func (s *Service) filterFeatures(st *state, techniqueID string, level int64) {
	for _, bucket := range []map[string][]string{st.CharInUse, st.CharUnused} {
		list := bucket[techniqueID]
		if len(list) == 0 {
			continue
		}
		kept := make([]string, 0, len(list))
		for _, cid := range list {
			if s.content.characterValid(cid, level) {
				kept = append(kept, cid)
			}
		}
		if len(kept) == 0 {
			delete(bucket, techniqueID)
		} else {
			bucket[techniqueID] = kept
		}
	}
}

// AddUnusedFeature 实现 test_update_technique_feature。
func (s *Service) AddUnusedFeature(ctx context.Context, accountID string, userID int64, techniqueID, characterID string) (map[string]any, error) {
	if techniqueID == "" || characterID == "" {
		return nil, failf(codeBusiness, ErrInvalidRequest, "技巧 id / 特性 id 为空")
	}
	var data map[string]any
	err := s.mutate(ctx, accountID, userID, func(_ *roledata.Role, st *state) error {
		ensureUnlocked(st)
		tech, ok := s.content.technique(techniqueID)
		if !ok {
			return failf(codeBusiness, ErrUnknownTechnique, "技巧 %s 不在 techniqueLevel.lua 里", techniqueID)
		}
		level := st.TechLv[techniqueID]
		if level <= 0 {
			level = 1
		}
		if !tech.validLevel(level) {
			return failf(codeBusiness, ErrUnknownTechnique, "技巧 %s 不在 techniqueLevel.lua 里", techniqueID)
		}
		if !s.content.characterValid(characterID, level) {
			return failf(codeBusiness, ErrUnknownFeature, "特性 %s 在技巧 %s 的 Lv%d 没有记录", characterID, techniqueID, level)
		}
		st.CharUnused[techniqueID] = []string{characterID}
		data = map[string]any{"techniqueId": techniqueID, "characterId": characterID}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return data, nil
}

// ---------------------------------------------------------------------------
// 供经脉域 (修炼/练功) 调用的心神/笃志收付接口。
//
// 两个模块共用同一份角色档 _fist 账，但状态只由本模块读写；经脉域通过
// 这些方法扣/返，避免跨域直接改 _fist。
// ---------------------------------------------------------------------------

// UsePracticeXinShen 扣练功/修炼需要的心神；不足时返回业务错误"您的心神不足"。
func (s *Service) UsePracticeXinShen(ctx context.Context, accountID string, userID, amount int64) error {
	if amount < 0 {
		return failf(codeBusiness, ErrInvalidRequest, "参数异常")
	}
	if amount == 0 {
		return nil
	}
	return s.mutate(ctx, accountID, userID, func(_ *roledata.Role, st *state) error {
		curr, maximum := s.syncXinShen(st)
		if curr < amount {
			return failf(codeBusiness, ErrNoXinShen, "您的心神不足")
		}
		wasFull := curr >= maximum
		next := curr - amount
		st.XsCurr = next
		if next < maximum && (wasFull || st.XsRecoverStart == 0) {
			st.XsRecoverStart = s.nowUnix()
			st.XsLast = s.nowUnix()
		}
		return nil
	})
}

// AddPracticeXinShen 返还练功/修炼结束后的心神（封顶 max）。
func (s *Service) AddPracticeXinShen(ctx context.Context, accountID string, userID, amount int64) (int64, int64, error) {
	if amount < 0 {
		amount = 0
	}
	var curr, maximum int64
	err := s.mutate(ctx, accountID, userID, func(_ *roledata.Role, st *state) error {
		c, m := s.syncXinShen(st)
		next := clamp(c+amount, 0, m)
		st.XsCurr = next
		if next >= m {
			st.XsRecoverStart = 0
		} else if st.XsRecoverStart == 0 {
			st.XsRecoverStart = s.nowUnix()
			st.XsLast = s.nowUnix()
		}
		curr, maximum = next, m
		return nil
	})
	return curr, maximum, err
}

// UsePracticeTili 扣练功笃志；不足时返回业务错误。
func (s *Service) UsePracticeTili(ctx context.Context, accountID string, userID, amount int64) error {
	if amount < 0 {
		return failf(codeBusiness, ErrInvalidRequest, "参数异常")
	}
	if amount == 0 {
		return nil
	}
	return s.mutate(ctx, accountID, userID, func(role *roledata.Role, st *state) error {
		s.ensureTili(role, st)
		st.Tili = clamp(st.Tili, 0, st.TiliMax)
		if st.Tili < amount {
			return failf(codeBusiness, ErrNoTili, "您的笃志不足")
		}
		st.Tili -= amount
		return nil
	})
}

// AddPracticeTili 返还练功笃志（封顶 max），返回当前值与上限。
func (s *Service) AddPracticeTili(ctx context.Context, accountID string, userID, amount int64) (int64, int64, error) {
	if amount < 0 {
		amount = 0
	}
	var curr, maximum int64
	err := s.mutate(ctx, accountID, userID, func(role *roledata.Role, st *state) error {
		s.ensureTili(role, st)
		st.Tili = clamp(st.Tili+amount, 0, st.TiliMax)
		curr, maximum = st.Tili, st.TiliMax
		return nil
	})
	return curr, maximum, err
}

// BusinessMessage 返回 fist 业务错误的对外文案（供经脉域映射 errcode）。
func BusinessMessage(err error) (string, bool) {
	var f *fault
	if errors.As(err, &f) {
		return f.message, true
	}
	return "", false
}

func roleBucket(userID int64) string { return strconv.FormatInt(userID, 10) }
