package hanguptask

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"sync"
	"testing"
	"time"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
)

// hangExtra 构造包含四个必填结算输入的 start/hang extra。
func hangExtra(overrides map[string]any) map[string]any {
	out := map[string]any{
		"kongfu":          100,
		"luck":            3,
		"inheritAddition": 0,
		"shiSiZhenValue":  0,
	}
	for key, value := range overrides {
		out[key] = value
	}
	return out
}

func TestStartReplayAndPersistence(t *testing.T) {
	env := newTestEnv(t)

	start := mustOK(t, env.call(http.MethodPost, pathStart, map[string]any{
		"task_id": "1001",
		"version": 0,
		"extra":   hangExtra(map[string]any{"kongfu": 100, "luck": 3}),
	}))
	startedAt := intAt(t, start, "start_time")
	if want := env.now.Unix(); startedAt != want {
		t.Fatalf("start_time = %d, want %d", startedAt, want)
	}
	version := intAt(t, start, "version")
	if version != 1 {
		t.Fatalf("version = %d, want 1", version)
	}

	// 同一请求重放: 回放同一任务, 不新插一行。
	replay := mustOK(t, env.call(http.MethodPost, pathStart, map[string]any{
		"task_id": "1001",
		"version": 0,
	}))
	if got := intAt(t, replay, "version"); got != version {
		t.Fatalf("replay version = %d, want %d", got, version)
	}
	if got := intAt(t, replay, "start_time"); got != startedAt {
		t.Fatalf("replay start_time = %d, want %d", got, startedAt)
	}

	st := env.state()
	if got := len(st.Tasks); got != 1 {
		t.Fatalf("tasks = %d rows, want 1", got)
	}
	active := st.activeTask()
	if active == nil {
		t.Fatal("no running task persisted")
	}
	if active.TaskID != "1001" || active.StartTime != startedAt {
		t.Fatalf("persisted task = %+v, want task 1001 at %d", *active, startedAt)
	}
	if got := active.EndTime1; got != startedAt+maxHangTime {
		t.Fatalf("end_time1 = %d, want %d", got, startedAt+maxHangTime)
	}
	if got, ok := toInt64(active.Extra["kongfu"]); !ok || got != 100 {
		t.Fatalf("extra.kongfu = %v, want 100", active.Extra["kongfu"])
	}

	// 另一条任务不能覆盖进行中的任务。
	failOf(t, env.call(http.MethodPost, pathStart, map[string]any{
		"task_id": "1002",
		"version": 0,
	}), codeBusiness, "已有进行中的挂机任务")

	// 新 roledata.Service 重新读存档也能看到任务。
	fresh := env.freshState()
	if got := fresh.activeTask(); got == nil || got.TaskID != "1001" {
		t.Fatalf("fresh state active task = %+v, want 1001", got)
	}
}

func TestStartValidation(t *testing.T) {
	env := newTestEnv(t)
	failOf(t, env.call(http.MethodPost, pathStart, map[string]any{}), codeBusiness, "参数错误")
	failOf(t, env.call(http.MethodPost, pathStart, map[string]any{"task_id": "1001"}), codeBusiness, "参数错误")
	failOf(t, env.call(http.MethodPost, pathStart, map[string]any{
		"task_id": "1001",
		"version": 0,
		"extra":   "not-an-object",
	}), codeBusiness, "参数错误")
	failOf(t, env.call(http.MethodPost, pathStart, map[string]any{
		"task_id": "1001",
		"version": -1,
	}), codeBusiness, "参数错误")
	failOf(t, env.call(http.MethodPost, pathStart, map[string]any{
		"task_id": "1001",
		"version": 0,
		"extra":   map[string]any{"kongfu": 100, "luck": 3},
	}), codeBusiness, "挂机参数异常，请重试")
	failOf(t, env.call(http.MethodPost, pathStart, map[string]any{
		"task_id": "1001",
		"version": 0,
		"extra":   map[string]any{"kongfu": 100, "luck": 3, "inheritAddition": "x", "shiSiZhenValue": 0},
	}), codeBusiness, "挂机参数异常，请重试")

	// 校验失败不建任务。
	if got := len(env.state().Tasks); got != 0 {
		t.Fatalf("tasks = %d rows, want 0 after invalid starts", got)
	}
}

