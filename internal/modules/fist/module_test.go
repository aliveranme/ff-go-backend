package fist

import (
	"encoding/json"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
)

// 这些测试跑真实加密 HTTP: 请求用 FZJH03 加密, 应答解密后按官方 data 结构断言。

func routePath(pattern string) string {
	_, path, ok := strings.Cut(pattern, " ")
	if !ok {
		return pattern
	}
	return path
}

func TestCreateInfoAndTaskList(t *testing.T) {
	env := newTestEnv(t)

	// 未开启时 get_fist_info 回 errcode 2 (客户端走 callback(false, errmsg))。
	mustErr(t, env.call(t, "POST", routePath(pathFistInfo), nil), 2)

	created := mustData(t, env.call(t, "POST", routePath(pathCreateFistInfo), nil))
	if intAt(created, "dataVer") == 0 {
		t.Fatalf("create dataVer missing: %v", created)
	}
	if got := intAt(created, "accpoint"); got != 0 {
		t.Fatalf("accpoint = %d, want 0", got)
	}
	branches := objectAt(t, created, "branchInfo")
	if len(branches) != len(branchTypes) {
		t.Fatalf("branchInfo has %d branches, want %d", len(branches), len(branchTypes))
	}
	for _, branch := range branchTypes {
		info := objectAt(t, branches, branch)
		// 首次开启送 1 点启动阅历, 正好 1 级。
		if got := intAt(info, "exp"); got != 1 {
			t.Fatalf("branch %s exp = %d, want starter 1", branch, got)
		}
		if got := intAt(info, "costTechnique"); got != 0 {
			t.Fatalf("branch %s costTechnique = %d, want 0", branch, got)
		}
		if len(objectAt(t, info, "techniqueList")) != 0 {
			t.Fatalf("branch %s techniqueList not empty", branch)
		}
	}
	if guaji := objectAt(t, created, "guajiInfo"); len(guaji) != 0 {
		t.Fatalf("guajiInfo = %v, want empty", guaji)
	}

	// 重复 create 不重复送启动阅历。
	again := mustData(t, env.call(t, "POST", routePath(pathCreateFistInfo), nil))
	branch := objectAt(t, objectAt(t, again, "branchInfo"), "10010")
	if got := intAt(branch, "exp"); got != 1 {
		t.Fatalf("second create branch exp = %d, want 1", got)
	}

	tasks := mustData(t, env.call(t, "POST", routePath(pathFistTasks), nil))
	list := arrayAt(t, tasks, "list")
	if len(list) != 146 {
		t.Fatalf("task list = %d rows, want 146", len(list))
	}
	starter := findTask(t, list, "50201010101")
	if got := intAt(starter, "state"); got != 1 {
		t.Fatalf("starter task state = %d, want 1", got)
	}
	locked := findTask(t, list, "50307020003")
	if got := intAt(locked, "state"); got != 0 {
		t.Fatalf("flag task state = %d, want 0", got)
	}
}

