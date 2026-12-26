package gm

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"aliveranme.io/ff-go-backend/internal/modules/hanguptask"
	"aliveranme.io/ff-go-backend/internal/modules/roledata"
	"aliveranme.io/ff-go-backend/internal/modules/wallet"
	"aliveranme.io/ff-go-backend/internal/platform/dataver"
	"aliveranme.io/ff-go-backend/internal/platform/protocol"
)

// callEncrypted 发送一条 FZJH03 加密业务请求并解出 JSON 应答。
func callEncrypted(t *testing.T, proto *protocol.Store, baseURL, method, path string, body map[string]any) map[string]any {
	t.Helper()
	plain := []byte("{}")
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("encoding request body: %v", err)
		}
		plain = encoded
	}
	encrypted, err := proto.BusinessBytes(plain)
	if err != nil {
		t.Fatalf("encrypting request: %v", err)
	}
	req, err := http.NewRequestWithContext(t.Context(), method, baseURL+path, bytes.NewReader(encrypted))
	if err != nil {
		t.Fatalf("creating request: %v", err)
	}
	req.Header.Set("uuid", testAccount)
	req.Header.Set("userid", strconv.FormatInt(testUserID, 10))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	defer func() {
		if err := resp.Body.Close(); err != nil {
			t.Errorf("closing response: %v", err)
		}
	}()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("reading response: %v", err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("%s %s status = %d, want 200", method, path, resp.StatusCode)
	}
	decrypted, err := proto.DecryptBusiness(raw)
	if err != nil {
		t.Fatalf("decrypting response: %v", err)
	}
	var out map[string]any
	if err := json.Unmarshal(decrypted, &out); err != nil {
		t.Fatalf("decoding response: %v", err)
	}
	return out
}

// hangupServer 在 gm 测试服上再挂一个 hanguptask 模块, 验证 GM 写入
// _hangup 后 start/stop/get 等真实接口可读且不丢档。
func hangupServer(t *testing.T, env *testEnv) string {
	t.Helper()
	mux := http.NewServeMux()
	env.module.Register(mux)
	hp, err := hanguptask.New(
		env.roles, dataver.New(0), env.proto,
		slog.New(slog.NewTextHandler(io.Discard, nil)),
		hanguptask.WithClock(func() time.Time { return time.Unix(testNow, 0).In(time.Local) }),
	)
	if err != nil {
		t.Fatalf("hanguptask.New() error = %v", err)
	}
	hp.Register(mux)
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	return server.URL
}

func updateRoleDoc(t *testing.T, env *testEnv, fn func(*roledata.Role) error) {
	t.Helper()
	if err := env.roles.Update(t.Context(), testAccount, testUserID, fn); err != nil {
		t.Fatalf("updating role: %v", err)
	}
}

