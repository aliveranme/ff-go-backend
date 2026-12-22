package inheritskin

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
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
	testAccount = "acct-inheritskin"
	testUserID  = int64(42)
	testYuanbao = int64(10_000)
)

// seededRoleDoc 是一份带养成进度、书页武学、皮肤货币与自创道具的最小存档。
const seededRoleDoc = `{
	"userid": 42,
	"name": "叶知秋",
	"lv": 1000,
	"dataVer": 7,
	"currencyVersion": 2,
	"inheritCount": 0,
	"inherit": {
		"physique": 100, "physiqueMax": 100,
		"noema": 100, "noemaMax": 100,
		"morality": 100, "moralityMax": 100,
		"temperament": 100, "temperamentMax": 100,
		"intimacy": 40
	},
	"canghuangling": 1000,
	"amartial": 10,
	"bmartial": 10,
	"zhengqi": 12,
	"xingzhen": {"effectsCount": {"zhengqi": {"zhen1": 2}}},
	"skills": {
		"skillA": {"exp": 10},
		"skillB": {"exp": 20},
		"sectSkill": {"exp": 5}
	},
	"bookSkills": {"skills": {
		"skillA": {"belong": 0},
		"skillB": {"belong": 1},
		"sectSkill": {"belong": 1}
	}},
	"_misc": {"prop": {"chuangzuodaoju001": 2, "gailiangshengpin001": 1}}
}`

// testClock 是可推进的时钟。
type testClock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *testClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *testClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

type testEnv struct {
	module *Module
	server *httptest.Server
	proto  *protocol.Store
	saves  *saves.Store
	ledger *wallet.Ledger
	roles  *roledata.Service
	store  *Store
	clock  *testClock
}

// newTestEnv 起一套临时 SQLite + 内嵌迁移 + 合成协议密钥的完整传承栈。
func newTestEnv(t *testing.T, opts ...Option) *testEnv {
	t.Helper()

	db, err := database.Open(filepath.Join(t.TempDir(), "inheritskin.db"))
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
	clock := &testClock{now: time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)}

	all := []Option{WithClock(clock.Now)}
	all = append(all, opts...)
	mod := New(db, roles, walletMod.Ledger(), savesMod.Store(), nil, dataver.New(1), proto, log, all...)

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
		server: server,
		proto:  proto,
		saves:  savesMod.Store(),
		ledger: walletMod.Ledger(),
		roles:  roles,
		store:  mod.Service().store,
		clock:  clock,
	}
	env.seed(t)
	return env
}

// seed 写入角色存档并给钱包充元宝。
func (e *testEnv) seed(t *testing.T) {
	t.Helper()
	if err := e.saves.PutRoleSave(t.Context(), saves.RoleSave{
		AccountID: testAccount,
		UserID:    testUserID,
		SlotIndex: 1,
		Document:  []byte(seededRoleDoc),
	}); err != nil {
		t.Fatalf("PutRoleSave() error = %v", err)
	}
	if _, err := e.ledger.Credit(t.Context(), wallet.Entry{
		IdempotencyKey: "seed-yuanbao",
		AccountID:      testAccount,
		RoleID:         roleBucket(testUserID),
		Currency:       wallet.AccountCurrency,
		Amount:         testYuanbao,
		Reference:      "test-seed",
	}); err != nil {
		t.Fatalf("seeding yuanbao: %v", err)
	}
}

// call 发一次 FZJH03 加密请求并解出应答 (body 可以是对象或数组)。
func (e *testEnv) call(t *testing.T, method, path string, body any) map[string]any {
	t.Helper()
	return e.callAs(t, testAccount, testUserID, method, path, body)
}

// callAs 以指定账号/userid 发请求。
func (e *testEnv) callAs(t *testing.T, account string, userID int64, method, path string, body any) map[string]any {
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

// mustData 断言 errcode 为 0 并返回 data 对象。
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

// mustErr 断言应答的 errcode 与短语。
func mustErr(t *testing.T, response map[string]any, code int, contains string) {
	t.Helper()
	if got := intAt(response, "errcode"); got != int64(code) {
		t.Fatalf("errcode = %d, want %d (response = %v)", got, code, response)
	}
	if contains == "" {
		return
	}
	message, _ := response["errmsg"].(string)
	if !bytes.Contains([]byte(message), []byte(contains)) {
		t.Fatalf("errmsg = %q, want it to contain %q", message, contains)
	}
}

func intAt(response map[string]any, key string) int64 {
	value, ok := response[key]
	if !ok {
		return 0
	}
	n, _ := numberValue(value)
	return n
}

// role 读取当前角色档。
func (e *testEnv) role(t *testing.T, userID int64) *roledata.Role {
	t.Helper()
	role, err := e.roles.Load(t.Context(), testAccount, userID)
	if err != nil {
		t.Fatalf("loading role %d: %v", userID, err)
	}
	return role
}

// state 读取角色档里的 _inheritskin 账。
func (e *testEnv) state(t *testing.T, userID int64) roleState {
	t.Helper()
	return loadState(e.role(t, userID))
}

// propCount 读取 _misc.prop 里某件道具的数量。
func (e *testEnv) propCount(t *testing.T, propID string) int64 {
	t.Helper()
	return propsOf(e.role(t, testUserID))[propID]
}

// yuanbao 读钱包余额。
func (e *testEnv) yuanbao(t *testing.T) int64 {
	t.Helper()
	balance, err := e.ledger.Balance(t.Context(), testAccount, roleBucket(testUserID), wallet.AccountCurrency)
	if err != nil {
		t.Fatalf("reading yuanbao balance: %v", err)
	}
	return balance
}

// testPath 把官方路由模板里的 {name} 换成实际值。
func testPath(pattern, segment string) string {
	open := strings.Index(pattern, "{")
	if open < 0 {
		return pattern
	}
	close := strings.Index(pattern[open:], "}")
	if close < 0 {
		return pattern
	}
	return pattern[:open] + segment + pattern[open+close+1:]
}

// listOf 把应答数组转成对象列表。
func listOf(t *testing.T, value any) []map[string]any {
	t.Helper()
	raw, ok := value.([]any)
	if !ok {
		t.Fatalf("value is %T, want array (%v)", value, value)
	}
	out := make([]map[string]any, 0, len(raw))
	for _, entry := range raw {
		object, ok := entry.(map[string]any)
		if !ok {
			t.Fatalf("entry is %T, want object", entry)
		}
		out = append(out, object)
	}
	return out
}

// stubMail 是 MailRewards 的测试替身。
type stubMail struct {
	rewards mailbox.Rewards
	err     error
}

func (s stubMail) RewardsList(context.Context, string, int64) (mailbox.Rewards, error) {
	return s.rewards, s.err
}
