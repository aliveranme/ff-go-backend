package inheritskin

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"aliveranme.io/ff-go-backend/internal/modules/mailbox"
	"aliveranme.io/ff-go-backend/internal/modules/roledata"
)

// mutateRole 直接改角色档 (模拟客户端存档里的养成进度)。
func (e *testEnv) mutateRole(t *testing.T, fn func(*roledata.Role)) {
	t.Helper()
	if err := e.roles.Update(t.Context(), testAccount, testUserID, func(role *roledata.Role) error {
		fn(role)
		return nil
	}); err != nil {
		t.Fatalf("updating role: %v", err)
	}
}

func TestCanInheritMissingCurrencyVersion(t *testing.T) {
	env := newTestEnv(t)
	response := env.call(t, "POST", pathCanInherit, map[string]any{})
	mustErr(t, response, 1, "参数异常")
}

func TestCanInheritWithoutPendingHeir(t *testing.T) {
	env := newTestEnv(t)
	response := env.call(t, "POST", pathCanInherit, map[string]any{"currencyVersion": 2})
	mustErr(t, response, 5, "传承角色不存在")
}

func TestCanInheritLevelGate(t *testing.T) {
	env := newTestEnv(t)
	env.mutateRole(t, func(role *roledata.Role) {
		role.SetInt("lv", 599)
	})
	// 官方 createNextRoleTask 不看等级 (门槛在客户端 + canInherit), 所以先取名。
	env.call(t, "POST", pathCreateNextRole, map[string]any{"name": "叶小秋"})

	response := env.call(t, "POST", pathCanInherit, map[string]any{"currencyVersion": 2})
	mustErr(t, response, 1, "需要达到600级方可传承")
}

func TestCanInheritChildAndIntimacyGates(t *testing.T) {
	env := newTestEnv(t)
	env.call(t, "POST", pathCreateNextRole, map[string]any{"name": "叶小秋"})

	env.mutateRole(t, func(role *roledata.Role) {
		inherit := objectOf(role.Doc["inherit"])
		inherit["morality"] = json.Number("50")
		role.Doc["inherit"] = inherit
	})
	mustErr(t, env.call(t, "POST", pathCanInherit, map[string]any{"currencyVersion": 2}), 1, "morality 未满")

	env.mutateRole(t, func(role *roledata.Role) {
		inherit := objectOf(role.Doc["inherit"])
		inherit["morality"] = json.Number("100")
		inherit["intimacy"] = json.Number("10")
		role.Doc["inherit"] = inherit
	})
	mustErr(t, env.call(t, "POST", pathCanInherit, map[string]any{"currencyVersion": 2}), 1, "亲近度不足")
}

func TestCanInheritMeridianAndInsightGates(t *testing.T) {
	env := newTestEnv(t)
	env.call(t, "POST", pathCreateNextRole, map[string]any{"name": "叶小秋"})

	env.mutateRole(t, func(role *roledata.Role) {
		role.Doc["hiddenMeridianData"] = map[string]any{"breakThroughState": true}
	})
	mustErr(t, env.call(t, "POST", pathCanInherit, map[string]any{"currencyVersion": 2}), 1, "破境")

	env.mutateRole(t, func(role *roledata.Role) {
		role.Doc["hiddenMeridianData"] = map[string]any{"acupointActivateState": true}
	})
	mustErr(t, env.call(t, "POST", pathCanInherit, map[string]any{"currencyVersion": 2}), 1, "冲脉")

	env.mutateRole(t, func(role *roledata.Role) {
		role.Doc["hiddenMeridianData"] = map[string]any{}
		role.SetString(insightKey, `{"activeInsights":[{"zhaoId":"z1"}]}`)
	})
	mustErr(t, env.call(t, "POST", pathCanInherit, map[string]any{"currencyVersion": 2}), 1, "正在领悟招式")
}

func TestCanInheritRejectsUnclaimedMail(t *testing.T) {
	mail := stubMail{rewards: mailbox.Rewards{
		LocItems: []mailbox.RewardItem{{ID: "gold", Num: 10}},
	}}
	env := newTestEnv(t, WithMail(mail))
	env.call(t, "POST", pathCreateNextRole, map[string]any{"name": "叶小秋"})
	mustErr(t, env.call(t, "POST", pathCanInherit, map[string]any{"currencyVersion": 2}), 7, "附件未领取")
}

func TestCanInheritMailFailure(t *testing.T) {
	env := newTestEnv(t, WithMail(stubMail{err: errors.New("mailbox down")}))
	env.call(t, "POST", pathCreateNextRole, map[string]any{"name": "叶小秋"})
	mustErr(t, env.call(t, "POST", pathCanInherit, map[string]any{"currencyVersion": 2}), 8, "服务器异常")
}