func TestConcurrentStartIsIdempotent(t *testing.T) {
	env := newTestEnv(t)
	const workers = 8

	plain, err := json.Marshal(map[string]any{"task_id": "1001", "version": 0, "extra": hangExtra(nil)})
	if err != nil {
		t.Fatal(err)
	}
	encrypted, err := env.proto.BusinessBytes(plain)
	if err != nil {
		t.Fatal(err)
	}

	var wg sync.WaitGroup
	start := make(chan struct{})
	responses := make(chan map[string]any, workers)
	failures := make(chan error, workers)
	wg.Add(workers)
	for range workers {
		go func() {
			defer wg.Done()
			<-start
			req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, env.server.URL+pathStart, bytes.NewReader(encrypted))
			if err != nil {
				failures <- err
				return
			}
			req.Header.Set("uuid", testAccount)
			req.Header.Set("userid", strconv.FormatInt(testUserID, 10))
			resp, err := env.server.Client().Do(req)
			if err != nil {
				failures <- err
				return
			}
			defer func() { _ = resp.Body.Close() }()
			raw, err := io.ReadAll(resp.Body)
			if err != nil {
				failures <- err
				return
			}
			decrypted, err := env.proto.DecryptBusiness(raw)
			if err != nil {
				failures <- err
				return
			}
			var out map[string]any
			if err := json.Unmarshal(decrypted, &out); err != nil {
				failures <- err
				return
			}
			responses <- out
		}()
	}
	close(start)
	wg.Wait()
	close(responses)
	close(failures)
	for err := range failures {
		t.Fatalf("concurrent start: %v", err)
	}

	version := int64(-1)
	for response := range responses {
		data := mustOK(t, response)
		got := intAt(t, data, "version")
		if version < 0 {
			version = got
			continue
		}
		if got != version {
			t.Fatalf("concurrent start version = %d, want %d", got, version)
		}
	}
	st := env.state()
	if got := len(st.Tasks); got != 1 {
		t.Fatalf("tasks = %d rows, want 1 after concurrent starts", got)
	}
}

