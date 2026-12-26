package gm

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestGuardAllowsNonProduction(t *testing.T) {
	env := newTestEnv(t, false)
	response := env.call(t, http.MethodPost, pathTestCurrency, map[string]any{
		"currencyId": "yuanbao", "num": 10,
	})
	mustData(t, response)
	if got := env.balance(t, "yuanbao"); got != 10 {
		t.Fatalf("yuanbao = %d, want 10", got)
	}
}

func TestGuardDeniesProductionWithoutFzjhtest(t *testing.T) {
	env := newTestEnv(t, true)
	response, status := env.callAs(t, http.MethodPost, pathTestCurrency, map[string]any{
		"currencyId": "yuanbao", "num": 10,
	}, "acct-prod")
	if status != http.StatusNotFound {
		t.Fatalf("status = %d, want official route-missing 404", status)
	}
	if response != nil {
		t.Fatalf("404 response = %v, want no invented business payload", response)
	}
	deniedBalance, err := env.ledger.Balance(t.Context(), "acct-prod", roleBucket(testUserID), "yuanbao")
	if err != nil {
		t.Fatalf("reading denied balance: %v", err)
	}
	if deniedBalance != 0 {
		t.Fatalf("yuanbao = %d, want 0 (denied request must not mutate)", deniedBalance)
	}

	response, status = env.callAs(t, http.MethodPost, pathTestCurrency, map[string]any{
		"currencyId": "yuanbao", "num": 10,
	}, testAccount+"-fzjhtest")
	if status != http.StatusOK {
		t.Fatalf("status = %d, want 200 for fzjhtest uuid", status)
	}
	mustData(t, response)
	allowed, err := env.ledger.Balance(t.Context(), testAccount+"-fzjhtest", roleBucket(testUserID), "yuanbao")
	if err != nil {
		t.Fatalf("reading allowed balance: %v", err)
	}
	if allowed != 10 {
		t.Fatalf("yuanbao = %d, want 10", allowed)
	}
}

func TestGuardModes(t *testing.T) {
	ok := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	cases := []struct {
		name       string
		module     *Module
		wantStatus int
	}{
		{"production-denied", &Module{production: true}, http.StatusNotFound},
		{"allow-all", &Module{production: true, allowAll: true}, http.StatusOK},
		{"disabled", &Module{allowAll: true, disabled: true}, http.StatusNotFound},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, pathTestCurrency, nil)
			rec := httptest.NewRecorder()
			tc.module.guard(ok).ServeHTTP(rec, req)
			if rec.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d", rec.Code, tc.wantStatus)
			}
		})
	}
}

