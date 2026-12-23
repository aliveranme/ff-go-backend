package integration_test

import (
	"encoding/json/v2"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"aliveranme.io/ff-go-backend/internal/modules/wallet"
)

func TestSinglePlayerRecharge(t *testing.T) {
	h := newHarness(t)
	const path = "/local/recharge"
	const first = `{"product":"com.mkjump.fzjha.product1","order_id":"wallet-order"}`
	headers := map[string]string{"uuid": h.accountID, "userid": strconv.FormatInt(h.userID, 10)}
	if status, _ := h.do(http.MethodPost, path, []byte(first), headers); status != http.StatusNotFound {
		t.Fatalf("default server recharge status = %d, want 404", status)
	}
	const exportPath = "/api/v5/save_export_archive"
	if status, _ := h.do(http.MethodPost, exportPath, nil, headers); status != http.StatusNotFound {
		t.Fatalf("default server raw export status = %d, want 404", status)
	}
	h.cfg.SinglePlayer = true
	h.cfg.HTTPAddr = "127.0.0.1:0"
	h.restart()

	status, archiveHeader, _ := h.doWithHeaders(http.MethodPost, exportPath, nil, headers)
	if status != http.StatusOK || archiveHeader.Get("Content-Type") != "application/zip" {
		t.Fatalf("single player server raw export status = %d, headers = %v", status, archiveHeader)
	}
	status, raw := h.do(http.MethodGet, path, nil, map[string]string{"uuid": h.accountID, "userid": "9999"})
	var localCatalog map[string]any
	if err := json.Unmarshal(raw, &localCatalog); err != nil || status != http.StatusOK {
		t.Fatalf("local recharge catalog HTTP %d: %s, error=%v", status, raw, err)
	}
	listed := dataMap(t, localCatalog)
	if listed["userid"] != headers["userid"] || listed["name"] != "Integration" {
		t.Fatalf("local catalog did not select the active saved role: %v", listed)
	}

	catalog := dataMap(t, h.call(http.MethodGet, "/api/v5/get_applestore_list", nil))
	if catalog["store_status"] != "OPEN" || len(catalog["list"].([]any)) == 0 ||
		len(listed["list"].([]any)) != len(catalog["list"].([]any)) {
		t.Fatalf("local recharge catalog = %v", catalog)
	}

	submit := func(body string, requestHeaders map[string]string, wantCode int64) {
		t.Helper()
		status, raw := h.do(http.MethodPost, path, []byte(body), requestHeaders)
		var response struct {
			Code int64 `json:"errcode"`
			Data struct {
				Status string `json:"status"`
			} `json:"data"`
		}
		if status != http.StatusOK {
			t.Fatalf("recharge HTTP status = %d, body %s", status, raw)
		}
		if err := json.Unmarshal(raw, &response); err != nil {
			t.Fatal(err)
		}
		if response.Code != wantCode || (wantCode == 0 && response.Data.Status != "completed") {
			t.Fatalf("recharge = %s, want code %d", raw, wantCode)
		}
	}
	balance := func() int64 {
		t.Helper()
		amount, err := h.app.Wallet().Balance(t.Context(), h.accountID, "", wallet.AccountCurrency)
		if err != nil {
			t.Fatal(err)
		}
		return amount
	}
	original := balance()
	submit(first, map[string]string{"uuid": "other-account", "userid": headers["userid"]}, 1)
	submit(`{"product":"unconfigured","order_id":"unknown-order"}`, headers, 1)
	submit(first+` {}`, headers, 1)
	if got := balance(); got != original {
		t.Fatalf("invalid orders changed balance to %d, want %d", got, original)
	}

	submit(first, headers, 0)
	submit(first, headers, 0)
	submit(`{"product":"com.mkjump.fzjha.product2","order_id":"wallet-order"}`, headers, 1)
	if got := balance(); got != original+100 {
		t.Fatalf("replayed balance = %d, want %d", got, original+100)
	}
	const month = `{"product":"com.mkjump.fzjha.product5","order_id":"month-order"}`
	submit(month, headers, 0)
	store := dataMap(t, h.call(http.MethodGet, "/api/v5/get_store_list_3", nil))
	expires := num(store["yueka_expired_time"])
	if expires <= 0 {
		t.Fatalf("monthly perk vanished: %v", store)
	}

	stale := []byte(`[{"userid":` + headers["userid"] + `,"name":"Updated","_miscextra":"{}","_shop":{}}]`)
	if got := h.callPlain(http.MethodPost, "/api/v5/upload_user_file_3/3/3", stale, h.accountID, h.userID); num(got["errcode"]) != 0 {
		t.Fatalf("ordinary client upload = %v", got)
	}
	h.restart()
	submit(first, headers, 0)
	submit(month, headers, 0)
	if got := balance(); got != original+100 {
		t.Fatalf("restart and upload changed order balance to %d, want %d", got, original+100)
	}
	store = dataMap(t, h.call(http.MethodGet, "/api/v5/get_store_list_3", nil))
	if got := num(store["yueka_expired_time"]); got != expires {
		t.Fatalf("replayed monthly perk expires at %v, want %v", got, expires)
	}
	progress := dataMap(t, h.call(http.MethodGet, "/api/v5/get_recharge_benefits_info", nil))
	if got := num(progress["totalRecharge"]); got != 36 {
		t.Fatalf("local recharge progress = %v, want 36", got)
	}
	if got := h.downloadRole().Name; got != "Updated" {
		t.Fatalf("upload did not retain client-authored name: %q", got)
	}
}

func TestSinglePlayerClientLinks(t *testing.T) {
	h := newHarness(t)
	h.cfg.SinglePlayer = true
	h.cfg.HTTPAddr = "127.0.0.1:0"
	h.restart()

	const path = "/local/info"
	want := strings.TrimRight(h.cfg.Protocol.BackendHost, "/") + path
	for _, route := range []string{"/api/v5/get_history_notice", "/api/v5/get_logoutAccount_url"} {
		data := dataMap(t, h.call(http.MethodGet, route, nil))
		if data["url"] != want {
			t.Fatalf("%s url = %v, want %s", route, data["url"], want)
		}
	}
	config := dataMap(t, h.call(http.MethodGet, "/api/v5/getWebConfig", nil))
	if len(config["UPLAdsList"].(map[string]any)) != 0 || config["IsAesEncrypt"] != true {
		t.Fatalf("local ads or client protocol configuration = %v", config)
	}
	for _, key := range []string{"WeiXinSHareList", "ShiMingList"} {
		values := config[key].(map[string]any)
		if len(values) != 1 || values["default"] != false {
			t.Fatalf("local %s = %v", key, values)
		}
	}
	share := config["FenXiangList"].(map[string]any)
	if len(share) != 1 || share["default"] != want {
		t.Fatalf("local share URL = %v, want %s", share, want)
	}
	status, body := h.plainCall(http.MethodGet, path, nil)
	if status != http.StatusOK || !strings.Contains(string(body), "SQLite") {
		t.Fatalf("info page status = %d, body %q", status, body)
	}
}
