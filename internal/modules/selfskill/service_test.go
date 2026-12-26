package selfskill

import (
	"testing"
	"time"
)

func TestBooksEmpty(t *testing.T) {
	env := newTestEnv(t)
	data := mustData(t, env.callPath(pathBooks, nil))
	if books := listOf(t, data["createdBooks"]); len(books) != 0 {
		t.Fatalf("createdBooks = %v, want empty", books)
	}
	if _, ok := data["creatingBook"].([]any); !ok {
		t.Fatalf("creatingBook = %T, want array", data["creatingBook"])
	}
}

func TestCreateZhaoAndCooldown(t *testing.T) {
	env := newTestEnv(t)
	data := mustData(t, env.callPath(pathCreateZhao, map[string]any{"methods": 1001, "lv": 50, "maps": 1}))
	if result, _ := data["result"].(bool); !result {
		t.Fatalf("result = %v, want true; data = %v", data["result"], data)
	}
	zhaoData, ok := data["zhaoData"].(map[string]any)
	if !ok {
		t.Fatalf("zhaoData = %T, want object", data["zhaoData"])
	}
	zhao, ok := zhaoData["zhaos"].(map[string]any)
	if !ok {
		t.Fatalf("zhaoData.zhaos = %T, want object", zhaoData["zhaos"])
	}
	if got := intAt(zhao, "index"); got != 1 {
		t.Fatalf("index = %d, want 1", got)
	}
	if got := intAt(zhao, "templateId"); got <= 0 {
		t.Fatalf("templateId = %d, want > 0", got)
	}
	if got := intAt(zhao, "quality"); got < 1 || got > 4 {
		t.Fatalf("quality = %d, want 1..4", got)
	}
	if got := len(listOf(t, zhao["atkAffixs"])); got > 3 {
		t.Fatalf("atkAffixs = %d, want <= 3", got)
	}
	if got := intAt(zhaoData, "typeId"); got != 1001 {
		t.Fatalf("typeId = %d, want 1001", got)
	}
	point, _ := data["point"].(map[string]any)
	if point == nil {
		t.Fatalf("point = %T, want object", data["point"])
	}

	// 5 秒创作锁: 立刻再创作回 errcode 9 + data.times。
	response := env.callPath(pathCreateZhao, map[string]any{"methods": 1001, "lv": 50, "maps": 1})
	mustErr(t, response, 9, "")
	lockData, _ := response["data"].(map[string]any)
	if times := intAt(lockData, "times"); times < 1 || times > 5 {
		t.Fatalf("times = %d, want 1..5", times)
	}

	env.clock.Advance(6 * time.Second)
	data = mustData(t, env.callPath(pathCreateZhao, map[string]any{"methods": 1001, "lv": 50, "maps": 1}))
	zhao = data["zhaoData"].(map[string]any)["zhaos"].(map[string]any)
	if got := intAt(zhao, "index"); got != 2 {
		t.Fatalf("second zhao index = %d, want 2", got)
	}

	// 已有创作中的武学时, 换武学三型是官方「武学类型错误」。
	env.clock.Advance(6 * time.Second)
	mustErr(t, env.callPath(pathCreateZhao, map[string]any{"methods": 1002, "lv": 50}), 1, "武学类型错误")

	books := mustData(t, env.callPath(pathBooks, nil))
	creating, ok := books["creatingBook"].(map[string]any)
	if !ok {
		t.Fatalf("creatingBook = %T, want object", books["creatingBook"])
	}
	if got := len(listOf(t, creating["zhaos"])); got != 2 {
		t.Fatalf("creating zhaos = %d, want 2", got)
	}
	if name, _ := creating["name"].(string); name != "无名武学" {
		t.Fatalf("creating name = %q", name)
	}
	if prop, _ := creating["prop"].(string); prop != "" {
		t.Fatalf("creating prop = %q, want empty", prop)
	}
}

func TestQualityTopProducesSixAffixes(t *testing.T) {
	env := newTestEnv(t, WithRandom(fixedRandom{f: 0, i64: 0}))
	env.mutate(func(doc map[string]any) {
		doc["qualityMode"] = qualityTop
	})
	data := mustData(t, env.callPath(pathCreateZhao, map[string]any{"methods": 1001, "lv": 80}))
	zhao := data["zhaoData"].(map[string]any)["zhaos"].(map[string]any)
	if got := intAt(zhao, "quality"); got != 4 {
		t.Fatalf("quality = %d, want 4", got)
	}
	atk := listOf(t, zhao["atkAffixs"])
	def := listOf(t, zhao["defAffixs"])
	if len(atk) != 3 || len(def) != 3 {
		t.Fatalf("affixes = %d/%d, want 3/3", len(atk), len(def))
	}
	for _, entry := range append(atk, def...) {
		if intAt(entry, "value1") <= 0 {
			t.Fatalf("affix = %v, want value1 > 0", entry)
		}
		if effect, _ := entry["effectId"].(string); effect == "" {
			t.Fatalf("affix = %v, want effectId", entry)
		}
	}
}

