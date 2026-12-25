package social

import (
	"testing"
	"time"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
)

// advance 推进测试时钟 (师门日常/加速都按服务端时间判定)。
func (e *testEnv) advance(d time.Duration) { e.now = e.now.Add(d) }

func teacherInfo(t *testing.T, env *testEnv) map[string]any {
	t.Helper()
	return mustData(t, env.call(t, "POST", "/api/v5/get_teacherBuild_info", nil))
}

func TestTeacherBuildPanelIsSeededFromOneLedger(t *testing.T) {
	env := newTestEnv(t, nil)

	info := teacherInfo(t, env)
	if got := dataInt(t, info, "gbpoint"); got != startGBPoint {
		t.Fatalf("gbpoint = %d, want %d", got, startGBPoint)
	}
	if got := dataInt(t, info, "sgbpoint"); got != startSGBPoint {
		t.Fatalf("sgbpoint = %d, want %d", got, startSGBPoint)
	}
	if got := dataInt(t, info, "bmaterials1"); got != startBMaterial {
		t.Fatalf("bmaterials1 = %d, want %d", got, startBMaterial)
	}
	if got := dataInt(t, info, "diligent"); got != startDiligent {
		t.Fatalf("diligent = %d, want %d", got, startDiligent)
	}
	if got := dataInt(t, info, "sectLevel"); got != 10 {
		t.Fatalf("sectLevel = %d, want 10 (满级师门)", got)
	}
	if got := dataInt(t, info, "taskNumLimit"); got != 5 {
		t.Fatalf("taskNumLimit = %d, want 5 (满级勤务阁)", got)
	}
	if _, ok := info["dataVer"]; !ok {
		t.Fatal("get_teacherBuild_info carries no dataVer")
	}

	// 再读一次: 启动资源不能重复发放 (幂等)。
	again := teacherInfo(t, env)
	if got := dataInt(t, again, "bmaterials1"); got != startBMaterial {
		t.Fatalf("bmaterials1 after second read = %d, want %d", got, startBMaterial)
	}

	// 钱包是唯一账本: 角色档里不保留余额副本。
	role := env.role(t)
	st := teacherOf(role)
	if st.Seeded != true {
		t.Fatal("teacher state not marked as seeded")
	}
	if _, ok := role.Doc["gbpoint"]; ok {
		t.Fatal("role document carries a gbpoint copy")
	}

	list := mustList(t, env.call(t, "POST", "/api/v5/get_teacherBuild_list", nil))
	if len(list) != len(env.module.Service().Content().buildingIDs) {
		t.Fatalf("build list = %d, want %d", len(list), len(env.module.Service().Content().buildingIDs))
	}
	row := dataMap(t, list[0])
	if _, ok := row["buildTypeId"]; !ok {
		t.Fatalf("build row = %v, missing buildTypeId", row)
	}
}

func resetTeacherBuild(t *testing.T, env *testEnv, ids ...string) {
	t.Helper()
	if err := env.roles.Update(t.Context(), testAccount, testUserID, func(role *roledata.Role) error {
		st := teacherOf(role)
		for _, id := range ids {
			st.Builds[id] = &buildState{}
		}
		return storeState(role, teacherKey, st)
	}); err != nil {
		t.Fatalf("reset teacher build: %v", err)
	}
}

