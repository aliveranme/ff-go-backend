package gm

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
)

// resetTaskTargets 是官方 PublishTask::resetTask 的 type → 真实账本位点。
// 0 指派领取状态 / 1 每日领奖次数 / 2 刷新同门次数 / 3 指派次数 /
// 4 师门贡献点日累计 / 5 师门日常完成次数 / 6 师门商店刷新次数 /
// 7 师门商店货架缓存。
var resetTaskTargets = map[int64][]string{
	0: {"_tasksystem.zhipai.records[].isGet"},
	1: {"_tasksystem.zhipai.claimCount"},
	2: {"_tasksystem.menpai.refreshCount"},
	3: {"_tasksystem.zhipai.publishCount", "_contentFill.zhipai.count"},
	4: {"_shop.devote.today"},
	5: {"_teacherBuild.taskNumDay"},
	6: {"_contentFill.teacherShop.refresh"},
	7: {"_contentFill.teacherShop.items"},
}

// handleResetTask 实现 TaskController::testResetTask/{type}。
func (m *Module) handleResetTask(w http.ResponseWriter, r *http.Request) {
	taskType, err := pathInt(r, "type")
	if err != nil {
		m.fail(w, r, 1, "参数异常")
		return
	}
	keys, ok := resetTaskTargets[taskType]
	if !ok {
		m.fail(w, r, 1, fmt.Sprintf("未知的师门任务类型：%d", taskType))
		return
	}
	account := officialAccount(r)
	userID := officialUser(r)
	err = m.service.update(r.Context(), account, userID, func(role *roledata.Role) error {
		switch taskType {
		case 0:
			state, err := stateDocument(role, tasksystemKey)
			if err != nil {
				return err
			}
			zhipai := mapField(state, "zhipai")
			records := mapField(zhipai, "records")
			for _, raw := range records {
				if record, ok := raw.(map[string]any); ok {
					record["isGet"] = false
				}
			}
			return storeStateDocument(role, tasksystemKey, state)
		case 1:
			state, err := stateDocument(role, tasksystemKey)
			if err != nil {
				return err
			}
			mapField(state, "zhipai")["claimCount"] = int64(0)
			return storeStateDocument(role, tasksystemKey, state)
		case 2:
			state, err := stateDocument(role, tasksystemKey)
			if err != nil {
				return err
			}
			mapField(state, "menpai")["refreshCount"] = int64(0)
			return storeStateDocument(role, tasksystemKey, state)
		case 3:
			tasks, err := stateDocument(role, tasksystemKey)
			if err != nil {
				return err
			}
			mapField(tasks, "zhipai")["publishCount"] = int64(0)
			if err := storeStateDocument(role, tasksystemKey, tasks); err != nil {
				return err
			}
			state, err := objectDocument(role, contentFillKey)
			if err != nil {
				return err
			}
			mapField(state, "zhipai")["count"] = int64(0)
			return storeObjectDocument(role, contentFillKey, state)
		case 4:
			shop := documentMap(role, shopKey)
			devote := mapField(shop, "devote")
			devote["today"] = int64(0)
			// 与 shop 的 05:00 游戏日对齐，重置后当天额度从 0 起算。
			devote["day"] = m.service.gameDay()
			return nil
		case 5:
			teacher, err := objectDocument(role, teacherBuildKey)
			if err != nil {
				return err
			}
			teacher["taskNumDay"] = int64(0)
			teacher["day"] = m.service.gameDayDash()
			return storeObjectDocument(role, teacherBuildKey, teacher)
		case 6:
			state, err := objectDocument(role, contentFillKey)
			if err != nil {
				return err
			}
			mapField(state, "teacherShop")["refresh"] = int64(0)
			return storeObjectDocument(role, contentFillKey, state)
		case 7:
			state, err := objectDocument(role, contentFillKey)
			if err != nil {
				return err
			}
			shop := mapField(state, "teacherShop")
			shop["items"] = []any{}
			shop["sold"] = map[string]any{}
			return storeObjectDocument(role, contentFillKey, state)
		default:
			return fmt.Errorf("%w: unknown task type %d", errBadRequest, taskType)
		}
	})
	if err != nil {
		m.failErr(w, r, err)
		return
	}
	m.ok(w, r, map[string]any{"type": taskType, "keys": keys})
}

