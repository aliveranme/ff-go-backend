package tasksystem

import (
	"strconv"
	"testing"
	"time"

	"aliveranme.io/ff-go-backend/internal/modules/wallet"
)

// testNow 是任务配置窗口 (20261126-20261211) 内的固定时间;
// 2026-12-06 是周日, 属于 2026-11-30 那一周。
func testNow() time.Time {
	return time.Date(2026, 12, 6, 12, 0, 0, 0, time.Local)
}

func TestTaskListEncrypted(t *testing.T) {
	env := newTestEnv(t, testNow())
	env.seedSelf(t)

	data := mustData(t, env.call(t, "/api/v5/get_task_list", map[string]any{}))
	record, ok := data["task22"].(map[string]any)
	if !ok {
		t.Fatalf("task22 is %T, want object (data = %v)", data["task22"], data)
	}
	if state := numberAt(record, "state"); state != weeklyOpen {
		t.Fatalf("weekly state = %d, want %d", state, weeklyOpen)
	}
	if uid := numberAt(record, "uid"); uid != testUserID {
		t.Fatalf("weekly uid = %d, want %d", uid, testUserID)
	}
	extra, ok := record["extra"].(map[string]any)
	if !ok {
		t.Fatalf("extra is %T, want object", record["extra"])
	}
	if points := numberAt(extra, "gujiPoint"); points != 0 {
		t.Fatalf("gujiPoint = %d, want 0", points)
	}

	// 再次访问只读回同一条周记录, 不重复建账。
	again := mustData(t, env.call(t, "/api/v5/get_task_list", map[string]any{}))
	againRecord := again["task22"].(map[string]any)
	if numberAt(againRecord, "state") != weeklyOpen {
		t.Fatalf("second read state = %v", againRecord["state"])
	}
	if numberAt(againRecord, "dcount") != 0 || numberAt(againRecord, "zcount") != 0 {
		t.Fatalf("second read counters = %v", againRecord)
	}
	getData := mustData(t, env.callGet(t, "/api/v5/get_task_list", nil))
	getRecord, ok := getData["task22"].(map[string]any)
	if !ok || numberAt(getRecord, "state") != weeklyOpen || numberAt(getRecord, "uid") != testUserID {
		t.Fatalf("GET task22 = %v", getData["task22"])
	}
}

// taskTypePool 返回配置窗口内全部任务类型 (客户端 taskList 参数)。
func (e *testEnv) taskTypePool() []string {
	seen := map[string]struct{}{}
	out := make([]string, 0)
	for _, conf := range e.module.content.tasksInWindow(e.clock.now) {
		if _, ok := seen[conf.TaskType]; ok {
			continue
		}
		seen[conf.TaskType] = struct{}{}
		out = append(out, conf.TaskType)
	}
	return out
}

// trainingStateForTest 读取主角色当前的历练账。
func (e *testEnv) trainingStateForTest(t *testing.T, activityID string) *trainingState {
	t.Helper()
	role, err := e.roles.Load(t.Context(), testAccount, testUserID)
	if err != nil {
		t.Fatalf("loading role: %v", err)
	}
	st := loadState(role)
	return st.training(activityID)
}

