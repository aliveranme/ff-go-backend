package festival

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
	testAccount = "acct-festival"
	testUserID  = int64(42)
)

type testEnv struct {
	module  *Module
	proto   *protocol.Store
	server  *httptest.Server
	saves   *saves.Store
	roles   *roledata.Service
	economy *economy.Service
	ledger  *wallet.Ledger
	counter *dataver.Counter
	now     time.Time
}

func defaultRoleDoc() map[string]any {
	return map[string]any{
		"userid":          testUserID,
		"name":            "测试侠客",
		"dataVer":         3,
		"currencyVersion": 2,
		"sex":             "男",
		"items":           []any{},
		"skills":          map[string]any{"skill1": map[string]any{"exp": 100}},
		"bianpao":         20,
		"haoyuntongbao":   500,
		"zhounianqin_jf":  900,
		"wakingPoint":     8,
	}
}

func newTestEnv(t *testing.T, doc map[string]any) *testEnv {
	t.Helper()
	return newTestEnvWith(t, doc)
}

func newTestEnvWith(t *testing.T, doc map[string]any, opts ...Option) *testEnv {
	t.Helper()
	if doc == nil {
		doc = defaultRoleDoc()
	}
	db, err := database.Open(filepath.Join(t.TempDir(), "festival.db"))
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
	savesModule := saves.New(db, proto, log)
	walletModule := wallet.New(db)
	roles := roledata.New(savesModule.Store())
	counter := dataver.New(0)
	economySvc := economy.NewService(roles, walletModule.Ledger())
	mod := New(roles, economySvc, walletModule.Ledger(), counter, proto, log, opts...)

	sources := []database.Source{
		{Name: savesModule.Name(), FS: savesModule.Migrations()},
		{Name: walletModule.Name(), FS: walletModule.Migrations()},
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
		proto:   proto,
		server:  server,
		saves:   savesModule.Store(),
		roles:   roles,
		economy: economySvc,
		ledger:  walletModule.Ledger(),
		counter: counter,
		now:     time.Now(),
	}
	env.module.Service().now = func() time.Time { return env.now }
	env.seed(t, doc)
	return env
}

func (e *testEnv) seed(t *testing.T, doc map[string]any) {
	t.Helper()
	e.seedAs(t, testAccount, doc)
}

// seedAs 给指定账号 (uuid) 放一份角色档, 供生产环境测试账号断言。
func (e *testEnv) seedAs(t *testing.T, account string, doc map[string]any) {
	t.Helper()
	raw, err := json.Marshal(doc)
	if err != nil {
		t.Fatalf("encoding seed document: %v", err)
	}
	if err := e.saves.PutRoleSave(t.Context(), saves.RoleSave{
		AccountID: account,
		UserID:    testUserID,
		SlotIndex: 1,
		Document:  raw,
	}); err != nil {
		t.Fatalf("PutRoleSave() error = %v", err)
	}
}

// credit 往钱包里放元宝, 供消耗类端点使用。
func (e *testEnv) credit(t *testing.T, currency string, amount int64) {
	t.Helper()
	if _, err := e.ledger.Credit(t.Context(), wallet.Entry{
		IdempotencyKey: "seed-" + currency + "-" + strconv.FormatInt(amount, 10),
		AccountID:      testAccount,
		RoleID:         roleBucket(testUserID),
		Currency:       currency,
		Amount:         amount,
		Reference:      "test seed",
	}); err != nil {
		t.Fatalf("crediting %s: %v", currency, err)
	}
}

// call 发送一条 FZJH03 加密请求并解密应答。
func (e *testEnv) call(t *testing.T, method, path string, body map[string]any) map[string]any {
	t.Helper()
	return e.callAs(t, testAccount, method, path, body)
}

func (e *testEnv) callAs(t *testing.T, uuid, method, path string, body map[string]any) map[string]any {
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
	req.Header.Set("uuid", uuid)
	req.Header.Set("userid", strconv.FormatInt(testUserID, 10))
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

// status 发送同样的加密请求, 但不解密应答, 供 404 这类非业务应答断言。
func (e *testEnv) status(t *testing.T, uuid, method, path string, body map[string]any) (int, []byte) {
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
	req.Header.Set("uuid", uuid)
	req.Header.Set("userid", strconv.FormatInt(testUserID, 10))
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
	return resp.StatusCode, raw
}

func errcode(response map[string]any) int64 {
	value, _ := toInt64(response["errcode"])
	return value
}

func mustData(t *testing.T, response map[string]any) map[string]any {
	t.Helper()
	if code := errcode(response); code != 0 {
		t.Fatalf("errcode = %d, response = %v", code, response)
	}
	data, ok := response["data"].(map[string]any)
	if !ok {
		t.Fatalf("data is %T, want object (response = %v)", response["data"], response)
	}
	return data
}

func mustFail(t *testing.T, response map[string]any) {
	t.Helper()
	if code := errcode(response); code == 0 {
		t.Fatalf("errcode = 0, want failure (response = %v)", response)
	}
	if message, _ := response["errmsg"].(string); message == "" {
		t.Fatalf("errmsg is empty (response = %v)", response)
	}
}

func (e *testEnv) role(t *testing.T) *roledata.Role {
	t.Helper()
	role, err := e.roles.Load(t.Context(), testAccount, testUserID)
	if err != nil {
		t.Fatalf("loading role: %v", err)
	}
	return role
}

func (e *testEnv) items(t *testing.T, itemID string) int64 {
	t.Helper()
	return e.role(t).ItemCount(itemID)
}

func (e *testEnv) currency(t *testing.T, name string) int64 {
	t.Helper()
	return e.role(t).Currency(name)
}

func (e *testEnv) state(t *testing.T) state {
	t.Helper()
	return loadState(e.role(t))
}

// walletEntry 构造一笔测试用的元宝流水。
func walletEntry(key string, amount int64) wallet.Entry {
	return wallet.Entry{
		IdempotencyKey: key,
		AccountID:      testAccount,
		RoleID:         roleBucket(testUserID),
		Currency:       wallet.AccountCurrency,
		Amount:         amount,
		Reference:      "test",
	}
}

func dataInt(t *testing.T, data map[string]any, key string) int64 {
	t.Helper()
	value, ok := data[key]
	if !ok {
		t.Fatalf("data[%q] missing (data = %v)", key, data)
	}
	number, ok := toInt64(value)
	if !ok {
		t.Fatalf("data[%q] is %T, want number", key, value)
	}
	return number
}

func dataList(t *testing.T, data map[string]any, key string) []any {
	t.Helper()
	value, ok := data[key]
	if !ok {
		t.Fatalf("data[%q] missing (data = %v)", key, data)
	}
	list, ok := value.([]any)
	if !ok {
		t.Fatalf("data[%q] is %T, want array", key, value)
	}
	return list
}

func dataMap(t *testing.T, value any) map[string]any {
	t.Helper()
	object, ok := value.(map[string]any)
	if !ok {
		t.Fatalf("value is %T, want object", value)
	}
	return object
}
