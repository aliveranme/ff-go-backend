package social

import (
	"strconv"
	"testing"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
)

// TestGiftToNPCMemberAndInventoryChecks 覆盖 G7-381/G7-383(部分):
// 向默认同门 NPC 送礼不再因无角色档失败; 背包不足/自送/超量 num 均拒绝。
func TestGiftToNPCMemberAndInventoryChecks(t *testing.T) {
	env := newTestEnv(t, nil)
	if err := env.roles.Update(t.Context(), testAccount, testUserID, func(role *roledata.Role) error {
		role.AddItem("smfriend01", 2)
		return nil
	}); err != nil {
		t.Fatalf("seeding gift item: %v", err)
	}
	group := mustList(t, env.call(t, "POST", "/api/v5/get_user_group", nil))
	npcID := dataInt(t, dataMap(t, group[0]), "userid")

	sent := mustData(t, env.call(t, "POST", "/api/v5/send_gift", map[string]any{
		"to_uid": strconv.FormatInt(npcID, 10), "gift": "smfriend01", "num": 1,
		"addIntimacy": 9999, "addPrestige": 9999,
	}))
	if dataInt(t, sent, "addIntimacy") > intimacyDailyCap {
		t.Fatalf("gift intimacy not capped: %v", sent)
	}
	if env.role(t).ItemCount("smfriend01") != 1 {
		t.Fatalf("sender gift item not deducted")
	}

	// 自送拒绝。
	self := env.call(t, "POST", "/api/v5/send_gift", map[string]any{
		"to_uid": strconv.FormatInt(testUserID, 10), "gift": "smfriend01", "num": 1,
	})
	mustFail(t, self)

	// 背包仅剩 1 件, 送 2 件拒绝。
	tooMany := env.call(t, "POST", "/api/v5/send_gift", map[string]any{
		"to_uid": strconv.FormatInt(friendUserID, 10), "gift": "smfriend01", "num": 2,
	})
	if code := errcode(tooMany); code != 1 {
		t.Fatalf("insufficient item errcode = %d, want 1", code)
	}
	// 超上限 num 拒绝 (即使背包够也走 num 上限)。
	if err := env.roles.Update(t.Context(), testAccount, testUserID, func(role *roledata.Role) error {
		role.AddItem("smfriend01", 200)
		return nil
	}); err != nil {
		t.Fatalf("seeding gifts: %v", err)
	}
	huge := env.call(t, "POST", "/api/v5/send_gift", map[string]any{
		"to_uid": strconv.FormatInt(friendUserID, 10), "gift": "smfriend01", "num": maxGiftNum + 1,
	})
	if code := errcode(huge); code != 1 {
		t.Fatalf("oversized num errcode = %d, want 1", code)
	}
}

