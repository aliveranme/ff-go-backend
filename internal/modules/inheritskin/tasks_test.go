package inheritskin

import (
	"testing"
	"time"
)

func TestGujiTaskLifecycle(t *testing.T) {
	env := newTestEnv(t)

	initial := mustData(t, env.call(t, "POST", pathTaskInfo, map[string]any{"task_id": "task22"}))
	if id, _ := initial["task_id"].(string); id != "task22" {
		t.Fatalf("task_id = %v, want task22", initial["task_id"])
	}
	if intAt(initial, "state") != taskStateIdle {
		t.Fatalf("state = %v, want %d", initial["state"], taskStateIdle)
	}
	if extra := objectOf(initial["extra"]); extra["gujiPoint"] == nil {
		t.Fatalf("extra = %v, want gujiPoint", initial["extra"])
	}

	// 未接取时不能完成/提交。
	mustErr(t, env.call(t, "POST", pathFinishTask, map[string]any{"task_id": "task22"}), 2, "任务未接取")
	mustErr(t, env.call(t, "POST", pathSubmitTask, map[string]any{"task_id": "task22"}), 2, "任务未接取")
	mustErr(t, env.call(t, "POST", pathResetTask, map[string]any{"task_id": "task22"}), 1, "未接取状态")

	accepted := mustData(t, env.call(t, "POST", pathAcceptTask, map[string]any{
		"task_id": "task22",
		"extra":   map[string]any{"roleLv": 800, "luck": 1, "kongfu": 2, "exp": 3},
	}))
	if intAt(accepted, "state") != taskStateTake {
		t.Fatalf("state = %v, want %d", accepted["state"], taskStateTake)
	}
	if extra := objectOf(accepted["extra"]); intAt(extra, "roleLv") != 800 {
		t.Fatalf("extra.roleLv = %v, want 800", extra["roleLv"])
	}
	mustErr(t, env.call(t, "POST", pathAcceptTask, map[string]any{"task_id": "task22"}), 2, "已接取")

	// 已接取状态不能重置 (官方 errcode 2)。
	mustErr(t, env.call(t, "POST", pathResetTask, map[string]any{"task_id": "task22"}), 2, "已接取状态")

	finished := mustData(t, env.call(t, "POST", pathFinishTask, map[string]any{
		"task_id": "task22",
		"extra":   map[string]any{"gujiPoint": 400},
	}))
	if intAt(finished, "state") != taskStateFinish {
		t.Fatalf("state = %v, want %d", finished["state"], taskStateFinish)
	}
	if extra := objectOf(finished["extra"]); intAt(extra, "gujiPoint") != 400 {
		t.Fatalf("extra.gujiPoint = %v, want 400", extra["gujiPoint"])
	}

	// 重置已完成的任务: 回到已接取且清空积分。
	reset := mustData(t, env.call(t, "POST", pathResetTask, map[string]any{"task_id": "task22"}))
	if intAt(reset, "state") != taskStateTake {
		t.Fatalf("state after reset = %v, want %d", reset["state"], taskStateTake)
	}
	if extra := objectOf(reset["extra"]); intAt(extra, "gujiPoint") != 0 {
		t.Fatalf("extra.gujiPoint after reset = %v, want 0", extra["gujiPoint"])
	}

	// 重新跑一遍并提交。
	mustData(t, env.call(t, "POST", pathFinishTask, map[string]any{
		"task_id": "task22",
		"extra":   map[string]any{"gujiPoint": 400},
	}))
	submitted := mustData(t, env.call(t, "POST", pathSubmitTask, map[string]any{"task_id": "task22"}))
	task := objectOf(submitted["task"])
	if intAt(task, "state") != taskStateSubmit {
		t.Fatalf("state = %v, want %d", task["state"], taskStateSubmit)
	}
	if intAt(task, "zcount") != 1 {
		t.Fatalf("zcount = %v, want 1", task["zcount"])
	}
	reward := objectOf(submitted["reward"])
	server := objectOf(reward["server"])
	items := objectOf(server["selfCreatedItems"])
	if intAt(items, "glczwanquanchongzhi001") != 1 {
		t.Fatalf("reward items = %v, want 复思之书 x1", items)
	}
	if got := env.propCount(t, "glczwanquanchongzhi001"); got != 1 {
		t.Fatalf("prop count = %d, want 1", got)
	}

	// 重复提交 / 提交后接取 / 提交后重置。
	mustErr(t, env.call(t, "POST", pathSubmitTask, map[string]any{"task_id": "task22"}), 1, "任务已提交")
	mustErr(t, env.call(t, "POST", pathAcceptTask, map[string]any{"task_id": "task22"}), 3, "周期内已提交")
	mustErr(t, env.call(t, "POST", pathResetTask, map[string]any{"task_id": "task22"}), 3, "已提交状态")
}

