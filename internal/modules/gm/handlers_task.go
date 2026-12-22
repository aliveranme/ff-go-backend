package gm

import (
	"fmt"
	"net/http"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
)

// resetTaskFields 是官方 PublishTask::resetTask 的 type → 角色档字段映射。
// 0 奖励状态 / 1 领取次数 / 2 刷新次数 / 3 指派次数 / 4 贡献点 /
// 5 完成任务次数 / 6 师门商店刷新 / 7 商品缓存。
var resetTaskFields = map[int64][]string{
	0: {"isGet", "isComplete", "isAppoint"},
	1: {"count"},
	2: {"appointRefreshCount"},
	3: {"appointCount"},
	4: {"ContributionPoint"},
	5: {"dCount"},
	6: {"shopRefreshCount"},
	7: {"shopGoodsRefreshCount"},
}

// handleResetTask 实现 TaskController::testResetTask/{type}。
func (m *Module) handleResetTask(w http.ResponseWriter, r *http.Request) {
	taskType, err := pathInt(r, "type")
	if err != nil {
		m.fail(w, r, 1, "参数异常")
		return
	}
	keys, ok := resetTaskFields[taskType]
	if !ok {
		m.fail(w, r, 1, fmt.Sprintf("未知的师门任务类型：%d", taskType))
		return
	}
	account := officialAccount(r)
	userID := officialUser(r)
	err = m.service.update(r.Context(), account, userID, func(role *roledata.Role) error {
		teacher, ok := role.Doc[teacherTaskKey].(map[string]any)
		if !ok || teacher == nil {
			teacher = map[string]any{}
			role.Doc[teacherTaskKey] = teacher
		}
		for _, key := range keys {
			teacher[key] = int64(0)
		}
		teacher["date"] = m.service.today()
		return nil
	})
	if err != nil {
		m.failErr(w, r, err)
		return
	}
	m.ok(w, r, map[string]any{"type": taskType, "keys": keys})
}

// handleUpdateTask 实现 TaskSystemController::testUpdateTask:
// {task_id, data{state,start_time,...}}. 本仓库尚无任务表模块, 写入角色档
// tasks[task_id] 这一调试账 (doc.go 记录为 partial)。
func (m *Module) handleUpdateTask(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.failErr(w, r, err)
		return
	}
	taskID := stringParam(body, "task_id", "taskId")
	data, ok := objectParam(body, "data")
	if taskID == "" || !ok {
		m.fail(w, r, 1, "参数错误")
		return
	}
	account := officialAccount(r)
	userID := officialUser(r)
	var stored map[string]any
	err = m.service.update(r.Context(), account, userID, func(role *roledata.Role) error {
		tasks, ok := role.Doc[tasksKey].(map[string]any)
		if !ok || tasks == nil {
			tasks = map[string]any{}
			role.Doc[tasksKey] = tasks
		}
		record, ok := tasks[taskID].(map[string]any)
		if !ok || record == nil {
			record = map[string]any{}
			tasks[taskID] = record
		}
		for key, value := range data {
			record[key] = value
		}
		record["task_id"] = taskID
		stored = record
		return nil
	})
	if err != nil {
		m.failErr(w, r, err)
		return
	}
	m.ok(w, r, map[string]any{"task": stored, "task_id": taskID})
}

// hangupDocument 读/建 _hangup 调试账。本仓库未移植 HangUpTaskController,
// GM 写入的挂机任务供后续挂机域/排查复用。
func hangupDocument(role *roledata.Role) map[string]any {
	doc, ok := role.Doc[hangupKey].(map[string]any)
	if !ok || doc == nil {
		doc = map[string]any{}
		role.Doc[hangupKey] = doc
	}
	return doc
}

func (m *Module) handleGetHangTask(w http.ResponseWriter, r *http.Request) {
	if _, err := m.decodeBody(r); err != nil {
		m.failErr(w, r, err)
		return
	}
	role, err := m.service.load(r.Context(), officialAccount(r), officialUser(r))
	if err != nil {
		m.failErr(w, r, err)
		return
	}
	doc := hangupDocument(role)
	start, _ := toInt64(doc["start_time"])
	version, _ := toInt64(doc["version"])
	if version == 0 {
		version = 1
	}
	end1, _ := toInt64(doc["end_time1"])
	if end1 == 0 && start > 0 {
		end1 = start + 72*3600
	}
	extra := doc["extra"]
	if extra == nil {
		extra = "{}"
	}
	reward := doc["reward"]
	if reward == nil {
		reward = ""
	}
	m.ok(w, r, map[string]any{
		"version":    version,
		"task_id":    stringParam(doc, "task_id"),
		"start_time": start,
		"end_time1":  end1,
		"end_time2":  int64(0),
		"extra":      extra,
		"reward":     reward,
	})
}

// handleUpdateHangTask 实现 HangUpTaskController::testUpdateHangUpTask:
// {version, data:{task_id,start_time,end_time1,reset}}。
func (m *Module) handleUpdateHangTask(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.failErr(w, r, err)
		return
	}
	version, versionPresent, err := intParam(body, "version")
	if err != nil {
		m.failErr(w, r, err)
		return
	}
	data, ok := objectParam(body, "data")
	if !versionPresent || !ok {
		m.fail(w, r, 1, "参数错误")
		return
	}
	reset, _ := toInt64(data["reset"])
	account := officialAccount(r)
	userID := officialUser(r)
	err = m.service.update(r.Context(), account, userID, func(role *roledata.Role) error {
		doc := hangupDocument(role)
		if reset != 0 {
			for key := range doc {
				delete(doc, key)
			}
			doc["version"] = version
			return nil
		}
		doc["version"] = version
		for _, key := range []string{"task_id", "start_time", "end_time1"} {
			if value, exists := data[key]; exists {
				doc[key] = value
			}
		}
		return nil
	})
	if err != nil {
		m.failErr(w, r, err)
		return
	}
	m.ok(w, r, map[string]any{"version": version})
}

