package miscsystems

import (
	"strings"
	"testing"
)

func TestMaskPayMaskSpendsAndIsNotRepeatable(t *testing.T) {
	env := newTestEnv(t, nil)

	response := env.call(t, "POST", "/api/v5/make_payMask", map[string]any{
		"id": 1, "spCost": 100, "grantType": 1, "currencyVersion": 3,
	})
	data := mustData(t, response)
	if got := dataInt(t, data, "spNum"); got != 900 {
		t.Fatalf("spNum = %d, want 900", got)
	}
	if got := dataInt(t, data, "payNum"); got != 79 {
		t.Fatalf("payNum = %d, want 79", got)
	}
	if got := env.currency(t, "spcl"); got != 900 {
		t.Fatalf("spcl = %d, want 900", got)
	}
	if got := env.currency(t, "paymaskmake"); got != 79 {
		t.Fatalf("paymaskmake = %d, want 79", got)
	}

	repeat := env.call(t, "POST", "/api/v5/make_payMask", map[string]any{
		"id": 1, "spCost": 100, "grantType": 1, "currencyVersion": 3,
	})
	code, message := mustFail(t, repeat)
	if code != 1 || !strings.Contains(message, "已制作") {
		t.Fatalf("repeat = errcode %d %q, want 1 已制作", code, message)
	}

	info := mustData(t, env.call(t, "GET", "/api/v5/get_makeMask_info", nil))
	if got := dataInt(t, info, "spNum"); got != 900 {
		t.Fatalf("info spNum = %d, want 900", got)
	}
	if state := payMaskState(t, info, 1); state != 1 {
		t.Fatalf("payMaskList id=1 state = %d, want 1", state)
	}
}

func TestMakePayMaskRejectsInsufficientMaterials(t *testing.T) {
	doc := defaultRoleDoc()
	doc["paymaskmake"] = 5
	env := newTestEnv(t, doc)

	response := env.call(t, "POST", "/api/v5/make_payMask", map[string]any{
		"id": 1, "spCost": 100, "grantType": 1,
	})
	code, message := mustFail(t, response)
	if code != 1 || !strings.Contains(message, "鹿胶不足") {
		t.Fatalf("errcode %d %q, want 1 鹿胶不足", code, message)
	}
	if got := env.currency(t, "spcl"); got != 1000 {
		t.Fatalf("spcl after failure = %d, want 1000", got)
	}
}

func TestMaskUpgradeSpendsOfficialCurrencies(t *testing.T) {
	env := newTestEnv(t, nil)

	response := env.call(t, "POST", "/api/v5/mask_upgrade", map[string]any{
		"params":          []any{[]any{7, 135}, []any{6, 20}, []any{8, 10}},
		"currencyVersion": 3,
	})
	data := mustData(t, response)
	if got := dataInt(t, data, "currencyVersion"); got < 3 {
		t.Fatalf("currencyVersion = %d, want >= 3", got)
	}
	if got := env.currency(t, "spcl"); got != 865 {
		t.Fatalf("spcl = %d, want 865", got)
	}
	if got := env.currency(t, "yinpiao"); got != 80 {
		t.Fatalf("yinpiao = %d, want 80", got)
	}
	if got := env.currency(t, "zongheng"); got != 40 {
		t.Fatalf("zongheng = %d, want 40", got)
	}

	insufficient := env.call(t, "POST", "/api/v5/mask_upgrade", map[string]any{
		"params":          []any{[]any{7, 99999}},
		"currencyVersion": 3,
	})
	code, message := mustFail(t, insufficient)
	if code != 1 || !strings.Contains(message, "饰品材料不足") {
		t.Fatalf("insufficient = errcode %d %q", code, message)
	}
	if got := env.currency(t, "spcl"); got != 865 {
		t.Fatalf("spcl after failure = %d, want 865", got)
	}
}

func TestMaskUpgradeChecksPrestige(t *testing.T) {
	env := newTestEnv(t, nil)

	denied := env.call(t, "POST", "/api/v5/mask_upgrade", map[string]any{
		"params":          []any{[]any{4, 500}},
		"currencyVersion": 3,
	})
	code, message := mustFail(t, denied)
	if code != 1 || !strings.Contains(message, "声望未满足") {
		t.Fatalf("denied = errcode %d %q", code, message)
	}
	creditPrestige(t, env, 500)
	allowed := env.call(t, "POST", "/api/v5/mask_upgrade", map[string]any{
		"params":          []any{[]any{4, 500}},
		"currencyVersion": 3,
	})
	mustData(t, allowed)
}