func TestCompleteLearnDelete(t *testing.T) {
	env := newTestEnv(t)
	for i := 0; i < 6; i++ {
		data := mustData(t, env.callPath(pathCreateZhao, map[string]any{"methods": 1001, "lv": 50}))
		if result, _ := data["result"].(bool); !result {
			t.Fatalf("create #%d failed: %v", i+1, data)
		}
		env.clock.Advance(6 * time.Second)
	}

	data := mustData(t, env.callPath(pathComplete, map[string]any{"skillName": "测试武学"}))
	created := listOf(t, data["createdBooks"])
	if len(created) != 1 {
		t.Fatalf("createdBooks = %d, want 1", len(created))
	}
	book := created[0]
	if name, _ := book["name"].(string); name != "测试武学" {
		t.Fatalf("book name = %q", name)
	}
	bookID := intAt(book, "id")
	if bookID <= 0 {
		t.Fatalf("book id = %d", bookID)
	}
	if got := len(listOf(t, book["zhaos"])); got != 6 {
		t.Fatalf("book zhaos = %d, want 6", got)
	}
	if _, ok := data["creatingBook"].([]any); !ok {
		t.Fatalf("creatingBook = %T, want array", data["creatingBook"])
	}

	// 同一自然日第二本书被官方每日上限拦住。
	mustErr(t, env.callPath(pathCreateZhao, map[string]any{"methods": 1001, "lv": 50}), 10, "今日创作书籍已达上限")

	learned := mustData(t, env.callPath(pathLearn, map[string]any{"skillId": bookID}))
	learnBook := listOf(t, learned["createdBooks"])[0]
	if got := intAt(learnBook, "id"); got != bookID {
		t.Fatalf("learned id = %d, want %d", got, bookID)
	}
	// 已学过: errcode 6 且仍带书数据 (客户端用它刷新面板)。
	repeat := env.callPath(pathLearn, map[string]any{"skillId": bookID})
	mustErr(t, repeat, 6, "该武学已学习过")
	if _, ok := repeat["data"].(map[string]any); !ok {
		t.Fatalf("repeat learn data = %T, want object", repeat["data"])
	}

	deleted := mustData(t, env.callPath(pathDelete, map[string]any{"skillId": bookID}))
	if got := intAt(deleted, "skillId"); got != bookID {
		t.Fatalf("deleted skillId = %d, want %d", got, bookID)
	}
	mustErr(t, env.callPath(pathDelete, map[string]any{"skillId": bookID}), 2, "未找到该书籍")

	books := mustData(t, env.callPath(pathBooks, nil))
	if got := len(listOf(t, books["createdBooks"])); got != 0 {
		t.Fatalf("createdBooks after delete = %d, want 0", got)
	}
}

func TestCompleteLimits(t *testing.T) {
	t.Run("no creating book", func(t *testing.T) {
		env := newTestEnv(t)
		mustErr(t, env.callPath(pathComplete, map[string]any{"skillName": "书"}), 1, "当前没有正在创作的武学")
	})

	t.Run("not enough zhaos", func(t *testing.T) {
		env := newTestEnv(t)
		env.seedCreating(1001, 1, 10010, 5)
		mustErr(t, env.callPath(pathComplete, map[string]any{"skillName": "书"}), 1, "武学招式未达【6】招")
	})

	t.Run("not enough passive zhaos", func(t *testing.T) {
		env := newTestEnv(t)
		env.mutate(func(doc map[string]any) {
			creating := map[string]any{
				"id": "1", "templateId": int64(1), "methods": int64(1001),
				"name": "无名武学", "colorId": int64(1), "outputType": int64(1),
				"createDay": env.clock.Now().Format("2006-01-02"),
				"zhaos":     buildZhaos(t, 10010, 6),
			}
			zhaos := creating["zhaos"].([]any)
			for i := 0; i < 2; i++ {
				zhaos[i].(map[string]any)["useType"] = int64(1)
			}
			doc["creating"] = creating
		})
		mustErr(t, env.callPath(pathComplete, map[string]any{"skillName": "书"}), 1, "武学被动招式未达【5】招")
	})

	t.Run("duplicate name", func(t *testing.T) {
		env := newTestEnv(t)
		env.seedBooks(1)
		env.seedCreating(1001, 1, 10010, 6)
		mustErr(t, env.callPath(pathComplete, map[string]any{"skillName": "旧书1"}), 6, "该名称已存在")
	})

	t.Run("book cap", func(t *testing.T) {
		env := newTestEnv(t)
		env.seedBooks(10)
		env.seedCreating(1001, 1, 10010, 6)
		mustErr(t, env.callPath(pathComplete, map[string]any{"skillName": "新书"}), 11, "创作书籍已达上限")
	})

	t.Run("daily cap", func(t *testing.T) {
		env := newTestEnv(t)
		env.seedCreating(1001, 1, 10010, 6)
		env.mutate(func(doc map[string]any) {
			doc["dailyBookDay"] = env.clock.Now().Format("2006-01-02")
		})
		mustErr(t, env.callPath(pathComplete, map[string]any{"skillName": "新书"}), 10, "今日创作书籍已达上限")
	})
}

