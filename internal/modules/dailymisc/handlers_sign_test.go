package dailymisc

import (
	"fmt"
	"testing"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
	"aliveranme.io/ff-go-backend/internal/modules/wallet"
)

func seedYuanbao(t *testing.T, env *testEnv, amount int64) {
	t.Helper()
	_, err := env.ledger.Credit(t.Context(), wallet.Entry{
		IdempotencyKey: "test:seed:" + roleBucket(testUserID),
		AccountID:      testAccount,
		RoleID:         roleBucket(testUserID),
		Currency:       wallet.AccountCurrency,
		Amount:         amount,
		Reference:      "test seed",
	})
	if err != nil {
		t.Fatalf("seeding yuanbao: %v", err)
	}
}

func yuanbaoBalance(t *testing.T, env *testEnv) int64 {
	t.Helper()
	balance, err := env.ledger.Balance(t.Context(), testAccount, roleBucket(testUserID), wallet.AccountCurrency)
	if err != nil {
		t.Fatalf("reading yuanbao: %v", err)
	}
	return balance
}

func TestSignListShape(t *testing.T) {
	t.Parallel()
	env := newTestEnv(t, nil)
	data := mustData(t, env.call(t, "GET", "/api/v5/get_sign_list", nil))

	if got := data["beginDate"]; got != "20261209" {
		t.Fatalf("beginDate = %v, want 20261209", got)
	}
	if got := data["endDate"]; got != "20270126" {
		t.Fatalf("endDate = %v, want 20270126", got)
	}
	if got := dataInt(t, data, "seasonId"); got != 76 {
		t.Fatalf("seasonId = %d, want 76", got)
	}
	if got := dataInt(t, data, "historySignCount"); got != 0 {
		t.Fatalf("historySignCount = %d, want 0", got)
	}
	if got := dataInt(t, data, "prizeId"); got != 15 {
		t.Fatalf("prizeId = %d, want 15", got)
	}
	if got := dataInt(t, data, "yuanbao"); got != 20 {
		t.Fatalf("yuanbao = %d, want 20", got)
	}
	if got := data["createDate"]; got != "19700101" {
		t.Fatalf("createDate = %v", got)
	}
	if got := dataInt(t, data, "dataVer"); got <= 0 {
		t.Fatalf("dataVer = %d, want > 0", got)
	}
	if list, ok := data["signedList"].([]any); !ok || len(list) != 0 {
		t.Fatalf("signedList = %#v", data["signedList"])
	}
	if list, ok := data["prizeList"].([]any); !ok || len(list) != 0 {
		t.Fatalf("prizeList = %#v", data["prizeList"])
	}
}

func TestSignPrizeTodayAndIdempotentRetry(t *testing.T) {
	t.Parallel()
	env := newTestEnv(t, nil)

	data := mustData(t, env.call(t, "POST", "/api/v5/get_sign_prize", map[string]any{
		"trans_id": "tx-1", "date": "20261222", "item_id": "qiandao14",
	}))
	if got := dataInt(t, data, "yinpiao"); got != 0 {
		t.Fatalf("yinpiao = %d, want 0", got)
	}
	if got := dataInt(t, data, "yuanbao"); got != 0 {
		t.Fatalf("yuanbao = %d, want 0", got)
	}
	if got := dataInt(t, data, "daily_point"); got != 0 {
		t.Fatalf("daily_point = %d, want 0", got)
	}
	if got := dataInt(t, data, "dataVer"); got <= 0 {
		t.Fatalf("dataVer = %d, want > 0", got)
	}

	st := env.role(t)
	signState := loadState(st)
	if _, signed := signState.Sign.Signed["76:20261222"]; !signed {
		t.Fatalf("signed state = %#v", signState.Sign.Signed)
	}

	replay := mustData(t, env.call(t, "POST", "/api/v5/get_sign_prize", map[string]any{
		"trans_id": "tx-1", "date": "20261222", "item_id": "qiandao14",
	}))
	if got := dataInt(t, replay, "dataVer"); got <= 0 {
		t.Fatalf("replay dataVer = %d", got)
	}

	requireFail(t, env.call(t, "POST", "/api/v5/get_sign_prize", map[string]any{
		"trans_id": "tx-2", "date": "20261222", "item_id": "qiandao14",
	}), 3, "每天只能签到一次，20261222 已经签过到.")
}

func TestSignPrizeValidation(t *testing.T) {
	t.Parallel()
	env := newTestEnv(t, nil)

	requireFail(t, env.call(t, "POST", "/api/v5/get_sign_prize", map[string]any{
		"date": "20261222", "item_id": "qiandao14",
	}), 1, "invalid date or trans_id param")
	requireFail(t, env.call(t, "POST", "/api/v5/get_sign_prize", map[string]any{
		"trans_id": "tx", "date": "2026-12-22", "item_id": "qiandao14",
	}), 1, "invalid date or trans_id param")
	requireFail(t, env.call(t, "POST", "/api/v5/get_sign_prize", map[string]any{
		"trans_id": "tx", "date": "20261223", "item_id": "qiandao15",
	}), 4, "签到还未开始")
	requireFail(t, env.call(t, "POST", "/api/v5/get_sign_prize", map[string]any{
		"trans_id": "tx", "date": "20260101", "item_id": "qiandao15",
	}), 5, "不在签到周期以内,无法签到")
	requireFail(t, env.call(t, "POST", "/api/v5/get_sign_prize", map[string]any{
		"trans_id": "tx", "date": "20261222", "item_id": "qiandao15",
	}), 6, "当前签到奖励异常")
}