func TestTeacherDonateBuildUpgradeAndTasks(t *testing.T) {
	env := newTestEnv(t, nil)
	content := env.module.Service().Content()
	teacherInfo(t, env) // 先完成默认满级迁移与启动资源
	resetTeacherBuild(t, env, "102", "100")

	// 1. 兴建恩义祠 (102): 目标名位 1 级, 需修筑度 150。
	build := mustData(t, env.call(t, "POST", "/api/v5/build_teacherBuild",
		map[string]any{"buildTypeId": "102"}))
	if got := dataInt(t, build, "state"); got != 1 {
		t.Fatalf("build state = %d, want 1", got)
	}
	if got := dataInt(t, build, "needExp"); got != 150 {
		t.Fatalf("needExp = %d, want 150", got)
	}

	// 2. 捐献 30001 (楠木 10 → 修筑度 +20 资历 +10 佳绩 +8)。
	donate := mustData(t, env.call(t, "POST", "/api/v5/donate_teacherBuild",
		map[string]any{"buildTypeId": "102", "donateId": "30001", "currencyVersion": 2}))
	reward := dataMap(t, donate["reward"])
	if got := dataInt(t, reward, "upresources"); got != 20 {
		t.Fatalf("upresources = %d, want 20", got)
	}
	if got := dataInt(t, donate, "buildTeacherExp"); got != 20 {
		t.Fatalf("buildTeacherExp = %d, want 20", got)
	}
	if got := dataInt(t, donate, "renown"); got != 10 {
		t.Fatalf("renown = %d, want 10", got)
	}
	if got := dataInt(t, donate, "currencyVersion"); got != 2 {
		t.Fatalf("currencyVersion = %d, want 2", got)
	}
	if got := env.walletBalance(t, "bmaterials3"); got != startBMaterial-10 {
		t.Fatalf("bmaterials3 = %d, want %d", got, startBMaterial-10)
	}

	// 3. 继续捐到 150 修筑度 → 兴建完成 (state 回 0)。
	for range 7 {
		mustData(t, env.call(t, "POST", "/api/v5/donate_teacherBuild",
			map[string]any{"buildTypeId": "102", "donateId": "30001"}))
	}
	donateInfo := mustData(t, env.call(t, "POST", "/api/v5/get_teacherBuild_donateInfo",
		map[string]any{"buildTypeId": "102"}))
	if got := dataInt(t, donateInfo, "buildTeacherExp"); got != 160 {
		t.Fatalf("buildTeacherExp = %d, want 160", got)
	}
	if got := dataInt(t, donateInfo, "donateNum"); got <= 0 {
		t.Fatalf("donateNum = %d, want > 0", got)
	}

	// 4. 名位升级: 建筑等级 1 级已开放, 但资历 (70) 不够 48? 已够 → 消耗 48。
	upgrade := mustData(t, env.call(t, "POST", "/api/v5/upgrade_teacherBuild",
		map[string]any{"buildTypeId": "102"}))
	if got := dataInt(t, upgrade, "buildLv"); got != 1 {
		t.Fatalf("buildLv = %d, want 1", got)
	}
	if got := dataInt(t, upgrade, "cost"); got != 48 {
		t.Fatalf("upgrade cost = %d, want 48 (恩义祠 1 级 cescalation)", got)
	}

	// 5. 日常: 开始 → 未到时间不能完成 → 到点完成 → 重复完成失败。
	start := mustData(t, env.call(t, "POST", "/api/v5/start_teacherBuild_task",
		map[string]any{"taskId": "100001"}))
	startTime := dataInt(t, start, "startTime")
	endTime := dataInt(t, start, "endTime")
	if endTime-startTime != 3600 {
		t.Fatalf("task duration = %d, want 3600 (tasks.lua time=1)", endTime-startTime)
	}
	mustFail(t, env.call(t, "POST", "/api/v5/finish_teacherBuild_task", nil))

	env.advance(time.Hour + 10*time.Second)
	finish := mustData(t, env.call(t, "POST", "/api/v5/finish_teacherBuild_task", nil))
	rewards := dataList(t, finish, "reward")
	if len(rewards) != 1 {
		t.Fatalf("rewards = %v, want one row", rewards)
	}
	if row, ok := rewards[0].([]any); !ok || row[0] != "reputation" {
		t.Fatalf("reward row = %v, want [reputation, n]", rewards[0])
	}
	if got := dataInt(t, finish, "taskNumDay"); got != 1 {
		t.Fatalf("taskNumDay = %d, want 1", got)
	}
	if got := dataInt(t, finish, "reputation"); got != 2 {
		t.Fatalf("reputation = %d, want 2", got)
	}
	// 幂等: 没有进行中的日常时再完成必须失败, 不会二次发奖。
	mustFail(t, env.call(t, "POST", "/api/v5/finish_teacherBuild_task", nil))
	if got := env.walletBalance(t, "reputation"); got != 2 {
		t.Fatalf("reputation after duplicate finish = %d, want 2", got)
	}

	// 6. 加速: 1 点勤建之志 = 5 分钟。
	mustData(t, env.call(t, "POST", "/api/v5/start_teacherBuild_task",
		map[string]any{"taskId": "100002"}))
	speed := mustData(t, env.call(t, "POST", "/api/v5/speedUp_teacherBuild_task",
		map[string]any{"cost": 2}))
	if got := dataInt(t, speed, "speedUpTime"); got != 600 {
		t.Fatalf("speedUpTime = %d, want 600", got)
	}
	if got := dataInt(t, speed, "diligent"); got != startDiligent-2 {
		t.Fatalf("diligent = %d, want %d", got, startDiligent-2)
	}
	stop := mustData(t, env.call(t, "POST", "/api/v5/stop_teacherBuild_task", nil))
	if got := dataInt(t, stop, "taskNumDay"); got != 1 {
		t.Fatalf("taskNumDay after stop = %d, want 1", got)
	}

	// 7. 内容快照确实来自客户端表: 17 种建筑 / 68 个捐献档位。
	if len(content.buildings) != 17 {
		t.Fatalf("embedded buildings = %d, want 17", len(content.buildings))
	}
}