func TestMakeRandomMaskSpendsSPCL(t *testing.T) {
	env := newTestEnv(t, nil)

	response := env.call(t, "POST", "/api/v5/make_randomMask", map[string]any{
		"cost": 100, "grantType": 1,
	})
	data := mustData(t, response)
	if got := dataInt(t, data, "spNum"); got != 900 {
		t.Fatalf("spNum = %d, want 900", got)
	}
	goodsID, _ := data["goodsId"].(string)
	if goodsID == "" {
		t.Fatalf("goodsId is empty: %v", data)
	}
	if _, ok := env.service.content.Good(goodsID); !ok {
		t.Fatalf("goodsId %q not in embedded shoplist", goodsID)
	}

	doc := defaultRoleDoc()
	doc["spcl"] = 50
	env2 := newTestEnv(t, doc)
	poor := env2.call(t, "POST", "/api/v5/make_randomMask", map[string]any{
		"cost": 100, "grantType": 1,
	})
	code, message := mustFail(t, poor)
	if code != 1 || !strings.Contains(message, "饰品材料不足") {
		t.Fatalf("poor = errcode %d %q", code, message)
	}
}

func TestMaskGiftInfoListsOfficialWindows(t *testing.T) {
	// testNow = 2026-09-01，只有第 4 档（2026-08-01~2026-11-01）在窗口内。
	env := newTestEnv(t, nil)
	data := mustData(t, env.call(t, "GET", "/api/v5/get_payMask_gift_info", nil))
	gifts, ok := data["giftList"].([]any)
	if !ok {
		t.Fatalf("giftList is %T, want array", data["giftList"])
	}
	if len(gifts) != 1 {
		t.Fatalf("giftList len = %d, want 1: %v", len(gifts), gifts)
	}
	entry, _ := gifts[0].(map[string]any)
	if got := intAt(entry, "id"); got != 4 {
		t.Fatalf("gift id = %d, want 4", got)
	}
	if got := intAt(entry, "state"); got != 1 {
		t.Fatalf("gift state = %d, want 1", got)
	}
}

func payMaskState(t *testing.T, info map[string]any, id int64) int64 {
	t.Helper()
	groups, ok := info["payMaskList"].([]any)
	if !ok {
		t.Fatalf("payMaskList is %T", info["payMaskList"])
	}
	for _, group := range groups {
		object, _ := group.(map[string]any)
		list, _ := object["list"].([]any)
		for _, raw := range list {
			entry, _ := raw.(map[string]any)
			if intAt(entry, "id") == id {
				return intAt(entry, "state")
			}
		}
	}
	t.Fatalf("payMaskList has no id %d: %v", id, info["payMaskList"])
	return 0
}

func TestMakeRandomMaskClampsClientCost(t *testing.T) {
	for _, cost := range []int64{0, 9999} {
		env := newTestEnv(t, nil)
		data := mustData(t, env.call(t, "POST", "/api/v5/make_randomMask", map[string]any{
			"cost": cost, "grantType": 1,
		}))
		if got := dataInt(t, data, "spNum"); got != 900 {
			t.Fatalf("cost=%d spNum = %d, want 900 (server clamps to 100)", cost, got)
		}
	}
}

func TestMakePayMaskClampsZeroOrOverBaseSPCost(t *testing.T) {
	for _, spCost := range []int64{0, 9999} {
		env := newTestEnv(t, nil)
		data := mustData(t, env.call(t, "POST", "/api/v5/make_payMask", map[string]any{
			"id": 1, "spCost": spCost, "grantType": 1, "currencyVersion": 3,
		}))
		if got := dataInt(t, data, "spNum"); got != 865 {
			t.Fatalf("spCost=%d spNum = %d, want 865 (config base 135)", spCost, got)
		}
		if got := dataInt(t, data, "payNum"); got != 79 {
			t.Fatalf("spCost=%d payNum = %d, want 79", spCost, got)
		}
	}
}