func TestTaskLifecycle(t *testing.T) {
	env := newTestEnv(t)
	mustData(t, env.call(t, "POST", routePath(pathCreateFistInfo), nil))

	start := mustData(t, env.call(t, "POST", routePath(pathStartTask), map[string]any{
		"taskId": "50201010101",
	}))
	if got := intAt(start, "startTime"); got != env.clock.Now().Unix() {
		t.Fatalf("startTime = %d, want %d", got, env.clock.Now().Unix())
	}

	// 同一任务不能重复开始。
	duplicate := env.call(t, "POST", routePath(pathStartTask), map[string]any{"taskId": "50201010101"})
	if message := mustErr(t, duplicate, 1); !strings.Contains(message, "已在修行中") {
		t.Fatalf("duplicate start message = %q", message)
	}

	info := mustData(t, env.call(t, "POST", routePath(pathFistInfo), nil))
	guaji := objectAt(t, info, "guajiInfo")
	if guaji["taskId"] != "50201010101" {
		t.Fatalf("guajiInfo = %v", guaji)
	}

	// 未到点不能领。
	early := env.call(t, "POST", routePath(pathFinishTask), map[string]any{
		"taskId": "50201010101", "bagEnough": 1,
	})
	if message := mustErr(t, early, 1); !strings.Contains(message, "还未完成") {
		t.Fatalf("early finish message = %q", message)
	}

	env.clock.Advance(time.Hour)
	finished := mustData(t, env.call(t, "POST", routePath(pathFinishTask), map[string]any{
		"taskId": "50201010101", "bagEnough": 1,
	}))
	reward := arrayAt(t, finished, "reward")
	if len(reward) != 1 {
		t.Fatalf("reward = %v, want one entry", reward)
	}
	entry, ok := reward[0].([]any)
	if !ok {
		t.Fatalf("reward entry is %T", reward[0])
	}
	if got := intAt(map[string]any{"v": entry[0]}, "v"); got != 1 {
		t.Fatalf("reward type = %v, want 1", entry[0])
	}
	if got := intAt(map[string]any{"v": entry[2]}, "v"); got != 10 {
		t.Fatalf("reward amount = %v, want 10", entry[2])
	}

	info = mustData(t, env.call(t, "POST", routePath(pathFistInfo), nil))
	branch := objectAt(t, objectAt(t, info, "branchInfo"), "10010")
	if got := intAt(branch, "exp"); got != 11 {
		t.Fatalf("branch exp = %d, want 11", got)
	}
	if got := intAt(info, "feelPoint"); got != 0 {
		t.Fatalf("feelPoint = %d, want 0", got)
	}

	// 加速: 先因固身元气不足失败, 再真实扣点并把剩余时间缩短 600 秒。
	mustData(t, env.call(t, "POST", routePath(pathStartTask), map[string]any{"taskId": "50201010101"}))
	insufficient := env.call(t, "POST", routePath(pathExpediteTask), map[string]any{
		"taskId": "50201010101", "cost": 2,
	})
	if message := mustErr(t, insufficient, 1); !strings.Contains(message, "固身元气不足") {
		t.Fatalf("expedite message = %q", message)
	}

	env.updateState(t, func(st *state) { st.AccPoint = 100 })
	expedited := mustData(t, env.call(t, "POST", routePath(pathExpediteTask), map[string]any{
		"taskId": "50201010101", "cost": 2,
	}))
	if got := intAt(expedited, "cost"); got != 2 {
		t.Fatalf("expedite cost = %d, want 2", got)
	}
	if got := intAt(expedited, "speedUpTime"); got != 600 {
		t.Fatalf("speedUpTime = %d, want 600", got)
	}

	env.clock.Advance(3000 * time.Second)
	mustData(t, env.call(t, "POST", routePath(pathFinishTask), map[string]any{
		"taskId": "50201010101", "bagEnough": 1,
	}))
	env.updateState(t, func(st *state) {
		if st.AccPoint != 98 {
			t.Errorf("accpoint = %d, want 98", st.AccPoint)
		}
	})

	// 中途终止不发奖励。
	mustData(t, env.call(t, "POST", routePath(pathStartTask), map[string]any{"taskId": "50201010101"}))
	mustData(t, env.call(t, "POST", routePath(pathStopTask), map[string]any{"taskId": "50201010101"}))
	stopped := env.call(t, "POST", routePath(pathStopTask), map[string]any{"taskId": "50201010101"})
	if message := mustErr(t, stopped, 1); !strings.Contains(message, "没有修行中的任务") {
		t.Fatalf("stop message = %q", message)
	}
}