func TestCurrencyAddRemoveSetAndEdges(t *testing.T) {
	env := newTestEnv(t, false)

	data := mustData(t, env.call(t, http.MethodPost, pathTestCurrency, map[string]any{
		"currencyId": "yuanbao", "num": 500, "action": "add",
	}))
	if got := dataInt(t, data, "balance"); got != 500 {
		t.Fatalf("balance = %d, want 500", got)
	}
	if got := dataInt(t, data, "num"); got != 500 {
		t.Fatalf("official data.num = %d, want 500", got)
	}
	if got := dataInt(t, data, "dataVer"); got == 0 {
		t.Fatal("dataVer must be non-zero")
	}
	if got := dataInt(t, data, "currencyVersion"); got != dataInt(t, data, "dataVer") {
		t.Fatalf("currencyVersion = %d, dataVer = %d; want equal", got, dataInt(t, data, "dataVer"))
	}

	data = mustData(t, env.call(t, http.MethodPost, pathTestCurrency, map[string]any{
		"currencyId": "yuanbao", "num": 125, "action": "remove",
	}))
	if got := dataInt(t, data, "balance"); got != 375 {
		t.Fatalf("balance = %d, want 375", got)
	}

	data = mustData(t, env.call(t, http.MethodPost, pathTestCurrency, map[string]any{
		"currencyId": "yuanbao", "num": 1000, "action": "set",
	}))
	if got := dataInt(t, data, "balance"); got != 1000 {
		t.Fatalf("balance = %d, want 1000", got)
	}

	// Official Currency::test ignores remove's false return: insufficient funds
	// leave the ledger untouched but still return errcode=0 and current data.num.
	data = mustData(t, env.call(t, http.MethodPost, pathTestCurrency, map[string]any{
		"currencyId": "yuanbao", "num": 5000, "action": "remove",
	}))
	if got := dataInt(t, data, "num"); got != 1000 {
		t.Fatalf("data.num after insufficient remove = %d, want 1000", got)
	}
	if got := env.balance(t, "yuanbao"); got != 1000 {
		t.Fatalf("yuanbao = %d, want 1000 after insufficient spend", got)
	}

	// Official add(abs(num)) treats a negative add as a positive addition.
	data = mustData(t, env.call(t, http.MethodPost, pathTestCurrency, map[string]any{
		"currencyId": "yuanbao", "num": -25, "action": "add",
	}))
	if got := dataInt(t, data, "num"); got != 1025 {
		t.Fatalf("data.num after negative add = %d, want 1025", got)
	}
	if got := env.balance(t, "yuanbao"); got != 1025 {
		t.Fatalf("yuanbao = %d, want 1025 after negative add", got)
	}

	// Unknown currency and unknown action are explicit failures, not silent 0.
	response := env.call(t, http.MethodPost, pathTestCurrency, map[string]any{
		"currencyId": "not-a-currency", "num": 1,
	})
	if code, _ := mustFail(t, response); code != 1 {
		t.Fatalf("errcode = %d, want 1 for unknown currency", code)
	}
	response = env.call(t, http.MethodPost, pathTestCurrency, map[string]any{
		"currencyId": "yuanbao", "num": 1, "action": "explode",
	})
	if code, _ := mustFail(t, response); code != 1 {
		t.Fatalf("errcode = %d, want 1 for unknown action", code)
	}
}

func TestAddMartialCurrency(t *testing.T) {
	env := newTestEnv(t, false)
	data := mustData(t, env.call(t, http.MethodPost, pathAddMartialCurrency, nil))
	balances, ok := data["currency"].(map[string]any)
	if !ok {
		t.Fatalf("currency is %T, want object", data["currency"])
	}
	for _, currency := range martialCurrencies {
		if got := intAt(balances, currency); got != 1000 {
			t.Fatalf("%s = %d, want 1000", currency, got)
		}
	}
}

func TestAddZhaoCurrencyGrantsEveryRenewalItem(t *testing.T) {
	env := newTestEnv(t, false)
	mustData(t, env.call(t, http.MethodGet, pathAddZhaoCurrency, nil))
	role := env.role(t)
	for _, itemID := range breakthroughItems {
		if got := role.ItemCount(itemID); got != 1000 {
			t.Fatalf("%s count = %d, want 1000", itemID, got)
		}
	}
}

