package payments

import (
	"crypto/rand"
	"math/big"
	"net/http"
)

// handleIOSOrderID 实现官方 ApplePayController2::getOrderId。
// 只在本地生成 20 位订单号并记录, 不产生实际扣款; 回执仍需外部验单。
func (m *Module) handleIOSOrderID(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.NotFound(w, r)
		return
	}
	orderID, err := newOrderID()
	if err != nil {
		writeJSON(w, map[string]any{"errcode": 1, "errmsg": "generate order id fail"})
		return
	}
	if err := m.record(r, "ios_order", orderID, map[string]any{
		"product_key": r.Header.Get("product_key"),
		"platform":    r.Header.Get("platform"),
	}); err != nil {
		m.log.ErrorContext(r.Context(), "payments: recording ios order", "error", err)
		writeJSON(w, map[string]any{"errcode": 1, "errmsg": "generate order id fail"})
		return
	}
	writeJSON(w, map[string]any{
		"errcode": 0,
		"data":    map[string]any{"order_id": orderID},
	})
}

func newOrderID() (string, error) {
	const digits = 20
	buf := make([]byte, digits)
	for i := range buf {
		n, err := rand.Int(rand.Reader, big.NewInt(10))
		if err != nil {
			return "", err
		}
		buf[i] = byte('0' + n.Int64())
	}
	if buf[0] == '0' {
		buf[0] = '1'
	}
	return string(buf), nil
}
