package fist

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"sync"
	"testing"
	"time"

	"aliveranme.io/ff-go-backend/internal/modules/mailbox"
	"aliveranme.io/ff-go-backend/internal/modules/roledata"
	"aliveranme.io/ff-go-backend/internal/modules/saves"
	"aliveranme.io/ff-go-backend/internal/modules/wallet"
	"aliveranme.io/ff-go-backend/internal/platform/database"
	"aliveranme.io/ff-go-backend/internal/platform/dataver"
	"aliveranme.io/ff-go-backend/internal/platform/protocol"
)

const (
	testAccount = "acct-fist"
	testUserID  = int64(42)
	testYuanbao = int64(100_000)
)

const seededRoleDoc = `{
	"userid": 42,
	"dataVer": 3,
	"jing": 500,
	"jingMax": 500,
	"lianGongTiLi": 100,
	"money": 100000,
	"items": []
}`

// fakeClock 是并发安全的可控时钟。
type fakeClock struct {
	mu  sync.Mutex
	now time.Time
}

func newFakeClock() *fakeClock {
	return &fakeClock{now: time.Unix(1_800_000_000, 0)}
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *fakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

type testEnv struct {
	module *Module
	mux    *http.ServeMux
	server *httptest.Server
	proto  *protocol.Store
	saves  *saves.Store
	ledger *wallet.Ledger
	roles  *roledata.Service
	clock  *fakeClock
}

func newTestEnv(t *testing.T) *testEnv {
	t.Helper()
	return newTestEnvWith(t, seededRoleDoc, testYuanbao)
}

func newTestEnvWith(t *testing.T, roleDoc string, yuanbao int64) *testEnv {
	t.Helper()

	db, err := database.Open(filepath.Join(t.TempDir(), "fist.db"))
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
	clock := newFakeClock()

	mod, err := New(roles, walletMod.Ledger(), proto, log,
		WithClock(clock.Now),
		WithRand(func() float64 { return 0 }),
		WithDataVer(dataver.New(0)),
	)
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

	env := &testEnv{
		module: mod,
		mux:    mux,
		server: server,
		proto:  proto,
		saves:  savesMod.Store(),
		ledger: walletMod.Ledger(),
		roles:  roles,
		clock:  clock,
	}
	env.seed(t, roleDoc, yuanbao)
	return env
}

func (e *testEnv) seed(t *testing.T, roleDoc string, yuanbao int64) {
	t.Helper()
	if err := e.saves.PutRoleSave(t.Context(), saves.RoleSave{
		AccountID: testAccount,
		UserID:    testUserID,
		SlotIndex: 1,
		Document:  []byte(roleDoc),
	}); err != nil {
		t.Fatalf("PutRoleSave() error = %v", err)
	}
	if yuanbao > 0 {
		if _, err := e.ledger.Credit(t.Context(), wallet.Entry{
			IdempotencyKey: "seed-yuanbao",
			AccountID:      testAccount,
			RoleID:         roleBucket(testUserID),
			Currency:       wallet.AccountCurrency,
			Amount:         yuanbao,
			Reference:      "test-seed",
		}); err != nil {
			t.Fatalf("seeding yuanbao: %v", err)
		}
	}
}

// call 发一次 FZJH03 加密请求并解出应答。
func (e *testEnv) call(t *testing.T, method, path string, body map[string]any) map[string]any {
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

// updateState 直接改服务端状态, 用于测试前置数据 (如 accpoint/characterPoint)。
func (e *testEnv) updateState(t *testing.T, fn func(*state)) {
	t.Helper()
	err := e.roles.Update(t.Context(), testAccount, testUserID, func(role *roledata.Role) error {
		st, err := loadState(role)
		if err != nil {
			return err
		}
		fn(&st)
		return saveState(role, st)
	})
	if err != nil {
		t.Fatalf("updateState() error = %v", err)
	}
}

func (e *testEnv) roleItems(t *testing.T, itemID string) int64 {
	t.Helper()
	role, err := e.roles.Load(t.Context(), testAccount, testUserID)
	if err != nil {
		t.Fatalf("loading role: %v", err)
	}
	return role.ItemCount(itemID)
}

func (e *testEnv) yuanbao(t *testing.T) int64 {
	t.Helper()
	balance, err := e.ledger.Balance(t.Context(), testAccount, roleBucket(testUserID), wallet.AccountCurrency)
	if err != nil {
		t.Fatalf("reading yuanbao balance: %v", err)
	}
	return balance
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

func mustErr(t *testing.T, response map[string]any, code int64) string {
	t.Helper()
	if got := intAt(response, "errcode"); got != code {
		t.Fatalf("errcode = %d, want %d (response = %v)", got, code, response)
	}
	message, _ := response["errmsg"].(string)
	return message
}

func intAt(object map[string]any, key string) int64 {
	value, ok := object[key]
	if !ok {
		return 0
	}
	number, _ := toInt64(value)
	return number
}

func objectAt(t *testing.T, object map[string]any, key string) map[string]any {
	t.Helper()
	value, ok := object[key].(map[string]any)
	if !ok {
		t.Fatalf("%s is %T, want object (%v)", key, object[key], object[key])
	}
	return value
}

func arrayAt(t *testing.T, object map[string]any, key string) []any {
	t.Helper()
	value, ok := object[key].([]any)
	if !ok {
		t.Fatalf("%s is %T, want array (%v)", key, object[key], object[key])
	}
	return value
}

func objectsOf(t *testing.T, value []any) []map[string]any {
	t.Helper()
	out := make([]map[string]any, 0, len(value))
	for _, entry := range value {
		object, ok := entry.(map[string]any)
		if !ok {
			t.Fatalf("entry is %T, want object", entry)
		}
		out = append(out, object)
	}
	return out
}

func findTask(t *testing.T, list []any, taskID string) map[string]any {
	t.Helper()
	for _, entry := range objectsOf(t, list) {
		if entry["taskId"] == taskID {
			return entry
		}
	}
	t.Fatalf("task %s not found", taskID)
	return nil
}

// testMailer 记录被投递的系统邮件。
type testMailer struct {
	title   string
	content string
	items   []mailbox.SystemItem
	fail    bool
}

func (m *testMailer) Deliver(_ context.Context, _ string, _ int64, title, contents string, items []mailbox.SystemItem) (int64, error) {
	m.title, m.content, m.items = title, contents, append([]mailbox.SystemItem(nil), items...)
	if m.fail {
		return 0, errTestMail
	}
	return 1, nil
}

var errTestMail = errors.New("test mail failure")
