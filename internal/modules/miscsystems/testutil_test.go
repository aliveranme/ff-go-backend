package miscsystems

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

	"aliveranme.io/ff-go-backend/internal/modules/economy"
	"aliveranme.io/ff-go-backend/internal/modules/roledata"
	"aliveranme.io/ff-go-backend/internal/modules/saves"
	"aliveranme.io/ff-go-backend/internal/modules/wallet"
	"aliveranme.io/ff-go-backend/internal/platform/database"
	"aliveranme.io/ff-go-backend/internal/platform/dataver"
	"aliveranme.io/ff-go-backend/internal/platform/protocol"
)

const (
	testAccount = "acct-misc"
	testUserID  = int64(42)
)

var testNow = time.Date(2026, 9, 1, 12, 0, 0, 0, time.Local)

type testEnv struct {
	module  *Module
	service *Service
	proto   *protocol.Store
	server  *httptest.Server
	saves   *saves.Store
	roles   *roledata.Service
	ledger  *wallet.Ledger
	store   *Store
	now     time.Time
}

func defaultRoleDoc() map[string]any {
	return map[string]any{
		"userid":          testUserID,
		"dataVer":         1,
		"currencyVersion": 3,
		"spcl":            1000,
		"paymaskmake":     100,
		"yinpiao":         100,
		"zongheng":        50,
		"guanyingquan":    0,
		"items":           []any{},
	}
}

func newTestEnv(t *testing.T, doc map[string]any) *testEnv {
	t.Helper()
	if doc == nil {
		doc = defaultRoleDoc()
	}
	db, err := database.Open(filepath.Join(t.TempDir(), "misc.db"))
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
	savesMod := saves.New(db, proto, log)
	walletMod := wallet.New(db)
	roles := roledata.New(savesMod.Store())
	counter := dataver.New(0)
	economySvc := economy.NewService(roles, walletMod.Ledger())

	mod := New(db, roles, economySvc, walletMod.Ledger(), counter, nil, proto, log)

	sources := []database.Source{
		{Name: savesMod.Name(), FS: savesMod.Migrations()},
		{Name: walletMod.Name(), FS: walletMod.Migrations()},
		{Name: mod.Name(), FS: mod.Migrations()},
	}
	if err := database.Migrate(t.Context(), db, sources...); err != nil {
		t.Fatalf("database.Migrate() error = %v", err)
	}

	mux := http.NewServeMux()
	mod.Register(mux)
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)

	env := &testEnv{
		module:  mod,
		service: mod.Service(),
		proto:   proto,
		server:  server,
		saves:   savesMod.Store(),
		roles:   roles,
		ledger:  walletMod.Ledger(),
		store:   NewStore(db),
		now:     testNow,
	}
	env.service.now = func() time.Time { return env.now }
	env.seed(t, testAccount, testUserID, doc)
	return env
}

func (e *testEnv) seed(t *testing.T, account string, userID int64, doc map[string]any) {
	t.Helper()
	raw, err := json.Marshal(doc)
	if err != nil {
		t.Fatalf("encoding seed document: %v", err)
	}
	if err := e.saves.PutRoleSave(t.Context(), saves.RoleSave{
		AccountID: account,
		UserID:    userID,
		SlotIndex: 1,
		Document:  raw,
	}); err != nil {
		t.Fatalf("PutRoleSave() error = %v", err)
	}
}

// call 发送一条 FZJH03 加密请求并解密响应。
func (e *testEnv) call(t *testing.T, method, path string, body map[string]any) map[string]any {
	t.Helper()
	return e.callAs(t, method, path, testAccount, testUserID, body)
}

func (e *testEnv) callAs(t *testing.T, method, path, account string, userID int64, body map[string]any) map[string]any {
	t.Helper()
	plain := []byte("{}")
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("encoding request body: %v", err)
		}
		plain = encoded
	}
	encrypted, err := e.proto.BusinessBytes(plain)
	if err != nil {
		t.Fatalf("encrypting request: %v", err)
	}
	req, err := http.NewRequestWithContext(t.Context(), method, e.server.URL+path, bytes.NewReader(encrypted))
	if err != nil {
		t.Fatalf("creating request: %v", err)
	}
	req.Header.Set("uuid", account)
	req.Header.Set("userid", strconv.FormatInt(userID, 10))
	resp, err := e.server.Client().Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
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
	decrypted, err := e.proto.DecryptBusiness(raw)
	if err != nil {
		t.Fatalf("decrypting response (%s): %v", raw, err)
	}
	var out map[string]any
	if err := json.Unmarshal(decrypted, &out); err != nil {
		t.Fatalf("decoding response (%s): %v", decrypted, err)
	}
	return out
}

func mustData(t *testing.T, response map[string]any) map[string]any {
	t.Helper()
	if code := intAt(response, "errcode"); code != 0 {
		t.Fatalf("errcode = %d, response = %v", code, response)
	}
	data, ok := response["data"].(map[string]any)
	if !ok {
		t.Fatalf("data is %T, want object (response = %v)", response["data"], response)
	}
	return data
}

func mustFail(t *testing.T, response map[string]any) (int64, string) {
	t.Helper()
	code := intAt(response, "errcode")
	if code == 0 {
		t.Fatalf("errcode = 0, want failure (response = %v)", response)
	}
	message, _ := response["errmsg"].(string)
	return code, message
}

func intAt(value map[string]any, key string) int64 {
	number, _ := numberToInt64(value[key])
	return number
}

func dataInt(t *testing.T, data map[string]any, key string) int64 {
	t.Helper()
	value, ok := data[key]
	if !ok {
		t.Fatalf("data[%q] missing (data = %v)", key, data)
	}
	number, ok := numberToInt64(value)
	if !ok {
		t.Fatalf("data[%q] is %T, want number", key, value)
	}
	return number
}

func (e *testEnv) role(t *testing.T) *roledata.Role {
	t.Helper()
	role, err := e.roles.Load(t.Context(), testAccount, testUserID)
	if err != nil {
		t.Fatalf("loading role: %v", err)
	}
	return role
}

func (e *testEnv) currency(t *testing.T, name string) int64 {
	t.Helper()
	return e.role(t).Currency(name)
}

func (e *testEnv) walletCurrency(t *testing.T, currency string) int64 {
	t.Helper()
	balance, err := e.ledger.Balance(t.Context(), testAccount, roleBucket(testUserID), currency)
	if err != nil {
		t.Fatalf("reading wallet %s: %v", currency, err)
	}
	return balance
}

// mutateRole 在测试里直接改角色档（模拟客户端存档上送）。
func (e *testEnv) mutateRole(t *testing.T, fn func(*roledata.Role) error) {
	t.Helper()
	if err := e.roles.Update(t.Context(), testAccount, testUserID, fn); err != nil {
		t.Fatalf("updating role: %v", err)
	}
}
