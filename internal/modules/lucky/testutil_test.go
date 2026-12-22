package lucky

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

	"aliveranme.io/ff-go-backend/internal/modules/economy"
	"aliveranme.io/ff-go-backend/internal/modules/roledata"
	"aliveranme.io/ff-go-backend/internal/modules/saves"
	"aliveranme.io/ff-go-backend/internal/modules/wallet"
	"aliveranme.io/ff-go-backend/internal/platform/database"
	"aliveranme.io/ff-go-backend/internal/platform/dataver"
	"aliveranme.io/ff-go-backend/internal/platform/protocol"
)

const (
	testAccount = "acct-lucky"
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
}

func defaultRoleDoc() map[string]any {
	return map[string]any{
		"userid":          testUserID,
		"name":            "测试侠客",
		"dataVer":         3,
		"currencyVersion": 2,
		"sex":             "男",
		"items":           []any{},
		"haoyuntongbao":   0,
	}
}

func newTestEnv(t *testing.T, doc map[string]any, opts ...Option) *testEnv {
	t.Helper()
	if doc == nil {
		doc = defaultRoleDoc()
	}
	db, err := database.Open(filepath.Join(t.TempDir(), "lucky.db"))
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
	mod := New(roles, economySvc, counter, proto, log, opts...)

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
	}
	env.seed(t, testAccount, doc)
	return env
}

func (e *testEnv) seed(t *testing.T, account string, doc map[string]any) {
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

func roleBucket(userID int64) string { return strconv.FormatInt(userID, 10) }

// call 发送一条 FZJH03 加密请求并解密应答。
func (e *testEnv) call(t *testing.T, method, path string, body map[string]any) map[string]any {
	t.Helper()
	return e.callAs(t, testAccount, method, path, body)
}

func (e *testEnv) callAs(t *testing.T, uuid, method, path string, body map[string]any) map[string]any {
	t.Helper()
	response, err := e.request(uuid, method, path, body)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	return response
}

// request 与 callAs 相同, 但把失败作为 error 返回, 方便并发测试在 goroutine 里调用。
func (e *testEnv) request(uuid, method, path string, body map[string]any) (map[string]any, error) {
	plain := []byte("{}")
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		plain = encoded
	}
	encrypted, err := e.proto.BusinessBytes(plain)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequest(method, e.server.URL+path, bytes.NewReader(encrypted))
	if err != nil {
		return nil, err
	}
	req.Header.Set("uuid", uuid)
	req.Header.Set("userid", strconv.FormatInt(testUserID, 10))
	resp, err := e.server.Client().Do(req)
	if err != nil {
		return nil, err
	}
	defer func() {
		_ = resp.Body.Close()
	}()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	decrypted, err := e.proto.DecryptBusiness(raw)
	if err != nil {
		return nil, err
	}
	var out map[string]any
	if err := json.Unmarshal(decrypted, &out); err != nil {
		return nil, err
	}
	return out, nil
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
	req, err := http.NewRequest(method, e.server.URL+path, bytes.NewReader(encrypted))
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

func mustFail(t *testing.T, response map[string]any, message string) {
	t.Helper()
	if code := errcode(response); code == 0 {
		t.Fatalf("errcode = 0, want failure (response = %v)", response)
	}
	if got, _ := response["errmsg"].(string); got != message {
		t.Fatalf("errmsg = %q, want %q (response = %v)", got, message, response)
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

func (e *testEnv) role(t *testing.T) *roledata.Role {
	t.Helper()
	role, err := e.roles.Load(t.Context(), testAccount, testUserID)
	if err != nil {
		t.Fatalf("loading role: %v", err)
	}
	return role
}

func (e *testEnv) state(t *testing.T) state {
	t.Helper()
	return loadState(e.role(t))
}