func TestTrainingPointAndReward(t *testing.T) {
	env := newTestEnv(t, testNow())
	env.seedSelf(t)
	pool := env.taskTypePool()

	// 2026-12-06 / seq 0 抽到 yiwen(2)+chuangmen(2)+tiaoxi(1) = 5 分。
	for _, tid := range []string{"yiwen", "chuangmen", "tiaoxi"} {
		response := env.call(t, "/api/v5/add_training_task_point", map[string]any{
			"tid":      tid,
			"taskList": pool,
		})
		if code := numberAt(response, "errcode"); code != 0 {
			t.Fatalf("add point(%s) errcode = %v, response = %v", tid, response["errcode"], response)
		}
		if _, hasData := response["data"]; hasData {
			t.Fatalf("add point(%s) returned data, want empty success", tid)
		}
	}

	state := env.trainingStateForTest(t, "trainingtask")
	if state.Point != 5 {
		t.Fatalf("training point = %d, want 5", state.Point)
	}
	if state.CompletionTimes != 3 {
		t.Fatalf("completion times = %d, want 3", state.CompletionTimes)
	}
	if len(state.Done) != 3 {
		t.Fatalf("done tasks = %v, want 3 entries", state.Done)
	}

	claim := mustData(t, env.call(t, "/api/v5/get_training_task_reward", map[string]any{
		"activity_id":     "trainingtask",
		"activityId":      "trainingtask",
		"rid":             1,
		"giftId":          1000,
		"isEmail":         0,
		"dataVer":         1,
		"currencyVersion": 1,
	}))
	rewards, ok := claim["reward"].([]any)
	if !ok || len(rewards) != 2 {
		t.Fatalf("reward = %v, want 2 rows", claim["reward"])
	}
	if version := numberAt(claim, "dataVer"); version <= 0 {
		t.Fatalf("dataVer = %d, want positive", version)
	}
	if version := numberAt(claim, "currencyVersion"); version != 2 {
		t.Fatalf("currencyVersion = %d, want 2", version)
	}
	if got := env.roleCurrency(t, "ningshendan"); got != 50 {
		t.Fatalf("ningshendan = %d, want 50", got)
	}
	if got := env.roleCurrency(t, "yinpiao"); got != 100 {
		t.Fatalf("yinpiao = %d, want 100", got)
	}

	// 同一档位重放: 官方回 "已领取过该奖励", 且不再落账。
	replay := env.call(t, "/api/v5/get_training_task_reward", map[string]any{
		"activity_id": "trainingtask",
		"rid":         1,
		"giftId":      1000,
	})
	mustErr(t, replay)
	if got := env.roleCurrency(t, "ningshendan"); got != 50 {
		t.Fatalf("ningshendan after replay = %d, want 50", got)
	}
}

func TestTrainingRefreshEncrypted(t *testing.T) {
	env := newTestEnv(t, testNow())
	env.seedSelf(t)
	pool := env.taskTypePool()

	refreshed := mustData(t, env.call(t, "/api/v5/refresh_training_task_list", map[string]any{
		"activity_id": "trainingtask",
		"activityId":  "trainingtask",
		"taskList":    pool,
	}))
	if got := numberAt(refreshed, "completion_times"); got != 0 {
		t.Fatalf("completion_times = %d, want 0", got)
	}
	rows := taskList(t, refreshed)
	if len(rows) != 3 {
		t.Fatalf("task_list length = %d, want 3", len(rows))
	}
	for _, row := range rows {
		if name, _ := row["name"].(string); name == "" {
			t.Fatalf("task row name missing: %v", row)
		}
		if desc, _ := row["desc"].(string); desc == "" {
			t.Fatalf("task row desc missing: %v", row)
		}
		if score := numberAt(row, "score"); score <= 0 {
			t.Fatalf("task row score = %d, want positive", score)
		}
		if state := numberAt(row, "state"); state != 0 {
			t.Fatalf("task row state = %d, want 0", state)
		}
	}
	if got := env.yuanbao(t); got != testYuanbao-100 {
		t.Fatalf("yuanbao = %d, want %d", got, testYuanbao-100)
	}

	// 完成刷新后的三单, 累计它们各自的 needpoints。
	byID := map[int64]task{}
	for _, conf := range env.module.content.tasksInWindow(env.clock.now) {
		byID[conf.ID] = conf
	}
	var wantPoint int64
	for _, row := range rows {
		wantPoint += max(1, byID[numberAt(row, "id")].NeedPoints)
	}
	for _, row := range rows {
		id := numberAt(row, "id")
		conf, ok := byID[id]
		if !ok {
			t.Fatalf("task id %d missing from config", id)
		}
		response := env.call(t, "/api/v5/add_training_task_point", map[string]any{
			"tid":      conf.TaskType,
			"taskList": pool,
		})
		if code := numberAt(response, "errcode"); code != 0 {
			t.Fatalf("add point(%s) errcode = %v", conf.TaskType, response["errcode"])
		}
	}
	state := env.trainingStateForTest(t, "trainingtask")
	if state.Point != wantPoint || state.CompletionTimes != 3 {
		t.Fatalf("training state = point %d / completions %d, want %d/3", state.Point, state.CompletionTimes, wantPoint)
	}

	// 今日完成数已达上限, 再刷新会被拒。
	blocked := env.call(t, "/api/v5/refresh_training_task_list", map[string]any{
		"activity_id": "trainingtask",
		"taskList":    pool,
	})
	if code := mustErr(t, blocked); code != 1 {
		t.Fatalf("blocked refresh errcode = %d, want 1", code)
	}
	if got := env.yuanbao(t); got != testYuanbao-100 {
		t.Fatalf("yuanbao after blocked refresh = %d, want %d", got, testYuanbao-100)
	}

	// 跨天后任务列表重置, 免费档位再次可刷新。
	env.clock.now = env.clock.now.AddDate(0, 0, 1)
	next := mustData(t, env.call(t, "/api/v5/refresh_training_task_list", map[string]any{
		"activity_id": "trainingtask",
		"taskList":    pool,
	}))
	if got := len(taskList(t, next)); got != 3 {
		t.Fatalf("next-day task_list length = %d, want 3", got)
	}
}