func TestFlagUnlocksTaskAndItemAward(t *testing.T) {
	env := newTestEnv(t)
	mustData(t, env.call(t, "POST", routePath(pathCreateFistInfo), nil))

	locked := env.call(t, "POST", routePath(pathStartTask), map[string]any{"taskId": "50307020003"})
	if message := mustErr(t, locked, 1); !strings.Contains(message, "还未解锁") {
		t.Fatalf("locked start message = %q", message)
	}

	mustData(t, env.call(t, "POST", routePath(pathUpdateFlag), map[string]any{
		"addFlags":    []any{"6020003llk"},
		"deleteFlags": []any{},
	}))
	tasks := mustData(t, env.call(t, "POST", routePath(pathFistTasks), nil))
	if got := intAt(findTask(t, arrayAt(t, tasks, "list"), "50307020003"), "state"); got != 1 {
		t.Fatalf("task state after flag = %d, want 1", got)
	}

	mustData(t, env.call(t, "POST", routePath(pathStartTask), map[string]any{"taskId": "50307020003"}))
	env.clock.Advance(8 * time.Hour)

	// 背包满 (bagEnough=0) 时官方仍允许完成，type=3 道具改走系统邮件。
	mailer := &testMailer{}
	env.module.service.mailer = mailer
	finished := mustData(t, env.call(t, "POST", routePath(pathFinishTask), map[string]any{
		"taskId": "50307020003", "bagEnough": 0,
	}))
	reward := arrayAt(t, finished, "reward")
	if len(reward) != 1 {
		t.Fatalf("reward = %v", reward)
	}
	entry := reward[0].([]any)
	if entry[1] != "22qjjq1Baritem03" {
		t.Fatalf("reward item = %v", entry[1])
	}
	if len(mailer.items) != 1 || mailer.items[0].ID != "22qjjq1Baritem03" || mailer.items[0].Num != 30 {
		t.Fatalf("mailed items = %#v, want 22qjjq1Baritem03 x30", mailer.items)
	}
	if mailer.title != "修行任务" {
		t.Fatalf("mail title = %q, want 修行任务", mailer.title)
	}
	if got := env.roleItems(t, "22qjjq1Baritem03"); got != 0 {
		t.Fatalf("bagEnough=0 must mail rather than grant directly, got %d", got)
	}

	mustData(t, env.call(t, "POST", routePath(pathUpdateFlag), map[string]any{
		"addFlags":    []any{},
		"deleteFlags": []any{"6020003llk"},
	}))
	tasks = mustData(t, env.call(t, "POST", routePath(pathFistTasks), nil))
	if got := intAt(findTask(t, arrayAt(t, tasks, "list"), "50307020003"), "state"); got != 0 {
		t.Fatalf("task state after delete = %d, want 0", got)
	}

	empty := env.call(t, "POST", routePath(pathUpdateFlag), map[string]any{
		"addFlags": []any{}, "deleteFlags": []any{},
	})
	if message := mustErr(t, empty, 1); !strings.Contains(message, "标记参数为空") {
		t.Fatalf("empty flags message = %q", message)
	}
}

