package intelligence

import (
	"bytes"
	"encoding/json"
	"fmt"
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

const (
	testAccount = "acc"
	testUserID  = int64(1)
	testDoc     = `{"name":"tester","sex":"男","looks":22,"lv":30,"menpai":"emei","kongfu":100,"money":1200,"yinpiao":10,"currencyVersion":3}`
)

type testEnv struct {
	t      *testing.T
	module *Module
	roles  *roledata.Service
	saves  *saves.Store
	ledger *wallet.Ledger
	proto  *protocol.Store
	server *httptest.Server
	now    time.Time
	seedID int
}

func newTestEnv(t *testing.T, production bool) *testEnv {
	t.Helper()
	db, err := database.Open(filepath.Join(t.TempDir(), "intelligence.db"))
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
	walletMod := wallet.New(db)
	for _, source := range []database.Source{
		{Name: savesMod.Name(), FS: savesMod.Migrations()},
		{Name: walletMod.Name(), FS: walletMod.Migrations()},
	} {
		if err := database.Migrate(t.Context(), db, source); err != nil {
			t.Fatal(err)
		}
	}
	if err := savesMod.Store().PutRoleSave(t.Context(), saves.RoleSave{
		AccountID: testAccount, UserID: testUserID, SlotIndex: 1, Document: []byte(testDoc),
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
	env := &testEnv{
		t:      t,
		roles:  roles,
		saves:  savesMod.Store(),
		ledger: ledger,
		proto:  proto,
		now:    time.Date(2026, 8, 1, 12, 0, 0, 0, time.Local),
	}
	module, err := New(roles, ledger, dataver.New(1), proto, log,
		WithProduction(production),
		WithClock(func() time.Time { return env.now }),
	)
	if err != nil {
		t.Fatal(err)
	}
	env.module = module
	mux := http.NewServeMux()
	module.Register(mux)
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	env.server = server
	return env
}

func (e *testEnv) call(method, path string, body any) map[string]any {
	e.t.Helper()
	response, status := e.callAs(method, path, body, testAccount)
	if status != http.StatusOK {
		e.t.Fatalf("%s %s status = %d, want 200", method, path, status)
	}
	return response
}

func (e *testEnv) callAs(method, path string, body any, uuid string) (map[string]any, int) {
	e.t.Helper()
	plain := []byte("{}")
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			e.t.Fatalf("encoding request body: %v", err)
		}
		plain = encoded
	}
	encrypted, err := e.proto.BusinessBytes(plain)
	if err != nil {
		e.t.Fatalf("encrypting request: %v", err)
	}
	req, err := http.NewRequestWithContext(e.t.Context(), method, e.server.URL+path, bytes.NewReader(encrypted))
	if err != nil {
		e.t.Fatalf("creating request: %v", err)
	}
	req.Header.Set("uuid", uuid)
	req.Header.Set("userid", strconv.FormatInt(testUserID, 10))
	resp, err := e.server.Client().Do(req)
	if err != nil {
		e.t.Fatalf("%s %s: %v", method, path, err)
	}
	defer func() {
		if err := resp.Body.Close(); err != nil {
			e.t.Errorf("closing response: %v", err)
		}
	}()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		e.t.Fatalf("reading response: %v", err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, resp.StatusCode
	}
	decrypted, err := e.proto.DecryptBusiness(raw)
	if err != nil {
		e.t.Fatalf("decrypting response (%s): %v", raw, err)
	}
	var out map[string]any
	if err := json.Unmarshal(decrypted, &out); err != nil {
		e.t.Fatalf("decoding response (%s): %v", decrypted, err)
	}
	return out, resp.StatusCode
}

func (e *testEnv) update(fn func(*roledata.Role) error) {
	e.t.Helper()
	if err := e.roles.Update(e.t.Context(), testAccount, testUserID, fn); err != nil {
		e.t.Fatalf("updating role: %v", err)
	}
}

// seedRole publishes the standard role document for another account (the
// production gate test needs a save for the "-fzjhtest" uuid).
func (e *testEnv) seedRole(accountID string) {
	e.t.Helper()
	if err := e.saves.PutRoleSave(e.t.Context(), saves.RoleSave{
		AccountID: accountID, UserID: testUserID, SlotIndex: 1, Document: []byte(testDoc),
	}); err != nil {
		e.t.Fatalf("seeding role %q: %v", accountID, err)
	}
}

func (e *testEnv) role() *roledata.Role {
	e.t.Helper()
	role, err := e.roles.Load(e.t.Context(), testAccount, testUserID)
	if err != nil {
		e.t.Fatalf("loading role: %v", err)
	}
	return role
}

func (e *testEnv) setCurrency(name string, amount int64) {
	e.t.Helper()
	e.update(func(role *roledata.Role) error {
		role.SetInt(name, amount)
		return nil
	})
}

func (e *testEnv) seed(key string, value any) {
	e.t.Helper()
	e.update(func(role *roledata.Role) error {
		role.Doc[key] = value
		return nil
	})
}

func (e *testEnv) credit(currency string, amount int64) {
	e.t.Helper()
	e.seedID++
	if _, err := e.ledger.Credit(e.t.Context(), wallet.Entry{
		IdempotencyKey: fmt.Sprintf("seed:%s:%d:%d", currency, amount, e.seedID),
		AccountID:      testAccount,
		RoleID:         roleBucket(testUserID),
		Currency:       currency,
		Amount:         amount,
		Reference:      "test seed",
	}); err != nil {
		e.t.Fatalf("crediting %s: %v", currency, err)
	}
}

func (e *testEnv) ledgerBalance(currency string) int64 {
	e.t.Helper()
	balance, err := e.ledger.Balance(e.t.Context(), testAccount, roleBucket(testUserID), currency)
	if err != nil {
		e.t.Fatalf("reading %s balance: %v", currency, err)
	}
	return balance
}

func (e *testEnv) state() *state {
	e.t.Helper()
	st, err := loadState(e.role(), e.now)
	if err != nil {
		e.t.Fatalf("loading state: %v", err)
	}
	return st
}

func codeOf(t *testing.T, response map[string]any) int64 {
	t.Helper()
	return intAt(t, response, "errcode")
}

func dataOf(t *testing.T, response map[string]any) map[string]any {
	t.Helper()
	data, ok := response["data"].(map[string]any)
	if !ok {
		t.Fatalf("data is %T, want object (response = %v)", response["data"], response)
	}
	return data
}

func mustOK(t *testing.T, response map[string]any) map[string]any {
	t.Helper()
	if code := codeOf(t, response); code != 0 {
		t.Fatalf("errcode = %d, errmsg = %v, want 0", code, response["errmsg"])
	}
	data := dataOf(t, response)
	if _, ok := data["dataVer"]; !ok {
		t.Fatalf("data.dataVer missing (data = %v)", data)
	}
	return data
}

func failOf(t *testing.T, response map[string]any, code int64, message string) {
	t.Helper()
	if got := codeOf(t, response); got != code {
		t.Fatalf("errcode = %d, want %d (response = %v)", got, code, response)
	}
	if message != "" {
		if got, _ := response["errmsg"].(string); got != message {
			t.Fatalf("errmsg = %q, want %q", got, message)
		}
	}
}

func intAt(t *testing.T, object map[string]any, key string) int64 {
	t.Helper()
	value, ok := toInt64(object[key])
	if !ok {
		t.Fatalf("%s is %T, want number (object = %v)", key, object[key], object)
	}
	return value
}

func toInt64(value any) (int64, bool) {
	switch typed := value.(type) {
	case float64:
		return int64(typed), true
	case int64:
		return typed, true
	case json.Number:
		parsed, err := typed.Int64()
		return parsed, err == nil
	default:
		return 0, false
	}
}

// itemsOf 读 {id, is_read} 数组。
func itemsOf(t *testing.T, data map[string]any, key string) []map[string]any {
	t.Helper()
	raw, ok := data[key].([]any)
	if !ok {
		t.Fatalf("%s is %T, want array (data = %v)", key, data[key], data)
	}
	out := make([]map[string]any, 0, len(raw))
	for _, entry := range raw {
		item, ok := entry.(map[string]any)
		if !ok {
			t.Fatalf("%s entry is %T, want object", key, entry)
		}
		out = append(out, item)
	}
	return out
}

func idsOf(t *testing.T, data map[string]any, key string) []string {
	t.Helper()
	raw, ok := data[key].([]any)
	if !ok {
		t.Fatalf("%s is %T, want array (data = %v)", key, data[key], data)
	}
	out := make([]string, 0, len(raw))
	for _, entry := range raw {
		id, ok := entry.(string)
		if !ok {
			t.Fatalf("%s entry is %T, want string", key, entry)
		}
		out = append(out, id)
	}
	return out
}