func TestHangupGMUpdatesRealState(t *testing.T) {
	env := newTestEnv(t, false)
	base := hangupServer(t, env)

	startResp := callEncrypted(t, env.proto, base, http.MethodPost, "/api/v5/start_hang_up_task", map[string]any{
		"task_id": "1001", "version": 0,
		"extra": map[string]any{"kongfu": 100, "luck": 3, "inheritAddition": 0, "shiSiZhenValue": 0},
	})
	startData, ok := startResp["data"].(map[string]any)
	if !ok || intAt(startResp, "errcode") != 0 {
		t.Fatalf("start_hang_up_task = %v", startResp)
	}
	if version := dataInt(t, startData, "version"); version != 1 {
		t.Fatalf("start version = %d, want 1", version)
	}
	// 记一条点击账, GM 改写不能把它丢掉。
	clickResp := callEncrypted(t, env.proto, base, http.MethodPost, "/api/v5/record_click_task", map[string]any{
		"task_id": "1001", "extra": map[string]any{"a": 1}, "reward": map[string]any{"b": 2},
	})
	if intAt(clickResp, "errcode") != 0 {
		t.Fatalf("record_click_task = %v", clickResp)
	}

	// 起点早于 72h 上限: 服务端钳到 now-72h, 并回传实际生效值。
	updateResp := callEncrypted(t, env.proto, base, http.MethodPost, pathUpdateHangTask, map[string]any{
		"version": int64(1),
		"data": map[string]any{
			"task_id":    "1001",
			"start_time": testNow - 1_000_000,
			"end_time1":  testNow + 1_000,
		},
	})
	updateData, ok := updateResp["data"].(map[string]any)
	if !ok || intAt(updateResp, "errcode") != 0 {
		t.Fatalf("test_update_hang_task = %v", updateResp)
	}
	wantStart := testNow - 72*3600
	if got := dataInt(t, updateData, "start_time"); got != wantStart {
		t.Fatalf("clamped start_time = %d, want %d", got, wantStart)
	}
	if got := dataInt(t, updateData, "end_time1"); got != testNow {
		t.Fatalf("clamped end_time1 = %d, want %d", got, testNow)
	}

	role := env.role(t)
	if _, ok := role.Doc[hangupKey].(string); !ok {
		t.Fatalf("_hangup stored as %T, want JSON string", role.Doc[hangupKey])
	}
	state, err := stateDocument(role, hangupKey)
	if err != nil {
		t.Fatalf("decoding _hangup state: %v", err)
	}
	click, _ := state["click"].(map[string]any)
	if _, ok := click["1001"]; !ok {
		t.Fatalf("click ledger lost after GM update: %v", state["click"])
	}

	getResp := callEncrypted(t, env.proto, base, http.MethodPost, pathGetHangTask, map[string]any{"version": int64(1)})
	getData, ok := getResp["data"].(map[string]any)
	if !ok || intAt(getResp, "errcode") != 0 {
		t.Fatalf("test_get_hang_task = %v", getResp)
	}
	if text, _ := getData["task_id"].(string); text != "1001" {
		t.Fatalf("task_id = %v, want 1001", getData["task_id"])
	}
	if got := dataInt(t, getData, "start_time"); got != wantStart {
		t.Fatalf("get start_time = %d, want %d", got, wantStart)
	}
	if extra, ok := getData["extra"].(string); !ok || extra == "" {
		t.Fatalf("get extra = %v, want JSON string", getData["extra"])
	}

	// 不存在的版本按官方回 errcode 2, 且不改档。
	wrong := callEncrypted(t, env.proto, base, http.MethodPost, pathGetHangTask, map[string]any{"version": int64(99)})
	if code, _ := mustFail(t, wrong); code != 2 {
		t.Fatalf("get wrong version errcode = %d, want 2", code)
	}
	wrongUpdate := callEncrypted(t, env.proto, base, http.MethodPost, pathUpdateHangTask, map[string]any{
		"version": int64(99), "data": map[string]any{"start_time": testNow},
	})
	if code, _ := mustFail(t, wrongUpdate); code != 2 {
		t.Fatalf("update wrong version errcode = %d, want 2", code)
	}

	// 真 stop 读取 GM 钳制后的 start_time 复算, 不再纸上任务/幻影结算。
	stopResp := callEncrypted(t, env.proto, base, http.MethodPost, "/api/v5/stop_hang_up_task", map[string]any{
		"task_id": "1001", "version": int64(1),
		"extra": map[string]any{}, "reward": map[string]any{"exp": 1},
	})
	stopData, ok := stopResp["data"].(map[string]any)
	if !ok || intAt(stopResp, "errcode") != 0 {
		t.Fatalf("stop_hang_up_task = %v", stopResp)
	}
	if phantom, _ := stopData["phantom"].(bool); phantom {
		t.Fatalf("stop treated GM-updated task as phantom: %v", stopData)
	}
	if got := dataInt(t, stopData, "elapsed"); got != 72*3600 {
		t.Fatalf("elapsed = %d, want 72h", got)
	}
	afterStop, err := stateDocument(env.role(t), hangupKey)
	if err != nil {
		t.Fatalf("decoding _hangup after stop: %v", err)
	}
	if _, ok := afterStop["last"].(map[string]any); !ok {
		t.Fatalf("stop settlement missing from real state: %v", afterStop)
	}

	// reset 在真实 state 上清 tasks/click/last 并把 next_version 归零。
	resetResp := callEncrypted(t, env.proto, base, http.MethodPost, pathUpdateHangTask, map[string]any{
		"version": int64(1), "data": map[string]any{"reset": int64(1)},
	})
	resetData, ok := resetResp["data"].(map[string]any)
	if !ok || intAt(resetResp, "errcode") != 0 {
		t.Fatalf("reset hangup = %v", resetResp)
	}
	if got := dataInt(t, resetData, "version"); got != 0 {
		t.Fatalf("reset version = %d, want 0", got)
	}
	resetState, err := stateDocument(env.role(t), hangupKey)
	if err != nil {
		t.Fatalf("decoding _hangup after reset: %v", err)
	}
	if tasks, _ := resetState["tasks"].([]any); len(tasks) != 0 {
		t.Fatalf("tasks after reset = %v, want empty", resetState["tasks"])
	}
	if click, _ := resetState["click"].(map[string]any); len(click) != 0 {
		t.Fatalf("click after reset = %v, want empty", resetState["click"])
	}
	if _, exists := resetState["last"]; exists {
		t.Fatalf("last after reset = %v, want cleared", resetState["last"])
	}
	if got, _ := toInt64(resetState["next_version"]); got != 0 {
		t.Fatalf("next_version after reset = %d, want 0", got)
	}
	// 重置后客户端以 version=0 重新开始能与服务端对齐。
	restart := callEncrypted(t, env.proto, base, http.MethodPost, "/api/v5/start_hang_up_task", map[string]any{
		"task_id": "1001", "version": 0,
		"extra": map[string]any{"kongfu": 100, "luck": 3, "inheritAddition": 0, "shiSiZhenValue": 0},
	})
	restartData, ok := restart["data"].(map[string]any)
	if !ok || intAt(restart, "errcode") != 0 {
		t.Fatalf("restart after reset = %v", restart)
	}
	if got := dataInt(t, restartData, "version"); got != 1 {
		t.Fatalf("restart version = %d, want 1", got)
	}
}