func TestXinShenValueRecoverAndUpgrade(t *testing.T) {
	env := newTestEnv(t)

	value := mustData(t, env.call(t, "POST", routePath(pathXinShenValue), nil))
	if got := intAt(value, "curr"); got != 400 {
		t.Fatalf("curr = %d, want 400", got)
	}
	if got := intAt(value, "max"); got != 400 {
		t.Fatalf("max = %d, want 400", got)
	}
	level := mustData(t, env.call(t, "POST", routePath(pathXinShenLevel), nil))
	if got := intAt(level, "level"); got != 1 {
		t.Fatalf("level = %d, want 1", got)
	}

	// 满值恢复不会超过上限。
	full := mustData(t, env.call(t, "POST", routePath(pathRecoverXinShen), map[string]any{"value": 100}))
	if got := intAt(full, "curr"); got != 400 {
		t.Fatalf("curr after full recover = %d", got)
	}

	upgraded := mustData(t, env.call(t, "POST", routePath(pathUpgradeXinShen), nil))
	if got := intAt(upgraded, "max"); got != 666 {
		t.Fatalf("max after upgrade = %d, want 666", got)
	}
	if got := intAt(upgraded, "cost"); got != 130 {
		t.Fatalf("upgrade cost = %d, want 130", got)
	}
	level = mustData(t, env.call(t, "POST", routePath(pathXinShenLevel), nil))
	if got := intAt(level, "level"); got != 2 {
		t.Fatalf("level after upgrade = %d, want 2", got)
	}

	recovered := mustData(t, env.call(t, "POST", routePath(pathRecoverXinShen), map[string]any{"value": 100}))
	if got := intAt(recovered, "curr"); got != 500 {
		t.Fatalf("curr after recover = %d, want 500", got)
	}
	start := mustData(t, env.call(t, "POST", routePath(pathXinShenRecoverStart), nil))
	if intAt(start, "time") == 0 {
		t.Fatalf("recover start time missing: %v", start)
	}

	env.clock.Advance(300 * time.Second)
	ticked := mustData(t, env.call(t, "POST", routePath(pathXinShenValue), nil))
	if got := intAt(ticked, "curr"); got != 510 {
		t.Fatalf("curr after tick = %d, want 510", got)
	}

	// 满级后拒绝继续提升。
	env.updateState(t, func(st *state) { st.XsLevel = 50 })
	maxed := env.call(t, "POST", routePath(pathUpgradeXinShen), nil)
	if message := mustErr(t, maxed, 1); !strings.Contains(message, "最高等级") {
		t.Fatalf("max level message = %q", message)
	}
}

func TestXinShenUpgradeNeedsJing(t *testing.T) {
	doc := `{"userid":42,"jing":10,"jingMax":100,"items":[]}`
	env := newTestEnvWith(t, doc, testYuanbao)
	response := env.call(t, "POST", routePath(pathUpgradeXinShen), nil)
	if message := mustErr(t, response, 1); !strings.Contains(message, "心神上限升级资源不足") {
		t.Fatalf("insufficient jing message = %q", message)
	}
}

func TestTalentPagesAndPool(t *testing.T) {
	env := newTestEnv(t)
	mustData(t, env.call(t, "POST", routePath(pathCreateFistInfo), nil))

	mustData(t, env.call(t, "POST", routePath(pathTestSetTechniqueLevel), map[string]any{
		"techniqueId": "10002", "level": 1,
	}))

	info := mustData(t, env.call(t, "POST", routePath(pathTalentInfo), nil))
	if got := intAt(info, "resetCount"); got != 1 {
		t.Fatalf("resetCount = %d, want 1", got)
	}
	if got := intAt(info, "currPageIndex"); got != 1 {
		t.Fatalf("currPageIndex = %d, want 1", got)
	}
	list := arrayAt(t, info, "list")
	if len(list) != 10 {
		t.Fatalf("talent pages = %d, want 10", len(list))
	}
	first := objectsOf(t, list)[0]
	techList := objectAt(t, objectAt(t, first, "branchInfo"), "10010")
	techniques := objectAt(t, techList, "techniqueList")
	if _, ok := techniques["10002"]; !ok {
		t.Fatalf("technique 10002 missing from page 1: %v", techniques)
	}

	count := mustData(t, env.call(t, "POST", routePath(pathTalentPageCount), nil))
	if got := intAt(count, "count"); got != 10 {
		t.Fatalf("page count = %d, want 10", got)
	}
	added := mustData(t, env.call(t, "POST", routePath(pathTestAddTalentPage), map[string]any{"number": 1}))
	if got := intAt(added, "count"); got != 11 {
		t.Fatalf("page count after add = %d, want 11", got)
	}

	switched := mustData(t, env.call(t, "POST", routePath(pathSwitchTalentPage), map[string]any{"pageIndex": 2}))
	if got := intAt(switched, "feelPoint"); got != 0 {
		t.Fatalf("switch feelPoint = %d", got)
	}
	if len(objectAt(t, switched, "branchInfo")) != len(branchTypes) {
		t.Fatalf("switch branchInfo missing branches")
	}
	bad := env.call(t, "POST", routePath(pathSwitchTalentPage), map[string]any{"pageIndex": 12})
	if message := mustErr(t, bad, 1); !strings.Contains(message, "页码错误") {
		t.Fatalf("bad page message = %q", message)
	}

	pool := mustData(t, env.call(t, "POST", routePath(pathCharacterPool), map[string]any{"papool": "101"}))
	rows := arrayAt(t, pool, "characterList")
	if len(rows) == 0 {
		t.Fatalf("character pool 101 is empty")
	}
	for _, row := range objectsOf(t, rows) {
		if row["state"] != float64(1) {
			t.Fatalf("pool state = %v, want 1", row["state"])
		}
	}
	unknownPool := mustData(t, env.call(t, "POST", routePath(pathCharacterPool), map[string]any{"papool": "999"}))
	if rows := arrayAt(t, unknownPool, "characterList"); len(rows) != 0 {
		t.Fatalf("unknown pool = %v, want empty", rows)
	}
}