// handleUpdateTask 实现 TaskSystemController::testUpdateTask:
// {task_id, data{state,start_time,...}}. 官方 TaskFactory 里本服实现的
// 只有 DigongYiji(task22), 真实账本在角色档 _tasksystem.weekly.task22
// (tasksystem 模块的 JSON 字符串); 客户端 GM 面板写死的就是 task22。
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
	if taskID != "task22" {
		m.fail(w, r, 1, fmt.Sprintf("本服未实现该任务类型的账本：%s", taskID))
		return
	}
	account := officialAccount(r)
	userID := officialUser(r)
	var stored map[string]any
	err = m.service.update(r.Context(), account, userID, func(role *roledata.Role) error {
		state, err := stateDocument(role, tasksystemKey)
		if err != nil {
			return err
		}
		weekly := mapField(state, "weekly")
		record, ok := weekly[taskID].(map[string]any)
		if !ok || record == nil {
			record = map[string]any{"taskId": taskID, "uid": userID, "extra": map[string]any{}}
			weekly[taskID] = record
		}
		record["taskId"] = taskID
		if uid, _ := toInt64(record["uid"]); uid == 0 {
			record["uid"] = userID
		}
		for input, field := range map[string]string{
			"start_time": "startTime", "finish_time": "finishTime", "end_time": "endTime",
			"state": "state", "dcount": "dcount", "zcount": "zcount",
			"startTime": "startTime", "finishTime": "finishTime", "endTime": "endTime",
		} {
			raw, exists := data[input]
			if !exists {
				continue
			}
			value, ok := toInt64(raw)
			if !ok {
				return fmt.Errorf("%w: %s is not a number", errBadRequest, input)
			}
			record[field] = value
		}
		extra, ok := record["extra"].(map[string]any)
		if !ok || extra == nil {
			extra = map[string]any{}
		}
		if incoming, ok := data["extra"].(map[string]any); ok {
			for key, value := range incoming {
				extra[key] = value
			}
		}
		for _, key := range []string{"gujiPoint", "roleLv", "luck", "kongfu", "exp"} {
			if value, exists := data[key]; exists {
				extra[key] = value
			}
		}
		record["extra"] = extra
		stored = record
		return storeStateDocument(role, tasksystemKey, state)
	})
	if err != nil {
		m.failErr(w, r, err)
		return
	}
	m.ok(w, r, map[string]any{"task": stored, "task_id": taskID})
}

// hangupMaxSeconds 与 hanguptask / 官方 TaskConst.MaxHangUpTime 一致。
const hangupMaxSeconds int64 = 72 * 3600

// errHangTaskNotFound 对应官方 testGet/testUpdateHangUpTask 找不到版本号时
// 的 errcode=2 "参数异常"。
var errHangTaskNotFound = errors.New("gm: hangup task not found")

// findHangTask 在 _hangup.tasks 里按版本号定位任务, 返回任务与下标。
func findHangTask(tasks []any, version int64) (map[string]any, int) {
	for index, raw := range tasks {
		task, ok := raw.(map[string]any)
		if !ok || task == nil {
			continue
		}
		if taskVersion, _ := toInt64(task["version"]); taskVersion == version {
			return task, index
		}
	}
	return nil, -1
}

// hangupJSONText 把 _hangup.tasks 里的对象字段转成客户端读取的 JSON 字符串。
func hangupJSONText(value any, empty string) string {
	switch typed := value.(type) {
	case map[string]any:
		if len(typed) == 0 {
			return empty
		}
		encoded, err := json.Marshal(typed)
		if err != nil {
			return empty
		}
		return string(encoded)
	case string:
		return typed
	default:
		return empty
	}
}

func (m *Module) handleGetHangTask(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.failErr(w, r, err)
		return
	}
	version, present, err := intParam(body, "version")
	if err != nil {
		m.fail(w, r, 2, "参数异常")
		return
	}
	if !present {
		m.fail(w, r, 1, "参数错误")
		return
	}
	role, err := m.service.load(r.Context(), officialAccount(r), officialUser(r))
	if err != nil {
		m.failErr(w, r, err)
		return
	}
	state, err := stateDocument(role, hangupKey)
	if err != nil {
		m.failErr(w, r, err)
		return
	}
	tasks, _ := state["tasks"].([]any)
	task, _ := findHangTask(tasks, version)
	if task == nil {
		m.fail(w, r, 2, "参数异常")
		return
	}
	start, _ := toInt64(task["start_time"])
	end1, _ := toInt64(task["end_time1"])
	if end1 <= 0 && start > 0 {
		end1 = start + hangupMaxSeconds
	}
	end2, _ := toInt64(task["end_time2"])
	taskID, _ := stringValue(task["task_id"])
	stateValue, _ := toInt64(task["state"])
	m.ok(w, r, map[string]any{
		"version":    version,
		"task_id":    taskID,
		"start_time": start,
		"end_time1":  end1,
		"end_time2":  end2,
		"state":      stateValue,
		"extra":      hangupJSONText(task["extra"], "{}"),
		"reward":     hangupJSONText(task["reward"], ""),
	})
}

