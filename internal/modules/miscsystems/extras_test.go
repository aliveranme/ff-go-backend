package miscsystems

import (
	"strings"
	"testing"
	"time"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
)

func TestPayMaskGiftReceiveEnforcesInterval(t *testing.T) {
	env := newTestEnv(t, nil)
	mustData(t, env.call(t, "POST", "/api/v5/make_payMask", map[string]any{
		"id": 4, "spCost": 140, "grantType": 1,
	}))
	claimed := mustData(t, env.call(t, "POST", "/api/v5/receive_payMask_gift", map[string]any{
		"id": 4, "dataVer": 1, "currencyVersion": 3,
	}))
	rewards, ok := claimed["rewards"].([]any)
	if !ok || len(rewards) == 0 {
		t.Fatalf("rewards = %v", claimed["rewards"])
	}
	again := env.call(t, "POST", "/api/v5/receive_payMask_gift", map[string]any{
		"id": 4, "dataVer": 1, "currencyVersion": 3,
	})
	if code, message := mustFail(t, again); code != 1 || !strings.Contains(message, "未到领取时间") {
		t.Fatalf("again = %d %q", code, message)
	}
}

func TestGuanzhiZhengjiAndDailyFenlu(t *testing.T) {
	env := newTestEnv(t, nil)
	upload := mustData(t, env.call(t, "POST", "/api/v5/upload_zhengji", map[string]any{
		"zhengji": 200, "guanzhi": 1,
	}))
	if got := dataInt(t, upload, "zhengji"); got != 200 {
		t.Fatalf("zhengji = %d, want 200", got)
	}
	current := mustData(t, env.call(t, "GET", "/api/v5/get_user_guanzhi", nil))
	if got := dataInt(t, current, "guanzhi"); got != 1 {
		t.Fatalf("guanzhi = %d, want 1", got)
	}
	first := mustData(t, env.call(t, "GET", "/api/v5/get_guanzhi_fenlu", nil))
	if got := dataInt(t, first, "meiyu"); got != 2 {
		t.Fatalf("meiyu = %d, want 2", got)
	}
	second := mustData(t, env.call(t, "GET", "/api/v5/get_guanzhi_fenlu", nil))
	if got := dataInt(t, second, "meiyu"); got != 0 {
		t.Fatalf("second meiyu = %d, want 0", got)
	}
	mustData(t, env.call(t, "GET", "/api/v5/delete_my_guanzhi", nil))
	after := mustData(t, env.call(t, "GET", "/api/v5/get_user_guanzhi", nil))
	if got := dataInt(t, after, "guanzhi"); got != 0 {
		t.Fatalf("guanzhi after delete = %d, want 0", got)
	}
}

func TestYouxiaUpgradeFlow(t *testing.T) {
	doc := defaultRoleDoc()
	doc["dmartial"] = 4000
	doc["amartial"] = 6000
	doc["bmartial"] = 600
	env := newTestEnv(t, doc)

	condition := mustData(t, env.call(t, "POST", "/api/v5/get_youxia_upgradeCondition", map[string]any{
		"familyId": "youxia", "currencyVersion": 3,
	}))
	if got := dataInt(t, condition, "id"); got != 100 {
		t.Fatalf("first id = %d, want 100", got)
	}
	upgraded := mustData(t, env.call(t, "POST", "/api/v5/youxia_upgrade_condition", map[string]any{
		"familyId": "youxia", "currencyVersion": 3,
	}))
	if got := dataInt(t, upgraded, "id"); got != 100 {
		t.Fatalf("upgrade id = %d, want 100", got)
	}
	if got := env.currency(t, "dmartial"); got != 3904 {
		t.Fatalf("dmartial = %d, want 3904", got)
	}
	second := mustData(t, env.call(t, "POST", "/api/v5/youxia_upgrade_condition", map[string]any{
		"familyId": "youxia", "currencyVersion": 3,
	}))
	if got := dataInt(t, second, "id"); got != 101 {
		t.Fatalf("second id = %d, want 101", got)
	}
	exhausted := env.call(t, "POST", "/api/v5/youxia_upgrade_condition", map[string]any{
		"familyId": "youxia", "currencyVersion": 3,
	})
	if code, message := mustFail(t, exhausted); code != 1 || !strings.Contains(message, "全部技巧") {
		t.Fatalf("exhausted = %d %q", code, message)
	}
	mustData(t, env.call(t, "POST", "/api/v5/delete_youxia_upgradeCondition", map[string]any{
		"currencyVersion": 4,
	}))
	empty := env.call(t, "POST", "/api/v5/delete_youxia_upgradeCondition", map[string]any{
		"currencyVersion": 4,
	})
	if code, _ := mustFail(t, empty); code != 2 {
		t.Fatalf("empty delete errcode = %d, want 2", code)
	}
}

func TestConfigTimesAndYashi(t *testing.T) {
	env := newTestEnv(t, nil)
	env.mutateRole(t, func(role *roledata.Role) error {
		role.Doc[miscKey] = map[string]any{
			"configTimes": map[string]any{"JingMaiChongZhu": 1},
		}
		role.Doc["_shop"] = map[string]any{
			"privilege": map[string]any{
				"yashi_expired_time": env.now.Add(48 * time.Hour).Unix(),
			},
		}
		return nil
	})
	times := mustData(t, env.call(t, "POST", "/api/v5/get_config_times", map[string]any{
		"com_config": "JingMaiChongZhu",
	}))
	if got := dataInt(t, times, "num"); got != 1 {
		t.Fatalf("num = %d, want 1", got)
	}
	if got := dataInt(t, times, "remove"); got != 500 {
		t.Fatalf("remove = %d, want 500", got)
	}
	yashi := mustData(t, env.call(t, "GET", "/api/v5/check_has_yashi", nil))
	if got := dataInt(t, yashi, "yashi"); got != env.now.Add(48*time.Hour).Unix() {
		t.Fatalf("yashi = %d", got)
	}
}