func TestTechniqueUpgradeGraspAndReplace(t *testing.T) {
	env := newTestEnv(t)
	mustData(t, env.call(t, "POST", routePath(pathCreateFistInfo), nil))
	mustData(t, env.call(t, "POST", routePath(pathTestSetTechniqueLevel), map[string]any{
		"techniqueId": "10002", "level": 1,
	}))

	// 技巧升级: 10002 从 Lv1 → Lv2 需要 3 点感悟。
	mustData(t, env.call(t, "POST", routePath(pathTestAddFeelPoint), map[string]any{"number": 10}))
	upgraded := mustData(t, env.call(t, "POST", routePath(pathUpgradeTechnique), map[string]any{
		"techniqueId": "10002",
	}))
	if got := intAt(upgraded, "lv"); got != 2 {
		t.Fatalf("technique lv = %d, want 2", got)
	}
	if got := intAt(upgraded, "cost"); got != 3 {
		t.Fatalf("technique cost = %d, want 3", got)
	}
	if got := intAt(upgraded, "feelPoint"); got != 7 {
		t.Fatalf("feelPoint = %d, want 7", got)
	}

	// 领悟第一条特性直接装备; 第二次进未装备槽。
	env.updateState(t, func(st *state) { st.CharacterPoint = 500 })
	grasped := mustData(t, env.call(t, "POST", routePath(pathGraspFeature), map[string]any{
		"techniqueId": "10002",
	}))
	characterInfo := objectAt(t, grasped, "characterInfo")
	first, _ := objectAt(t, characterInfo, "10002")["characterId"].(string)
	if first == "" {
		t.Fatalf("grasp returned no characterId: %v", grasped)
	}
	if got := intAt(grasped, "characterPoint"); got != 420 {
		t.Fatalf("characterPoint = %d, want 420", got)
	}

	mustData(t, env.call(t, "POST", routePath(pathGraspFeature), map[string]any{"techniqueId": "10002"}))

	// 替换把未装备槽的特性装到装备位。
	replaced := mustData(t, env.call(t, "POST", routePath(pathReplaceFeature), map[string]any{
		"techniqueId": "10002",
	}))
	replacedID, _ := replaced["characterId"].(string)
	if replacedID == "" {
		t.Fatalf("replace returned no characterId: %v", replaced)
	}
	env.updateState(t, func(st *state) {
		if got := st.CharInUse["10002"]; len(got) != 1 || got[0] != replacedID {
			t.Fatalf("charInUse = %v, want %s", got, replacedID)
		}
	})

	// 特性见解不足时不假装成功。
	env.updateState(t, func(st *state) { st.CharacterPoint = 0 })
	insufficient := env.call(t, "POST", routePath(pathGraspFeature), map[string]any{"techniqueId": "10002"})
	if message := mustErr(t, insufficient, 1); !strings.Contains(message, "特性见解不足") {
		t.Fatalf("insufficient characterPoint message = %q", message)
	}

	// 未知技巧一律报错。
	unknown := env.call(t, "POST", routePath(pathUpgradeTechnique), map[string]any{"techniqueId": "999999"})
	if message := mustErr(t, unknown, 1); !strings.Contains(message, "技巧不存在") {
		t.Fatalf("unknown technique message = %q", message)
	}
	noFeature := env.call(t, "POST", routePath(pathReplaceFeature), map[string]any{"techniqueId": "10001"})
	if message := mustErr(t, noFeature, 1); !strings.Contains(message, "没有可替换的特性") {
		t.Fatalf("no feature message = %q", message)
	}
}