func TestStopBoundedElapsed(t *testing.T) {
	env := newTestEnv(t)
	startData := mustOK(t, env.call(http.MethodPost, pathStart, map[string]any{
		"task_id": "1001",
		"version": 0,
		"extra":   hangExtra(nil),
	}))
	startedAt := intAt(t, startData, "start_time")
	version := intAt(t, startData, "version")

	// 客户端谎报 100 小时后的完成时间; 服务端按 72 小时封顶。
	env.advance(100 * time.Hour)
	stop := mustOK(t, env.call(http.MethodPost, pathStop, map[string]any{
		"task_id": "1001",
		"version": version,
		"extra": map[string]any{
			"calStartTime":  startedAt - 1000,
			"calFinishTime": env.now.Unix() + 100000,
		},
		"reward": map[string]any{"money": 5000, "exp": 12.5, "pot": 0, "bad": -1},
	}))
	if got, want := intAt(t, stop, "end_time"), startedAt+maxHangTime; got != want {
		t.Fatalf("end_time = %d, want %d (72h cap)", got, want)
	}
	if got := intAt(t, stop, "elapsed"); got != maxHangTime {
		t.Fatalf("elapsed = %d, want %d", got, maxHangTime)
	}
	reward := objectAt(t, stop, "reward")
	if got := numberAt(t, reward, "money"); got != 5000 {
		t.Fatalf("reward.money = %v, want 5000", got)
	}
	if _, exists := reward["bad"]; exists {
		t.Fatalf("negative reward value must be dropped (reward = %v)", reward)
	}

	// 收益只留痕, 不写角色货币。
	if got := env.role().Int("money"); got != 1200 {
		t.Fatalf("role money = %d, want 1200 (server must not pay hangup reward)", got)
	}

	st := env.state()
	if got := st.activeTask(); got != nil {
		t.Fatalf("active task still running after stop: %+v", *got)
	}
	task := st.taskByVersion(version)
	if task == nil || task.State != taskStateFinished {
		t.Fatalf("task after stop = %+v, want finished", task)
	}
	if task.EndTime2 != startedAt+maxHangTime {
		t.Fatalf("task end_time2 = %d, want %d", task.EndTime2, startedAt+maxHangTime)
	}

	// 停止重放: 回放同一结算, 不再改档。
	replay := mustOK(t, env.call(http.MethodPost, pathStop, map[string]any{
		"task_id": "1001",
		"version": version,
		"reward":  map[string]any{"money": 999999},
	}))
	if got, want := intAt(t, replay, "end_time"), startedAt+maxHangTime; got != want {
		t.Fatalf("replay end_time = %d, want %d", got, want)
	}
	if got := intAt(t, replay, "elapsed"); got != maxHangTime {
		t.Fatalf("replay elapsed = %d, want %d", got, maxHangTime)
	}
	if got := numberAt(t, objectAt(t, replay, "reward"), "money"); got != 5000 {
		t.Fatalf("replay reward.money = %v, want original 5000", got)
	}

	// 未知任务改为幻影零奖励结算 (errcode 0 + phantom=true)，让客户端能收尾。
	phantom := mustOK(t, env.call(http.MethodPost, pathStop, map[string]any{
		"task_id": "9999",
		"version": 99,
	}))
	if got, _ := phantom["phantom"].(bool); !got {
		t.Fatalf("phantom stop = %v, want phantom=true", phantom)
	}
	if got := objectAt(t, phantom, "reward"); len(got) != 0 {
		t.Fatalf("phantom reward = %v, want zero/empty", got)
	}
	if got := len(env.state().Tasks); got < 1 {
		t.Fatalf("phantom stop must not touch existing tasks")
	}

	// 停止后可以重新开始, 版本号继续递增。
	next := mustOK(t, env.call(http.MethodPost, pathStart, map[string]any{
		"task_id": "1001",
		"version": version,
		"extra":   hangExtra(nil),
	}))
	nextVersion := intAt(t, next, "version")
	if nextVersion != version+1 {
		t.Fatalf("next version = %d, want %d", nextVersion, version+1)
	}
	nextStart := intAt(t, next, "start_time")

	// calFinishTime 只能把结算时间往回收。
	env.advance(3 * time.Hour)
	early := mustOK(t, env.call(http.MethodPost, pathStop, map[string]any{
		"task_id": "1001",
		"version": nextVersion,
		"extra":   map[string]any{"calFinishTime": nextStart + 1800},
	}))
	if got := intAt(t, early, "elapsed"); got != 1800 {
		t.Fatalf("early elapsed = %d, want 1800", got)
	}
}

