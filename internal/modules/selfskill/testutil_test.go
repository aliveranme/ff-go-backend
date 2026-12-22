package selfskill

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"sync"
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
	testAccount = "acct-selfskill"
	testUserID  = int64(783783)
	testYuanbao = int64(500_000)
)

const seededRoleDoc = `{"userid":783783,"money":0,"yuanbao":0,"items":[]}`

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

// fixedRandom 让创作/抽取可复现: f 控制成功率掷骰, i64 控制品质/模板选择。
type fixedRandom struct {
	f   float64
	n   int
	i64 int64
}

func (r fixedRandom) Float64() float64 { return r.f }
func (r fixedRandom) IntN(n int) int {
	if n <= 0 {
		return 0
	}
	return r.n % n
}
func (r fixedRandom) Int64N(n int64) int64 {
	if n <= 0 {
		return 0
	}
	return r.i64 % n
}

type testEnv struct {
	t      *testing.T
	module *Module
	server *httptest.Server
	proto  *protocol.Store
	roles  *roledata.Service
	saves  *saves.Store
	ledger *wallet.Ledger
	clock  *testClock
}

func newTestEnv(t *testing.T, opts ...Option) *testEnv {
	return newTestEnvWithBalance(t, testYuanbao, opts...)
}

func newTestEnvWithBalance(t *testing.T, balance int64, opts ...Option) *testEnv {
	t.Helper()
	db, err := database.Open(filepath.Join(t.TempDir(), "selfskill.db"))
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
	roles := roledata.New(savesMod.Store())
	clock := &testClock{now: time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)}

	all := []Option{WithClock(clock.Now), WithRandom(fixedRandom{f: 0, i64: 14})}
	all = append(all, opts...)
	module, err := New(roles, walletMod.Ledger(), dataver.New(1), mustProtocol(t), log, all...)
	if err != nil {
		t.Fatal(err)
	}
	if err := database.Migrate(t.Context(), db,
		database.Source{Name: savesMod.Name(), FS: savesMod.Migrations()},
		database.Source{Name: walletMod.Name(), FS: walletMod.Migrations()},
	); err != nil {
		t.Fatal(err)
	}
	if err := savesMod.Store().PutRoleSave(t.Context(), saves.RoleSave{
		AccountID: testAccount,
		UserID:    testUserID,
		SlotIndex: 1,
		Document:  []byte(seededRoleDoc),
	}); err != nil {
		t.Fatal(err)
	}
	if balance > 0 {
		if _, err := walletMod.Ledger().Credit(t.Context(), wallet.Entry{
			IdempotencyKey: "seed-yuanbao",
			AccountID:      testAccount,
			RoleID:         roleBucket(testUserID),
			Currency:       wallet.AccountCurrency,
			Amount:         balance,
			Reference:      "test-seed",
		}); err != nil {
			t.Fatal(err)
		}
	}
	mux := http.NewServeMux()
	module.Register(mux)
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)

	env := &testEnv{
		t:      t,
		module: module,
		server: server,
		proto:  module.proto,
		roles:  roles,
		saves:  savesMod.Store(),
		ledger: walletMod.Ledger(),
		clock:  clock,
	}
	return env
}

func mustProtocol(t *testing.T) *protocol.Store {
	t.Helper()
	proto, err := protocol.New(protocol.Config{
		Key: bytes.Repeat([]byte{'k'}, 32),
		IV:  bytes.Repeat([]byte{'i'}, 16),
	})
	if err != nil {
		t.Fatal(err)
	}
	return proto
}

// call 发一次 FZJH03 加密请求并解出应答。
func (e *testEnv) call(method, path string, body any) map[string]any {
	e.t.Helper()
	plain := []byte("{}")
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			e.t.Fatal(err)
		}
		plain = encoded
	}
	encrypted, err := e.proto.BusinessBytes(plain)
	if err != nil {
		e.t.Fatal(err)
	}
	req, err := http.NewRequestWithContext(e.t.Context(), method, e.server.URL+path, bytes.NewReader(encrypted))
	if err != nil {
		e.t.Fatal(err)
	}
	req.Header.Set("uuid", testAccount)
	req.Header.Set("userid", strconv.FormatInt(testUserID, 10))
	resp, err := e.server.Client().Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer func() {
		if err := resp.Body.Close(); err != nil {
			e.t.Errorf("closing response: %v", err)
		}
	}()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		e.t.Fatal(err)
	}
	decrypted, err := e.proto.DecryptBusiness(raw)
	if err != nil {
		e.t.Fatalf("decrypt (%s): %v", raw, err)
	}
	var out map[string]any
	if err := json.Unmarshal(decrypted, &out); err != nil {
		e.t.Fatalf("decode (%s): %v", decrypted, err)
	}
	return out
}

func (e *testEnv) callPath(pattern string, body any) map[string]any {
	e.t.Helper()
	method, path, ok := splitPattern(pattern)
	if !ok {
		e.t.Fatalf("bad pattern %q", pattern)
	}
	return e.call(method, path, body)
}

func splitPattern(pattern string) (method, path string, ok bool) {
	for i := 0; i < len(pattern); i++ {
		if pattern[i] == ' ' {
			return pattern[:i], pattern[i+1:], true
		}
	}
	return "", "", false
}

func mustData(t *testing.T, response map[string]any) map[string]any {
	t.Helper()
	if code := intAt(response, "errcode"); code != 0 {
		t.Fatalf("errcode = %v (%v), want 0; response = %v", code, response["errmsg"], response)
	}
	data, ok := response["data"].(map[string]any)
	if !ok {
		t.Fatalf("data = %T, want object; response = %v", response["data"], response)
	}
	return data
}