func TestNextRoleTaskLifecycle(t *testing.T) {
	env := newTestEnv(t)

	// 空名字 / 超长名字。
	mustErr(t, env.call(t, "POST", pathCreateNextRole, map[string]any{"name": "  "}), 1, "名称不能为空")
	mustErr(t, env.call(t, "POST", pathCreateNextRole, map[string]any{"name": "叶小秋同学"}), 545, "名字不合法")

	created := mustData(t, env.call(t, "POST", pathCreateNextRole, map[string]any{"name": "叶小秋"}))
	heirID := intAt(created, "userid")
	if heirID < heirUserIDBase {
		t.Fatalf("heir userid = %d, want >= %d", heirID, heirUserIDBase)
	}
	if name, _ := created["name"].(string); name != "叶小秋" {
		t.Fatalf("heir name = %v, want 叶小秋", created["name"])
	}

	// 已有未完成传承: 官方 errcode 3 + 名字/userid, 客户端继续原流程。
	repeat := env.call(t, "POST", pathCreateNextRole, map[string]any{"name": "另一个"})
	mustErr(t, repeat, 3, "")
	if intAt(objectOf(repeat["data"]), "userid") != heirID {
		t.Fatalf("pending heir userid = %v, want %d", repeat["data"], heirID)
	}

	// 现在可以传承。
	status := mustData(t, env.call(t, "POST", pathCanInherit, map[string]any{"currencyVersion": 2}))
	if allowed, _ := status["canInherit"].(bool); !allowed {
		t.Fatalf("canInherit = %v, want true", status["canInherit"])
	}
	if intAt(status, "inheritCount") != 0 {
		t.Fatalf("inheritCount = %v, want 0", status["inheritCount"])
	}

	// 缺少新角色档: 官方 errcode 5。
	mustErr(t, env.call(t, "POST", pathFinishNextRole, map[string]any{"dataVer": 7, "currencyVersion": 2}), 5, "传承数据异常")

	heirDoc := []any{
		map[string]any{"userid": heirID, "name": "叶小秋", "lv": 1, "inheritCount": 0},
		map[string]any{"jingMaxRecord": 1},
	}
	finished := mustData(t, env.call(t, "POST", pathFinishNextRole, map[string]any{
		"roleData": heirDoc, "dataVer": 7, "currencyVersion": 2,
	}))
	if intAt(finished, "inheritCount") != 1 {
		t.Fatalf("inheritCount = %v, want 1", finished["inheritCount"])
	}

	// 继承人角色档已落盘 (userid/名字/次数)。
	heir := env.role(t, heirID)
	if heir.Int("inheritCount") != 1 {
		t.Fatalf("heir inheritCount = %d, want 1", heir.Int("inheritCount"))
	}
	if heir.String("name") != "叶小秋" || heir.Int("userid") != heirID {
		t.Fatalf("heir doc = name %q userid %d, want 叶小秋/%d", heir.String("name"), heir.Int("userid"), heirID)
	}

	// 同一份 roleData 的重发是幂等的: 次数不涨。
	again := mustData(t, env.call(t, "POST", pathFinishNextRole, map[string]any{
		"roleData": heirDoc, "dataVer": 7, "currencyVersion": 2,
	}))
	if intAt(again, "inheritCount") != 1 {
		t.Fatalf("idempotent inheritCount = %v, want 1", again["inheritCount"])
	}
	if repeated, _ := again["repeat"].(bool); !repeated {
		t.Fatalf("repeat = %v, want true", again["repeat"])
	}

	// 老角色再次 canInherit: 官方 errcode 6。
	mustErr(t, env.call(t, "POST", pathCanInherit, map[string]any{"currencyVersion": 2}), 6, "已经完成传承")

	// 传承间隔: 1 次之后要 24 天。
	mustErr(t, env.call(t, "POST", pathCreateNextRole, map[string]any{"name": "第三代"}), 1, "传承时间过快")
	env.clock.Advance(24 * 24 * time.Hour)
	second := mustData(t, env.call(t, "POST", pathCreateNextRole, map[string]any{"name": "第三代"}))
	if intAt(second, "userid") <= heirID {
		t.Fatalf("second heir userid = %v, want > %d", second["userid"], heirID)
	}
}