func TestResetTechniqueChargesYuanbao(t *testing.T) {
	env := newTestEnv(t)
	mustData(t, env.call(t, "POST", routePath(pathCreateFistInfo), nil))
	mustData(t, env.call(t, "POST", routePath(pathTestSetTechniqueLevel), map[string]any{
		"techniqueId": "10002", "level": 5,
	}))

	before := env.yuanbao(t)
	reset := mustData(t, env.call(t, "POST", routePath(pathResetTechnique), map[string]any{
		"techniquePageId": 1,
	}))
	if got := intAt(reset, "resetCount"); got != 2 {
		t.Fatalf("resetCount = %d, want 2", got)
	}
	// 10002 升到 Lv5 累计消耗 3+4+4 = 11? 表里 skillcon: Lv2=3, Lv3=4, Lv4=4, Lv5=4。
	if got := intAt(reset, "feelPoint"); got != 15 {
		t.Fatalf("refunded feelPoint = %d, want 15", got)
	}
	if got := env.yuanbao(t); got != before-1500 {
		t.Fatalf("yuanbao = %d, want %d", got, before-1500)
	}
	branch := objectAt(t, objectAt(t, reset, "branchInfo"), "10010")
	if len(objectAt(t, branch, "techniqueList")) != 0 {
		t.Fatalf("techniqueList not cleared: %v", branch)
	}

	// 已清空时第二次回溯不扣费, 回 errcode 2。
	nothing := env.call(t, "POST", routePath(pathResetTechnique), map[string]any{"techniquePageId": 1})
	if message := mustErr(t, nothing, 2); !strings.Contains(message, "无需重置") {
		t.Fatalf("nothing to reset message = %q", message)
	}
	if got := env.yuanbao(t); got != before-1500 {
		t.Fatalf("yuanbao changed on no-op reset: %d", got)
	}

	bad := env.call(t, "POST", routePath(pathResetTechnique), map[string]any{"techniquePageId": 0})
	if message := mustErr(t, bad, 1); !strings.Contains(message, "页码错误") {
		t.Fatalf("bad page message = %q", message)
	}
}

func TestResetTechniqueNeedsYuanbao(t *testing.T) {
	env := newTestEnvWith(t, seededRoleDoc, 0)
	mustData(t, env.call(t, "POST", routePath(pathCreateFistInfo), nil))
	mustData(t, env.call(t, "POST", routePath(pathTestSetTechniqueLevel), map[string]any{
		"techniqueId": "10002", "level": 2,
	}))
	response := env.call(t, "POST", routePath(pathResetTechnique), map[string]any{"techniquePageId": 1})
	if message := mustErr(t, response, 1); !strings.Contains(message, "元宝不足") {
		t.Fatalf("insufficient yuanbao message = %q", message)
	}
}

