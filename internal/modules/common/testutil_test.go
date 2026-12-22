package common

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
	"time"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
	"aliveranme.io/ff-go-backend/internal/modules/saves"
	"aliveranme.io/ff-go-backend/internal/modules/wallet"
	"aliveranme.io/ff-go-backend/internal/platform/database"
	"aliveranme.io/ff-go-backend/internal/platform/dataver"
	"aliveranme.io/ff-go-backend/internal/platform/protocol"
)

const testDoc = `{"name":"tester","sex":"男","looks":22,"lv":30,"menpai":"emei","kongfu":100,"money":1200,"yueli":3000,"currencyVersion":7,"bmaterials1":0}`

type testEnv struct {
	t       *testing.T
	module  *Module
	service *Service
	roles   *roledata.Service
	ledger  *wallet.Ledger
	proto   *protocol.Store
	server  *httptest.Server
}

func newTestEnv(t *testing.T) *testEnv {
	t.Helper()
	db, err := database.Open(filepath.Join(t.TempDir(), "common.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Errorf("closing db: %v", err)
		}
	})
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	savesMod := saves.New(db, nil, log)
	if err := database.Migrate(t.Context(), db, database.Source{Name: savesMod.Name(), FS: savesMod.Migrations()}); err != nil {
		t.Fatal(err)
	}
	walletMod := wallet.New(db)
	if err := database.Migrate(t.Context(), db, database.Source{Name: walletMod.Name(), FS: walletMod.Migrations()}); err != nil {
		t.Fatal(err)
	}
	if err := savesMod.Store().PutRoleSave(t.Context(), saves.RoleSave{
		AccountID: "acc", UserID: 1, SlotIndex: 1, Document: []byte(testDoc),
	}); err != nil {
		t.Fatal(err)
	}
	roles := roledata.New(savesMod.Store())
	ledger := wallet.NewLedger(db)
	proto, err := protocol.New(protocol.Config{
		Key: bytes.Repeat([]byte{'k'}, 32),
		IV:  bytes.Repeat([]byte{'i'}, 16),
	})
	if err != nil {
		t.Fatal(err)
	}
	module, err := New(roles, dataver.New(1), ledger, proto, log)
	if err != nil {
		t.Fatal(err)
	}
	module.service.now = func() time.Time {
		return time.Date(2026, 8, 1, 12, 0, 0, 0, time.Local)
	}
	mux := http.NewServeMux()
	module.Register(mux)
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	return &testEnv{
		t:       t,
		module:  module,
		service: module.service,
		roles:   roles,
		ledger:  ledger,
		proto:   proto,
		server:  server,
	}
}

func (e *testEnv) call(method, path string, body any) map[string]any {
	e.t.Helper()
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			e.t.Fatal(err)
		}
		encrypted, err := e.proto.BusinessBytes(raw)
		if err != nil {
			e.t.Fatal(err)
		}
		reader = bytes.NewReader(encrypted)
	}
	req, err := http.NewRequestWithContext(e.t.Context(), method, e.server.URL+path, reader)
	if err != nil {
		e.t.Fatal(err)
	}
	req.Header.Set("uuid", "acc")
	req.Header.Set("userid", "1")
	resp, err := e.server.Client().Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	out, err := io.ReadAll(resp.Body)
	if err != nil {
		e.t.Fatal(err)
	}
	plain, err := e.proto.DecryptBusiness(out)
	if err != nil {
		e.t.Fatalf("decrypt: %v (%s)", err, out)
	}
	var decoded map[string]any
	if err := json.Unmarshal(plain, &decoded); err != nil {
		e.t.Fatalf("decode: %v (%s)", err, plain)
	}
	return decoded
}

