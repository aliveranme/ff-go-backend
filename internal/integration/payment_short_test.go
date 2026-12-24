package integration_test

import (
	"net/http"
	"testing"

	"aliveranme.io/ff-go-backend/internal/modules/wallet"
)

func TestPaymentShortCircuitGrantsBusinessState(t *testing.T) {
	h := newHarness(t)
	h.cfg.SinglePlayer = true
	h.cfg.HTTPAddr = "127.0.0.1:0"
	h.cfg.Payment.Mode = "short"
	h.restart()
	balance := func() int64 {
		t.Helper()
		amount, err := h.app.Wallet().Balance(t.Context(), h.accountID, "", wallet.AccountCurrency)
		if err != nil {
			t.Fatal(err)
		}
		return amount
	}
	before := balance()

	response := h.call(http.MethodPost, "/api/v5/check_pay_sign", map[string]any{
		"key":         "com.mkjump.fzjha.product1",
		"order_id":    "short-circuit-1",
		"activity_id": "dailyPay1",
	})
	if code := num(response["errcode"]); code != 0 {
		t.Fatalf("check_pay_sign = %v", response)
	}
	data := dataMap(t, response)
	if data["mock_unlock"] != true || data["activity_id"] != "dailyPay1" {
		t.Fatalf("short-circuit data = %v", data)
	}
	if got := balance(); got != before+100 {
		t.Fatalf("balance = %d, want %d", got, before+100)
	}

	// The same order id must not grant twice.
	h.call(http.MethodPost, "/api/v5/check_pay_sign", map[string]any{
		"key":      "com.mkjump.fzjha.product1",
		"order_id": "short-circuit-1",
	})
	if got := balance(); got != before+100 {
		t.Fatalf("replayed balance = %d, want %d", got, before+100)
	}

	// A privilege product must write the thirty-day expiry used by the store.
	h.call(http.MethodPost, "/api/v5/check_pay_sign", map[string]any{
		"key":      "com.mkjump.fzjha.product5",
		"order_id": "short-circuit-month",
	})
	store := dataMap(t, h.call(http.MethodGet, "/api/v5/get_store_list_3", nil))
	if num(store["yueka_expired_time"]) == 0 {
		t.Fatalf("monthly privilege was not written: %v", store)
	}

	// Unknown keys fail instead of pretending success.
	unknown := h.call(http.MethodPost, "/api/v5/check_pay_sign", map[string]any{
		"key": "not-a-product",
	})
	if code := num(unknown["errcode"]); code == 0 {
		t.Fatalf("unknown product succeeded: %v", unknown)
	}

	// Both products contribute to the recharge ledger (6 + 30 points).
	benefits := dataMap(t, h.call(http.MethodGet, "/api/v5/get_recharge_benefits_info", nil))
	if got := num(benefits["totalRecharge"]); got != 36 {
		t.Fatalf("totalRecharge = %v, want 36", got)
	}
	plan := dataMap(t, h.call(http.MethodGet, "/api/v5/get_spend_plan_gift_list/dailyPay1", nil))
	if got := num(plan["shopping_money"]); got != 36 {
		t.Fatalf("daily-pay shopping_money = %v, want 36", got)
	}
}