// fistDocument 读/建 _fist 子档 (fist 模块的权威账)。
func fistDocument(role *roledata.Role) (map[string]any, error) {
	return stateDocument(role, fistKey)
}

func fistGuaji(state map[string]any) map[string]any {
	if guaji, ok := state["guaji"].(map[string]any); ok && guaji != nil {
		return guaji
	}
	return map[string]any{}
}

func (m *Module) handleGetFistTask(w http.ResponseWriter, r *http.Request) {
	if _, err := m.decodeBody(r); err != nil {
		m.failErr(w, r, err)
		return
	}
	role, err := m.service.load(r.Context(), officialAccount(r), officialUser(r))
	if err != nil {
		m.failErr(w, r, err)
		return
	}
	state, err := fistDocument(role)
	if err != nil {
		m.failErr(w, r, err)
		return
	}
	if unlocked, _ := toInt64(state["unlocked"]); unlocked == 0 {
		m.fail(w, r, 1, "拳脚系统还未开启")
		return
	}
	m.ok(w, r, map[string]any{"guajiInfo": fistGuaji(state)})
}

// handleUpdateFistTask 修改拳脚修行 (extension; 与 Python test_update_fist_task 同义)。
func (m *Module) handleUpdateFistTask(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.failErr(w, r, err)
		return
	}
	data, ok := objectParam(body, "data")
	if !ok {
		m.fail(w, r, 1, "缺少修行参数")
		return
	}
	account := officialAccount(r)
	userID := officialUser(r)
	var result map[string]any
	err = m.service.update(r.Context(), account, userID, func(role *roledata.Role) error {
		state, err := fistDocument(role)
		if err != nil {
			return err
		}
		if unlocked, _ := toInt64(state["unlocked"]); unlocked == 0 {
			return fmt.Errorf("%w: 拳脚系统还未开启", errBadRequest)
		}
		if reset, _ := toInt64(data["reset"]); reset != 0 {
			state["guaji"] = nil
			result = map[string]any{}
			return storeStateDocument(role, fistKey, state)
		}
		guaji, ok := state["guaji"].(map[string]any)
		if !ok || guaji == nil {
			return fmt.Errorf("%w: 当前没有拳脚修行", errBadRequest)
		}
		startRaw, hasStart := data["startTime"]
		speedRaw, hasSpeed := data["speedUpTime"]
		if !hasStart && !hasSpeed {
			return fmt.Errorf("%w: 缺少时间参数", errBadRequest)
		}
		if hasStart {
			value, ok := toInt64(startRaw)
			if !ok || value <= 0 || value > m.service.now() {
				return fmt.Errorf("%w: 开始时间无效", errBadRequest)
			}
			guaji["startTime"] = value
		}
		if hasSpeed {
			value, ok := toInt64(speedRaw)
			if !ok || value < 0 {
				return fmt.Errorf("%w: 加速时间无效", errBadRequest)
			}
			guaji["speedUpTime"] = value
		}
		state["guaji"] = guaji
		result = guaji
		return storeStateDocument(role, fistKey, state)
	})
	if err != nil {
		m.failErr(w, r, err)
		return
	}
	m.ok(w, r, map[string]any{"guajiInfo": result})
}

// handleGMFistAll 一键升满拳脚：分支阅历/潜思/固身元气/感悟/见解/心得页/技巧。
// 数值取自客户端表 (branchLevel 最高 exp 133171, techniqueLevel 最高 10 级)。
func (m *Module) handleGMFistAll(w http.ResponseWriter, r *http.Request) {
	if _, err := m.decodeBody(r); err != nil {
		m.failErr(w, r, err)
		return
	}
	account := officialAccount(r)
	userID := officialUser(r)
	var branches map[string]any
	err := m.service.update(r.Context(), account, userID, func(role *roledata.Role) error {
		state, err := fistDocument(role)
		if err != nil {
			return err
		}
		state["unlocked"] = true
		state["starterExpGranted"] = true
		exp, ok := state["branchExp"].(map[string]any)
		if !ok || exp == nil {
			exp = map[string]any{}
			state["branchExp"] = exp
		}
		branches = make(map[string]any, len(fistBranchTypes))
		for _, branch := range fistBranchTypes {
			exp[branch] = fistBranchMaxExp
			branches[branch] = fistBranchMaxExp
		}
		state["reflectExp"] = fistPointMax
		state["accpoint"] = fistPointMax
		state["feelPoint"] = fistPointMax
		state["characterPoint"] = fistPointMax
		state["talentPage"] = fistTalentPageMax
		state["tili"] = int64(1000)
		state["tiliMax"] = int64(1000)
		state["cleared"] = map[string]any{}
		tech, ok := state["techLv"].(map[string]any)
		if !ok || tech == nil {
			tech = map[string]any{}
			state["techLv"] = tech
		}
		for _, id := range fistTechniqueIDs {
			tech[id] = fistTechniqueMaxLevel
		}
		return storeStateDocument(role, fistKey, state)
	})
	if err != nil {
		m.failErr(w, r, err)
		return
	}
	m.ok(w, r, map[string]any{
		"branches":       branches,
		"reflectExp":     fistPointMax,
		"accpoint":       fistPointMax,
		"techniques":     len(fistTechniqueIDs),
		"feelPoint":      fistPointMax,
		"characterPoint": fistPointMax,
		"talentPage":     fistTalentPageMax,
	})
}