func TestUpdateTaskWritesTasksystemWeekly(t *testing.T) {
	env := newTestEnv(t, false)
	data := mustData(t, env.call(t, http.MethodPost, pathUpdateTask, map[string]any{
		"task_id": "task22",
		"data": map[string]any{
			"state": 9, "start_time": 111, "finish_time": 222, "end_time": 333,
			"dcount": 1, "zcount": 2,
			"extra": map[string]any{"gujiPoint": 100, "luck": 5},
		},
	}))
	if text, _ := data["task_id"].(string); text != "task22" {
		t.Fatalf("task_id = %v, want task22", data["task_id"])
	}
	role := env.role(t)
	state, err := stateDocument(role, tasksystemKey)
	if err != nil {
		t.Fatalf("reading tasksystem state: %v", err)
	}
	weekly, _ := state["weekly"].(map[string]any)
	record, ok := weekly["task22"].(map[string]any)
	if !ok {
		t.Fatalf("weekly.task22 missing: %v", weekly)
	}
	for key, want := range map[string]int64{
		"state": 9, "startTime": 111, "finishTime": 222, "endTime": 333, "dcount": 1, "zcount": 2,
	} {
		if got := intAt(record, key); got != want {
			t.Fatalf("weekly.task22.%s = %d, want %d", key, got, want)
		}
	}
	extra, _ := record["extra"].(map[string]any)
	if got := intAt(extra, "gujiPoint"); got != 100 {
		t.Fatalf("extra.gujiPoint = %d, want 100", got)
	}
	if got := intAt(extra, "luck"); got != 5 {
		t.Fatalf("extra.luck = %d, want 5", got)
	}
	// 同一角色档里的其它任务账不能被覆盖。
	zhipai, _ := state["zhipai"].(map[string]any)
	if got := intAt(zhipai, "claimCount"); got != 2 {
		t.Fatalf("zhipai.claimCount = %d, want preserved 2", got)
	}

	response := env.call(t, http.MethodPost, pathUpdateTask, map[string]any{
		"task_id": "room", "data": map[string]any{"state": 1},
	})
	if code, _ := mustFail(t, response); code != 1 {
		t.Fatalf("unknown task errcode = %d, want 1", code)
	}
}