func TestLianGongTili(t *testing.T) {
	env := newTestEnv(t)

	tili := mustData(t, env.call(t, "POST", routePath(pathLianGongTili), nil))
	if got := intAt(tili, "currTiLi"); got != 100 {
		t.Fatalf("currTiLi = %d, want 100", got)
	}
	if got := intAt(tili, "maxTiLi"); got != 100 {
		t.Fatalf("maxTiLi = %d, want 100", got)
	}

	added := mustData(t, env.call(t, "POST", routePath(pathTestAddTili), map[string]any{"count": 50}))
	if got := intAt(added, "currTiLi"); got != 150 {
		t.Fatalf("currTiLi after add = %d, want 150", got)
	}
	if got := intAt(added, "maxTiLi"); got != 150 {
		t.Fatalf("maxTiLi after add = %d, want 150", got)
	}
	zero := mustData(t, env.call(t, "POST", routePath(pathTestAddTili), map[string]any{"count": 0}))
	if got := intAt(zero, "currTiLi"); got != 150 {
		t.Fatalf("currTiLi after zero add = %d, want 150", got)
	}
	// 负数不扣笃志 (GM 只会加), 也不会把上限压低。
	negative := mustData(t, env.call(t, "POST", routePath(pathTestAddTili), map[string]any{"count": -20}))
	if got := intAt(negative, "currTiLi"); got != 150 {
		t.Fatalf("currTiLi after negative add = %d, want 150", got)
	}

	doc := `{"userid":42,"jing":500,"jingMax":500,"lianGongTiLi":0,"items":[]}`
	fallback := newTestEnvWith(t, doc, testYuanbao)
	defaulted := mustData(t, fallback.call(t, "POST", routePath(pathLianGongTili), nil))
	if got := intAt(defaulted, "maxTiLi"); got != 100 {
		t.Fatalf("fallback maxTiLi = %d, want 100", got)
	}

	doc = `{"userid":42,"jing":500,"jingMax":500,"lianGongTiLi":250,"items":[]}`
	seeded := newTestEnvWith(t, doc, testYuanbao)
	custom := mustData(t, seeded.call(t, "POST", routePath(pathLianGongTili), nil))
	if got := intAt(custom, "maxTiLi"); got != 250 {
		t.Fatalf("maxTiLi from role save = %d, want 250", got)
	}
}

func TestUnknownTemplateAndSystemGate(t *testing.T) {
	env := newTestEnv(t)

	// 未 create 时, 任务/修行接口都应回 errcode 2。
	for _, path := range []string{pathFistTasks, pathStartTask} {
		response := env.call(t, "POST", routePath(path), map[string]any{
			"taskId": "50201010101",
		})
		mustErr(t, response, 2)
	}

	// 未知任务不假装成功。
	mustData(t, env.call(t, "POST", routePath(pathCreateFistInfo), nil))
	unknown := env.call(t, "POST", routePath(pathStartTask), map[string]any{"taskId": "999999999"})
	if message := mustErr(t, unknown, 1); !strings.Contains(message, "任务不存在") {
		t.Fatalf("unknown task message = %q", message)
	}
}

func TestConcurrentPanelReads(t *testing.T) {
	env := newTestEnv(t)
	mustData(t, env.call(t, "POST", routePath(pathCreateFistInfo), nil))

	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			response := env.call(t, "POST", routePath(pathFistInfo), nil)
			if intAt(response, "errcode") != 0 {
				t.Errorf("concurrent get_fist_info failed: %v", response)
			}
		}()
	}
	wg.Wait()
}