func TestSameMenpaiListEncrypted(t *testing.T) {
	env := newTestEnv(t, testNow())
	env.seedSelf(t)
	env.seedPeers(t, 5)

	body := map[string]any{
		"type":       0,
		"menpai":     "huashan",
		"task_level": 2,
		"task_name":  "师门任务",
		"task_id":    "task-teacher-1",
	}
	data := mustData(t, env.call(t, "/api/v5/get_same_menpai_user_list", body))
	users, ok := data["user_list"].([]any)
	if !ok || len(users) != 3 {
		t.Fatalf("user_list = %v, want 3 rows", data["user_list"])
	}
	for _, raw := range users {
		row := raw.(map[string]any)
		if name, _ := row["username"].(string); len(name) < 4 || name[:4] != "Peer" {
			t.Fatalf("username = %v, want Peer*", row["username"])
		}
		if got := numberAt(row, "dsc"); got != 4 {
			t.Fatalf("dsc = %d, want 4", got)
		}
		reward, ok := row["reward"].(map[string]any)
		if !ok || len(reward) != 1 {
			t.Fatalf("reward = %v, want one resource", row["reward"])
		}
		for key, amount := range reward {
			if key != "money" && key != "yuanbao" {
				t.Fatalf("reward key = %q", key)
			}
			if amount.(float64) <= 0 {
				t.Fatalf("reward amount = %v, want positive", amount)
			}
		}
		if spend, _ := row["spend_time"].(float64); spend <= 0 {
			t.Fatalf("spend_time = %v, want positive", row["spend_time"])
		}
	}
	if got := numberAt(data, "refreshCount"); got != 0 {
		t.Fatalf("refreshCount = %d, want 0", got)
	}
	if got := numberAt(data, "yuanbao"); got != 0 {
		t.Fatalf("yuanbao = %d, want 0", got)
	}

	// 第 1 次刷新免费, 名单重建且计数 +1。
	refreshed := mustData(t, env.call(t, "/api/v5/get_same_menpai_user_list", map[string]any{
		"type":       1,
		"menpai":     "huashan",
		"task_level": 2,
		"task_name":  "师门任务",
		"task_id":    "task-teacher-1",
	}))
	if got := numberAt(refreshed, "refreshCount"); got != 1 {
		t.Fatalf("refreshCount = %d, want 1", got)
	}
	if got := len(refreshed["user_list"].([]any)); got != 3 {
		t.Fatalf("refreshed user_list length = %d, want 3", got)
	}

	badType := env.call(t, "/api/v5/get_same_menpai_user_list", map[string]any{
		"type": 3, "menpai": "huashan", "task_level": 2, "task_name": "x", "task_id": "y",
	})
	if code := mustErr(t, badType); code != 2 {
		t.Fatalf("bad type errcode = %d, want 2", code)
	}
	missing := env.call(t, "/api/v5/get_same_menpai_user_list", map[string]any{
		"type": 0, "menpai": "huashan", "task_level": 2, "task_name": "x",
	})
	mustErr(t, missing)
}