// TestIntimacyDailyAndTotalCaps 覆盖 G7-67/G7-382/G7-68:
// 每日 120 上限截断/拒绝、默认同门 3000 亲密度落入唯一 Intimacy 账。
func TestIntimacyDailyAndTotalCaps(t *testing.T) {
	env := newTestEnv(t, nil)

	group := mustList(t, env.call(t, "POST", "/api/v5/get_user_group", nil))
	npc := strconv.FormatInt(dataInt(t, dataMap(t, group[0]), "userid"), 10)
	read := mustData(t, env.call(t, "POST", "/api/v5/get_user_intimacy", map[string]any{"to_uid": npc}))
	if got := dataInt(t, read, "total"); got != groupIntimacy {
		t.Fatalf("default group intimacy = %d, want %d (3000 已写入唯一账)", got, groupIntimacy)
	}

	first := mustData(t, env.call(t, "POST", "/api/v5/update_user_intimacy", map[string]any{
		"to_uid": npc, "intimacy": 100, "event": "test",
	}))
	if got := dataInt(t, first, "intimacy"); got != groupIntimacy+100 {
		t.Fatalf("first intimacy = %d, want %d", got, groupIntimacy+100)
	}
	second := mustData(t, env.call(t, "POST", "/api/v5/update_user_intimacy", map[string]any{
		"to_uid": npc, "intimacy": 100, "event": "test",
	}))
	if got := dataInt(t, second, "add"); got != intimacyDailyCap-100 {
		t.Fatalf("clamped add = %d, want %d", got, intimacyDailyCap-100)
	}
	if got := dataInt(t, second, "intimacy"); got != groupIntimacy+intimacyDailyCap {
		t.Fatalf("total intimacy = %d, want %d", got, groupIntimacy+intimacyDailyCap)
	}
	third := env.call(t, "POST", "/api/v5/update_user_intimacy", map[string]any{
		"to_uid": npc, "intimacy": 10, "event": "test",
	})
	if code := errcode(third); code != 2 {
		t.Fatalf("daily cap errcode = %d, want 2 (%v)", code, third)
	}

	// 负向调整不能跌破 0。
	dec := mustData(t, env.call(t, "POST", "/api/v5/update_user_intimacy", map[string]any{
		"to_uid": strconv.FormatInt(friendUserID, 10), "intimacy": -10, "event": "test",
	}))
	if got := dataInt(t, dec, "intimacy"); got != 0 {
		t.Fatalf("negative intimacy = %d, want 0", got)
	}
}

// TestPrestigeClampsAndRejectsNegative 覆盖 G7-384。
func TestPrestigeClampsAndRejectsNegative(t *testing.T) {
	env := newTestEnv(t, nil)
	neg := env.call(t, "POST", "/api/v5/add_user_prestige", map[string]any{
		"addPrestige": -100, "event": "bad",
	})
	if code := errcode(neg); code != 1 {
		t.Fatalf("negative prestige errcode = %d, want 1", code)
	}
	first := mustData(t, env.call(t, "POST", "/api/v5/add_user_prestige", map[string]any{
		"addPrestige": 400, "event": "task",
	}))
	second := mustData(t, env.call(t, "POST", "/api/v5/add_user_prestige", map[string]any{
		"addPrestige": 400, "event": "task",
	}))
	if got := dataInt(t, first, "num"); got != 400 {
		t.Fatalf("first prestige num = %d, want 400", got)
	}
	if got := dataInt(t, second, "num"); got != prestigeDailyCap-400 {
		t.Fatalf("second prestige num = %d, want %d", got, prestigeDailyCap-400)
	}
	if got := dataInt(t, second, "total"); got != prestigeDailyCap {
		t.Fatalf("prestige total = %d, want %d", got, prestigeDailyCap)
	}
}

// TestQixiRecordAcceptsTypeFieldAndClamps 覆盖 G7-385。
func TestQixiRecordAcceptsTypeFieldAndClamps(t *testing.T) {
	env := newTestEnv(t, nil)
	// 客户端 HttpManager 把整串放在 type 字段。
	created := mustData(t, env.call(t, "POST", "/api/v5/add_qixi_record", map[string]any{
		"type": "9;npc1;npc2;3;textkey",
	}))
	if got := dataInt(t, created, "day"); got != 7 {
		t.Fatalf("clamped day = %d, want 7", got)
	}
	record := dataMap(t, created["record"])
	if got := dataInt(t, record, "ratio"); got != 0 {
		t.Fatalf("default ratio = %d, want 0 (不伪造 1)", got)
	}
	// day=0 夹到 1。
	low := mustData(t, env.call(t, "POST", "/api/v5/add_qixi_record", map[string]any{
		"uploadStr": "0;npc1;npc2;3;textkey", "ratio": 2,
	}))
	if got := dataInt(t, low, "day"); got != 1 {
		t.Fatalf("low day = %d, want 1", got)
	}
	days := mustList(t, env.call(t, "GET", "/api/v5/get_qixi_record", nil))
	if len(days) != 7 {
		t.Fatalf("qixi days = %d, want 7", len(days))
	}
}

