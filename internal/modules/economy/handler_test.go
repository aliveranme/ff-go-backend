package economy

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"testing"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
	"aliveranme.io/ff-go-backend/internal/modules/saves"
	"aliveranme.io/ff-go-backend/internal/modules/wallet"
	"aliveranme.io/ff-go-backend/internal/platform/database"
	"aliveranme.io/ff-go-backend/internal/platform/protocol"
)

func newTestServer(t *testing.T) (*protocol.Store, *httptest.Server, *saves.Store) {
	t.Helper()

	db, err := database.Open(filepath.Join(t.TempDir(), "economy-http.db"))
	if err != nil {
		t.Fatalf("database.Open() error = %v", err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Errorf("closing database: %v", err)
		}
	})

	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	proto, err := protocol.New(protocol.Config{
		Key: bytes.Repeat([]byte{'k'}, 32),
		IV:  bytes.Repeat([]byte{'i'}, 16),
	})
	if err != nil {
		t.Fatalf("protocol.New() error = %v", err)
	}
	savesMod := saves.New(db, nil, log)
	walletMod := wallet.New(db)
	if err := database.Migrate(t.Context(), db,
		database.Source{Name: savesMod.Name(), FS: savesMod.Migrations()},
		database.Source{Name: walletMod.Name(), FS: walletMod.Migrations()},
	); err != nil {
		t.Fatalf("database.Migrate() error = %v", err)
	}

	mod := New(roledata.New(savesMod.Store()), walletMod.Ledger(), proto, log)
	mux := http.NewServeMux()
	mod.Register(mux)
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	return proto, server, savesMod.Store()
}

func encryptedCall(t *testing.T, proto *protocol.Store, server *httptest.Server, path string, body []byte) map[string]any {
	t.Helper()

	encrypted, err := proto.BusinessBytes(body)
	if err != nil {
		t.Fatalf("encrypting request: %v", err)
	}
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, server.URL+path, bytes.NewReader(encrypted))
	if err != nil {
		t.Fatalf("creating request: %v", err)
	}
	req.Header.Set("uuid", testAccount)
	req.Header.Set("userid", strconv.FormatInt(testUserID, 10))

	resp, err := server.Client().Do(req)
	if err != nil {
		t.Fatalf("posting request: %v", err)
	}
	defer func() {
		if err := resp.Body.Close(); err != nil {
			t.Errorf("closing response: %v", err)
		}
	}()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("reading response: %v", err)
	}
	plain, err := proto.DecryptBusiness(raw)
	if err != nil {
		t.Fatalf("decrypting response: %v (%s)", err, raw)
	}
	var out map[string]any
	if err := json.Unmarshal(plain, &out); err != nil {
		t.Fatalf("decoding response: %v (%s)", err, plain)
	}
	return out
}

func dataObject(t *testing.T, response map[string]any) map[string]any {
	t.Helper()
	data, ok := response["data"].(map[string]any)
	if !ok {
		t.Fatalf("data is %T, want object (response: %v)", response["data"], response)
	}
	return data
}

func numberAt(t *testing.T, object map[string]any, key string) int64 {
	t.Helper()
	value, ok := object[key]
	if !ok {
		t.Fatalf("missing %q in %v", key, object)
	}
	number, ok := value.(float64)
	if !ok {
		t.Fatalf("%q is %T, want number", key, value)
	}
	return int64(number)
}