func TestExchangeGoodsValidationAndNegative(t *testing.T) {
	env := newTestEnv(t, false)
	for _, body := range []map[string]any{
		{"itemId": "dingzhiwan", "num": 0},
		{"itemId": "dingzhiwan", "num": -1},
		{"itemId": "dingzhiwan", "num": maxGMItemGrant + 1},
		{"itemId": "forge_all", "num": 0},
		{"itemId": "forge_all", "num": -1},
		{"itemId": "refine_all", "num": 0},
		{"itemId": "sectbuild_max", "num": 0},
	} {
		response := env.call(t, http.MethodPost, pathExchangeGoods, body)
		if code, _ := mustFail(t, response); code != 1 {
			t.Fatalf("%v errcode = %d, want 1", body, code)
		}
	}

	// 负数走 SpendItem: 扣真实库存。
	data := mustData(t, env.call(t, http.MethodPost, pathExchangeGoods, map[string]any{
		"itemId": "ygpill", "num": -1,
	}))
	if got := dataInt(t, data, "count"); got != 1 {
		t.Fatalf("count = %d, want 1", got)
	}
	if got := env.role(t).ItemCount("ygpill"); got != 1 {
		t.Fatalf("ygpill = %d, want 1", got)
	}
	response := env.call(t, http.MethodPost, pathExchangeGoods, map[string]any{
		"itemId": "ygpill", "num": -5,
	})
	if code, _ := mustFail(t, response); code != 1 {
		t.Fatalf("insufficient negative errcode = %d, want 1", code)
	}
	if got := env.role(t).ItemCount("ygpill"); got != 1 {
		t.Fatalf("ygpill after failed spend = %d, want 1", got)
	}
}

func TestOtherSkillAndDeleteFondDreamRoleUseRealState(t *testing.T) {
	env := newTestEnv(t, false)
	mustData(t, env.call(t, http.MethodPost, pathOtherSkill, map[string]any{"skill": "10001"}))
	role := env.role(t)
	if _, ok := role.Doc[dreamWorldKey].(string); !ok {
		t.Fatalf("_dreamworld stored as %T, want JSON string", role.Doc[dreamWorldKey])
	}
	state, err := stateDocument(role, dreamWorldKey)
	if err != nil {
		t.Fatalf("decoding _dreamworld: %v", err)
	}
	owned, _ := state["owned_skills"].(map[string]any)
	if got := intAt(owned, "10001"); got != 1 {
		t.Fatalf("owned_skills.10001 = %d, want 1", got)
	}
	if got := intAt(owned, "old"); got != 1 {
		t.Fatalf("existing owned_skills.old = %d, want preserved 1", got)
	}
	mapshop, err := stateDocument(role, mapshopKey)
	if err != nil {
		t.Fatalf("decoding _mapshop: %v", err)
	}
	dream, _ := mapshop["dream"].(map[string]any)
	skills, _ := dream["skills"].([]any)
	if len(skills) != 2 {
		t.Fatalf("mapshop dream skills = %v, want 2 entries", skills)
	}
	// 重复调用去重。
	mustData(t, env.call(t, http.MethodPost, pathOtherSkill, map[string]any{"skill": "10001"}))
	mapshop, _ = stateDocument(env.role(t), mapshopKey)
	dream, _ = mapshop["dream"].(map[string]any)
	if skills, _ := dream["skills"].([]any); len(skills) != 2 {
		t.Fatalf("mapshop dream skills after repeat = %v, want 2", skills)
	}

	// 南柯对局 status=4 且创建于昨天 00:00 之后: 真正删除。
	deleteResp := mustData(t, env.call(t, http.MethodGet, pathDeleteFondDreamRole, nil))
	if deleted, _ := deleteResp["deleted"].(bool); !deleted {
		t.Fatalf("delete_fond_dream_role deleted = %v, want true", deleteResp["deleted"])
	}
	state, _ = stateDocument(env.role(t), dreamWorldKey)
	if _, exists := state["fond"]; exists {
		t.Fatalf("fond still present after delete: %v", state["fond"])
	}
	if owned, _ := state["owned_skills"].(map[string]any); len(owned) < 2 {
		t.Fatalf("delete_fond_dream_role clobbered other _dreamworld fields: %v", state)
	}

	// status 不是 4 时不删。
	env2 := newTestEnv(t, false)
	updateRoleDoc(t, env2, func(role *roledata.Role) error {
		state, err := stateDocument(role, dreamWorldKey)
		if err != nil {
			return err
		}
		fond, _ := state["fond"].(map[string]any)
		fond["status"] = int64(0)
		return storeStateDocument(role, dreamWorldKey, state)
	})
	keep := mustData(t, env2.call(t, http.MethodGet, pathDeleteFondDreamRole, nil))
	if deleted, _ := keep["deleted"].(bool); deleted {
		t.Fatalf("delete_fond_dream_role deleted unfinished fond run")
	}
	state, _ = stateDocument(env2.role(t), dreamWorldKey)
	if _, exists := state["fond"]; !exists {
		t.Fatalf("unfinished fond run was removed")
	}
}