func TestYashiTime(t *testing.T) {
	env := newTestEnv(t)
	startData := mustOK(t, env.call(http.MethodPost, pathStart, map[string]any{
		"task_id": "1001",
		"version": 0,
		"extra":   hangExtra(nil),
	}))
	startedAt := intAt(t, startData, "start_time")
	version := intAt(t, startData, "version")

	// 没有雅士: 即使挂机已进行一段时间, data 也是空数组而不是 null。
	env.advance(time.Hour)
	none := arrayDataOf(t, env.call(http.MethodGet, pathYashi+"?version=1", nil))
	if len(none) != 0 {
		t.Fatalf("yashi time without privilege = %v, want empty array", none)
	}

	expiry := startedAt + 10*3600
	env.setYashi(expiry)
	items := arrayDataOf(t, env.call(http.MethodGet, pathYashi+"?version=1", nil))
	if len(items) != 1 {
		t.Fatalf("yashi time = %v, want one interval", items)
	}
	if got := intAt(t, items[0], "start_time"); got != startedAt {
		t.Fatalf("yashi start_time = %d, want %d", got, startedAt)
	}
	if got := intAt(t, items[0], "end_time"); got != startedAt+3600 {
		t.Fatalf("yashi end_time = %d, want %d", got, startedAt+3600)
	}

	// 走到雅士到期之后: 区间收在雅士到期时刻。
	env.advance(19 * time.Hour)
	items = arrayDataOf(t, env.call(http.MethodGet, pathYashi+"?version=1", nil))
	if got := intAt(t, items[0], "end_time"); got != expiry {
		t.Fatalf("expired yashi end_time = %d, want %d", got, expiry)
	}

	// 雅士比 72h 封顶更久: 区间收在 start+72h。
	env.setYashi(startedAt + 200*3600)
	env.advance(80 * time.Hour)
	items = arrayDataOf(t, env.call(http.MethodGet, pathYashi+"?version=1", nil))
	if got, want := intAt(t, items[0], "end_time"), startedAt+maxHangTime; got != want {
		t.Fatalf("capped yashi end_time = %d, want %d", got, want)
	}

	// 官方注册为 POST; 同一处理逻辑也要能用 POST 调。
	posted := arrayDataOf(t, env.call(http.MethodPost, pathYashi, map[string]any{"version": version}))
	if len(posted) != 1 {
		t.Fatalf("POST yashi time = %v, want one interval", posted)
	}

	// 停止后历史任务仍可按版本查雅士时段。
	mustOK(t, env.call(http.MethodPost, pathStop, map[string]any{
		"task_id": "1001",
		"version": version,
	}))
	after := arrayDataOf(t, env.call(http.MethodGet, pathYashi+"?version=1", nil))
	if len(after) != 1 {
		t.Fatalf("yashi time after stop = %v, want one interval", after)
	}

	// 未知版本: 官方 errcode 2 参数异常。
	failOf(t, env.call(http.MethodGet, pathYashi+"?version=999", nil), codeInvalid, "参数异常")
	// 缺少 version。
	failOf(t, env.call(http.MethodGet, pathYashi, nil), codeBusiness, "参数错误")
}

func TestRecordClickDaily(t *testing.T) {
	env := newTestEnv(t)

	first := mustOK(t, env.call(http.MethodPost, pathClick, map[string]any{
		"task_id": "clickA",
		"extra":   map[string]any{"from": "ui"},
		"reward":  map[string]any{"money": 10},
	}))
	if got := intAt(t, first, "count"); got != 1 {
		t.Fatalf("first click count = %d, want 1", got)
	}
	if got, _ := first["day"].(string); got != env.now.Format(clickDayLayout) {
		t.Fatalf("day = %q, want %q", got, env.now.Format(clickDayLayout))
	}

	second := mustOK(t, env.call(http.MethodPost, pathClick, map[string]any{
		"task_id": "clickA",
	}))
	if got := intAt(t, second, "count"); got != 2 {
		t.Fatalf("second click count = %d, want 2", got)
	}

	// 未知任务也认账 (客户端只看 errcode)。
	mustOK(t, env.call(http.MethodPost, pathClick, map[string]any{"task_id": "unknown"}))

	// 跨日归零。
	env.advance(24 * time.Hour)
	nextDay := mustOK(t, env.call(http.MethodPost, pathClick, map[string]any{"task_id": "clickA"}))
	if got := intAt(t, nextDay, "count"); got != 1 {
		t.Fatalf("next-day click count = %d, want 1", got)
	}

	st := env.freshState()
	record, ok := st.Click["clickA"]
	if !ok {
		t.Fatal("click record not persisted")
	}
	if record.Day != env.now.Format(clickDayLayout) || record.Count != 1 {
		t.Fatalf("persisted click record = %+v, want day %s count 1", record, env.now.Format(clickDayLayout))
	}
}

func TestRecordClickValidation(t *testing.T) {
	env := newTestEnv(t)
	failOf(t, env.call(http.MethodPost, pathClick, map[string]any{}), codeBusiness, "参数错误")
	failOf(t, env.call(http.MethodPost, pathClick, map[string]any{"task_id": ""}), codeBusiness, "参数错误")
	failOf(t, env.call(http.MethodPost, pathClick, map[string]any{
		"task_id": "clickA",
		"extra":   "not-an-object",
	}), codeBusiness, "参数错误")
	if got := len(env.state().Click); got != 0 {
		t.Fatalf("click map = %d entries, want 0 after invalid requests", got)
	}
}