func TestEncryptedItemAndCurrencyRoundTrip(t *testing.T) {
	proto, server, store := newTestServer(t)
	seedRole(t, store)

	addItem := encryptedCall(t, proto, server, pathAddItemCount,
		[]byte(`{"dataVer":7,"codeVer":1,"itemId":"minditem1","count":2}`))
	if code := numberAt(t, addItem, "errcode"); code != 0 {
		t.Fatalf("addItemCount errcode = %d (%v)", code, addItem)
	}
	data := dataObject(t, addItem)
	if got := numberAt(t, data, "count"); got != 7 {
		t.Fatalf("addItemCount count = %d, want 7", got)
	}
	if data["itemId"] != "minditem1" {
		t.Fatalf("addItemCount itemId = %v", data["itemId"])
	}
	numberAt(t, data, "dataVer")

	getItem := encryptedCall(t, proto, server, pathGetItemCount,
		[]byte(`{"dataVer":7,"codeVer":1,"itemId":"minditem1"}`))
	if code := numberAt(t, getItem, "errcode"); code != 0 {
		t.Fatalf("getItemCount errcode = %d (%v)", code, getItem)
	}
	data = dataObject(t, getItem)
	if numberAt(t, data, "count") != 7 || numberAt(t, data, "limit") != DefaultItemLimit {
		t.Fatalf("getItemCount data = %v, want count 7 limit %d", data, DefaultItemLimit)
	}

	itemMap := encryptedCall(t, proto, server, pathGetItemMap, []byte(`{}`))
	if code := numberAt(t, itemMap, "errcode"); code != 0 {
		t.Fatalf("getItemMap errcode = %d (%v)", code, itemMap)
	}
	data = dataObject(t, itemMap)
	entries, ok := data["itemMap"].(map[string]any)
	if !ok {
		t.Fatalf("itemMap is %T, want object", data["itemMap"])
	}
	stack, ok := entries["minditem1"].(map[string]any)
	if !ok {
		t.Fatalf("itemMap[minditem1] = %v", entries["minditem1"])
	}
	if numberAt(t, stack, "count") != 7 {
		t.Fatalf("itemMap minditem1 = %v, want count 7", stack)
	}

	refresh := encryptedCall(t, proto, server, pathRefreshItemMapCache,
		[]byte(`{"dataVer":7,"codeVer":1}`))
	if code := numberAt(t, refresh, "errcode"); code != 0 {
		t.Fatalf("refreshItemMapCache errcode = %d (%v)", code, refresh)
	}
	if _, ok := dataObject(t, refresh)["itemMap"].(map[string]any); !ok {
		t.Fatalf("refreshItemMapCache data = %v", refresh)
	}

	view := encryptedCall(t, proto, server, pathViewCurrency,
		[]byte(`{"currency_type":"yinpiao","currencyVersion":3}`))
	if code := numberAt(t, view, "errcode"); code != 0 {
		t.Fatalf("view_currency_by_type errcode = %d (%v)", code, view)
	}
	data = dataObject(t, view)
	if numberAt(t, data, "number") != 0 || data["currency_type"] != "yinpiao" {
		t.Fatalf("view data = %v", data)
	}
	if numberAt(t, data, "limitNumber") != CurrencyLimitUnknown || numberAt(t, data, "costYb") != CurrencyCostYB {
		t.Fatalf("view limits = %v", data)
	}
	if numberAt(t, data, "currencyVersion") != 3 {
		t.Fatalf("view currencyVersion = %v, want 3", data["currencyVersion"])
	}

	update := encryptedCall(t, proto, server, pathUpdateCurrency,
		[]byte(`{"action":"add","currency":{"mingbi":25}}`))
	if code := numberAt(t, update, "errcode"); code != 0 {
		t.Fatalf("update_currency_by_type errcode = %d (%v)", code, update)
	}
	data = dataObject(t, update)
	currencies, ok := data["currency"].(map[string]any)
	if !ok {
		t.Fatalf("currency is %T, want object", data["currency"])
	}
	if numberAt(t, currencies, "mingbi") != 25 {
		t.Fatalf("currency = %v, want mingbi 25", currencies)
	}
	if numberAt(t, data, "currencyVersion") != 4 {
		t.Fatalf("currencyVersion = %v, want 4", data["currencyVersion"])
	}

	grant := encryptedCall(t, proto, server, pathAddCurrencyByType,
		[]byte(`{"currency":{"mingbi":5}}`))
	if code := numberAt(t, grant, "errcode"); code != 0 {
		t.Fatalf("add_currency_by_type errcode = %d (%v)", code, grant)
	}
	data = dataObject(t, grant)
	currencies, ok = data["currency"].(map[string]any)
	if !ok {
		t.Fatalf("grant currency = %v", data["currency"])
	}
	entry, ok := currencies["mingbi"].(map[string]any)
	if !ok {
		t.Fatalf("grant mingbi = %v", currencies["mingbi"])
	}
	if numberAt(t, entry, "value") != 0 || numberAt(t, entry, "count") != 30 {
		t.Fatalf("grant mingbi = %v, want value 0 count 30", entry)
	}

	numbers := encryptedCall(t, proto, server, pathAddCurrencyNumber,
		[]byte(`{"currency":{"yinpiao":10},"addType":"test"}`))
	if code := numberAt(t, numbers, "errcode"); code != 0 {
		t.Fatalf("add_currency_number errcode = %d (%v)", code, numbers)
	}
	data = dataObject(t, numbers)
	if data["addType"] != "test" {
		t.Fatalf("addType = %v", data["addType"])
	}
	currencies, ok = data["currency"].(map[string]any)
	if !ok {
		t.Fatalf("number currency = %v", data["currency"])
	}
	entry, ok = currencies["yinpiao"].(map[string]any)
	if !ok {
		t.Fatalf("number yinpiao = %v", currencies["yinpiao"])
	}
	if numberAt(t, entry, "value") != 10 || numberAt(t, entry, "count") != 10 {
		t.Fatalf("number yinpiao = %v, want value 10 count 10", entry)
	}
}