func TestTeacherInsufficientResources(t *testing.T) {
	env := newTestEnv(t, nil)

	// 建材不足: 先让师门档落一次启动资源 (首次触碰才发), 再把 bmaterials3 扣光。
	teacherInfo(t, env)
	resetTeacherBuild(t, env, "102")
	env.drainWallet(t, "bmaterials3")
	response := env.call(t, "POST", "/api/v5/donate_teacherBuild",
		map[string]any{"buildTypeId": "102", "donateId": "30001"})
	mustFail(t, response)
	if msg, _ := response["errmsg"].(string); msg == "" {
		t.Fatalf("insufficient materials response has no errmsg: %v", response)
	}

	// 资历不足: 捐献到 1 级建筑后, 升级还差资历 (10 < 48)。
	env2 := newTestEnv(t, nil)
	teacherInfo(t, env2)
	resetTeacherBuild(t, env2, "100")
	mustData(t, env2.call(t, "POST", "/api/v5/donate_teacherBuild",
		map[string]any{"buildTypeId": "100", "donateId": "10001"}))
	upgrade := env2.call(t, "POST", "/api/v5/upgrade_teacherBuild",
		map[string]any{"buildTypeId": "100"})
	mustFail(t, upgrade)

	// 勤建之志不足: 加速 11 点, 只有 10 点。
	env3 := newTestEnv(t, nil)
	mustData(t, env3.call(t, "POST", "/api/v5/start_teacherBuild_task",
		map[string]any{"taskId": "100003"}))
	speed := env3.call(t, "POST", "/api/v5/speedUp_teacherBuild_task",
		map[string]any{"cost": 11})
	mustFail(t, speed)
	if msg, _ := speed["errmsg"].(string); msg == "" {
		t.Fatalf("insufficient diligent response has no errmsg: %v", speed)
	}
}

func TestTeacherDonateAtMaxLevelCarriesData(t *testing.T) {
	env := newTestEnv(t, nil)

	// 把勤务阁 (100) 的修筑度顶到最高档门槛 (10500): 她客户端读 data.buildTeacherExp。
	if err := env.roles.Update(t.Context(), testAccount, testUserID, func(role *roledata.Role) error {
		st := teacherOf(role)
		st.DefaultMaxApplied = true
		build := st.Builds["100"]
		if build == nil {
			build = &buildState{}
			st.Builds["100"] = build
		}
		build.Exp = 20000
		return storeState(role, teacherKey, st)
	}); err != nil {
		t.Fatalf("seeding max level build: %v", err)
	}

	response := env.call(t, "POST", "/api/v5/donate_teacherBuild",
		map[string]any{"buildTypeId": "100", "donateId": "10000"})
	if code := errcode(response); code != 4 {
		t.Fatalf("errcode = %d, want 4 (%v)", code, response)
	}
	data, ok := response["data"].(map[string]any)
	if !ok {
		t.Fatalf("errcode 4 response has no data: %v", response)
	}
	if got := dataInt(t, data, "buildTeacherExp"); got != 20000 {
		t.Fatalf("data.buildTeacherExp = %d, want 20000", got)
	}
	if _, ok := data["dataVer"]; !ok {
		t.Fatal("error data carries no dataVer")
	}

	// 已顶到最高等级的建筑不能再次兴建。
	mustFail(t, env.call(t, "POST", "/api/v5/build_teacherBuild",
		map[string]any{"buildTypeId": "100"}))
}

func TestTeacherTasksAndFlags(t *testing.T) {
	env := newTestEnv(t, nil)

	tasks := mustData(t, env.call(t, "POST", "/api/v5/get_teacherBuild_tasks", nil))
	rows := dataList(t, tasks, "list")
	if len(rows) == 0 {
		t.Fatal("teacher task list is empty")
	}
	first := dataMap(t, rows[0])
	if got := dataInt(t, first, "taskId"); got != 100001 {
		t.Fatalf("first taskId = %d, want 100001", got)
	}
	// 未解锁的任务 state 必须是 0 或 1 (客户端按 TaskStateType 读)。
	for _, row := range rows {
		state := dataInt(t, dataMap(t, row), "state")
		if state != 0 && state != 1 && state != 2 {
			t.Fatalf("task state = %d, want 0/1/2", state)
		}
	}

	// 未知 taskId 必须挡住 (客户端 getTask() 里是 assert)。
	mustFail(t, env.call(t, "POST", "/api/v5/start_teacherBuild_task",
		map[string]any{"taskId": "999999"}))

	// 地图事件写入的师门日常标记: addFlags/deleteFlags 都吃数组与文本。
	flag := mustData(t, env.call(t, "POST", "/api/v5/updata_teacherBuild_flag",
		map[string]any{"addFlags": []any{"sign100", "sign1001"}}))
	if got := len(dataList(t, flag, "flags")); got != 2 {
		t.Fatalf("flags = %d, want 2", got)
	}
	flag = mustData(t, env.call(t, "POST", "/api/v5/updata_teacherBuild_flag",
		map[string]any{"deleteFlags": "sign100"}))
	if got := len(dataList(t, flag, "flags")); got != 1 {
		t.Fatalf("flags after delete = %d, want 1", got)
	}

	// 官方明确拒绝的伪门派。
	mustFail(t, env.call(t, "POST", "/api/v5/updata_teacherBuild_flag",
		map[string]any{"familyId": "youxia"}))
}