func TestResetTaskResetsRealLedgers(t *testing.T) {
	env := newTestEnv(t, false)
	for _, testCase := range []struct {
		taskType string
		keys     []string
	}{
		{"0", []string{"_tasksystem.zhipai.records[].isGet"}},
		{"1", []string{"_tasksystem.zhipai.claimCount"}},
		{"2", []string{"_tasksystem.menpai.refreshCount"}},
		{"3", []string{"_tasksystem.zhipai.publishCount", "_contentFill.zhipai.count"}},
		{"4", []string{"_shop.devote.today"}},
		{"5", []string{"_teacherBuild.taskNumDay"}},
		{"6", []string{"_contentFill.teacherShop.refresh"}},
		{"7", []string{"_contentFill.teacherShop.items"}},
	} {
		data := mustData(t, env.call(t, http.MethodGet, "/api/v5/test_reset_task/"+testCase.taskType, nil))
		keys, ok := data["keys"].([]any)
		if !ok || len(keys) != len(testCase.keys) {
			t.Fatalf("reset type %s: data.keys = %v, want %v", testCase.taskType, data["keys"], testCase.keys)
		}
		role := env.role(t)
		switch testCase.taskType {
		case "0":
			state, err := stateDocument(role, tasksystemKey)
			if err != nil {
				t.Fatalf("reading tasksystem state: %v", err)
			}
			zhipai, _ := state["zhipai"].(map[string]any)
			records, _ := zhipai["records"].(map[string]any)
			record, _ := records["TX1"].(map[string]any)
			if got, ok := record["isGet"].(bool); !ok || got {
				t.Fatalf("zhipai TX1.isGet = %v, want false", record["isGet"])
			}
		case "1":
			state, _ := stateDocument(role, tasksystemKey)
			zhipai, _ := state["zhipai"].(map[string]any)
			if got := intAt(zhipai, "claimCount"); got != 0 {
				t.Fatalf("zhipai.claimCount = %d, want 0", got)
			}
		case "2":
			state, _ := stateDocument(role, tasksystemKey)
			menpai, _ := state["menpai"].(map[string]any)
			if got := intAt(menpai, "refreshCount"); got != 0 {
				t.Fatalf("menpai.refreshCount = %d, want 0", got)
			}
		case "3":
			tasks, _ := stateDocument(role, tasksystemKey)
			tz, _ := tasks["zhipai"].(map[string]any)
			if got := intAt(tz, "publishCount"); got != 0 {
				t.Fatalf("tasksystem.zhipai.publishCount = %d, want 0", got)
			}
			state, _ := objectDocument(role, contentFillKey)
			zhipai, _ := state["zhipai"].(map[string]any)
			if got := intAt(zhipai, "count"); got != 0 {
				t.Fatalf("contentFill.zhipai.count = %d, want 0", got)
			}
		case "4":
			shop, _ := objectDocument(role, shopKey)
			devote, _ := shop["devote"].(map[string]any)
			if got := intAt(devote, "today"); got != 0 {
				t.Fatalf("shop.devote.today = %d, want 0", got)
			}
		case "5":
			teacher, _ := objectDocument(role, teacherBuildKey)
			if got := intAt(teacher, "taskNumDay"); got != 0 {
				t.Fatalf("teacherBuild.taskNumDay = %d, want 0", got)
			}
		case "6":
			state, _ := objectDocument(role, contentFillKey)
			shop, _ := state["teacherShop"].(map[string]any)
			if got := intAt(shop, "refresh"); got != 0 {
				t.Fatalf("teacherShop.refresh = %d, want 0", got)
			}
		case "7":
			state, _ := objectDocument(role, contentFillKey)
			shop, _ := state["teacherShop"].(map[string]any)
			if items, _ := shop["items"].([]any); len(items) != 0 {
				t.Fatalf("teacherShop.items = %v, want empty", shop["items"])
			}
			if sold, _ := shop["sold"].(map[string]any); len(sold) != 0 {
				t.Fatalf("teacherShop.sold = %v, want empty", shop["sold"])
			}
		}
		if _, exists := role.Doc["_gmExam"]; exists {
			t.Fatal("shadow key _gmExam must not be written")
		}
	}
	// teacherTask 是客户端字段, GM 不再把它当服务器账本写。
	if got := intAt(env.role(t).Doc["teacherTask"].(map[string]any), "count"); got != 5 {
		t.Fatalf("client teacherTask.count changed to %d, want untouched 5", got)
	}
	response := env.call(t, http.MethodGet, "/api/v5/test_reset_task/99", nil)
	if code, _ := mustFail(t, response); code != 1 {
		t.Fatalf("errcode = %d, want 1 for unknown task type", code)
	}
}

func TestAddZhaoNumCapsAtLimitAndSyncsLearnedBook(t *testing.T) {
	env := newTestEnv(t, false)
	data := mustData(t, env.call(t, http.MethodPost, pathAddZhaoNum, map[string]any{
		"skillId": "783_selfCreatedSkill_3", "number": 100,
	}))
	if got := dataInt(t, data, "added"); got != 48 {
		t.Fatalf("added = %d, want 48 (book seeded with 1 zhao, cap 49)", got)
	}
	if got := dataInt(t, data, "zhaos"); got != 49 {
		t.Fatalf("zhaos = %d, want 49", got)
	}
	data = mustData(t, env.call(t, http.MethodPost, pathAddZhaoNum, map[string]any{
		"skillId": "3", "number": 5,
	}))
	if got := dataInt(t, data, "added"); got != 0 {
		t.Fatalf("second add added = %d, want 0 at max level", got)
	}

	role := env.role(t)
	learned, ok := role.Doc["selfCreatedSkillData"].(map[string]any)
	if !ok {
		t.Fatalf("selfCreatedSkillData is %T", role.Doc["selfCreatedSkillData"])
	}
	record, ok := learned["783_selfCreatedSkill_3"].(map[string]any)
	if !ok {
		t.Fatalf("learned record missing: %v", learned)
	}
	zhaos, ok := record["zhaos"].([]any)
	if !ok || len(zhaos) != 49 {
		t.Fatalf("learned zhaos = %v, want 49 entries", record["zhaos"])
	}

	response := env.call(t, http.MethodPost, pathAddZhaoNum, map[string]any{"skillId": "missing", "number": 1})
	if code, _ := mustFail(t, response); code != 1 {
		t.Fatalf("errcode = %d, want 1 for missing book", code)
	}
}