func TestInheritanceCapsAtFive(t *testing.T) {
	env := newTestEnv(t)
	for generation := 1; generation <= 5; generation++ {
		created := mustData(t, env.call(t, "POST", pathCreateNextRole,
			map[string]any{"name": "第" + formatNumber(int64(generation)) + "代"}))
		heirID := intAt(created, "userid")
		response := env.call(t, "POST", pathFinishNextRole, map[string]any{
			"roleData":        []any{map[string]any{"userid": heirID, "name": "继承者", "lv": 600}},
			"dataVer":         7,
			"currencyVersion": 2,
		})
		if got := intAt(mustData(t, response), "inheritCount"); got != int64(generation) {
			t.Fatalf("generation %d inheritCount = %d", generation, got)
		}
		if generation < 5 {
			env.clock.Advance(time.Duration(24*generation) * 24 * time.Hour)
		}
	}
	mustErr(t, env.call(t, "POST", pathCreateNextRole, map[string]any{"name": "第六代"}), 1, "最多只能开启5次传承过程")
}

func TestAncestorAttributesAndOtherSkills(t *testing.T) {
	env := newTestEnv(t)
	created := mustData(t, env.call(t, "POST", pathCreateNextRole, map[string]any{"name": "叶小秋"}))
	heirID := intAt(created, "userid")
	mustData(t, env.call(t, "POST", pathFinishNextRole, map[string]any{
		"roleData":        []any{map[string]any{"userid": heirID, "name": "叶小秋"}},
		"dataVer":         7,
		"currencyVersion": 2,
	}))

	// 历代角色属性: 客户端上行是字符串数组。
	response := env.call(t, "POST", pathChuanchenInfo, []any{"zhengqi", "xingzhen", "name", "missing"})
	if got := intAt(response, "errcode"); got != 0 {
		t.Fatalf("errcode = %d, response = %v", got, response)
	}
	rows := listOf(t, response["data"])
	if len(rows) != 1 {
		t.Fatalf("rows = %d, want 1", len(rows))
	}
	if intAt(rows[0], "zhengqi") != 12 {
		t.Fatalf("zhengqi = %v, want 12", rows[0]["zhengqi"])
	}
	xingzhen := objectOf(rows[0]["xingzhen"])
	counts := objectOf(objectOf(xingzhen["effectsCount"])["zhengqi"])
	if intAt(counts, "zhen1") != 2 {
		t.Fatalf("xingzhen = %v, want zhen1=2", rows[0]["xingzhen"])
	}
	if rows[0]["name"] != "叶知秋" || rows[0]["missing"] != "" {
		t.Fatalf("row = %v", rows[0])
	}

	// 前辈武学池: 只放 belong==0 的江湖书页武学。
	skills := mustData(t, env.call(t, "POST", pathOtherSkills, map[string]any{"inheritIndex": 1}))
	if intAt(skills, "userid") != testUserID {
		t.Fatalf("ancestor userid = %v, want %d", skills["userid"], testUserID)
	}
	list := objectOf(skills["list"])
	if len(list) != 1 || intAt(list, "skillA") != 10 {
		t.Fatalf("skill pool = %v, want {skillA:10}", list)
	}

	// 请教: 池内成功, 池外/未知前辈失败。
	mustData(t, env.call(t, "POST", pathStudySkill, map[string]any{"userid": testUserID, "skill": "skillA"}))
	mustErr(t, env.call(t, "POST", pathStudySkill, map[string]any{"userid": testUserID, "skill": "skillB"}), 2, "前辈没有这门武学")
	mustErr(t, env.call(t, "POST", pathStudySkill, map[string]any{"userid": 999, "skill": "skillA"}), 2, "前辈记录不存在")
	if state := env.state(t, testUserID); !containsString(state.Studied, "skillA") {
		t.Fatalf("studied = %v, want skillA", state.Studied)
	}

	// 越界的 inheritIndex 明确拒绝。
	mustErr(t, env.call(t, "POST", pathOtherSkills, map[string]any{"inheritIndex": 9}), 2, "前辈记录不存在")
}

func TestFinishNextRoleImplicitHeirForGM(t *testing.T) {
	env := newTestEnv(t)
	// GM 直接传承: 没有 createNextRoleTask, 用新角色档里的名字补一条记录。
	response := env.call(t, "POST", pathFinishNextRole, map[string]any{
		"roleData":        map[string]any{"userid": 0, "name": "直传者", "lv": 1},
		"dataVer":         7,
		"currencyVersion": 2,
	})
	data := mustData(t, response)
	heirID := intAt(data, "userid")
	if heirID < heirUserIDBase {
		t.Fatalf("heir userid = %d, want >= %d", heirID, heirUserIDBase)
	}
	heir := env.role(t, heirID)
	if heir.String("name") != "直传者" {
		t.Fatalf("heir name = %q, want 直传者", heir.String("name"))
	}

	// 未完成状态不存在时 canInherit 也应报「传承角色不存在」。
	mustErr(t, env.call(t, "POST", pathCanInherit, map[string]any{"currencyVersion": 2}), 6, "已经完成传承")
}

