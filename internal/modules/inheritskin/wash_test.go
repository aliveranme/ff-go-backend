package inheritskin

import (
	"testing"
	"time"

	"aliveranme.io/ff-go-backend/internal/modules/wallet"
)

func TestAttributeTimesInitial(t *testing.T) {
	env := newTestEnv(t)
	data := mustData(t, env.call(t, "POST", pathAttrTimes, nil))
	if intAt(data, "num") != 3 {
		t.Fatalf("num = %v, want 3", data["num"])
	}
	if intAt(data, "count") != 3 {
		t.Fatalf("count = %v, want 3", data["count"])
	}
	if intAt(data, "remove") != 300 {
		t.Fatalf("remove = %v, want 300", data["remove"])
	}
	if intAt(data, "cooltime") != 0 {
		t.Fatalf("cooltime = %v, want 0", data["cooltime"])
	}
	if point, _ := data["point"].(string); point != "yuanbao" {
		t.Fatalf("point = %v, want yuanbao", data["point"])
	}
	if intAt(data, "yuanbao") != testYuanbao {
		t.Fatalf("yuanbao = %v, want %d", data["yuanbao"], testYuanbao)
	}
}

func TestRemoveAttributePointLimits(t *testing.T) {
	env := newTestEnv(t)

	first := mustData(t, env.call(t, "POST", pathAttrRemove, nil))
	if intAt(first, "num") != 2 {
		t.Fatalf("num after first wash = %v, want 2", first["num"])
	}
	if intAt(first, "cooltime") != 43200 {
		t.Fatalf("cooltime = %v, want 43200", first["cooltime"])
	}
	if intAt(first, "yuanbao") != testYuanbao-300 {
		t.Fatalf("yuanbao = %v, want %d", first["yuanbao"], testYuanbao-300)
	}
	if got := env.yuanbao(t); got != testYuanbao-300 {
		t.Fatalf("ledger yuanbao = %d, want %d", got, testYuanbao-300)
	}

	mustData(t, env.call(t, "POST", pathAttrRemove, nil))
	last := mustData(t, env.call(t, "POST", pathAttrRemove, nil))
	if intAt(last, "num") != 0 {
		t.Fatalf("num after three washes = %v, want 0", last["num"])
	}

	// 次数用完: 官方先判元宝, 再判冷却; 余额够时报「冷却时间未到」且不扣钱。
	before := env.yuanbao(t)
	mustErr(t, env.call(t, "POST", pathAttrRemove, nil), 1, "冷却时间未到")
	if got := env.yuanbao(t); got != before {
		t.Fatalf("yuanbao changed to %d on refused wash, want %d", got, before)
	}

	// 每次洗点都把窗口再延长 12 小时: 三次之后共 36 小时才回到 3 次。
	env.clock.Advance(36 * time.Hour)
	reset := mustData(t, env.call(t, "POST", pathAttrTimes, nil))
	if intAt(reset, "num") != 3 {
		t.Fatalf("num after cooldown = %v, want 3", reset["num"])
	}
	if intAt(reset, "cooltime") != 0 {
		t.Fatalf("cooltime after cooldown = %v, want 0", reset["cooltime"])
	}
}

func TestRemoveAttributePointInsufficientYuanbao(t *testing.T) {
	env := newTestEnv(t)
	if _, err := env.ledger.Debit(t.Context(), wallet.Entry{
		IdempotencyKey: "drain-yuanbao",
		AccountID:      testAccount,
		RoleID:         roleBucket(testUserID),
		Currency:       wallet.AccountCurrency,
		Amount:         testYuanbao - 100,
		Reference:      "test-drain",
	}); err != nil {
		t.Fatalf("draining yuanbao: %v", err)
	}
	mustErr(t, env.call(t, "POST", pathAttrRemove, nil), 1, "元宝不足")
	if got := env.yuanbao(t); got != 100 {
		t.Fatalf("yuanbao = %d, want 100", got)
	}
	times := mustData(t, env.call(t, "POST", pathAttrTimes, nil))
	if intAt(times, "num") != 3 {
		t.Fatalf("num = %v, want 3", times["num"])
	}
}

func TestUploadWashAttributeRecord(t *testing.T) {
	env := newTestEnv(t)

	record := map[string]any{
		"method":     []any{1, 2},
		"beforeAttr": map[string]any{"str": 100},
		"afterAttr":  map[string]any{"str": 30},
		"basePoint":  100,
		"skillLv":    3,
	}
	data := mustData(t, env.call(t, "POST", pathWashRecord, map[string]any{"record": record}))
	if intAt(data, "count") != 1 {
		t.Fatalf("count = %v, want 1", data["count"])
	}

	// 第二份记录只追加。
	mustData(t, env.call(t, "POST", pathWashRecord, map[string]any{"record": map[string]any{"skillLv": 4}}))
	records, err := env.store.washRecords(t.Context(), testAccount, testUserID, 10)
	if err != nil {
		t.Fatalf("washRecords() error = %v", err)
	}
	if len(records) != 2 {
		t.Fatalf("wash records = %d, want 2", len(records))
	}

	// 缺 record: 官方 fail("参数有误！")。
	mustErr(t, env.call(t, "POST", pathWashRecord, map[string]any{}), 1, "参数有误")
}