// plainCall 打内部路由: 请求/应答都是明文 JSON。
func (e *testEnv) plainCall(method, path string, body any) (map[string]any, int) {
	e.t.Helper()
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			e.t.Fatal(err)
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(e.t.Context(), method, e.server.URL+path, reader)
	if err != nil {
		e.t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := e.server.Client().Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	out, err := io.ReadAll(resp.Body)
	if err != nil {
		e.t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, resp.StatusCode
	}
	var decoded map[string]any
	if err := json.Unmarshal(out, &decoded); err != nil {
		e.t.Fatalf("decode plain response: %v (%s)", err, out)
	}
	return decoded, resp.StatusCode
}

func (e *testEnv) role() *roledata.Role {
	e.t.Helper()
	role, err := e.roles.Load(e.t.Context(), "acc", 1)
	if err != nil {
		e.t.Fatal(err)
	}
	return role
}

func (e *testEnv) update(fn func(*roledata.Role) error) {
	e.t.Helper()
	if err := e.roles.Update(e.t.Context(), "acc", 1, fn); err != nil {
		e.t.Fatal(err)
	}
}

func (e *testEnv) credit(currency string, amount int64) {
	e.t.Helper()
	key := "seed:" + currency + ":" + strconv.FormatInt(amount, 10)
	if _, err := e.ledger.Credit(e.t.Context(), wallet.Entry{
		IdempotencyKey: key,
		AccountID:      "acc",
		RoleID:         "1",
		Currency:       currency,
		Amount:         amount,
		Reference:      "test seed",
	}); err != nil {
		e.t.Fatal(err)
	}
}

func (e *testEnv) debitAll(currency string) {
	e.t.Helper()
	balance, err := e.ledger.Balance(e.t.Context(), "acc", "1", currency)
	if err != nil {
		e.t.Fatal(err)
	}
	if balance == 0 {
		return
	}
	if _, err := e.ledger.Debit(e.t.Context(), wallet.Entry{
		IdempotencyKey: "drain:" + currency,
		AccountID:      "acc",
		RoleID:         "1",
		Currency:       currency,
		Amount:         balance,
		Reference:      "test drain",
	}); err != nil {
		e.t.Fatal(err)
	}
}

func (e *testEnv) ledgerBalance(currency string) int64 {
	e.t.Helper()
	balance, err := e.ledger.Balance(e.t.Context(), "acc", "1", currency)
	if err != nil {
		e.t.Fatal(err)
	}
	return balance
}

func (e *testEnv) state() *state {
	e.t.Helper()
	st, err := loadState(e.role())
	if err != nil {
		e.t.Fatal(err)
	}
	return st
}

func dataOf(t *testing.T, response map[string]any) map[string]any {
	t.Helper()
	if code := number(response["errcode"]); code != 0 {
		t.Fatalf("errcode = %v, errmsg = %v", response["errcode"], response["errmsg"])
	}
	data, ok := response["data"].(map[string]any)
	if !ok {
		t.Fatalf("response data = %#v", response["data"])
	}
	return data
}

func codeOf(t *testing.T, response map[string]any) int64 {
	t.Helper()
	return number(response["errcode"])
}

func failOf(t *testing.T, response map[string]any, code int64, message string) {
	t.Helper()
	if got := codeOf(t, response); got != code {
		t.Fatalf("errcode = %v, want %d (%v)", response["errcode"], code, response["errmsg"])
	}
	if message != "" {
		if got, _ := response["errmsg"].(string); got != message {
			t.Fatalf("errmsg = %q, want %q", got, message)
		}
	}
}

func number(value any) int64 {
	parsed, _ := toInt64(value)
	return parsed
}

func mustObject(t *testing.T, value map[string]any, key string) map[string]any {
	t.Helper()
	child, ok := value[key].(map[string]any)
	if !ok {
		t.Fatalf("%s = %#v, want object", key, value[key])
	}
	return child
}

// shelfRows 取服务生成的货架行 (id/rid/cost/state 已归一)。
type shelfRow struct {
	RID      int64
	ItemID   string
	Cost     int64
	State    int64
	Number   int64
	Currency string
}

func (e *testEnv) shelf(activityID string) []shelfRow {
	e.t.Helper()
	data, err := e.service.Shelf(e.t.Context(), "acc", 1, activityID)
	if err != nil {
		e.t.Fatal(err)
	}
	list, ok := data["list"].([]any)
	if !ok || len(list) == 0 {
		e.t.Fatalf("shelf list = %#v", data["list"])
	}
	rows := make([]shelfRow, 0, len(list))
	for _, raw := range list {
		row := raw.(luckRow)
		rows = append(rows, shelfRow{
			RID: row.RID, ItemID: row.ItemID, Cost: row.DisCost,
			State: row.State, Number: row.Number, Currency: row.BuyCurrency,
		})
	}
	return rows
}