func TestUploadAbnormalIdempotent(t *testing.T) {
	env := newTestEnv(t)
	taskStart := env.now.Unix() - 3600

	mustOK(t, env.call(http.MethodPost, pathAbnormal, map[string]any{
		"task_id":       "repair",
		"version":       5,
		"taskStartTime": taskStart,
		"extra":         map[string]any{"kongfu": 88},
	}))

	st := env.state()
	active := st.activeTask()
	if active == nil {
		t.Fatal("no running task after abnormal upload")
	}
	if active.TaskID != "repair" || active.Version != 5 || active.StartTime != taskStart {
		t.Fatalf("repaired task = %+v", *active)
	}
	if !active.Abnormal {
		t.Fatal("repaired task must be marked abnormal")
	}
	if got := len(st.Abnormal); got != 1 {
		t.Fatalf("abnormal rows = %d, want 1", got)
	}
	if got := active.EndTime1; got != taskStart+maxHangTime {
		t.Fatalf("end_time1 = %d, want %d", got, taskStart+maxHangTime)
	}

	// 同一任务同版本重放: 成功且不重复记异常。
	mustOK(t, env.call(http.MethodPost, pathAbnormal, map[string]any{
		"task_id":       "repair",
		"version":       5,
		"taskStartTime": taskStart,
	}))
	if got := len(env.state().Abnormal); got != 1 {
		t.Fatalf("abnormal rows after replay = %d, want 1", got)
	}

	// 修复后的任务可以被雅士查询和停止结算。
	items := arrayDataOf(t, env.call(http.MethodGet, pathYashi+"?version=5", nil))
	if len(items) != 0 {
		t.Fatalf("yashi time without privilege = %v, want empty", items)
	}
	mustOK(t, env.call(http.MethodPost, pathStop, map[string]any{
		"task_id": "repair",
		"version": 5,
	}))
}

func TestUploadAbnormalValidation(t *testing.T) {
	env := newTestEnv(t)
	base := map[string]any{"task_id": "repair", "version": 3}

	missingStart := map[string]any{"task_id": "repair", "version": 3}
	failOf(t, env.call(http.MethodPost, pathAbnormal, missingStart), codeBusiness, "参数异常")

	past := map[string]any{"task_id": "repair", "version": 3, "taskStartTime": 0}
	failOf(t, env.call(http.MethodPost, pathAbnormal, past), codeBusiness, "参数异常")

	future := map[string]any{
		"task_id":       "repair",
		"version":       3,
		"taskStartTime": env.now.Unix() + 3600,
	}
	failOf(t, env.call(http.MethodPost, pathAbnormal, future), codeBusiness, "参数异常")

	negative := map[string]any{
		"task_id":       "repair",
		"version":       -1,
		"taskStartTime": env.now.Unix() - 60,
	}
	failOf(t, env.call(http.MethodPost, pathAbnormal, negative), codeBusiness, "参数异常")

	if got := len(env.state().Abnormal); got != 0 {
		t.Fatalf("abnormal rows = %d, want 0 after invalid uploads", got)
	}

	// 先合法上传一条, 之后不同版本/任务的上传按官方"每个 uid 一条"拒绝。
	base["taskStartTime"] = env.now.Unix() - 60
	mustOK(t, env.call(http.MethodPost, pathAbnormal, base))
	failOf(t, env.call(http.MethodPost, pathAbnormal, map[string]any{
		"task_id":       "other",
		"version":       4,
		"taskStartTime": env.now.Unix() - 30,
	}), codeBusiness, "参数异常")
	if got := len(env.state().Abnormal); got != 1 {
		t.Fatalf("abnormal rows = %d, want 1", got)
	}
}

