package festival

import "testing"

func TestVoucherLegacySharesLedgerWithVoucher2(t *testing.T) {
	env := newTestEnv(t, nil)
	env.module.Service().SetVoucherCatalog(map[string]VoucherReward{
		"SHARED-1": {Yuanbao: 88},
		"SHARED-2": {Yuanbao: 88},
	})

	legacy := mustData(t, env.call(t, "GET", "/api/v5/get_voucher_prize?voucher=SHARED-1", nil))
	if got := dataInt(t, legacy, "yuanbao"); got != 88 {
		t.Fatalf("legacy voucher yuanbao = %d, want 88", got)
	}
	// 两个入口共用 _festivalState.voucher 使用账。
	mustFail(t, env.call(t, "POST", "/api/v5/get_voucher_prize_2",
		map[string]any{"voucher": "SHARED-1"}))

	next := mustData(t, env.call(t, "POST", "/api/v5/get_voucher_prize",
		map[string]any{"voucher": "SHARED-2"}))
	if got := dataInt(t, next, "yuanbao"); got != 88 {
		t.Fatalf("second voucher yuanbao = %d, want 88", got)
	}
	mustFail(t, env.call(t, "POST", "/api/v5/get_voucher_prize_2",
		map[string]any{"voucher": "SHARED-2"}))

	st := env.state(t)
	if len(st.Voucher) != 2 {
		t.Fatalf("voucher ledger = %v, want 2 used codes", st.Voucher)
	}
	if got := env.currency(t, "yuanbao"); got != 176 {
		t.Fatalf("yuanbao balance = %d, want 176 (2 × 88)", got)
	}
}

func TestCleanVoucherRoutesResetLedger(t *testing.T) {
	env := newTestEnv(t, nil)
	env.module.Service().SetVoucherCatalog(map[string]VoucherReward{
		"RESET-1": {Yuanbao: 88},
	})

	mustData(t, env.call(t, "POST", "/api/v5/get_voucher_prize_2",
		map[string]any{"voucher": "RESET-1"}))
	mustFail(t, env.call(t, "POST", "/api/v5/get_voucher_prize_2",
		map[string]any{"voucher": "RESET-1"}))

	if code := errcode(env.call(t, "GET", "/api/v5/clean_voucher_record", nil)); code != 0 {
		t.Fatalf("clean_voucher_record errcode = %d", code)
	}
	if st := env.state(t); len(st.Voucher) != 0 {
		t.Fatalf("voucher ledger = %v, want cleared", st.Voucher)
	}
	mustData(t, env.call(t, "POST", "/api/v5/get_voucher_prize_2",
		map[string]any{"voucher": "RESET-1"}))

	// 第二个清理入口是 POST 兼容别名, 同样只清使用账, 不回收已发的元宝。
	if code := errcode(env.call(t, "POST", "/api/v5/clean_voucher_record_2", nil)); code != 0 {
		t.Fatalf("clean_voucher_record_2 errcode = %d", code)
	}
	if got := env.currency(t, "yuanbao"); got != 176 {
		t.Fatalf("yuanbao balance = %d, want 176 after cleanup", got)
	}
	mustData(t, env.call(t, "GET", "/api/v5/get_voucher_prize?voucher=RESET-1", nil))
}

func TestCleanVoucherGatedInProduction(t *testing.T) {
	env := newTestEnvWith(t, nil, WithProduction(true))

	for _, call := range []struct {
		method string
		path   string
	}{
		{"GET", "/api/v5/clean_voucher_record"},
		{"POST", "/api/v5/clean_voucher_record_2"},
	} {
		if status, _ := env.status(t, testAccount, call.method, call.path, nil); status != 404 {
			t.Fatalf("%s %s status = %d, want 404 for production account", call.method, call.path, status)
		}
	}

	const testUUID = "acct-festival-fzjhtest"
	env.seedAs(t, testUUID, defaultRoleDoc())
	if status, _ := env.status(t, testUUID, "GET", "/api/v5/clean_voucher_record", nil); status != 200 {
		t.Fatalf("fzjhtest clean status = %d, want 200", status)
	}
	if code := errcode(env.callAs(t, testUUID, "POST", "/api/v5/clean_voucher_record_2", nil)); code != 0 {
		t.Fatalf("fzjhtest clean errcode = %d", code)
	}
}

func TestVoucherRejectsEmptyCode(t *testing.T) {
	env := newTestEnv(t, nil)
	mustFail(t, env.call(t, "GET", "/api/v5/get_voucher_prize", nil))
	mustFail(t, env.call(t, "POST", "/api/v5/get_voucher_prize", nil))
}