func TestCanInheritNameTaken(t *testing.T) {
	env := newTestEnv(t)
	env.call(t, "POST", pathCreateNextRole, map[string]any{"name": "叶小秋"})
	created := mustData(t, env.call(t, "POST", pathFinishNextRole, map[string]any{
		"roleData":        []any{map[string]any{"userid": 1, "name": "叶小秋"}},
		"dataVer":         7,
		"currencyVersion": 2,
	}))
	if intAt(created, "inheritCount") != 1 {
		t.Fatalf("inheritCount = %v, want 1", created["inheritCount"])
	}
	env.clock.Advance(30 * 24 * time.Hour)
	mustErr(t, env.call(t, "POST", pathCreateNextRole, map[string]any{"name": "叶小秋"}), 540, "名字已被使用")
}

func TestKeysParamRejectsNonArray(t *testing.T) {
	if _, err := keysParam(map[string]any{"x": 1}); err == nil {
		t.Fatal("keysParam() accepted an object without keys")
	}
	keys, err := keysParam([]any{"zhengqi", " xingzhen ", 3})
	if err != nil {
		t.Fatalf("keysParam() error = %v", err)
	}
	if strings.Join(keys, ",") != "zhengqi,xingzhen" {
		t.Fatalf("keys = %v", keys)
	}
}

// 继承人档补齐 inherit 模板、投影继承历史、清掉前世服务端状态（G6-42/G2-17/G6-49）。
func TestHeirDocumentDefaultsHistoryAndSanitize(t *testing.T) {
	env := newTestEnv(t)
	created := mustData(t, env.call(t, "POST", pathCreateNextRole, map[string]any{"name": "叶小秋"}))
	heirID := intAt(created, "userid")
	roleData := map[string]any{
		"userid":        heirID,
		"name":          "叶小秋",
		"lv":            1,
		"_fist":         `{"unlocked":true,"feelPoint":999}`,
		"_biwu":         `{"week_renqi":999999}`,
		"_selfskill":    `{"books":[{"id":"1"}]}`,
		"_challengemap": `{"finished":{"tzfb0101":99}}`,
		"skills":        map[string]any{"cheatSkill": map[string]any{"exp": 9999999}},
	}
	mustData(t, env.call(t, "POST", pathFinishNextRole, map[string]any{
		"roleData": roleData, "dataVer": 7, "currencyVersion": 2,
	}))
	heir := env.role(t, heirID)
	for _, key := range []string{"_fist", "_biwu", "_selfskill", "_challengemap"} {
		if _, exists := heir.Doc[key]; exists {
			t.Fatalf("heir inherited server state key %q: %v", key, heir.Doc[key])
		}
	}
	skills := objectOf(heir.Doc["skills"])
	if _, exists := skills["cheatSkill"]; exists {
		t.Fatalf("heir accepted client skills: %v", skills)
	}
	if base := objectOf(skills["jibenquanjiao"]); base == nil || intAt(base, "exp") != 1876 {
		t.Fatalf("heir base skill = %v, want jibenquanjiao exp 1876", skills["jibenquanjiao"])
	}

	inherit := objectOf(heir.Doc["inherit"])
	for key := range inheritTemplateDefaults {
		if _, exists := inherit[key]; !exists {
			t.Fatalf("heir inherit missing default field %q: %v", key, inherit)
		}
	}
	if got := intAt(inherit, "userid"); got != heirID {
		t.Fatalf("inherit.userid = %d, want %d", got, heirID)
	}
	history := listOf(t, heir.Doc["inheritHistory"])
	if len(history) != 1 {
		t.Fatalf("inheritHistory = %v, want one generation", history)
	}
	entry := history[0]
	if entry["parentName"] != "叶知秋" || entry["inheritName"] != "叶小秋" {
		t.Fatalf("history entry = %v", entry)
	}
	if got := intAt(entry, "zhengqi"); got != 12 {
		t.Fatalf("history zhengqi = %d, want 12", got)
	}
	if got, _ := entry["userid"].(string); got != "42" {
		t.Fatalf("history userid = %v, want \"42\"", entry["userid"])
	}
	parentSkills := listOf(t, entry["parentSkills"])
	if len(parentSkills) != 1 || parentSkills[0]["id"] != "skillA" {
		t.Fatalf("history parentSkills = %v, want skillA", parentSkills)
	}
}