func TestSelfSkillMaxFillAndStyles(t *testing.T) {
	env := newTestEnv(t, false)

	data := mustData(t, env.call(t, http.MethodPost, pathMaxSelfSkillZhaos, nil))
	if got := dataInt(t, data, "zhaos"); got != 1 {
		t.Fatalf("max zhaos = %d, want 1", got)
	}
	state, err := selfSkillDocument(env.role(t))
	if err != nil {
		t.Fatalf("reading selfskill state: %v", err)
	}
	book, ok := findSelfBook(state, "3")
	if !ok {
		t.Fatal("book 3 missing")
	}
	zhaos := selfZhaos(book)
	first, _ := zhaos[0].(map[string]any)
	if got := intAt(first, "quality"); got != 4 {
		t.Fatalf("quality = %d, want 4", got)
	}
	if atk, _ := first["atkAffixs"].([]any); len(atk) != 3 {
		t.Fatalf("atkAffixs = %v, want 3", first["atkAffixs"])
	}
	if def, _ := first["defAffixs"].([]any); len(def) != 3 {
		t.Fatalf("defAffixs = %v, want 3", first["defAffixs"])
	}

	data = mustData(t, env.call(t, http.MethodPost, pathFillSelfSkillZhaos, map[string]any{"number": 6}))
	if got := dataInt(t, data, "added"); got != 5 {
		t.Fatalf("fill added = %d, want 5", got)
	}
	data = mustData(t, env.call(t, http.MethodPost, pathFillSelfSkillZhaos, map[string]any{"number": 6}))
	if got := dataInt(t, data, "added"); got != 0 {
		t.Fatalf("second fill added = %d, want 0", got)
	}

	data = mustData(t, env.call(t, http.MethodPost, pathUnlockSelfSkillStyles, nil))
	if got := dataInt(t, data, "colors"); got != int64(len(selfSkillColors)) {
		t.Fatalf("colors = %d, want %d", got, len(selfSkillColors))
	}
	if got := dataInt(t, data, "affixs"); got != int64(len(selfSkillAffixs)) {
		t.Fatalf("affixs = %d, want %d", got, len(selfSkillAffixs))
	}

	data = mustData(t, env.call(t, http.MethodPost, pathSetSelfSkillQuality, map[string]any{"mode": "top"}))
	if got, _ := data["qualityMode"].(string); got != "top" {
		t.Fatalf("qualityMode = %q, want top", got)
	}
	data = mustData(t, env.call(t, http.MethodPost, pathSetSelfSkillQuality, map[string]any{"mode": "toggle"}))
	if got, _ := data["qualityMode"].(string); got != "random" {
		t.Fatalf("qualityMode = %q, want random after toggle", got)
	}
}

func TestDeleteBookRequiresActionAndClearsLearned(t *testing.T) {
	env := newTestEnv(t, false)
	response := env.call(t, http.MethodPost, pathDeleteBook, map[string]any{})
	if code, _ := mustFail(t, response); code != 1 {
		t.Fatalf("errcode = %d, want 1 when action missing", code)
	}
	mustData(t, env.call(t, http.MethodPost, pathDeleteBook, map[string]any{"action": 3}))

	role := env.role(t)
	if data, ok := role.Doc["selfCreatedSkillData"].(map[string]any); ok && len(data) != 0 {
		t.Fatalf("selfCreatedSkillData = %v, want empty", data)
	}
	if skills, ok := role.Doc["skills"].(map[string]any); ok && len(skills) != 0 {
		t.Fatalf("skills = %v, want empty", skills)
	}
	state, err := selfSkillDocument(role)
	if err != nil {
		t.Fatalf("reading selfskill state: %v", err)
	}
	if books, _ := state["books"].([]any); len(books) != 0 {
		t.Fatalf("books = %v, want empty", state["books"])
	}

	response = env.call(t, http.MethodPost, pathClearBook, map[string]any{"skillId": "3"})
	mustData(t, response)
}