// handleUpdateHangTask 实现 HangUpTaskController::testUpdateHangUpTask:
// {version, data:{task_id,start_time,end_time1,reset}}。
//
// 真实账本是 hanguptask 模块写进角色档的 _hangup JSON 字符串
// {version,next_version,tasks,last,click,abnormal}; 这里按同一形状定位任务、
// 更新开始/结束时间并做 72h 钳制, 应答返回实际生效的 start_time/end_time1
// (客户端成功回调据此覆盖本地开始/结束时间, 见 G7-331)。
func (m *Module) handleUpdateHangTask(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.failErr(w, r, err)
		return
	}
	version, versionPresent, err := intParam(body, "version")
	if err != nil || !versionPresent {
		m.fail(w, r, 1, "参数错误")
		return
	}
	data, ok := objectParam(body, "data")
	if !ok {
		m.fail(w, r, 1, "参数错误")
		return
	}
	reset, _ := toInt64(data["reset"])
	account := officialAccount(r)
	userID := officialUser(r)
	var response map[string]any
	err = m.service.update(r.Context(), account, userID, func(role *roledata.Role) error {
		state, err := stateDocument(role, hangupKey)
		if err != nil {
			return err
		}
		if _, exists := state["version"]; !exists {
			state["version"] = int64(1)
		}
		if reset != 0 {
			// 真实状态上清空进行中/历史任务、点击与最近结算; next_version 归零,
			// 客户端重置后从 version=0 开始的首次 start 会拿到 version=1。
			state["tasks"] = []any{}
			state["click"] = map[string]any{}
			delete(state, "last")
			state["next_version"] = int64(0)
			if err := storeStateDocument(role, hangupKey, state); err != nil {
				return err
			}
			response = map[string]any{
				"version":      int64(0),
				"next_version": int64(0),
				"reset":        true,
			}
			return nil
		}
		tasks, _ := state["tasks"].([]any)
		task, index := findHangTask(tasks, version)
		if task == nil {
			return errHangTaskNotFound
		}
		now := m.service.now()
		if raw, exists := data["task_id"]; exists {
			if id, ok := stringValue(raw); ok && strings.TrimSpace(id) != "" {
				task["task_id"] = strings.TrimSpace(id)
			}
		}
		startRaw, hasStart := data["start_time"]
		var start int64
		if hasStart {
			value, ok := toInt64(startRaw)
			if !ok {
				return fmt.Errorf("%w: start_time is not a number", errBadRequest)
			}
			start = value
		} else {
			start, _ = toInt64(task["start_time"])
		}
		if start <= 0 || start > now {
			start = now
		}
		if start < now-hangupMaxSeconds {
			start = now - hangupMaxSeconds
		}
		task["start_time"] = start
		endRaw, hasEnd := data["end_time1"]
		var end int64
		if hasEnd {
			value, ok := toInt64(endRaw)
			if !ok {
				return fmt.Errorf("%w: end_time1 is not a number", errBadRequest)
			}
			end = value
		} else {
			end, _ = toInt64(task["end_time1"])
		}
		limit := start + hangupMaxSeconds
		if end <= 0 || end > limit {
			end = limit
		}
		if end < start {
			end = start
		}
		task["end_time1"] = end
		if next, _ := toInt64(state["next_version"]); version > next {
			state["next_version"] = version
		}
		tasks[index] = task
		state["tasks"] = tasks
		if err := storeStateDocument(role, hangupKey, state); err != nil {
			return err
		}
		end2, _ := toInt64(task["end_time2"])
		taskID, _ := stringValue(task["task_id"])
		response = map[string]any{
			"version":    version,
			"task_id":    taskID,
			"start_time": start,
			"end_time1":  end,
			"end_time2":  end2,
		}
		return nil
	})
	if errors.Is(err, errHangTaskNotFound) {
		m.fail(w, r, 2, "参数异常")
		return
	}
	if err != nil {
		m.failErr(w, r, err)
		return
	}
	m.ok(w, r, response)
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