func TestGujiTaskRejectsUnknownMilestone(t *testing.T) {
	env := newTestEnv(t)
	mustData(t, env.call(t, "POST", pathAcceptTask, map[string]any{
		"task_id": "task22",
		"extra":   map[string]any{"roleLv": 800},
	}))
	mustData(t, env.call(t, "POST", pathFinishTask, map[string]any{
		"task_id": "task22",
		"extra":   map[string]any{"gujiPoint": 123},
	}))
	mustErr(t, env.call(t, "POST", pathSubmitTask, map[string]any{"task_id": "task22"}), 4, "任务异常")
}

func TestGujiTaskWeeklyRollover(t *testing.T) {
	env := newTestEnv(t)
	mustData(t, env.call(t, "POST", pathAcceptTask, map[string]any{
		"task_id": "task22",
		"extra":   map[string]any{"roleLv": 800},
	}))
	mustData(t, env.call(t, "POST", pathFinishTask, map[string]any{
		"task_id": "task22",
		"extra":   map[string]any{"gujiPoint": 400},
	}))
	mustData(t, env.call(t, "POST", pathSubmitTask, map[string]any{"task_id": "task22"}))

	env.clock.Advance(7 * 24 * time.Hour)
	rolled := mustData(t, env.call(t, "POST", pathTaskInfo, map[string]any{"task_id": "task22"}))
	if intAt(rolled, "state") != taskStateIdle {
		t.Fatalf("state after week rollover = %v, want %d", rolled["state"], taskStateIdle)
	}
	if intAt(rolled, "zcount") != 1 {
		t.Fatalf("zcount after rollover = %v, want 1 (累积提交次数保留)", rolled["zcount"])
	}
	mustData(t, env.call(t, "POST", pathAcceptTask, map[string]any{
		"task_id": "task22",
		"extra":   map[string]any{"roleLv": 800},
	}))
}

func TestGujiTaskSubmittedAfterWeekRollover(t *testing.T) {
	env := newTestEnv(t)
	mustData(t, env.call(t, "POST", pathAcceptTask, map[string]any{
		"task_id": "task22",
		"extra":   map[string]any{"roleLv": 800},
	}))
	mustData(t, env.call(t, "POST", pathFinishTask, map[string]any{
		"task_id": "task22",
		"extra":   map[string]any{"gujiPoint": 400},
	}))

	// 上周完成、这周才提交: 官方 errcode 5, 任务刷新, 不发奖。
	env.clock.Advance(7 * 24 * time.Hour)
	response := env.call(t, "POST", pathSubmitTask, map[string]any{"task_id": "task22"})
	if got := intAt(response, "errcode"); got != 5 {
		t.Fatalf("errcode = %d, want 5 (response = %v)", got, response)
	}
	data := objectOf(response["data"])
	task := objectOf(data["task"])
	if intAt(task, "state") != taskStateIdle {
		t.Fatalf("state = %v, want %d", task["state"], taskStateIdle)
	}
	if got := env.propCount(t, "glczwanquanchongzhi001"); got != 0 {
		t.Fatalf("prop count = %d, want 0", got)
	}
}

func TestGujiTaskRejectsOtherTaskIDs(t *testing.T) {
	env := newTestEnv(t)
	mustErr(t, env.call(t, "POST", pathAcceptTask, map[string]any{"task_id": "room"}), 1, "参数错误")
}