// TestTeacherTasksFullListSignAndUnlock 覆盖 G5-25/G5-44/G7-387/G7-433。
func TestTeacherTasksFullListSignAndUnlock(t *testing.T) {
	env := newTestEnv(t, nil)
	tasks := mustData(t, env.call(t, "POST", "/api/v5/get_teacherBuild_tasks", nil))
	rows := dataList(t, tasks, "list")
	if len(rows) <= 40 {
		t.Fatalf("teacher task list = %d rows, want full list (>40)", len(rows))
	}
	states := map[string]int64{}
	for _, raw := range rows {
		row := dataMap(t, raw)
		states[dataString(t, row, "taskId")] = dataInt(t, row, "state")
	}
	// 100002 需要 reputation 42, 初始 0 → 锁定 state=0; 100001 无门槛 → 1。
	if states["100001"] != 1 || states["100002"] != 0 {
		t.Fatalf("unlock states 100001=%d 100002=%d, want 1/0", states["100001"], states["100002"])
	}
	// sign 不满足的 110000 直接剔除, 不返回 state=0。
	if _, present := states["110000"]; present {
		t.Fatalf("sign-locked task 110000 was not filtered")
	}
	// 补上 sign 标记后出现。
	mustData(t, env.call(t, "POST", "/api/v5/updata_teacherBuild_flag", map[string]any{
		"addFlags": []any{"sign100"},
	}))
	after := mustData(t, env.call(t, "POST", "/api/v5/get_teacherBuild_tasks", nil))
	found := false
	for _, raw := range dataList(t, after, "list") {
		if dataString(t, dataMap(t, raw), "taskId") == "110000" {
			found = true
		}
	}
	if !found {
		t.Fatal("task 110000 did not appear after acquiring sign100")
	}
	// 运行中的任务不再错误标 state=2。
	mustData(t, env.call(t, "POST", "/api/v5/start_teacherBuild_task", map[string]any{"taskId": "100001"}))
	active := mustData(t, env.call(t, "POST", "/api/v5/get_teacherBuild_tasks", nil))
	for _, raw := range dataList(t, active, "list") {
		row := dataMap(t, raw)
		if dataString(t, row, "taskId") == "100001" && dataInt(t, row, "state") != 1 {
			t.Fatalf("running task state = %d, want 1", dataInt(t, row, "state"))
		}
	}

	// 捐献计数/上限与解锁档位。
	teacherInfo(t, env)
	resetTeacherBuild(t, env, "102")
	before := mustData(t, env.call(t, "POST", "/api/v5/get_teacherBuild_donateInfo", map[string]any{"buildTypeId": "102"}))
	if got := dataInt(t, before, "donateNum"); got != 0 {
		t.Fatalf("initial donateNum = %d, want 0", got)
	}
	if got := dataInt(t, before, "donateMax"); got != donateDailyLimit {
		t.Fatalf("donateMax = %d, want %d", got, donateDailyLimit)
	}
	donate := mustData(t, env.call(t, "POST", "/api/v5/donate_teacherBuild", map[string]any{
		"buildTypeId": "102", "donateId": "30001",
	}))
	if got := dataInt(t, donate, "donateNum"); got != 1 {
		t.Fatalf("donateNum after donate = %d, want 1", got)
	}
	info := mustData(t, env.call(t, "POST", "/api/v5/get_teacherBuild_donateInfo", map[string]any{"buildTypeId": "102"}))
	if got := dataInt(t, info, "donateNum"); got != 1 {
		t.Fatalf("donateInfo donateNum = %d, want 1", got)
	}
	for _, raw := range dataList(t, info, "donateList") {
		row := dataMap(t, raw)
		if dataInt(t, row, "state") != 1 {
			t.Fatalf("donate row state = %v, want 1", row["state"])
		}
	}
}