func TestEncryptedItemAndCurrencyFailures(t *testing.T) {
	proto, server, store := newTestServer(t)
	seedRole(t, store)

	insufficientItem := encryptedCall(t, proto, server, pathAddItemCount,
		[]byte(`{"dataVer":7,"codeVer":1,"itemId":"minditem1","count":-100}`))
	if code := numberAt(t, insufficientItem, "errcode"); code != 1 {
		t.Fatalf("insufficient item errcode = %d (%v)", code, insufficientItem)
	}
	if insufficientItem["errmsg"] != "物品不足" {
		t.Fatalf("insufficient item errmsg = %v", insufficientItem["errmsg"])
	}

	insufficientCurrency := encryptedCall(t, proto, server, pathUpdateCurrency,
		[]byte(`{"action":"remove","currency":{"mingbi":5}}`))
	if code := numberAt(t, insufficientCurrency, "errcode"); code != 1 {
		t.Fatalf("insufficient currency errcode = %d (%v)", code, insufficientCurrency)
	}

	unknownCurrency := encryptedCall(t, proto, server, pathUpdateCurrency,
		[]byte(`{"action":"add","currency":{"not_a_currency":1}}`))
	if code := numberAt(t, unknownCurrency, "errcode"); code != 1 {
		t.Fatalf("unknown currency errcode = %d (%v)", code, unknownCurrency)
	}

	guaji := encryptedCall(t, proto, server, pathAddCurrencyNumber,
		[]byte(`{"currency":{"prestige":10},"addType":"guajiTask","params":{"record_id":"r1"}}`))
	if code := numberAt(t, guaji, "errcode"); code != 0 {
		t.Fatalf("guajiTask errcode = %d (%v)", code, guaji)
	}
	guajiData := guaji["data"].(map[string]any)
	prestige := guajiData["currency"].(map[string]any)["prestige"].(map[string]any)
	if numberAt(t, prestige, "value") != 10 {
		t.Fatalf("guaji prestige = %v, want value 10", prestige)
	}

	missingItem := encryptedCall(t, proto, server, pathGetItemCount,
		[]byte(`{"dataVer":7,"codeVer":1}`))
	if code := numberAt(t, missingItem, "errcode"); code != 1 {
		t.Fatalf("missing itemId errcode = %d (%v)", code, missingItem)
	}

	// 解不开的请求体不能伪造成功。
	broken := encryptedCall(t, proto, server, pathGetItemCount, []byte(`not json`))
	if code := numberAt(t, broken, "errcode"); code != 1 {
		t.Fatalf("broken body errcode = %d (%v)", code, broken)
	}
}
