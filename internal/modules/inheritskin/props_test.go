package inheritskin

import (
	"testing"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
)

func TestPropListGroupsByPropType(t *testing.T) {
	env := newTestEnv(t)

	creation := env.call(t, "GET", testPath(pathPropList, "1"), nil)
	if got := intAt(creation, "errcode"); got != 0 {
		t.Fatalf("errcode = %d, response = %v", got, creation)
	}
	entries := listOf(t, creation["data"])
	if len(entries) != 1 || entries[0]["propId"] != "chuangzuodaoju001" || intAt(entries[0], "count") != 2 {
		t.Fatalf("creation props = %v", entries)
	}

	improve := env.call(t, "GET", testPath(pathPropList, "2"), nil)
	entries = listOf(t, improve["data"])
	if len(entries) != 1 || entries[0]["propId"] != "gailiangshengpin001" {
		t.Fatalf("improve props = %v", entries)
	}
}

func TestUseCreatePropAndImproveProp(t *testing.T) {
	env := newTestEnv(t)

	// 没有创作中的招式时, 改良道具不可用 (官方前置闸)。
	mustErr(t, env.call(t, "POST", pathImproveProp, map[string]any{
		"prop": "gailiangshengpin001", "skillId": "w1", "zhaoIndex": 1, "lv": 800,
	}), 1, "只适用于正在创作的武学")

	// 目录外的道具。
	mustErr(t, env.call(t, "POST", pathCreateProp, map[string]any{"prop": "nope", "lv": 800}), 1, "请使用正确的创作道具")

	used := mustData(t, env.call(t, "POST", pathCreateProp, map[string]any{"prop": "chuangzuodaoju001", "lv": 800}))
	if intAt(used, "count") != 1 {
		t.Fatalf("count = %v, want 1", used["count"])
	}
	if got := env.propCount(t, "chuangzuodaoju001"); got != 1 {
		t.Fatalf("prop count = %d, want 1", got)
	}

	// 同一时间只能用一张创作卷轴。
	mustErr(t, env.call(t, "POST", pathCreateProp, map[string]any{"prop": "chuangzuodaoju001", "lv": 800}),
		1, "你还有尚未进行自创的卷轴")

	// 改良: 有创作中的招式时消耗一本。
	improved := mustData(t, env.call(t, "POST", pathImproveProp, map[string]any{
		"prop": "gailiangshengpin001", "skillId": "w1", "zhaoIndex": 2, "lv": 800,
	}))
	if name, _ := improved["name"].(string); name != "精研之书" {
		t.Fatalf("name = %v, want 精研之书", improved["name"])
	}
	if got := env.propCount(t, "gailiangshengpin001"); got != 0 {
		t.Fatalf("improve prop count = %d, want 0", got)
	}
	mustErr(t, env.call(t, "POST", pathImproveProp, map[string]any{
		"prop": "gailiangshengpin001", "skillId": "w1", "zhaoIndex": 2, "lv": 800,
	}), 1, "道具不存在")
}

func TestRecordAndLearnSkill(t *testing.T) {
	env := newTestEnv(t)

	info := mustData(t, env.call(t, "GET", pathRecordSkills, nil))
	if currencies := objectOf(info["record"]); currencies["currency_type"] != "amartial" {
		t.Fatalf("record cost = %v", info["record"])
	}
	if skills, ok := info["record_skills"].([]any); !ok || len(skills) != 0 {
		t.Fatalf("record_skills = %v, want []", info["record_skills"])
	}

	mustData(t, env.call(t, "POST", pathRecordSkill, map[string]any{
		"skill_id": "skillA", "skill_type": 1,
	}))
	if got := env.role(t, testUserID).Currency("amartial"); got != 9 {
		t.Fatalf("amartial = %d, want 9", got)
	}
	after := mustData(t, env.call(t, "GET", pathRecordSkills, nil))
	if skills := after["record_skills"].([]any); len(skills) != 1 || skills[0] != "skillA" {
		t.Fatalf("record_skills = %v", after["record_skills"])
	}

	mustErr(t, env.call(t, "POST", pathRecordSkill, map[string]any{"skill_id": "skillA", "skill_type": 1}),
		1, "已记录过")
	mustErr(t, env.call(t, "POST", pathRecordSkill, map[string]any{"skill_id": "skillB", "skill_type": 2}),
		1, "非梦境获取")
	mustErr(t, env.call(t, "POST", pathRecordSkill, map[string]any{"skill_id": "skillC", "skill_type": 3}),
		1, "技能书")

	// 未记录过的武学不能学习。
	mustErr(t, env.call(t, "POST", pathLearnSkill, map[string]any{"skill_id": "skillB"}),
		1, "没有记录过")

	mustData(t, env.call(t, "POST", pathLearnSkill, map[string]any{"skill_id": "skillA"}))
	if got := env.role(t, testUserID).Currency("bmartial"); got != 9 {
		t.Fatalf("bmartial = %d, want 9", got)
	}

	// 货币不足时如实拒绝。
	env.mutateRole(t, func(role *roledata.Role) {
		role.SetInt("amartial", 0)
	})
	mustErr(t, env.call(t, "POST", pathRecordSkill, map[string]any{"skill_id": "skillD", "skill_type": 1}),
		1, "武学要领不足")
}