func TestGMFistAllMaxLevel(t *testing.T) {
	env := newTestEnv(t, false)
	data := mustData(t, env.call(t, http.MethodPost, pathGMFistAll, nil))
	if got := dataInt(t, data, "talentPage"); got != fistTalentPageMax {
		t.Fatalf("talentPage = %d, want %d", got, fistTalentPageMax)
	}
	if got := dataInt(t, data, "techniques"); got != int64(len(fistTechniqueIDs)) {
		t.Fatalf("techniques = %d, want %d", got, len(fistTechniqueIDs))
	}
	branches, _ := data["branches"].(map[string]any)
	for _, branch := range fistBranchTypes {
		if got := intAt(branches, branch); got != fistBranchMaxExp {
			t.Fatalf("branch %s exp = %d, want %d", branch, got, fistBranchMaxExp)
		}
	}

	state, err := fistDocument(env.role(t))
	if err != nil {
		t.Fatalf("reading fist state: %v", err)
	}
	tech, _ := state["techLv"].(map[string]any)
	if got := intAt(tech, "10001"); got != fistTechniqueMaxLevel {
		t.Fatalf("techLv[10001] = %d, want %d", got, fistTechniqueMaxLevel)
	}

	// Re-running is idempotent at max level.
	again := mustData(t, env.call(t, http.MethodPost, pathGMFistAll, nil))
	if got := dataInt(t, again, "reflectExp"); got != fistPointMax {
		t.Fatalf("reflectExp = %d, want %d", got, fistPointMax)
	}
}

func TestMeridianTalentPageEdges(t *testing.T) {
	env := newTestEnv(t, false)
	for _, num := range []int64{0, -3} {
		response := env.call(t, http.MethodPost, pathSetMeridianTalentPage, map[string]any{"num": num})
		if code, _ := mustFail(t, response); code != 1 {
			t.Fatalf("num=%d errcode = %d, want 1", num, code)
		}
	}
	mustData(t, env.call(t, http.MethodPost, pathSetMeridianTalentPage, map[string]any{"num": 3}))
	role := env.role(t)
	imprintings, ok := role.Doc["m_meridianImprintings"].(map[string]any)
	if !ok {
		t.Fatalf("m_meridianImprintings is %T", role.Doc["m_meridianImprintings"])
	}
	pages, ok := imprintings["mPageList"].(map[string]any)
	if !ok || len(pages) != 3 {
		t.Fatalf("mPageList = %v, want 3 pages", imprintings["mPageList"])
	}
	if _, ok := pages["3"]; !ok {
		t.Fatalf("page 3 missing from %v", pages)
	}
	if rev := intAt(imprintings, "_rev"); rev == 0 {
		t.Fatal("_rev was not bumped")
	}
}

func TestChongzhiTiersAndYueka(t *testing.T) {
	env := newTestEnv(t, false)
	mustData(t, env.call(t, http.MethodGet, "/api/v5/test_chongzhi/3", nil))
	if got := env.balance(t, "yuanbao"); got != 1080 {
		t.Fatalf("yuanbao = %d, want 1080", got)
	}

	data := mustData(t, env.call(t, http.MethodGet, "/api/v5/test_chongzhi/5", nil))
	expiry := dataInt(t, data, "yuekaExpiredTime")
	if expiry <= testNow {
		t.Fatalf("yuekaExpiredTime = %d, want > now", expiry)
	}

	// Gift packs record the product but never fabricate a yuanbao grant.
	mustData(t, env.call(t, http.MethodGet, "/api/v5/test_chongzhi/1/gift-abc", nil))
	if got := env.balance(t, "yuanbao"); got != 1080 {
		t.Fatalf("yuanbao = %d, want 1080 after gift record", got)
	}
}

