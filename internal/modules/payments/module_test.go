package payments

import (
	"database/sql"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"aliveranme.io/ff-go-backend/internal/modules/mailbox"
	"aliveranme.io/ff-go-backend/internal/platform/database"
)

func newTestModule(t *testing.T) (*Module, *sql.DB, *httptest.Server) {
	t.Helper()
	db, err := database.Open(filepath.Join(t.TempDir(), "payments.db"))
	if err != nil {
		t.Fatalf("database.Open() error = %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	mod := New(db, nil, WithTestKey("test-key"))
	if err := database.Migrate(t.Context(), db, database.Source{Name: mod.Name(), FS: mod.Migrations()}); err != nil {
		t.Fatalf("database.Migrate() error = %v", err)
	}
	mux := http.NewServeMux()
	mod.Register(mux)
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	return mod, db, server
}

func post(t *testing.T, server *httptest.Server, path, body string) map[string]any {
	t.Helper()
	resp, err := server.Client().Post(server.URL+path, "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatalf("POST %s: %v", path, err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("reading %s: %v", path, err)
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("decoding %q: %v", raw, err)
	}
	return out
}

func TestIOSOrderID(t *testing.T) {
	_, db, server := newTestModule(t)
	resp := post(t, server, "/api/service_ios/get_order_id", `{}`)
	if intOf(resp["errcode"]) != 0 {
		t.Fatalf("get_order_id = %v", resp)
	}
	data, _ := resp["data"].(map[string]any)
	orderID, _ := data["order_id"].(string)
	if len(orderID) != 20 {
		t.Fatalf("order_id = %q, want 20 digits", orderID)
	}
	for _, r := range orderID {
		if r < '0' || r > '9' {
			t.Fatalf("order_id = %q, want digits", orderID)
		}
	}
	var count int
	if err := db.QueryRow("SELECT count(*) FROM payment_events WHERE kind='ios_order'").Scan(&count); err != nil {
		t.Fatalf("counting ios_order: %v", err)
	}
	if count != 1 {
		t.Fatalf("ios_order rows = %d", count)
	}
}

func TestApplePayRequiresConfiguredKey(t *testing.T) {
	_, _, server := newTestModule(t)
	body := `{"transaction_id":"t1","receipt_data":"r1","order_id":"o1"}`
	resp := post(t, server, "/api/service_ios/apple_pay", body)
	if intOf(resp["errcode"]) != 1 {
		t.Fatalf("apple_pay without key = %v", resp)
	}
}

func TestApplePayWithTestKeyRecordsOnly(t *testing.T) {
	_, db, server := newTestModule(t)
	body := `{"transaction_id":"t1","receipt_data":"r1","order_id":"o1","test_key":"test-key"}`
	resp := post(t, server, "/api/service_ios/apple_pay", body)
	if intOf(resp["errcode"]) != 0 {
		t.Fatalf("apple_pay = %v", resp)
	}
	var count int
	if err := db.QueryRow(`SELECT COUNT(*) FROM payment_events WHERE kind = 'apple_pay' AND order_id = 'o1'`).Scan(&count); err != nil {
		t.Fatalf("query apple_pay: %v", err)
	}
	if count != 1 {
		t.Fatalf("apple_pay rows = %d, want 1", count)
	}

	bad := `{"transaction_id":"t1","receipt_data":"r1","order_id":"o1","test_key":"wrong"}`
	if resp := post(t, server, "/api/service_ios/apple_pay", bad); intOf(resp["errcode"]) == 0 {
		t.Fatalf("wrong test key accepted: %v", resp)
	}
}

func TestUpdateOrderAndUploads(t *testing.T) {
	_, db, server := newTestModule(t)
	if resp := post(t, server, "/api/service_ios/update_order_state", `{"order_id":"o1","state":3}`); intOf(resp["errcode"]) != 0 {
		t.Fatalf("update_order_state = %v", resp)
	}
	if resp := post(t, server, "/api/service/update_order_state", `{"cancel_flag":1}`); intOf(resp["errcode"]) != 0 {
		t.Fatalf("cancel order = %v", resp)
	}
	if resp := post(t, server, "/api/service_ios/upload_receipt", `{"order_id":"o1","receipt_data":"r1"}`); intOf(resp["errcode"]) != 0 {
		t.Fatalf("upload_receipt = %v", resp)
	}
	if resp := post(t, server, "/api/service_ios/upload_pay_log", `{"order_id":"o1","log":"x"}`); intOf(resp["errcode"]) != 0 {
		t.Fatalf("upload_pay_log = %v", resp)
	}
	for _, kind := range []string{"update_order_state", "cancel_order", "upload_receipt", "upload_pay_log"} {
		var count int
		if err := db.QueryRow(`SELECT COUNT(*) FROM payment_events WHERE kind = ?`, kind).Scan(&count); err != nil {
			t.Fatalf("query %s: %v", kind, err)
		}
		if count != 1 {
			t.Fatalf("%s rows = %d, want 1", kind, count)
		}
	}
}

func TestWarningReceiptGate(t *testing.T) {
	mod, _, server := newTestModule(t)
	mod.production = true
	resp, err := server.Client().Post(server.URL+"/api/v5/test_warning_receipt", "application/json", strings.NewReader(`{}`))
	if err != nil {
		t.Fatalf("POST warning receipt: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", resp.StatusCode)
	}

	req, _ := http.NewRequest("POST", server.URL+"/api/v5/test_warning_receipt", strings.NewReader(`{}`))
	req.Header.Set("uuid", "acct-fzjhtest")
	resp, err = server.Client().Do(req)
	if err != nil {
		t.Fatalf("POST warning receipt with uuid: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status with fzjhtest = %d, want 200", resp.StatusCode)
	}
}

func TestMessageCallbacks(t *testing.T) {
	_, _, server := newTestModule(t)

	assertText := func(method, path, body, want string) {
		t.Helper()
		req, err := http.NewRequest(method, server.URL+path, strings.NewReader(body))
		if err != nil {
			t.Fatalf("building request: %v", err)
		}
		resp, err := server.Client().Do(req)
		if err != nil {
			t.Fatalf("%s %s: %v", method, path, err)
		}
		defer func() { _ = resp.Body.Close() }()
		raw, _ := io.ReadAll(resp.Body)
		if got := strings.TrimSpace(string(raw)); got != want {
			t.Fatalf("%s = %q, want %q", path, got, want)
		}
	}

	assertText("GET", "/api/service/check_not_finished_message", "", "ok 0")
	assertText("POST", "/api/service/check_apple_pay_message/0", "", "fail")
	assertText("POST", "/api/service/check_apple_pay_message/9", "", "fail")
	assertText("POST", "/api/v5/message/0", "{}", "fail")
	assertText("POST", "/api/v5/message/1", `{"kind":"local_notice"}`, "fail")
	assertText("POST", "/api/v5/message/1", "not-json", "fail")
	assertText("GET", "/api/v5/update_game_version", "", "fail")
	assertText("GET", "/api/v5/update_game_version?applib_id=a&app_id=b", "", "success")
	assertText("POST", "/api/service/chongzhi", `{"list":[]}`, "2")
}

func TestLocalNoticeCallbacks(t *testing.T) {
	t.Parallel()

	db, err := database.Open(filepath.Join(t.TempDir(), "notices.db"))
	if err != nil {
		t.Fatalf("database.Open() error = %v", err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Errorf("closing database: %v", err)
		}
	})
	mailboxMod := mailbox.New(db, nil, nil, nil, nil)
	if err := database.Migrate(t.Context(), db, database.Source{
		Name: mailboxMod.Name(), FS: mailboxMod.Migrations(),
	}); err != nil {
		t.Fatalf("migrating mailbox: %v", err)
	}
	service := mailboxMod.Service()
	mod := New(db, nil, WithNoticeQueue(service))
	mux := http.NewServeMux()
	mod.Register(mux)
	notice := mailbox.Notice{AccountID: "alice", UserID: 11, Key: "event-1", Title: "notice", Text: "queued"}
	id, err := service.EnqueueNotice(t.Context(), notice)
	if err != nil {
		t.Fatalf("EnqueueNotice() error = %v", err)
	}
	const countPath = "/api/service/check_not_finished_message"
	const callbackBody = `{"kind":"local_notice"}`
	path := "/api/v5/message/" + strconv.FormatInt(id, 10)
	assertText := func(method, path, body, want string) {
		t.Helper()
		rr := httptest.NewRecorder()
		mux.ServeHTTP(rr, httptest.NewRequestWithContext(t.Context(), method, path, strings.NewReader(body)))
		if rr.Code != http.StatusOK || rr.Body.String() != want {
			t.Fatalf("%s %s = (%d, %q), want (200, %q)", method, path, rr.Code, rr.Body, want)
		}
	}

	assertText(http.MethodGet, countPath, "", "ok 1")
	assertText(http.MethodPost, path+"0", callbackBody, "fail")
	assertText(http.MethodPost, "/api/v5/message/9223372036854775808", callbackBody, "fail")
	assertText(http.MethodPost, path, `{"kind":"local_notice"`, "fail")
	assertText(http.MethodPost, path, `{"kind":"local_notice","userid":99,"order_id":"unverified"}`, "fail")
	assertText(http.MethodPost, path, `{"signature":"unverified","time":123}`, "fail")
	assertText(http.MethodGet, countPath, "", "ok 1")
	assertText(http.MethodPost, path, callbackBody, "success")
	assertText(http.MethodPost, path, callbackBody, "success")
	assertText(http.MethodGet, countPath, "", "ok 0")
	assertText(http.MethodPost, "/api/service/check_apple_pay_message/"+strconv.FormatInt(id, 10), callbackBody, "fail")

	result, err := service.List(t.Context(), notice.AccountID, notice.UserID)
	if err != nil {
		t.Fatalf("listing mailbox: %v", err)
	}
	var count int
	for _, mail := range result.Mails {
		if mail.Title == notice.Title && mail.Contents == notice.Text && mail.IsRead == mailbox.Unread {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("unread queued notices = %d, want 1 (mailbox: %v)", count, result.Mails)
	}
}

func TestChongzhiWithPassword(t *testing.T) {
	t.Setenv("FF_MESSAGE_PASSWORD", "secret")
	_, _, server := newTestModule(t)
	resp, err := server.Client().Post(server.URL+"/api/service/chongzhi", "application/json",
		strings.NewReader(`{"passwd":"secret","list":["ios,appstore,100,sku"]}`))
	if err != nil {
		t.Fatalf("POST chongzhi: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, _ := io.ReadAll(resp.Body)
	if !strings.Contains(string(raw), "user not found") {
		t.Fatalf("chongzhi = %q", raw)
	}
}

func TestAndroidOrderInfo(t *testing.T) {
	_, _, server := newTestModule(t)
	for _, path := range []string{"/api/service_android/get_wx_order_info", "/api/service_android/get_zfb_order_info"} {
		if resp := post(t, server, path, `{}`); intOf(resp["errcode"]) != 1 {
			t.Fatalf("%s missing key = %v", path, resp)
		}
		resp := post(t, server, path, `{"key":"com.mkjump.mud.product1"}`)
		if intOf(resp["errcode"]) != 1 || !strings.Contains(resp["errmsg"].(string), "支付服务未配置") {
			t.Fatalf("%s configured = %v", path, resp)
		}
	}
}

func TestAndroidNotifiesRecordFailure(t *testing.T) {
	_, db, server := newTestModule(t)
	wxXML := `<xml><out_trade_no><![CDATA[wx-order-1]]></out_trade_no></xml>`
	resp, err := server.Client().Post(server.URL+"/api/service_android/weixin_notify", "application/xml", strings.NewReader(wxXML))
	if err != nil {
		t.Fatalf("POST weixin_notify: %v", err)
	}
	raw, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if !strings.Contains(string(raw), "FAIL") {
		t.Fatalf("weixin_notify = %q", raw)
	}

	form := "out_trade_no=zfb-order-1&total_amount=6.00"
	resp, err = server.Client().Post(server.URL+"/api/service_android/zhifubao_notify", "application/x-www-form-urlencoded", strings.NewReader(form))
	if err != nil {
		t.Fatalf("POST zhifubao_notify: %v", err)
	}
	raw, _ = io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if strings.TrimSpace(string(raw)) != "failure" {
		t.Fatalf("zhifubao_notify = %q", raw)
	}

	for kind, order := range map[string]string{"weixin_notify": "wx-order-1", "zhifubao_notify": "zfb-order-1"} {
		var count int
		if err := db.QueryRow(`SELECT COUNT(*) FROM payment_events WHERE kind = ? AND order_id = ?`, kind, order).Scan(&count); err != nil {
			t.Fatalf("query %s: %v", kind, err)
		}
		if count != 1 {
			t.Fatalf("%s rows = %d, want 1", kind, count)
		}
	}
}

func intOf(value any) int64 {
	if number, ok := value.(float64); ok {
		return int64(number)
	}
	return 0
}

func TestV1OrderRoutesReturnExplicitFailure(t *testing.T) {
	_, _, server := newTestModule(t)
	create := post(t, server, "/v1/createOrder", `{"product_key":"k","game_id":"fzjh","pay_channel":"weixin"}`)
	if intOf(create["errcode"]) != 1 || create["errmsg"] != "支付服务未配置" {
		t.Fatalf("createOrder = %v", create)
	}
	query := post(t, server, "/v1/queryOrder", `{"order_id":"o1"}`)
	if intOf(query["errcode"]) != 1 || query["errmsg"] != "订单不存在" {
		t.Fatalf("queryOrder = %v", query)
	}
}
