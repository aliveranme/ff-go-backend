package payments

import (
	"encoding/json"
	"io"
	"net/http"
	"regexp"
	"strings"
)

const (
	pathWxOrderInfo = "POST /api/service_android/get_wx_order_info"
	pathWxNotify    = "POST /api/service_android/weixin_notify"
	pathZfbOrder    = "POST /api/service_android/get_zfb_order_info"
	pathZfbNotify   = "POST /api/service_android/zhifubao_notify"
)

var orderIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

func (m *Module) handleWxOrderInfo(w http.ResponseWriter, r *http.Request) {
	body, err := decodeBody(r)
	if err != nil {
		writeJSON(w, map[string]any{"errcode": 1, "errmsg": "参数错误"})
		return
	}
	if text(body["key"]) == "" {
		writeJSON(w, map[string]any{"errcode": 1, "errmsg": "商品不存在"})
		return
	}
	// 没有微信商户号/签名证书, 不能生成可支付的 App 调起参数。
	writeJSON(w, map[string]any{"errcode": 1, "errmsg": "支付服务未配置"})
}

func (m *Module) handleWxNotify(w http.ResponseWriter, r *http.Request) {
	raw, _ := io.ReadAll(io.LimitReader(r.Body, maxBody+1))
	orderID := xmlField(string(raw), "out_trade_no")
	_ = m.record(r, "weixin_notify", orderID, map[string]any{"body": clip(string(raw))})
	// 没有本地订单与商户密钥, 无法验签/发货; 按官方失败应答。
	writeText(w, `<xml><return_code><![CDATA[FAIL]]></return_code><return_msg><![CDATA[order not found]]></return_msg></xml>`)
}

func (m *Module) handleZfbOrderInfo(w http.ResponseWriter, r *http.Request) {
	body, err := decodeBody(r)
	if err != nil {
		writeJSON(w, map[string]any{"errcode": 1, "errmsg": "参数错误"})
		return
	}
	if text(body["key"]) == "" {
		writeJSON(w, map[string]any{"errcode": 1, "errmsg": "商品不存在"})
		return
	}
	writeJSON(w, map[string]any{"errcode": 1, "errmsg": "支付服务未配置"})
}

func (m *Module) handleZfbNotify(w http.ResponseWriter, r *http.Request) {
	_ = r.ParseForm()
	orderID := strings.TrimSpace(r.PostFormValue("out_trade_no"))
	payload := map[string]any{}
	for key, values := range r.PostForm {
		if len(values) > 0 {
			payload[key] = values[0]
		}
	}
	if orderID == "" || !orderIDPattern.MatchString(orderID) {
		writeText(w, "failure")
		return
	}
	encoded, _ := json.Marshal(payload)
	_ = m.record(r, "zhifubao_notify", orderID, map[string]any{"body": clip(string(encoded))})
	writeText(w, "failure")
}

func xmlField(body, name string) string {
	open := "<" + name + ">"
	close := "</" + name + ">"
	start := strings.Index(body, open)
	if start < 0 {
		start = strings.Index(body, "<![CDATA[")
		// 简化: 兼容 <name><![CDATA[value]]></name>
		if start < 0 {
			return ""
		}
	}
	if start < 0 {
		return ""
	}
	rest := body[start+len(open):]
	if idx := strings.Index(rest, "<![CDATA["); idx == 0 {
		rest = rest[len("<![CDATA["):]
		if end := strings.Index(rest, "]]>"); end >= 0 {
			return strings.TrimSpace(rest[:end])
		}
	}
	if end := strings.Index(rest, close); end >= 0 {
		return strings.TrimSpace(rest[:end])
	}
	return ""
}
