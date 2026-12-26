package integration_test

import (
	"net/http"
	"strconv"
	"testing"
	"time"
)

func TestSinglePlayerIdentityRechargeCatalogAndViewingPrivilege(t *testing.T) {
	h := newHarness(t)
	h.cfg.SinglePlayer = true
	h.cfg.Payment.Mode = "short"
	h.restart()

	catalog := dataMap(t, h.call(http.MethodGet, "/api/v5/get_applestore_list", nil))
	products, ok := catalog["list"].([]any)
	if !ok || len(products) != 4 {
		t.Fatalf("yuanbao recharge catalog = %v, want only 4 yuanbao products", catalog["list"])
	}
	for _, raw := range products {
		product := raw.(map[string]any)
		id := num(product["id"])
		if id == 5 || id == 124 || id == 102 {
			t.Fatalf("identity product %v leaked into yuanbao recharge list", id)
		}
	}

	desc := dataMap(t, h.call(http.MethodGet, "/api/v5/get_jhms_desc", nil))
	if desc["canBuy"] != true || desc["message"] != "" {
		t.Fatalf("single-player jhms desc must allow panel purchase: %v", desc)
	}
	before := time.Now().Unix()
	response := h.call(http.MethodPost, "/api/v5/check_pay_sign", map[string]any{
		"key": "com.mkjump.fzjha.product102",
	})
	data := dataMap(t, response)
	if data["mock_unlock"] != true {
		t.Fatalf("viewing privilege short-circuit = %v", data)
	}

	for _, key := range []string{"com.mkjump.mud.product5", "com.mkjump.mud.product124"} {
		perk := dataMap(t, h.call(http.MethodPost, "/api/v5/check_pay_sign", map[string]any{"key": key}))
		if perk["mock_unlock"] != true {
			t.Fatalf("identity purchase %s = %v", key, perk)
		}
	}

	viewing := dataMap(t, h.call(http.MethodGet, "/api/v5/get_viewing_hall", nil))
	expired := int64(num(viewing["privilege_expired_time"]))
	if expired < before+13*86400 || expired > before+15*86400 {
		t.Fatalf("viewing privilege expiry = %v, want about 14 days", expired)
	}
	login := dataMap(t, h.call(http.MethodPost, "/api/v5/get_game_user_info_2", nil))
	rolePayload, _ := login["role"].(map[string]any)
	if yueka := int64(num(rolePayload["yueka"])); yueka < before+29*86400 {
		t.Fatalf("login yueka expiry = %v, want active", rolePayload["yueka"])
	}
	if yashi := int64(num(rolePayload["yashi"])); yashi < before+29*86400 {
		t.Fatalf("login yashi expiry = %v, want active", rolePayload["yashi"])
	}
	if got := int64(num(rolePayload["privilege_expired_time"])); got != expired {
		t.Fatalf("login viewing expiry = %v, want %v", got, expired)
	}
	if got := num(rolePayload["privilege_remaining_watches"]); got != 8 {
		t.Fatalf("login viewing remaining = %v, want 8", got)
	}

	// 包月分身符: 元宝商城购买后货架显示剩余时间，登录响应同步到期时间。
	for i := 0; i < 2; i++ {
		dataMap(t, h.call(http.MethodPost, "/api/v5/check_pay_sign", map[string]any{
			"key": "com.mkjump.fzjha.product4", "order_id": "int-product4-" + strconv.Itoa(i),
		}))
	}
	bought := dataMap(t, h.call(http.MethodPost, "/api/v5/buy_goods_3/byfenshenfu", map[string]any{
		"quantity":        1,
		"client_trans_id": "int-month-clone",
	}))
	cloneExpiry := int64(num(bought["expired_time"]))
	if cloneExpiry < before+29*86400 {
		t.Fatalf("byfenshenfu expired_time = %v, want active 30 days", bought["expired_time"])
	}
	login = dataMap(t, h.call(http.MethodPost, "/api/v5/get_game_user_info_2", nil))
	rolePayload = login["role"].(map[string]any)
	if got := int64(num(rolePayload["baoyuefengshenfu"])); got != cloneExpiry {
		t.Fatalf("login baoyuefengshenfu = %v, want %v", got, cloneExpiry)
	}
	shelf := dataMap(t, h.call(http.MethodGet, "/api/v5/get_store_list_4", nil))
	if got := shelfExpired(t, shelf, "byfenshenfu"); got != cloneExpiry {
		t.Fatalf("shelf byfenshenfu expired_time = %v, want %v", got, cloneExpiry)
	}
	if got := num(viewing["privilege_remaining_watches"]); got != 8 {
		t.Fatalf("viewing remaining watches = %v, want 8", got)
	}

	store := dataMap(t, h.call(http.MethodGet, "/api/v5/get_store_list_4", nil))
	if got := int64(num(store["privilege_expired_time"])); got != expired {
		t.Fatalf("store privilege_expired_time = %v, want %v", got, expired)
	}
	if got := num(store["privilege_remaining_watches"]); got != 8 {
		t.Fatalf("store privilege_remaining_watches = %v, want 8", got)
	}

	// 客户端随后上传旧存档（不带 _misc），服务端必须保住观影堂权威状态。
	stale := []byte(`[{"userid":` + strconv.FormatInt(h.userID, 10) + `,"name":"Stale","_misc":{"viewing":{}}}]`)
	uploaded := h.callPlain(http.MethodPost, "/api/v5/upload_user_file_3/3/3", stale, h.accountID, h.userID)
	if got := num(uploaded["errcode"]); got != 0 {
		t.Fatalf("upload without _misc = %v", uploaded)
	}
	viewing = dataMap(t, h.call(http.MethodGet, "/api/v5/get_viewing_hall", nil))
	if got := int64(num(viewing["privilege_expired_time"])); got != expired {
		t.Fatalf("upload cleared viewing privilege: got %v want %v", got, expired)
	}
	store = dataMap(t, h.call(http.MethodGet, "/api/v5/get_store_list_4", nil))
	if got := int64(num(store["privilege_expired_time"])); got != expired {
		t.Fatalf("upload cleared store viewing privilege: got %v want %v", got, expired)
	}
}

func shelfExpired(t *testing.T, shelf map[string]any, itemID string) int64 {
	t.Helper()
	classes, _ := shelf["list"].([]any)
	for _, rawClass := range classes {
		class, _ := rawClass.(map[string]any)
		items, _ := class["items"].([]any)
		for _, rawItem := range items {
			item, _ := rawItem.(map[string]any)
			if item["itemId"] == itemID {
				return int64(num(item["expired_time"]))
			}
		}
	}
	t.Fatalf("shelf missing %s", itemID)
	return 0
}