func TestUploadAbnormalConflicts(t *testing.T) {
	env := newTestEnv(t)
	mustOK(t, env.call(http.MethodPost, pathStart, map[string]any{
		"task_id": "running",
		"version": 0,
		"extra":   hangExtra(nil),
	}))
	failOf(t, env.call(http.MethodPost, pathAbnormal, map[string]any{
		"task_id":       "repair",
		"version":       3,
		"taskStartTime": env.now.Unix() - 60,
	}), codeBusiness, "已有进行中的挂机任务")
	if got := len(env.state().Abnormal); got != 0 {
		t.Fatalf("abnormal rows = %d, want 0 after conflict", got)
	}
}

func TestUploadAbnormalRepairsSameTask(t *testing.T) {
	env := newTestEnv(t)
	start := mustOK(t, env.call(http.MethodPost, pathStart, map[string]any{
		"task_id": "1001",
		"version": 0,
		"extra":   hangExtra(nil),
	}))
	version := intAt(t, start, "version")
	repairStart := env.now.Unix() - 120

	// 同一任务的版本漂移: 允许修回, 任务仍只有一条。
	mustOK(t, env.call(http.MethodPost, pathAbnormal, map[string]any{
		"task_id":       "1001",
		"version":       version + 4,
		"taskStartTime": repairStart,
	}))
	st := env.state()
	if got := len(st.Tasks); got != 1 {
		t.Fatalf("tasks = %d rows, want 1", got)
	}
	active := st.activeTask()
	if active == nil || active.Version != version+4 || active.StartTime != repairStart {
		t.Fatalf("repaired active task = %+v", active)
	}
}

func TestCorruptStateRejected(t *testing.T) {
	env := newTestEnv(t)
	env.update(func(role *roledata.Role) error {
		role.SetString(stateKey, "{not json")
		return nil
	})
	failOf(t, env.call(http.MethodPost, pathStart, map[string]any{
		"task_id": "1001",
		"version": 0,
	}), codeBusiness, "挂机数据读取失败")
}

// TestStartVersionExhausted 覆盖版本号上界: 状态里的 next_version 已到
// maxTaskVersion 时不再加一, 避免溢出或丢精度。
func TestStartVersionExhausted(t *testing.T) {
	env := newTestEnv(t)
	env.update(func(role *roledata.Role) error {
		st, err := loadState(role)
		if err != nil {
			return err
		}
		st.NextVersion = maxTaskVersion
		return saveState(role, st)
	})

	failOf(t, env.call(http.MethodPost, pathStart, map[string]any{
		"task_id": "1001",
		"version": 0,
		"extra":   hangExtra(nil),
	}), codeBusiness, "任务版本已耗尽")

	if got := len(env.state().Tasks); got != 0 {
		t.Fatalf("tasks = %d rows, want 0 after exhausted version", got)
	}
}

// TestVersionCeilingRejected 确认开始与异常上报两个写入入口都拒绝客户端
// 回传的上界版本, 且拒绝后不留下任务、异常记录或 next_version。
func TestVersionCeilingRejected(t *testing.T) {
	env := newTestEnv(t)

	failOf(t, env.call(http.MethodPost, pathStart, map[string]any{
		"task_id": "1001",
		"version": maxTaskVersion,
		"extra":   hangExtra(nil),
	}), codeBusiness, "参数错误")

	failOf(t, env.call(http.MethodPost, pathAbnormal, map[string]any{
		"task_id":       "repair",
		"version":       maxTaskVersion,
		"taskStartTime": env.now.Unix() - 60,
	}), codeBusiness, "参数异常")

	st := env.state()
	if len(st.Tasks) != 0 || len(st.Abnormal) != 0 || st.NextVersion != 0 {
		t.Fatalf("state after rejected ceiling versions = %+v", st)
	}
}