func TestZhipaiRewardOnce(t *testing.T) {
	env := newTestEnv(t, testNow())
	now := env.clock.now.Unix()
	record := `{"zhipai":{"records":{` +
		`"TX1":{"rewardId":"TX1","userid":1,"username":"Self",` +
		`"taskId":"task-teacher-1","taskName":"师门任务","fromUserid":7,"fromUsername":"Boss",` +
		`"reward":{"money":1000},"isDone":true,"isGet":false,"updateTime":` + strconv.FormatInt(now, 10) + `},` +
		`"TX2":{"rewardId":"TX2","userid":1,"username":"Self",` +
		`"taskId":"task-teacher-1","taskName":"师门任务","fromUserid":8,"fromUsername":"Boss2",` +
		`"reward":{"money":500},"isDone":true,"isGet":false,"updateTime":` + strconv.FormatInt(now, 10) + `},` +
		`"TX3":{"rewardId":"TX3","userid":1,"username":"Self",` +
		`"taskId":"task-teacher-1","taskName":"师门任务","fromUserid":9,"fromUsername":"Boss3",` +
		`"reward":{"money":500},"isDone":true,"isGet":false,"updateTime":` + strconv.FormatInt(now, 10) + `}}}}`
	document := `{"userid":1,"name":"Self","lv":600,"menpai":"huashan","currencyVersion":2,` +
		`"_tasksystem":` + strconv.Quote(record) + `}`
	env.seedRole(t, testAccount, testUserID, document)
	if _, err := env.ledger.Credit(t.Context(), wallet.Entry{
		IdempotencyKey: "seed-yuanbao",
		AccountID:      testAccount,
		RoleID:         "1",
		Currency:       wallet.AccountCurrency,
		Amount:         testYuanbao,
		Reference:      "test-seed",
	}); err != nil {
		t.Fatalf("seeding yuanbao: %v", err)
	}

	claimed := mustData(t, env.call(t, "/api/v5/get_zhipai_task_reward", map[string]any{"reward_id": "TX1"}))
	if got := numberAt(claimed, "money"); got != 1000 {
		t.Fatalf("reward money = %d, want 1000", got)
	}
	if got := env.roleCurrency(t, "money"); got != 1000 {
		t.Fatalf("role money = %d, want 1000", got)
	}

	replay := env.call(t, "/api/v5/get_zhipai_task_reward", map[string]any{"reward_id": "TX1"})
	mustErr(t, replay)
	if got := env.roleCurrency(t, "money"); got != 1000 {
		t.Fatalf("role money after replay = %d, want 1000", got)
	}

	// 每日上限 2 次: 第二笔成功后, 第三笔被上限拒绝 (官方错误码 4)。
	if data := mustData(t, env.call(t, "/api/v5/get_zhipai_task_reward", map[string]any{"reward_id": "TX2"})); numberAt(data, "money") != 500 {
		t.Fatalf("second reward = %v, want money 500", data)
	}
	if got := env.roleCurrency(t, "money"); got != 1500 {
		t.Fatalf("role money after two claims = %d, want 1500", got)
	}
	limited := env.call(t, "/api/v5/get_zhipai_task_reward", map[string]any{"reward_id": "TX3"})
	if code := mustErr(t, limited); code != 4 {
		t.Fatalf("limited errcode = %d, want 4", code)
	}

	unknown := env.call(t, "/api/v5/get_zhipai_task_reward", map[string]any{"reward_id": "NOPE"})
	mustErr(t, unknown)
}