func mustErr(t *testing.T, response map[string]any, code int, contains string) {
	t.Helper()
	if got := intAt(response, "errcode"); got != int64(code) {
		t.Fatalf("errcode = %v (%v), want %d; response = %v", got, response["errmsg"], code, response)
	}
	if contains != "" {
		message, _ := response["errmsg"].(string)
		if !bytes.Contains([]byte(message), []byte(contains)) {
			t.Fatalf("errmsg = %q, want contains %q", message, contains)
		}
	}
}

func intAt(response map[string]any, key string) int64 {
	value, _ := toInt64(response[key])
	return value
}

func (e *testEnv) role() *roledata.Role {
	e.t.Helper()
	role, err := e.roles.Load(e.t.Context(), testAccount, testUserID)
	if err != nil {
		e.t.Fatal(err)
	}
	return role
}

// state 读取 (必要时初始化) _selfskill。
func (e *testEnv) state() map[string]any {
	e.t.Helper()
	role := e.role()
	st, err := loadState(role)
	if err != nil {
		e.t.Fatal(err)
	}
	return st.doc
}

// mutate 修改 _selfskill 文档。
func (e *testEnv) mutate(fn func(map[string]any)) {
	e.t.Helper()
	if err := e.roles.Update(e.t.Context(), testAccount, testUserID, func(role *roledata.Role) error {
		st, err := loadState(role)
		if err != nil {
			return err
		}
		fn(st.doc)
		st.normalize()
		return st.save(role)
	}); err != nil {
		e.t.Fatal(err)
	}
}

func (e *testEnv) balance() int64 {
	e.t.Helper()
	balance, err := e.ledger.Balance(e.t.Context(), testAccount, roleBucket(testUserID), wallet.AccountCurrency)
	if err != nil {
		e.t.Fatal(err)
	}
	return balance
}

func listOf(t *testing.T, value any) []map[string]any {
	t.Helper()
	raw, ok := value.([]any)
	if !ok {
		t.Fatalf("value = %T, want array", value)
	}
	out := make([]map[string]any, 0, len(raw))
	for _, entry := range raw {
		item, ok := entry.(map[string]any)
		if !ok {
			t.Fatalf("entry = %T, want object", entry)
		}
		out = append(out, item)
	}
	return out
}

// buildZhaos 造 n 条字段自洽的招式, 用于封顶/成书用例。
func buildZhaos(t *testing.T, templateID int64, n int) []any {
	t.Helper()
	out := make([]any, 0, n)
	for i := 1; i <= n; i++ {
		out = append(out, map[string]any{
			"index":      i,
			"name":       "测试招式",
			"colorId":    int64(1),
			"dscId":      int64(1),
			"lv":         int64(30),
			"quality":    int64(1),
			"useType":    int64(0),
			"templateId": templateID,
			"atkAffixs":  []any{},
			"defAffixs":  []any{},
		})
	}
	return out
}

// seedCreating 写入一本正在创作的武学; zhaoTemplate 必须与 methods 同三型。
func (e *testEnv) seedCreating(methods, skillID, zhaoTemplate int64, zhaoCount int) {
	e.t.Helper()
	e.mutate(func(doc map[string]any) {
		doc["creating"] = map[string]any{
			"id":         "1",
			"templateId": skillID,
			"methods":    methods,
			"name":       "无名武学",
			"colorId":    int64(1),
			"outputType": int64(1),
			"createDay":  e.clock.Now().Format("2006-01-02"),
			"zhaos":      buildZhaos(e.t, zhaoTemplate, zhaoCount),
			"unlocks":    []any{},
		}
	})
}

// mutateInherit 写入 _inheritskin 子档, 验证卷轴加成与清理。
func (e *testEnv) mutateInherit(doc map[string]any) {
	e.t.Helper()
	raw, err := json.Marshal(doc)
	if err != nil {
		e.t.Fatal(err)
	}
	if err := e.roles.Update(e.t.Context(), testAccount, testUserID, func(role *roledata.Role) error {
		role.SetString(inheritStateKey, string(raw))
		return nil
	}); err != nil {
		e.t.Fatal(err)
	}
}

// seedBooks 写入 n 本已完成书籍。
func (e *testEnv) seedBooks(n int) {
	e.t.Helper()
	e.mutate(func(doc map[string]any) {
		books := make([]any, 0, n)
		for i := 1; i <= n; i++ {
			books = append(books, map[string]any{
				"id":         strconv.Itoa(i),
				"templateId": int64(1),
				"methods":    int64(1001),
				"name":       "旧书" + strconv.Itoa(i),
				"colorId":    int64(1),
				"outputType": int64(1),
				"zhaos":      buildZhaos(e.t, 10010, 6),
				"unlocks":    []any{},
			})
		}
		doc["books"] = books
	})
}

func mustCatalog(t *testing.T) *Catalog {
	t.Helper()
	catalog, err := loadCatalog()
	if err != nil {
		t.Fatal(err)
	}
	return catalog
}

func zhaoAt(t *testing.T, book map[string]any, index int) map[string]any {
	t.Helper()
	zhaos := listOf(t, book["zhaos"])
	if index < 1 || index > len(zhaos) {
		t.Fatalf("zhao index %d out of range (%d)", index, len(zhaos))
	}
	return zhaos[index-1]
}
