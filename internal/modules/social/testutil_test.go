package social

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
	testAccount = "acct-social"
	testUserID  = int64(42)
	// friendUserID 是同一账号下的第二个角色 (默认收礼人解析口径)。
	friendUserID = int64(43)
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
		"family":          map[string]any{"name": "shaolin", "level": 1},
	}
}

func friendRoleDoc() map[string]any {
	return map[string]any{
		"userid": friendUserID,
		"name":   "同门好友",
		"items":  []any{},
	}
}

func newTestEnv(t *testing.T, doc map[string]any) *testEnv {
	t.Helper()
	if doc == nil {
		doc = defaultRoleDoc()
	}
	db, err := database.Open(filepath.Join(t.TempDir(), "social.db"))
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
	mod := New(roles, economySvc, walletModule.Ledger(), counter, proto, log)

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
	env.module.Service().SetClock(func() time.Time { return env.now })
	env.seed(t, doc)
	return env
}

// seed 写入主角色档 (slot 1)。
func (e *testEnv) seed(t *testing.T, doc map[string]any) {
	t.Helper()
	e.seedRole(t, doc, 1)
}

// seedRole 写入指定槽位的角色档。
func (e *testEnv) seedRole(t *testing.T, doc map[string]any, slot int) {
	t.Helper()
	raw, err := json.Marshal(doc)
	if err != nil {
		t.Fatalf("encoding seed document: %v", err)
	}
	userID := testUserID
	if value, ok := toInt64(doc["userid"]); ok && value != testUserID {
		userID = value
	}
	if err := e.saves.PutRoleSave(t.Context(), saves.RoleSave{
		AccountID: testAccount,
		UserID:    userID,
		SlotIndex: slot,
		Document:  raw,
	}); err != nil {
		t.Fatalf("PutRoleSave() error = %v", err)
	}
}

// call 发送一条 FZJH03 加密请求并解密应答 (主角色身份)。
func (e *testEnv) call(t *testing.T, method, path string, body map[string]any) map[string]any {
	t.Helper()
	return e.callAs(t, method, path, body, testUserID)
}

// callAs 以指定角色身份发送请求。
func (e *testEnv) callAs(t *testing.T, method, path string, body map[string]any, userID int64) map[string]any {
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
	req.Header.Set("uuid", testAccount)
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
		t.Fatalf("data is %T, want object (%v)", response["data"], response)
	}
	return data
}

func mustList(t *testing.T, response map[string]any) []any {
	t.Helper()
	if code := errcode(response); code != 0 {
		t.Fatalf("errcode = %d, response = %v", code, response)
	}
	list, ok := response["data"].([]any)
	if !ok {
		t.Fatalf("data is %T, want array (%v)", response["data"], response)
	}
	return list
}

func mustFail(t *testing.T, response map[string]any) {
	t.Helper()
	if code := errcode(response); code == 0 {
		t.Fatalf("expected failure, got success: %v", response)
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

func (e *testEnv) friendRole(t *testing.T) *roledata.Role {
	t.Helper()
	role, err := e.roles.Load(t.Context(), testAccount, friendUserID)
	if err != nil {
		t.Fatalf("loading friend role: %v", err)
	}
	return role
}

func dataInt(t *testing.T, data map[string]any, key string) int64 {
	t.Helper()
	value, ok := toInt64(data[key])
	if !ok {
		t.Fatalf("data[%q] is %T, want number (%v)", key, data[key], data)
	}
	return value
}

func dataList(t *testing.T, data map[string]any, key string) []any {
	t.Helper()
	list, ok := data[key].([]any)
	if !ok {
		t.Fatalf("data[%q] is %T, want array (%v)", key, data[key], data)
	}
	return list
}

func dataMap(t *testing.T, value any) map[string]any {
	t.Helper()
	row, ok := value.(map[string]any)
	if !ok {
		t.Fatalf("value is %T, want object (%v)", value, value)
	}
	return row
}

func dataString(t *testing.T, data map[string]any, key string) string {
	t.Helper()
	text, ok := data[key].(string)
	if !ok {
		t.Fatalf("data[%q] is %T, want string (%v)", key, data[key], data)
	}
	return text
}