func TestTrainingPanelSharesLedgerWithPoint(t *testing.T) {
	env := newTestEnv(t, testNow())
	env.seedSelf(t)
	pool := env.taskTypePool()

	panel := mustData(t, env.call(t, "/api/v5/get_training_task_list", map[string]any{
		"activityId": "trainingtask",
		"taskList":   pool,
	}))
	tasks, ok := panel["task_list"].([]any)
	if !ok || len(tasks) != 3 {
		t.Fatalf("task_list = %v, want 3 tasks", panel["task_list"])
	}
	rewards, ok := panel["reward_list"].([]any)
	if !ok || len(rewards) != 5 {
		t.Fatalf("reward_list len = %d, want 5", len(rewards))
	}
	if poolList, ok := panel["reward_pool_list"].(map[string]any); !ok || len(poolList) == 0 {
		t.Fatalf("reward_pool_list = %v", panel["reward_pool_list"])
	}

	// 完成面板上的三单后, 面板积分/完成数应与 add_training_task_point 同一账本。
	for _, raw := range tasks {
		row := raw.(map[string]any)
		tid, _ := row["tasktype"].(string)
		response := env.call(t, "/api/v5/add_training_task_point", map[string]any{
			"tid":      tid,
			"taskList": pool,
		})
		if code := numberAt(response, "errcode"); code != 0 {
			t.Fatalf("add point(%s) errcode = %v", tid, response["errcode"])
		}
	}
	after := mustData(t, env.call(t, "/api/v5/get_training_task_list", map[string]any{
		"activityId": "trainingtask",
		"taskList":   pool,
	}))
	if got := numberAt(after, "point"); got <= 0 {
		t.Fatalf("panel point after completions = %d, want positive", got)
	}
	if got := numberAt(after, "completion_times"); got != 3 {
		t.Fatalf("panel completion_times = %d, want 3", got)
	}
	firstReward := after["reward_list"].([]any)[0].(map[string]any)
	if got := numberAt(firstReward, "state"); got != 1 {
		t.Fatalf("first reward state = %d, want claimable (1)", got)
	}
	// 未知活动仍回 errcode 1。
	if resp := env.call(t, "/api/v5/get_training_task_list", map[string]any{
		"activityId": "nope", "taskList": pool,
	}); numberAt(resp, "errcode") == 0 {
		t.Fatalf("unknown activity accepted: %v", resp)
	}
}

func TestTrainingPointRejectsForeignTaskPool(t *testing.T) {
	env := newTestEnv(t, testNow())
	env.seedSelf(t)
	pool := env.taskTypePool()

	// 用不包含面板任务的池子加分, 不应串档加分。
	foreign := []any{"not-a-real-task-type"}
	for _, tid := range []string{"yiwen", "tiaoxi", "chuangmen"} {
		response := env.call(t, "/api/v5/add_training_task_point", map[string]any{
			"tid":      tid,
			"taskList": foreign,
		})
		if code := numberAt(response, "errcode"); code != 0 {
			t.Fatalf("add point errcode = %v", response["errcode"])
		}
	}
	state := env.trainingStateForTest(t, "trainingtask")
	if state.Point != 0 || state.CompletionTimes != 0 {
		t.Fatalf("foreign pool added points: %+v", state)
	}
	// 正常任务池仍可加分。
	response := env.call(t, "/api/v5/add_training_task_point", map[string]any{
		"tid":      pool[0],
		"taskList": pool,
	})
	if code := numberAt(response, "errcode"); code != 0 {
		t.Fatalf("valid pool errcode = %v", response["errcode"])
	}
}

func TestTrainingPointUsesLastPanelActivity(t *testing.T) {
	env := newTestEnv(t, testNow())
	env.seedSelf(t)
	pool := env.taskTypePool()

	// 先打开 trainingtask1 面板; 之后不带 activityId 的加分必须落 trainingtask1, 不能串到第一个活动。
	panel := mustData(t, env.call(t, "/api/v5/get_training_task_list", map[string]any{
		"activityId": "trainingtask1",
		"taskList":   pool,
	}))
	tasks, _ := panel["task_list"].([]any)
	if len(tasks) == 0 {
		t.Fatal("trainingtask1 panel returned no tasks")
	}
	row := tasks[0].(map[string]any)
	tid, _ := row["tasktype"].(string)
	times := numberAt(row, "cnumber")
	if times < 1 {
		times = 1
	}
	for i := int64(0); i < times; i++ {
		response := env.call(t, "/api/v5/add_training_task_point", map[string]any{
			"tid":      tid,
			"taskList": pool,
		})
		if code := numberAt(response, "errcode"); code != 0 {
			t.Fatalf("add point errcode = %v", response["errcode"])
		}
	}
	state1 := env.trainingStateForTest(t, "trainingtask1")
	state0 := env.trainingStateForTest(t, "trainingtask")
	if state1.Point <= 0 {
		t.Fatalf("trainingtask1 point = %d, want positive", state1.Point)
	}
	if state0.Point != 0 {
		t.Fatalf("trainingtask point = %d, want 0 (must not cross activity)", state0.Point)
	}
}