// TestAbnormalHighVersionSettlesAndResumes 覆盖上界附近的完整链路:
// 异常上报 (上界-1) → 结算 → 再次开始 (分配上界版本) → 结算 → 再次开始
// 明确报"任务版本已耗尽", 不再溢出成负版本。
func TestAbnormalHighVersionSettlesAndResumes(t *testing.T) {
	env := newTestEnv(t)
	repairStart := env.now.Unix() - 600

	mustOK(t, env.call(http.MethodPost, pathAbnormal, map[string]any{
		"task_id":       "repair",
		"version":       maxTaskVersion - 1,
		"taskStartTime": repairStart,
	}))
	if got := env.state().NextVersion; got != maxTaskVersion-1 {
		t.Fatalf("next_version after abnormal = %d, want %d", got, maxTaskVersion-1)
	}

	env.advance(time.Minute)
	mustOK(t, env.call(http.MethodPost, pathStop, map[string]any{
		"task_id": "repair",
		"version": maxTaskVersion - 1,
	}))

	start := mustOK(t, env.call(http.MethodPost, pathStart, map[string]any{
		"task_id": "next",
		"version": maxTaskVersion - 1,
		"extra":   hangExtra(nil),
	}))
	if got := intAt(t, start, "version"); got != maxTaskVersion {
		t.Fatalf("assigned version = %d, want %d", got, maxTaskVersion)
	}

	env.advance(time.Minute)
	mustOK(t, env.call(http.MethodPost, pathStop, map[string]any{
		"task_id": "next",
		"version": maxTaskVersion,
	}))

	failOf(t, env.call(http.MethodPost, pathStart, map[string]any{
		"task_id": "again",
		"version": 0,
		"extra":   hangExtra(nil),
	}), codeBusiness, "任务版本已耗尽")

	st := env.state()
	if st.NextVersion != maxTaskVersion {
		t.Fatalf("next_version = %d, want %d", st.NextVersion, maxTaskVersion)
	}
	for _, task := range st.Tasks {
		if task.Version < 0 {
			t.Fatalf("negative task version persisted: %+v", task)
		}
	}
}

func TestInfoReflectsActiveTaskAndClicks(t *testing.T) {
	env := newTestEnv(t)

	empty := mustOK(t, env.call(http.MethodGet, pathInfo, nil))
	if empty["task_id"] != "" || intAt(t, empty, "start_time") != 0 || intAt(t, empty, "version") != 0 {
		t.Fatalf("empty info = %v", empty)
	}

	start := mustOK(t, env.call(http.MethodPost, pathStart, map[string]any{
		"task_id": "1001",
		"version": 0,
		"extra":   hangExtra(map[string]any{"kongfu": 100, "luck": 2}),
	}))
	version := intAt(t, start, "version")

	info := mustOK(t, env.call(http.MethodPost, pathInfo, map[string]any{}))
	if info["task_id"] != "1001" {
		t.Fatalf("info task_id = %v", info["task_id"])
	}
	if got := intAt(t, info, "start_time"); got != intAt(t, start, "start_time") {
		t.Fatalf("info start_time = %d, want %d", got, intAt(t, start, "start_time"))
	}
	if got := intAt(t, info, "version"); got != version {
		t.Fatalf("info version = %d, want %d", got, version)
	}
	extra := objectAt(t, info, "extra")
	if numberAt(t, extra, "kongfu") != 100 {
		t.Fatalf("info extra = %v", extra)
	}

	mustOK(t, env.call(http.MethodPost, pathClick, map[string]any{"task_id": "1001"}))
	info = mustOK(t, env.call(http.MethodPost, pathInfo, map[string]any{}))
	click := objectAt(t, info, "click_daily")
	record, ok := click["1001"].([]any)
	if !ok || len(record) != 2 {
		t.Fatalf("click_daily = %v", click)
	}
	if record[1] != float64(1) {
		t.Fatalf("click count = %v, want 1", record[1])
	}

	mustOK(t, env.call(http.MethodPost, pathStop, map[string]any{
		"task_id": "1001",
		"version": version,
	}))
	info = mustOK(t, env.call(http.MethodGet, pathInfo, nil))
	if info["task_id"] != "" || intAt(t, info, "start_time") != 0 {
		t.Fatalf("info after stop = %v", info)
	}
	if got := intAt(t, info, "version"); got != version {
		t.Fatalf("info version after stop = %d, want %d", got, version)
	}
}