func TestResetDailyRecordAndZhengjiUseRealState(t *testing.T) {
	env := newTestEnv(t, false)
	mustData(t, env.call(t, http.MethodGet, "/api/v5/resetDailyRecord/1", nil))
	role := env.role(t)
	state, err := stateDocument(role, dailyMiscKey)
	if err != nil {
		t.Fatalf("decoding _dailyMiscState: %v", err)
	}
	respect, _ := state["respect"].(map[string]any)
	if got := intAt(respect, "times"); got != 0 {
		t.Fatalf("respect.times = %d, want 0", got)
	}
	if got := intAt(respect, "point"); got != 0 {
		t.Fatalf("respect.point = %d, want 0", got)
	}
	if roommate, _ := state["roommate"].([]any); len(roommate) != 1 {
		t.Fatalf("roommate = %v, want preserved 1 entry", state["roommate"])
	}
	response := env.call(t, http.MethodGet, "/api/v5/resetDailyRecord/2", nil)
	if code, _ := mustFail(t, response); code != 1 {
		t.Fatalf("unknown reset type errcode = %d, want 1", code)
	}

	data := mustData(t, env.call(t, http.MethodGet, pathCrontabCountZhengji, nil))
	if got := dataInt(t, data, "zhengji"); got != 250 {
		t.Fatalf("crontab_count_zhengji = %d, want 250", got)
	}
}

