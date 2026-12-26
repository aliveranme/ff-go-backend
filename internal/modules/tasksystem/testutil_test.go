package tasksystem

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
	testAccount = "acct-tasksystem"
	testUserID  = int64(1)
	testYuanbao = int64(1000)
)

type testClock struct{ now time.Time }

func (c *testClock) Now() time.Time { return c.now }

type testEnv struct {
	module *Module
	proto  *protocol.Store
	server *httptest.Server
	saves  *saves.Store
	ledger *wallet.Ledger
	roles  *roledata.Service
	clock  *testClock
	log    *slog.Logger
}

// newTestEnv 起一套临时 SQLite + 内嵌迁移 + 合成协议密钥的任务系统栈。
func newTestEnv(t *testing.T, now time.Time) *testEnv {
	t.Helper()
	db, err := database.Open(filepath.Join(t.TempDir(), "tasksystem.db"))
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
	clock := &testClock{now: now}
	mod, err := New(roles, economy.NewService(roles, walletMod.Ledger()), nil,
		proto, dataver.New(1), log,
		WithClock(clock.Now),
		WithPeerDirectory(NewRolePeerDirectory(db)))
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}

	if err := database.Migrate(t.Context(), db,
		database.Source{Name: savesMod.Name(), FS: savesMod.Migrations()},
		database.Source{Name: walletMod.Name(), FS: walletMod.Migrations()},
		database.Source{Name: mod.Name(), FS: mod.Migrations()},
	); err != nil {
		t.Fatalf("database.Migrate() error = %v", err)
	}

	mux := http.NewServeMux()
	mod.Register(mux)
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)

	return &testEnv{
		module: mod,
		proto:  proto,
		server: server,
		saves:  savesMod.Store(),
		ledger: walletMod.Ledger(),
		roles:  roles,
		clock:  clock,
		log:    log,
	}
}

// seedRole 写入一份角色存档。
func (e *testEnv) seedRole(t *testing.T, accountID string, userID int64, document string) {
	t.Helper()
	if err := e.saves.PutRoleSave(t.Context(), saves.RoleSave{
		AccountID: accountID,
		UserID:    userID,
		SlotIndex: 1,
		Document:  []byte(document),
	}); err != nil {
		t.Fatalf("PutRoleSave(%s/%d) error = %v", accountID, userID, err)
	}
}

// seedSelf 写入主角色并给钱包充元宝 (元宝真源是账本)。
func (e *testEnv) seedSelf(t *testing.T) {
	t.Helper()
	e.seedRole(t, testAccount, testUserID,
		`{"userid":1,"name":"Self","lv":600,"menpai":"huashan","family":{"name":"huashan","level":3},"currencyVersion":2}`)
	if _, err := e.ledger.Credit(t.Context(), wallet.Entry{
		IdempotencyKey: "seed-yuanbao",
		AccountID:      testAccount,
		RoleID:         "1",
		Currency:       wallet.AccountCurrency,
		Amount:         testYuanbao,
		Reference:      "test-seed",
	}); err != nil {
		t.Fatalf("seeding yuanbao: %v", err)
	}
}

// seedPeers 写入 n 名同门玩家 (各自独立账号, 避免角色槽上限)。
func (e *testEnv) seedPeers(t *testing.T, n int) {
	t.Helper()
	for i := range n {
		userID := int64(i + 2)
		document := `{"userid":` + strconv.FormatInt(userID, 10) +
			`,"name":"Peer` + strconv.Itoa(i+1) +
			`","lv":500,"menpai":"huashan","family":{"name":"huashan","level":4}}`
		e.seedRole(t, "peer"+strconv.Itoa(i+1), userID, document)
	}
}

// call 发一次 FZJH03 加密请求并解出应答。
func (e *testEnv) call(t *testing.T, path string, body map[string]any) map[string]any {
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
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, e.server.URL+path, bytes.NewReader(encrypted))
	if err != nil {
		t.Fatalf("creating request: %v", err)
	}
	req.Header.Set("uuid", testAccount)
	req.Header.Set("userid", strconv.FormatInt(testUserID, 10))
	resp, err := e.server.Client().Do(req)
	if err != nil {
		t.Fatalf("POST %s: %v", path, err)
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

// call 发一次 FZJH03 加密 POST 请求并解出应答。
func (e *testEnv) callGet(t *testing.T, path string, body map[string]any) map[string]any {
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
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, e.server.URL+path, bytes.NewReader(encrypted))
	if err != nil {
		t.Fatalf("creating request: %v", err)
	}
	req.Header.Set("uuid", testAccount)
	req.Header.Set("userid", strconv.FormatInt(testUserID, 10))
	resp, err := e.server.Client().Do(req)
	if err != nil {
		t.Fatalf("GET %s: %v", path, err)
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

// mustData 断言 errcode 为 0 并返回 data 对象。
func mustData(t *testing.T, response map[string]any) map[string]any {
	t.Helper()
	if code := numberAt(response, "errcode"); code != 0 {
		t.Fatalf("errcode = %v, response = %v", response["errcode"], response)
	}
	data, ok := response["data"].(map[string]any)
	if !ok {
		t.Fatalf("data is %T, want object (response = %v)", response["data"], response)
	}
	return data
}

// mustErr 断言业务失败并返回 errcode。
func mustErr(t *testing.T, response map[string]any) int64 {
	t.Helper()
	code := numberAt(response, "errcode")
	if code == 0 {
		t.Fatalf("errcode = 0, want failure (response = %v)", response)
	}
	if msg, _ := response["errmsg"].(string); msg == "" {
		t.Fatalf("missing errmsg (response = %v)", response)
	}
	return code
}

func numberAt(object map[string]any, key string) int64 {
	switch v := object[key].(type) {
	case float64:
		return int64(v)
	case json.Number:
		n, _ := v.Int64()
		return n
	case int64:
		return v
	}
	return 0
}

// roleCurrency 读角色档里的某币种余额。
func (e *testEnv) roleCurrency(t *testing.T, currency string) int64 {
	t.Helper()
	role, err := e.roles.Load(t.Context(), testAccount, testUserID)
	if err != nil {
		t.Fatalf("loading role: %v", err)
	}
	return role.Currency(currency)
}

// yuanbao 读钱包余额。
func (e *testEnv) yuanbao(t *testing.T) int64 {
	t.Helper()
	balance, err := e.ledger.Balance(t.Context(), testAccount, "1", wallet.AccountCurrency)
	if err != nil {
		t.Fatalf("reading yuanbao: %v", err)
	}
	return balance
}

// taskList 从应答里取 task_list 数组。
func taskList(t *testing.T, data map[string]any) []map[string]any {
	t.Helper()
	raw, ok := data["task_list"].([]any)
	if !ok {
		t.Fatalf("task_list is %T (data = %v)", data["task_list"], data)
	}
	out := make([]map[string]any, 0, len(raw))
	for _, item := range raw {
		row, ok := item.(map[string]any)
		if !ok {
			t.Fatalf("task_list row is %T", item)
		}
		out = append(out, row)
	}
	return out
}

// callAs 以指定账号/角色身份发送加密请求 (用于验证镜像/跨角色账)。
func (e *testEnv) callAs(t *testing.T, accountID string, userID int64, method, path string, body map[string]any) map[string]any {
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
	req.Header.Set("uuid", accountID)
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