func TestSignPreviousCostsYuanbaoAndYinpiao(t *testing.T) {
	t.Parallel()
	doc := defaultRoleDoc()
	doc["_homeland"] = map[string]any{"on_land": map[string]any{"dpId": "dp1", "moved_at": int64(1796000000)}}
	env := newTestEnv(t, doc)
	seedYuanbao(t, env, 100)

	first := mustData(t, env.call(t, "POST", "/api/v5/get_sign_prize", map[string]any{
		"trans_id": "tx-prev", "date": "20261210", "item_id": "qiandao2y",
	}))
	if got := dataInt(t, first, "yuanbao"); got != 30 {
		t.Fatalf("yuanbao = %d, want 30", got)
	}
	if got := yuanbaoBalance(t, env); got != 110 {
		t.Fatalf("yuanbao balance = %d, want 110 (100 + 30 - 20)", got)
	}

	second := mustData(t, env.call(t, "POST", "/api/v5/get_sign_prize", map[string]any{
		"trans_id": "tx-home", "date": "20261211", "item_id": "qiandao1", "is_homeland": "1",
	}))
	if got := dataInt(t, second, "yinpiao"); got < signYinpiaoBase || got > signYinpiaoBase+signYinpiaoSpread {
		t.Fatalf("yinpiao = %d, want %d..%d", got, signYinpiaoBase, signYinpiaoBase+signYinpiaoSpread)
	}
	if got := env.role(t).Currency("yinpiao"); got != dataInt(t, second, "yinpiao") {
		t.Fatalf("role yinpiao = %d", got)
	}
}

func TestSignPreviousWithoutYuanbao(t *testing.T) {
	t.Parallel()
	env := newTestEnv(t, nil)
	requireFail(t, env.call(t, "POST", "/api/v5/get_sign_prize", map[string]any{
		"trans_id": "tx-prev", "date": "20261210", "item_id": "qiandao2y",
	}), 5, "补签需缴纳20元宝,请充值后再补签。")
	st := loadState(env.role(t))
	if len(st.Sign.Signed) != 0 {
		t.Fatalf("signed = %#v", st.Sign.Signed)
	}
}

func TestSignHistoryPrizeClaimAndIdempotency(t *testing.T) {
	t.Parallel()
	env := newTestEnv(t, nil)
	if err := env.module.roles.Update(t.Context(), testAccount, testUserID, func(role *roledata.Role) error {
		st := loadState(role)
		for day := range 15 {
			date := fmt.Sprintf("202612%02d", 9+day)
			st.Sign.Signed[signKey(76, date)] = signEntry{Season: 76, Date: date, Type: 1}
		}
		st.addSignExtraPrize(15, env.now.Unix())
		return saveState(role, st)
	}); err != nil {
		t.Fatalf("seeding sign state: %v", err)
	}

	list := mustData(t, env.call(t, "GET", "/api/v5/get_sign_list", nil))
	if got := dataInt(t, list, "historySignCount"); got != 15 {
		t.Fatalf("historySignCount = %d, want 15", got)
	}
	prizes, ok := list["prizeList"].([]any)
	if !ok || len(prizes) != 1 || toInt64Value(prizes[0]) != 15 {
		t.Fatalf("prizeList = %#v", list["prizeList"])
	}
	if got := dataInt(t, list, "prizeId"); got != 15 {
		t.Fatalf("prizeId = %d, want 15", got)
	}

	mustData(t, env.call(t, "POST", "/api/v5/get_sign_history_prize", map[string]any{
		"trans_id": "tx-prize", "prize_id": 15,
	}))
	mustData(t, env.call(t, "POST", "/api/v5/get_sign_history_prize", map[string]any{
		"trans_id": "tx-prize", "prize_id": 15,
	}))
	requireFail(t, env.call(t, "POST", "/api/v5/get_sign_history_prize", map[string]any{
		"trans_id": "tx-other", "prize_id": 15,
	}), 1, "你没有额外签到奖励记录")
	requireFail(t, env.call(t, "POST", "/api/v5/get_sign_history_prize", map[string]any{
		"prize_id": 15,
	}), 3, "invalid prizeid or transid")

	after := mustData(t, env.call(t, "GET", "/api/v5/get_sign_list", nil))
	if got := dataInt(t, after, "prizeId"); got != 30 {
		t.Fatalf("prizeId after claim = %d, want 30", got)
	}
	if list, ok := after["prizeList"].([]any); !ok || len(list) != 0 {
		t.Fatalf("prizeList after claim = %#v", after["prizeList"])
	}
}

func toInt64Value(value any) int64 {
	parsed, _ := toInt64(value)
	return parsed
}

func requireFail(t *testing.T, response map[string]any, code int64, message string) {
	t.Helper()
	if got := errcode(response); got != code {
		t.Fatalf("errcode = %v, want %d (response = %v)", response["errcode"], code, response)
	}
	if message != "" {
		if got, _ := response["errmsg"].(string); got != message {
			t.Fatalf("errmsg = %q, want %q", got, message)
		}
	}
}

func TestSignHomelandCreatedAfterSignDateGetsNoYinpiao(t *testing.T) {
	t.Parallel()
	doc := defaultRoleDoc()
	// 家园在 2026-12-20 才开通, 补签 2026-12-11 不应发银票。
	doc["_homeland"] = map[string]any{"create_time": int64(1797715200)}
	env := newTestEnv(t, doc)
	seedYuanbao(t, env, 100)
	out := mustData(t, env.call(t, "POST", "/api/v5/get_sign_prize", map[string]any{
		"trans_id": "tx-home-late", "date": "20261211", "item_id": "qiandao1", "is_homeland": "1",
	}))
	if got := dataInt(t, out, "yinpiao"); got != 0 {
		t.Fatalf("yinpiao = %d, want 0 when home created after sign date", got)
	}
}