func TestBookAndZhaoCaps(t *testing.T) {
	t.Run("book cap blocks create", func(t *testing.T) {
		env := newTestEnv(t)
		env.seedBooks(10)
		mustErr(t, env.callPath(pathCreateZhao, map[string]any{"methods": 1001, "lv": 50}), 11, "创作书籍已达上限")
	})

	t.Run("zhao cap", func(t *testing.T) {
		env := newTestEnv(t)
		env.seedCreating(1001, 1, 10010, 49)
		mustErr(t, env.callPath(pathCreateZhao, map[string]any{"methods": 1001, "lv": 50}), 1, "你的招式已经足够多了")
	})
}

func TestDeleteCreatingBookRejected(t *testing.T) {
	env := newTestEnv(t)
	env.seedCreating(1001, 1, 10010, 1)
	mustErr(t, env.callPath(pathDelete, map[string]any{"skillId": 1}), 1, "没有创作完成的书籍不允许删除")
}

func TestLearnCreatingBookRejected(t *testing.T) {
	env := newTestEnv(t)
	env.seedCreating(1001, 1, 10010, 1)
	mustErr(t, env.callPath(pathLearn, map[string]any{"skillId": 1}), 5, "该书籍尚未完成")
}

// 旧 creating.templateId 失效时按 methods 的官方模板回填（G2-105）。
func TestCreateZhaoBackfillsTemplateID(t *testing.T) {
	env := newTestEnv(t)
	skill, ok := env.module.service.content.SkillByThird(1001)
	if !ok {
		t.Fatal("missing 1001 template")
	}
	env.seedCreating(1001, 999999, 10010, 1)
	data := mustData(t, env.callPath(pathCreateZhao, map[string]any{"methods": 1001, "lv": 50}))
	zhaoData := data["zhaoData"].(map[string]any)
	if got := intAt(zhaoData, "templateId"); got != skill.ID {
		t.Fatalf("response templateId = %d, want %d", got, skill.ID)
	}
	role, err := env.roles.Load(t.Context(), testAccount, testUserID)
	if err != nil {
		t.Fatal(err)
	}
	st, err := loadState(role)
	if err != nil {
		t.Fatal(err)
	}
	creating := st.creating()
	if creating == nil || intValue(creating["templateId"]) != skill.ID {
		t.Fatalf("persisted creating.templateId = %v, want %d", creating["templateId"], skill.ID)
	}
}

// nextId 计算同时纳入 books 与正在创作的 creating（G2-112）。
func TestNextIDIncludesCreating(t *testing.T) {
	env := newTestEnv(t)
	env.mutate(func(doc map[string]any) {
		doc["books"] = []any{}
		doc["nextId"] = int64(1)
		doc["creating"] = map[string]any{
			"id":         "9",
			"templateId": int64(1),
			"methods":    int64(1001),
			"name":       "无名武学",
			"colorId":    int64(1),
			"outputType": int64(1),
			"createDay":  env.clock.Now().Format("2006-01-02"),
			"zhaos":      buildZhaos(t, 10010, 1),
			"unlocks":    []any{},
		}
	})
	role, err := env.roles.Load(t.Context(), testAccount, testUserID)
	if err != nil {
		t.Fatal(err)
	}
	st, err := loadState(role)
	if err != nil {
		t.Fatal(err)
	}
	if got := st.intValue("nextId"); got != 10 {
		t.Fatalf("nextId = %d, want 10 (creating id 9 + 1)", got)
	}
}

// 成书书名与招式名必须过官方屏蔽词表（G7-450）。
func TestBlockedNamesRejected(t *testing.T) {
	env := newTestEnv(t)
	env.seedCreating(1001, 1, 10010, 6)
	response := env.callPath(pathSetAttr, map[string]any{
		"skillId": "1", "zhaoIndex": 1, "name": "小贩招式",
	})
	mustErr(t, response, 1, "非法词汇")
	response = env.callPath(pathComplete, map[string]any{"skillName": "小贩武学"})
	mustErr(t, response, 1, "非法词汇")
	if books := listOf(t, mustData(t, env.callPath(pathBooks, nil))["createdBooks"]); len(books) != 0 {
		t.Fatalf("blocked book persisted: %v", books)
	}
}