func TestRandomUserDataFallsBackToNPC(t *testing.T) {
	env := newTestEnv(t, nil)
	data := mustData(t, env.call(t, "GET", "/api/v5/get_random_userdata", nil))
	if name, _ := data["name"].(string); name == "" {
		t.Fatalf("name is empty: %v", data)
	}
	if id, _ := data["id"].(string); id == "" {
		t.Fatalf("id is empty: %v", data)
	}
	sex, _ := data["sex"].(string)
	if sex != "男" && sex != "女" {
		t.Fatalf("sex = %q", sex)
	}
}

func TestCouponAndMingbiCaps(t *testing.T) {
	env := newTestEnv(t, nil)
	first := mustData(t, env.call(t, "POST", "/api/v5/get_discount_coupon", map[string]any{"couponA": 3}))
	if got := dataInt(t, first, "success"); got != 0 {
		t.Fatalf("first coupon success = %d, want 0", got)
	}
	second := mustData(t, env.call(t, "POST", "/api/v5/get_discount_coupon", map[string]any{"couponA": 3}))
	if got := dataInt(t, second, "success"); got != 1 {
		t.Fatalf("second coupon success = %d, want 1", got)
	}

	small := mustData(t, env.call(t, "POST", "/api/v5/add_user_mingbi", map[string]any{
		"number": 1, "type": 1, "isNeed": 0,
	}))
	if got := dataInt(t, small, "number"); got != 1 {
		t.Fatalf("mingbi number = %d, want 1", got)
	}
	big := mustData(t, env.call(t, "POST", "/api/v5/add_user_mingbi", map[string]any{
		"number": 5000, "type": 1, "isNeed": 0,
	}))
	if got := dataInt(t, big, "number"); got != 1679 {
		t.Fatalf("capped number = %d, want 1679", got)
	}
	if got := dataInt(t, big, "mingbi"); got != 1680 {
		t.Fatalf("used = %d, want 1680", got)
	}
}

func TestAnniversaryAndMartialAwardIdempotency(t *testing.T) {
	env := newTestEnv(t, nil)
	first := mustData(t, env.call(t, "POST", "/api/v5/add_zhounian_jifen", map[string]any{
		"addType": "sign", "number": 60,
	}))
	if got := dataInt(t, first, "number"); got != 60 {
		t.Fatalf("first points = %d, want 60", got)
	}
	second := mustData(t, env.call(t, "POST", "/api/v5/add_zhounian_jifen", map[string]any{
		"addType": "sign", "number": 60,
	}))
	if got := dataInt(t, second, "number"); got != 40 {
		t.Fatalf("second points = %d, want 40", got)
	}

	award := mustData(t, env.call(t, "POST", "/api/v5/martial_upgrade_add_currency", map[string]any{
		"type": 1, "currencyVersion": 3,
	}))
	rewards, ok := award["reward"].([]any)
	if !ok || len(rewards) != 1 {
		t.Fatalf("reward = %v", award["reward"])
	}
	again := env.call(t, "POST", "/api/v5/martial_upgrade_add_currency", map[string]any{
		"type": 1, "currencyVersion": 3,
	})
	if code, message := mustFail(t, again); code != 1 || !strings.Contains(message, "已领取") {
		t.Fatalf("martial again = %d %q", code, message)
	}
}

func TestFondDreamAndFailedSignFallbacks(t *testing.T) {
	env := newTestEnv(t, nil)
	if code, _ := mustFail(t, env.call(t, "GET", "/api/v5/get_fond_dream_role", nil)); code != 2 {
		t.Fatalf("fond dream errcode = %d, want 2", code)
	}
	if code, _ := mustFail(t, env.call(t, "POST", "/api/v5/settle_overdue_fond_dream", nil)); code != 2 {
		t.Fatalf("settle overdue errcode = %d, want 2", code)
	}
	if code, _ := mustFail(t, env.call(t, "POST", "/api/v5/check_failed_history_sign", nil)); code != 4 {
		t.Fatalf("failed sign errcode = %d, want 4", code)
	}
	mustData(t, env.call(t, "POST", "/api/v5/check_failed_history_sign", map[string]any{"trans_id": "t1"}))
}

func TestShopExchangeAnniversaryGoods(t *testing.T) {
	doc := defaultRoleDoc()
	doc["zhounianqin_jf"] = 500
	env := newTestEnv(t, doc)
	good := env.service.content.ShopGoods[0]

	data := mustData(t, env.call(t, "POST", "/api/v5/shop_exchange_goods", map[string]any{
		"shop_id": "zhounianqin_jf", "itemId": good.ItemID, "number": 2,
		"client_trans_id": "tx-1", "currencyVersion": 3,
	}))
	if got := dataInt(t, data, "romove_point"); got != 200 {
		t.Fatalf("romove_point = %d, want 200", got)
	}
	if got := dataInt(t, data, "total_points"); got != 300 {
		t.Fatalf("total_points = %d, want 300", got)
	}
	if got := env.role(t).ItemCount(good.ItemID); got != 2 {
		t.Fatalf("item count = %d, want 2", got)
	}
}