func TestExamCleanupUsesRealState(t *testing.T) {
	t.Run("delete_all_data", func(t *testing.T) {
		env := newTestEnv(t, false)
		mustData(t, env.call(t, http.MethodGet, pathDeleteAllData, nil))
		role := env.role(t)
		if role.Int("officialType") != 0 || role.Int("officialAchievement") != 0 {
			t.Fatalf("official fields = (%d,%d), want 0", role.Int("officialType"), role.Int("officialAchievement"))
		}
		misc, _ := objectDocument(role, miscKey)
		official, _ := misc["official"].(map[string]any)
		for _, key := range []string{"guanzhi", "zhengji", "fenluDay", "isNormal", "ciguanTill"} {
			if _, exists := official[key]; exists {
				t.Fatalf("_misc.official.%s still present: %v", key, official)
			}
		}
		mapshop, _ := stateDocument(role, mapshopKey)
		exam, _ := mapshop["exam"].(map[string]any)
		if records, _ := exam["records"].(map[string]any); len(records) != 0 {
			t.Fatalf("exam records = %v, want empty", exam["records"])
		}
		daily, _ := stateDocument(role, dailyMiscKey)
		if claims, _ := daily["exam"].(map[string]any); len(claims) != 0 {
			t.Fatalf("daily exam claims = %v, want empty", daily["exam"])
		}
		flags, _ := role.Doc["_timeLimitFlags"].(map[string]any)
		for key := range flags {
			if containsAny(key, "乡试", "省试", "殿试", "科举") {
				t.Fatalf("time limit flag %q not cleared", key)
			}
		}
		if got := intAt(flags, "other"); got != 1 {
			t.Fatalf("unrelated _timeLimitFlags.other = %d, want preserved 1", got)
		}
		for _, key := range []string{"_gmExam", "_gmOfficial", "_gmDaily"} {
			if _, exists := role.Doc[key]; exists {
				t.Fatalf("legacy shadow key %s still present", key)
			}
		}
	})

	t.Run("delete_user_point", func(t *testing.T) {
		env := newTestEnv(t, false)
		mustData(t, env.call(t, http.MethodGet, pathDeleteUserPoint, nil))
		role := env.role(t)
		if role.Int("officialType") != 0 || role.Int("officialAchievement") != 0 {
			t.Fatalf("official fields = (%d,%d), want 0", role.Int("officialType"), role.Int("officialAchievement"))
		}
		misc, _ := objectDocument(role, miscKey)
		official, _ := misc["official"].(map[string]any)
		for _, key := range []string{"guanzhi", "zhengji", "fenluDay", "isNormal"} {
			if _, exists := official[key]; exists {
				t.Fatalf("_misc.official.%s still present", key)
			}
		}
		if _, exists := official["ciguanTill"]; !exists {
			t.Fatalf("delete_user_point should not clear ciguanTill: %v", official)
		}
		mapshop, _ := stateDocument(role, mapshopKey)
		exam, _ := mapshop["exam"].(map[string]any)
		if records, _ := exam["records"].(map[string]any); len(records) != 0 {
			t.Fatalf("exam records = %v, want empty", exam["records"])
		}
	})

	t.Run("delete_user_point_rank", func(t *testing.T) {
		env := newTestEnv(t, false)
		data := mustData(t, env.call(t, http.MethodGet, pathDeleteUserPointRank, nil))
		if got := dataInt(t, data, "cleared"); got != 1 {
			t.Fatalf("cleared = %d, want 1", got)
		}
		role := env.role(t)
		mapshop, _ := stateDocument(role, mapshopKey)
		exam, _ := mapshop["exam"].(map[string]any)
		records, _ := exam["records"].(map[string]any)
		record, _ := records["1"].(map[string]any)
		if _, exists := record["rank"]; exists {
			t.Fatalf("rank still present: %v", record)
		}
		if got := intAt(record, "point"); got != 88 {
			t.Fatalf("point = %d, want preserved 88", got)
		}
		if _, exists := role.Doc["_gmExam"]; exists {
			t.Fatal("legacy _gmExam shadow key was written")
		}
	})

	t.Run("delete_ciguan_redis", func(t *testing.T) {
		env := newTestEnv(t, false)
		mustData(t, env.call(t, http.MethodGet, pathDeleteCiguanRedis, nil))
		role := env.role(t)
		misc, _ := objectDocument(role, miscKey)
		official, _ := misc["official"].(map[string]any)
		if _, exists := official["ciguanTill"]; exists {
			t.Fatalf("ciguanTill still present: %v", official)
		}
		if got := intAt(official, "guanzhi"); got != 3 {
			t.Fatalf("_misc.official.guanzhi = %d, want preserved 3", got)
		}
		if got := intAt(official, "zhengji"); got != 250 {
			t.Fatalf("_misc.official.zhengji = %d, want preserved 250", got)
		}
		if role.Int("officialType") != 3 || role.Int("officialAchievement") != 250 {
			t.Fatalf("official fields = (%d,%d), want preserved", role.Int("officialType"), role.Int("officialAchievement"))
		}
	})
}

