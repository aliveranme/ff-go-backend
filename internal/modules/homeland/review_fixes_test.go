package homeland

import (
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestAskPriceBoundsAndCancelAfterAccept(t *testing.T) {
	env := newTestEnv(t, nil)
	const dpID = "yangzhou057" // startprice = 24000

	push := func(number int64) map[string]any {
		return env.call(t, http.MethodPost, pathPushAffair, map[string]any{
			"mid": testMid, "affair_id": 5, "biz_type": 1,
			"affair_val": map[string]any{
				"dpId": dpID, "number": number, "currency": "yinpiao", "from_name": "买家",
			},
		})
	}
	if code, _ := mustFail(t, push(23999)); code != 1 {
		t.Fatalf("below-start ask errcode = %d, want 1", code)
	}
	if code, _ := mustFail(t, push(48001)); code != 1 {
		t.Fatalf("above-2x ask errcode = %d, want 1", code)
	}
	ask := mustData(t, push(24000))
	aid := dataInt(t, ask, "id")
	env.now = env.now.Add(2 * time.Minute)
	mustArray(t, env.call(t, http.MethodPost, "/api/v5/get_affair_list/20", map[string]any{
		"mid": testMid, "biz_type": 1,
	}))
	before := env.yinpiao(t)
	response := env.call(t, http.MethodPost, pathProcessAffair, map[string]any{
		"aid": aid, "deal_type": "process", "process_type": 2,
	})
	code, message := mustFail(t, response)
	if code != 1 || !strings.Contains(message, "无法终止交易") {
		t.Fatalf("cancel accepted ask = %d %q", code, message)
	}
	if got := env.yinpiao(t); got != before {
		t.Fatalf("accepted ask cancel changed yinpiao %d → %d", before, got)
	}
}

func TestUseHomebwRejectsNonTreasure(t *testing.T) {
	env := newTestEnv(t, nil)
	response := env.call(t, http.MethodPost, pathUseHomebw, map[string]any{
		"mid": testMid, "prId": "guanjia1001", "bwid": "zhuozi001", "zc_val": 50,
	})
	if code, message := mustFail(t, response); code != 1 || !strings.Contains(message, "珍宝") {
		t.Fatalf("non-treasure reward = %d %q", code, message)
	}
	role := env.role(t)
	if got := role.ItemCount("zhuozi001"); got != 3 {
		t.Fatalf("zhuozi001 after rejected reward = %d, want 3", got)
	}
	if zc := empInt(env.state(t).findEmployeeIn(testMid, "guanjia1001"), "defaultZhongCheng"); zc != 3000 {
		t.Fatalf("loyalty after rejected reward = %d, want 3000", zc)
	}
}

func TestMenkeCardChargedOnceAndListNotRegenerated(t *testing.T) {
	env := newTestEnv(t, nil)
	saved := mustArray(t, env.call(t, http.MethodPost, pathSaveEmployeeList, map[string]any{
		"npcId": menkeNpc, "mid": testMid, "type": 1, "list": []any{},
	}))
	if len(saved) != 0 {
		t.Fatalf("empty saved menke list = %d rows, want 0 (空名单不造候选)", len(saved))
	}
	role := env.role(t)
	if got := role.ItemCount("menkecard1"); got != 0 {
		t.Fatalf("menkecard1 after save = %d, want 0 (single charge)", got)
	}
	if st := env.state(t); st.MenkeOpenDay != env.now.Format("2006-01-02") {
		t.Fatalf("menke open day = %q", st.MenkeOpenDay)
	}
	// 当日已开启：即使没有沧浪帖/客房也能再次打开列表，且列表保持不变。
	first := mustData(t, env.call(t, http.MethodGet, "/api/v5/get_employee_list/"+menkeNpc+"/"+testMid, nil))
	second := mustData(t, env.call(t, http.MethodGet, "/api/v5/get_employee_list/"+menkeNpc+"/"+testMid, nil))
	firstList, _ := first["list"].([]any)
	secondList, _ := second["list"].([]any)
	if len(firstList) != 0 || len(secondList) != 0 {
		t.Fatalf("menke list lengths = %d/%d, want 0/0 (空名单保留)", len(firstList), len(secondList))
	}
	again := env.call(t, http.MethodPost, pathSaveEmployeeList, map[string]any{
		"npcId": menkeNpc, "mid": testMid, "type": 1, "list": []any{},
	})
	if code, message := mustFail(t, again); code != 1 || !strings.Contains(message, "列表已存在") {
		t.Fatalf("same-day resave = %d %q", code, message)
	}
}

func TestGuanjiaLoyaltyLimitCapsRewards(t *testing.T) {
	doc := defaultRoleDoc()
	st, _ := doc[stateKey].(map[string]any)
	st["guanjia_limit"] = int64(3500)
	emp := st["employees"].([]any)[0].(map[string]any)
	emp["defaultZhongCheng"] = int64(3480)
	env := newTestEnv(t, doc)
	// 先设 guanjia_limit 为 3500 后使用珍宝赏赐：3480+50 应被压到 3500。
	treasure := mustData(t, env.call(t, http.MethodPost, pathUseHomebw, map[string]any{
		"mid": testMid, "prId": "guanjia1001", "bwid": "homebw1", "zc_val": 50,
	}))
	if got := dataInt(t, treasure, "defaultZhongCheng"); got != 3500 {
		t.Fatalf("capped loyalty = %d, want 3500", got)
	}
	// 再闲聊/赏赐应达到上限阻止 (errcode 3/2)。
	response := env.call(t, http.MethodPost, "/api/v5/update_employee_data", map[string]any{
		"mid": testMid, "objId": "guanjia1001", "zc_type": "chat", "zc_val": 10,
	})
	if code, _ := mustFail(t, response); code != 3 {
		t.Fatalf("chat at guanjia cap errcode = %d, want 3", code)
	}
}