// 多世历史合并：保留客户端字段、追加服务端新世、按 userid/名字后缀去重、截断 5 条。
func TestProjectInheritHistoryMerge(t *testing.T) {
	existing := []any{
		map[string]any{
			"parentName":   "王鸣凤1", // 客户端带世代后缀
			"inheritName":  "小李",
			"inheritTime":  int64(1000),
			"retireMap":    int64(5),
			"parentDsc":    "玩家自定义描述",
			"parentSkills": []any{map[string]any{"id": "skillA", "exp": 10}},
			"zhengqiState": int64(1),
			"userid":       "100",
			"zhengqi":      int64(3),
		},
		map[string]any{
			"parentName":   "客户端额外前辈",
			"inheritName":  "阿甲",
			"inheritTime":  int64(500),
			"retireMap":    int64(5),
			"parentDsc":    "",
			"parentSkills": []any{},
			"zhengqiState": int64(1),
			"userid":       "77",
			"zhengqi":      int64(1),
		},
	}
	history := []ChainStep{
		{OldUserID: 100, OldName: "王鸣凤", NewName: "小李", FinishedAtMS: 1000_000, ParentSkills: []ParentSkill{{ID: "skillA", Exp: 10}}},
		{OldUserID: 101, OldName: "新一世", NewName: "小王", FinishedAtMS: 2000_000, ParentSkills: []ParentSkill{{ID: "skillB", Exp: 20}}},
	}
	doc := map[string]any{"inheritHistory": existing}
	projectInheritDocument(doc, history, 200)

	merged := listOf(t, doc["inheritHistory"])
	if len(merged) != 3 {
		t.Fatalf("merged history = %d rows, want 3 (matched client + extra + new)", len(merged))
	}
	// 第一条命中客户端「王鸣凤1」，保留 parentDsc 与客户端名字后缀。
	first := merged[0]
	if first["parentName"] != "王鸣凤1" || first["parentDsc"] != "玩家自定义描述" {
		t.Fatalf("matched entry overwritten: %v", first)
	}
	// 客户端额外条目保留在中间，服务端新世追加到最后。
	if merged[1]["parentName"] != "客户端额外前辈" || merged[2]["parentName"] != "新一世" {
		t.Fatalf("merged order = %v", merged)
	}
	if got := intAt(merged[2], "zhengqi"); got != 0 {
		t.Fatalf("new entry zhengqi = %d, want 0", got)
	}

	// 超过 5 条时只保留最近 5 世。
	doc2 := map[string]any{}
	long := make([]ChainStep, 0, 6)
	for i := 1; i <= 6; i++ {
		long = append(long, ChainStep{
			OldUserID: int64(i), OldName: "前辈" + formatNumber(int64(i)),
			NewName: "继承" + formatNumber(int64(i)), FinishedAtMS: int64(i*1000) * 1000,
		})
	}
	projectInheritDocument(doc2, long, 999)
	truncated := listOf(t, doc2["inheritHistory"])
	if len(truncated) != 5 || truncated[0]["parentName"] != "前辈2" || truncated[4]["parentName"] != "前辈6" {
		t.Fatalf("truncated history = %v, want 前辈2..前辈6", truncated)
	}
	inherit := objectOf(doc2["inherit"])
	if _, exists := inherit["name"]; !exists {
		t.Fatalf("inherit defaults not applied: %v", inherit)
	}
}

// 继承人名接官方屏蔽词表（G7-450）。
func TestCreateNextRoleBlockedName(t *testing.T) {
	env := newTestEnv(t)
	response := env.call(t, "POST", pathCreateNextRole, map[string]any{"name": "小贩"})
	mustErr(t, response, 540, "非法词汇")
}

// GM 直传缺省继承人名同样过屏蔽词表，且失败不留下 pending 记录。
func TestImplicitHeirBlockedNameLeavesNoPending(t *testing.T) {
	env := newTestEnv(t)
	response := env.call(t, "POST", pathFinishNextRole, map[string]any{
		"roleData": map[string]any{"userid": 0, "name": "小贩", "lv": 1},
		"dataVer":  7, "currencyVersion": 2,
	})
	mustErr(t, response, 540, "非法词汇")
	finished, err := env.store.finishedChain(t.Context(), testAccount)
	if err != nil {
		t.Fatal(err)
	}
	if len(finished) != 0 {
		t.Fatalf("finished chain = %d, want 0", len(finished))
	}
}
