package social

import (
	"strconv"
	"testing"

	"aliveranme.io/ff-go-backend/internal/modules/wallet"
)

// walletBalance 读某个币种在当前角色下的余额。
func (e *testEnv) walletBalance(t *testing.T, currency string) int64 {
	t.Helper()
	balance, err := e.ledger.Balance(t.Context(), testAccount, strconv.FormatInt(testUserID, 10), currency)
	if err != nil {
		t.Fatalf("reading %s balance: %v", currency, err)
	}
	return balance
}

// drainWallet 把某个币种扣光 (构造"资源不足"场景)。
func (e *testEnv) drainWallet(t *testing.T, currency string) {
	t.Helper()
	balance := e.walletBalance(t, currency)
	if balance == 0 {
		return
	}
	if _, err := e.ledger.Debit(t.Context(), wallet.Entry{
		IdempotencyKey: "drain-" + currency + "-" + strconv.FormatInt(balance, 10),
		AccountID:      testAccount,
		RoleID:         strconv.FormatInt(testUserID, 10),
		Currency:       currency,
		Amount:         balance,
		Reference:      "test drain",
	}); err != nil {
		t.Fatalf("draining %s: %v", currency, err)
	}
}