func TestWishClearsRealState(t *testing.T) {
	env := newTestEnv(t, false)
	for _, typ := range []string{"1", "2"} {
		mustData(t, env.call(t, http.MethodGet, "/api/v5/test_wish/"+typ, nil))
		if _, exists := env.role(t).Doc["_gmWish"]; exists {
			t.Fatalf("test_wish/%s wrote _gmWish shadow key", typ)
		}
	}

	data := mustData(t, env.call(t, http.MethodGet, "/api/v5/test_wish/3", nil))
	if got := dataInt(t, data, "cleared"); got != 1 {
		t.Fatalf("wish/3 cleared = %d, want 1", got)
	}
	role := env.role(t)
	social, err := objectDocument(role, socialKey)
	if err != nil {
		t.Fatalf("reading _social: %v", err)
	}
	wishes, _ := social["wishes"].([]any)
	wish, _ := wishes[0].(map[string]any)
	if users, _ := wish["wished_users"].([]any); len(users) != 0 {
		t.Fatalf("wished_users = %v, want empty", wish["wished_users"])
	}

	mustData(t, env.call(t, http.MethodGet, "/api/v5/test_wish/4", nil))
	daily, _ := stateDocument(env.role(t), dailyMiscKey)
	if list, _ := daily["roommate"].([]any); len(list) != 0 {
		t.Fatalf("roommate = %v, want empty", daily["roommate"])
	}

	mustData(t, env.call(t, http.MethodGet, "/api/v5/test_wish/5", nil))
	role = env.role(t)
	social, _ = objectDocument(role, socialKey)
	if wishes, _ := social["wishes"].([]any); len(wishes) != 0 {
		t.Fatalf("social.wishes = %v, want empty", social["wishes"])
	}
	mapshop, _ := stateDocument(role, mapshopKey)
	if seventh, ok := mapshop["seventh"].(map[string]any); ok {
		if _, exists := seventh["open_mark"]; exists {
			t.Fatalf("mapshop.seventh.open_mark not cleared: %v", seventh)
		}
	}
}

func TestWishYuanbaoPlanResetsPlanAndConsume(t *testing.T) {
	env := newTestEnv(t, false)
	mustData(t, env.call(t, http.MethodGet, "/api/v5/test_wish/6", nil))
	state, _ := stateDocument(env.role(t), festivalKey)
	if plan, _ := state["plan"].(map[string]any); len(plan) != 0 {
		t.Fatalf("plan after wish/6 = %v, want empty", state["plan"])
	}
	yb, _ := state["ybconsume"].(map[string]any)
	if got := intAt(yb, "spent"); got != 0 {
		t.Fatalf("ybconsume.spent after wish/6 = %d, want 0", got)
	}
	if got, _ := yb["got"].(map[string]any); len(got) != 0 {
		t.Fatalf("ybconsume.got after wish/6 = %v, want empty", yb["got"])
	}
	// 叠金充值账 (total_spend) 不受元宝计划重置影响。
	totalSpend, _ := state["total_spend"].(map[string]any)
	if got := intAt(totalSpend, "spent"); got != 20 {
		t.Fatalf("total_spend.spent = %d, want preserved 20", got)
	}

	// 重新放入 plan/消耗, 验证 type7 只清领取状态不清消耗。
	updateRoleDoc(t, env, func(role *roledata.Role) error {
		state, err := stateDocument(role, festivalKey)
		if err != nil {
			return err
		}
		state["plan"] = map[string]any{"1": int64(1)}
		state["ybconsume"] = map[string]any{"spent": int64(20), "got": map[string]any{"1": int64(1)}}
		return storeStateDocument(role, festivalKey, state)
	})
	mustData(t, env.call(t, http.MethodGet, "/api/v5/test_wish/7", nil))
	state, _ = stateDocument(env.role(t), festivalKey)
	if plan, _ := state["plan"].(map[string]any); len(plan) != 0 {
		t.Fatalf("plan after wish/7 = %v, want empty", state["plan"])
	}
	yb, _ = state["ybconsume"].(map[string]any)
	if got := intAt(yb, "spent"); got != 20 {
		t.Fatalf("ybconsume.spent after wish/7 = %d, want preserved 20", got)
	}
	if got, _ := yb["got"].(map[string]any); len(got) != 0 {
		t.Fatalf("ybconsume.got after wish/7 = %v, want empty", yb["got"])
	}

	mustData(t, env.call(t, http.MethodGet, "/api/v5/test_wish/500", nil))
	state, _ = stateDocument(env.role(t), festivalKey)
	yb, _ = state["ybconsume"].(map[string]any)
	if got := intAt(yb, "spent"); got != 500 {
		t.Fatalf("ybconsume.spent after wish/500 = %d, want 500", got)
	}
	mustData(t, env.call(t, http.MethodGet, "/api/v5/test_wish/300", nil))
	state, _ = stateDocument(env.role(t), festivalKey)
	yb, _ = state["ybconsume"].(map[string]any)
	if got := intAt(yb, "spent"); got != 800 {
		t.Fatalf("ybconsume.spent after wish/300 = %d, want 800", got)
	}
}