// 固定周刷新 (cdType=3) 的任务写入冷却并阻止重复领奖（G7-327）。
func TestFixedCDTaskCooldown(t *testing.T) {
	env := newTestEnv(t)
	svc := env.module.service
	task, ok := svc.content.task("108010101")
	if !ok || task.CDType != 3 {
		t.Fatalf("fixture task 108010101 cdType = %d, want 3", task.CDType)
	}
	wednesday := time.Date(2026, 12, 23, 1, 0, 0, 0, time.Local) // 周三 01:00
	st := defaultState()
	st.Unlocked = true
	st.BranchExp["10010"] = 100 // 满足 conLevel=2
	now := wednesday.Unix()
	if got := svc.taskState(&st, task, now); got != 1 {
		t.Fatalf("initial state = %d, want 1", got)
	}
	st.Tasks[task.ID] = &taskRecord{Finish: now, Count: 1, Finishes: []int64{now}}
	if got := svc.taskState(&st, task, now+60); got != 2 {
		t.Fatalf("state after finish = %d, want 2 (weekly cooldown)", got)
	}
	// 下一周周三 00:00 后刷新。
	nextWeek := wednesday.AddDate(0, 0, 7)
	if got := svc.taskState(&st, task, nextWeek.Unix()); got != 1 {
		t.Fatalf("state after weekly reset = %d, want 1", got)
	}
	// 多周期间只会返回当前周的 cdTime。
	list := svc.taskList(&st, now+60)
	entry := findTask(t, list, task.ID)
	if state := intAt(entry, "state"); state != 2 {
		t.Fatalf("list state = %d, want 2", state)
	}
	if left := intAt(entry, "cdTime"); left <= 0 || left > 7*86400 {
		t.Fatalf("fixed cdTime = %d, want (0, 7d]", left)
	}
}

// 旧档只有 charUnused 的特性在首次读档迁移到 charInUse，且只迁移一次。
func TestLegacyUnusedFeatureMigration(t *testing.T) {
	env := newTestEnv(t)
	svc := env.module.service
	var techID, charID, branch string
	for id, tech := range svc.content.techniques {
		if tech.Pool != "" && tech.Pool != "0" && len(tech.Costs) > 0 {
			techID, branch = id, tech.Type
			if candidates := svc.content.pool(tech.Pool); len(candidates) > 0 {
				charID = candidates[0].ID
			}
			break
		}
	}
	if techID == "" || charID == "" {
		t.Fatal("no technique with feature pool in content")
	}
	oldState := map[string]any{
		"version":    1,
		"unlocked":   true,
		"branchExp":  map[string]any{branch: 10},
		"techLv":     map[string]any{techID: 1},
		"charInUse":  map[string]any{},
		"charUnused": map[string]any{techID: []any{charID}},
	}
	raw, _ := json.Marshal(oldState)
	doc := `{"userid":42,"items":[],"_fist":` + strconv.Quote(string(raw)) + `}`
	env2 := newTestEnvWith(t, doc, 0)
	info := mustData(t, env2.call(t, "POST", routePath(pathCreateFistInfo), nil))
	branchInfo := objectAt(t, info, "branchInfo")
	branchData := objectAt(t, branchInfo, branch)
	inUse := arrayAt(t, branchData, "characterInUse")
	if len(inUse) != 1 {
		t.Fatalf("characterInUse = %v, want migrated feature", inUse)
	}
	feature, ok := inUse[0].(map[string]any)
	if !ok || feature["characterId"] != charID || feature["techniqueId"] != techID {
		t.Fatalf("migrated feature = %#v, want %s/%s", inUse[0], techID, charID)
	}
	// 迁移后再由 GM 写入未装备槽，不会被下一次读档搬走。
	if err := env2.roles.Update(t.Context(), testAccount, testUserID, func(role *roledata.Role) error {
		st, err := loadState(role)
		if err != nil {
			return err
		}
		if !st.SlotMigrated {
			t.Fatal("slot migration flag was not persisted")
		}
		st.CharUnused[techID] = []string{charID}
		return saveState(role, st)
	}); err != nil {
		t.Fatalf("updating state: %v", err)
	}
	info = mustData(t, env2.call(t, "POST", routePath(pathFistInfo), nil))
	branchData = objectAt(t, objectAt(t, info, "branchInfo"), branch)
	if got := arrayAt(t, branchData, "characterUnused"); len(got) != 1 {
		t.Fatalf("characterUnused after GM write = %v, want preserved", got)
	}
}