func TestExchangeGoodsAndSectBuild(t *testing.T) {
	env := newTestEnv(t, false)
	mustData(t, env.call(t, http.MethodPost, pathExchangeGoods, map[string]any{
		"itemId": "dingzhiwan", "num": 7,
	}))
	if got := env.role(t).ItemCount("dingzhiwan"); got != 7 {
		t.Fatalf("dingzhiwan = %d, want 7", got)
	}
	mustData(t, env.call(t, http.MethodPost, pathExchangeGoods, map[string]any{
		"itemId": "forge_all", "num": 1,
	}))
	if got := env.role(t).ItemCount("duanzaocailiao21"); got != 99 {
		t.Fatalf("duanzaocailiao21 = %d, want 99", got)
	}

	data := mustData(t, env.call(t, http.MethodPost, pathSectBuildAction, map[string]any{
		"type": 17, "number": 5,
	}))
	if got := dataInt(t, data, "ygpill"); got != 7 {
		t.Fatalf("ygpill = %d, want 7", got)
	}
	data = mustData(t, env.call(t, http.MethodPost, pathSectBuildAction, map[string]any{
		"type": 1, "number": 50,
	}))
	if got := dataInt(t, data, "reputation"); got != 50 {
		t.Fatalf("reputation = %d, want 50", got)
	}
	mustData(t, env.call(t, http.MethodPost, pathSectBuildAction, map[string]any{
		"type": 2, "number": 4,
	}))
	teacher, err := teacherDocument(env.role(t))
	if err != nil {
		t.Fatalf("reading teacher build: %v", err)
	}
	if got := intAt(teacher, "diligent"); got != 7 {
		t.Fatalf("diligent = %d, want 7", got)
	}

	data = mustData(t, env.call(t, http.MethodPost, pathUpdateBuildingDegree, map[string]any{
		"buildTypeId": "b1", "number": 15,
	}))
	if got := dataInt(t, data, "exp"); got != 25 {
		t.Fatalf("build exp = %d, want 25", got)
	}
}

func TestSpendPlanWishAndBoatReset(t *testing.T) {
	env := newTestEnv(t, false)
	data := mustData(t, env.call(t, http.MethodGet, "/api/v5/test_spend_plan/add/add/40", nil))
	if got := dataInt(t, data, "spent"); got != 60 {
		t.Fatalf("spent = %d, want 60", got)
	}
	mustData(t, env.call(t, http.MethodGet, "/api/v5/test_spend_plan/reset/reset", nil))
	data = mustData(t, env.call(t, http.MethodGet, "/api/v5/test_spend_plan/add/add/5", nil))
	if got := dataInt(t, data, "spent"); got != 5 {
		t.Fatalf("spent after reset = %d, want 5", got)
	}
	// add without val is rejected like the official controller.
	response := env.call(t, http.MethodGet, "/api/v5/test_spend_plan/add/add", nil)
	if code, _ := mustFail(t, response); code != 1 {
		t.Fatalf("errcode = %d, want 1", code)
	}

	mustData(t, env.call(t, http.MethodGet, pathResetMyReward, nil))
	state, err := stateDocument(env.role(t), festivalKey)
	if err != nil {
		t.Fatalf("reading festival state: %v", err)
	}
	if boat, ok := state["boat"].(map[string]any); !ok || len(boat) != 0 {
		t.Fatalf("boat = %v, want empty", state["boat"])
	}

	response = env.call(t, http.MethodGet, "/api/v5/test_receive_anniversary_reward/2026-12-22", nil)
	if code, message := mustFail(t, response); code != 1 || !containsAny(message, "充值日期") {
		t.Fatalf("anniversary reward = (%d, %q), want explicit unsupported failure", code, message)
	}
	if _, exists := env.role(t).Doc["_gmAnniversary"]; exists {
		t.Fatal("_gmAnniversary shadow key must not be written")
	}
	if _, exists := env.role(t).Doc["_anniversaryLogin"]; exists {
		t.Fatal("unsupported anniversary endpoint must not invent state")
	}
}

func TestModifyQixiCtime(t *testing.T) {
	env := newTestEnv(t, false)
	response := env.call(t, http.MethodGet, "/api/v5/modify_qixi_ctime/3", nil)
	if response == nil {
		t.Fatal("modify_qixi_ctime returned no response")
	}
	data := mustData(t, response)
	if code, _ := toInt64(data["errcode"]); code != 0 {
		t.Fatalf("errcode = %v, want 0", data["errcode"])
	}
}