func TestSectBuildType6RefreshDoesNotResetTasks(t *testing.T) {
	env := newTestEnv(t, false)
	if _, err := env.ledger.Credit(t.Context(), wallet.Entry{
		IdempotencyKey: "gm-test-gbpoint", AccountID: testAccount,
		RoleID: roleBucket(testUserID), Currency: "gbpoint", Amount: 123, Reference: "test",
	}); err != nil {
		t.Fatalf("crediting gbpoint: %v", err)
	}
	data := mustData(t, env.call(t, http.MethodPost, pathSectBuildAction, map[string]any{
		"type": 6, "number": 0,
	}))
	if got := dataInt(t, data, "gbpoint"); got != 123 {
		t.Fatalf("gbpoint = %d, want real wallet 123", got)
	}
	if refreshed, _ := data["refreshed"].(bool); !refreshed {
		t.Fatalf("refreshed = %v, want true", data["refreshed"])
	}
	teacher, _ := objectDocument(env.role(t), teacherBuildKey)
	if got := intAt(teacher, "taskNumDay"); got != 4 {
		t.Fatalf("taskNumDay after type6 = %d, want preserved 4", got)
	}
	if _, ok := teacher["task"].(map[string]any); !ok {
		t.Fatalf("task after type6 = %v, want preserved", teacher["task"])
	}
	if day, _ := teacher["day"].(string); day != "20260101" {
		t.Fatalf("day after type6 = %q, want preserved 20260101", day)
	}

	// type3 才重置师门日常任务。
	mustData(t, env.call(t, http.MethodPost, pathSectBuildAction, map[string]any{
		"type": 3, "number": 0,
	}))
	teacher, _ = objectDocument(env.role(t), teacherBuildKey)
	if got := intAt(teacher, "taskNumDay"); got != 0 {
		t.Fatalf("taskNumDay after type3 = %d, want 0", got)
	}
	if _, exists := teacher["task"]; exists {
		t.Fatalf("task after type3 = %v, want removed", teacher["task"])
	}
	wantDay := time.Unix(testNow, 0).In(time.Local).Format("2006-01-02")
	if day, _ := teacher["day"].(string); day != wantDay {
		t.Fatalf("day after type3 = %q, want %q", day, wantDay)
	}
}

func TestDeleteInitialMeirongwanClearsFlags(t *testing.T) {
	env := newTestEnv(t, false)
	data := mustData(t, env.call(t, http.MethodGet, pathDeleteInitialMeirongwan, nil))
	if got := dataInt(t, data, "changed"); got != 2 {
		t.Fatalf("changed = %d, want 2", got)
	}
	role := env.role(t)
	flags, _ := role.Doc["_flags"].(map[string]any)
	if _, exists := flags["商城物品使用限制"]; exists {
		t.Fatalf("meirongwan flag still present: %v", flags)
	}
	if got := intAt(flags, "unrelated"); got != 2 {
		t.Fatalf("unrelated flag = %d, want preserved 2", got)
	}
	dayFlags, _ := role.Doc["_dayFlags"].(map[string]any)
	if _, exists := dayFlags["药品使用时间"]; exists {
		t.Fatalf("meirongwan day flag still present: %v", dayFlags)
	}
}
