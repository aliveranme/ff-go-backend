package groupfight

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

	"aliveranme.io/ff-go-backend/internal/modules/economy"
	"aliveranme.io/ff-go-backend/internal/modules/roledata"
	"aliveranme.io/ff-go-backend/internal/modules/saves"
	"aliveranme.io/ff-go-backend/internal/modules/wallet"
	"aliveranme.io/ff-go-backend/internal/platform/database"
	"aliveranme.io/ff-go-backend/internal/platform/dataver"
	"aliveranme.io/ff-go-backend/internal/platform/protocol"
)

const testAccount = "acct-groupfight"

type fakeClock struct {
	mu  sync.Mutex
	now time.Time
}

func newFakeClock() *fakeClock {
	return &fakeClock{now: time.Date(2026, 12, 23, 12, 0, 0, 0, time.Local)}
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *fakeClock) Set(now time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = now
}

func (c *fakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

type testEnv struct {
	module  *Module
	server  *httptest.Server
	proto   *protocol.Store
	saves   *saves.Store
	ledger  *wallet.Ledger
	roles   *roledata.Service
	economy *economy.Service
	clock   *fakeClock
	stop    func()
}

func roleDoc(userID int64, name string) string {
	doc := map[string]any{
		"userid": userID,
		"name":   name,
		"sex":    "男",
		"looks":  25,
		"lv":     90,
		"money":  1000,
		"family": map[string]any{"name": "huashan", "level": 3},
		"items":  []any{},
		"equips": map[string]any{},
		"skills": map[string]any{},
	}
	raw, err := json.Marshal(doc)
	if err != nil {
		panic(err)
	}
	return string(raw)
}

func newTestEnv(t *testing.T, yuanbao int64, userIDs ...int64) *testEnv {
	t.Helper()
	if len(userIDs) == 0 {
		userIDs = []int64{42}
	}

	env := openTestEnv(t, filepath.Join(t.TempDir(), "groupfight.db"), newFakeClock())
	for _, userID := range userIDs {
		env.seedRole(t, testAccount, userID, "侠客"+strconv.FormatInt(userID, 10))
	}
	if yuanbao > 0 {
		if _, err := env.ledger.Credit(t.Context(), wallet.Entry{
			IdempotencyKey: "seed-yuanbao",
			AccountID:      testAccount,
			RoleID:         "42",
			Currency:       wallet.AccountCurrency,
			Amount:         yuanbao,
			Reference:      "test-seed",
		}); err != nil {
			t.Fatalf("seeding yuanbao: %v", err)
		}
	}
	return env
}

func openTestEnv(t *testing.T, path string, clock *fakeClock, opts ...Option) *testEnv {
	t.Helper()
	db, err := database.Open(path)
	if err != nil {
		t.Fatalf("database.Open() error = %v", err)
	}
	closeDB := sync.OnceFunc(func() {
		if err := db.Close(); err != nil {
			t.Errorf("closing database: %v", err)
		}
	})
	t.Cleanup(closeDB)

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
	eco := economy.NewService(roles, walletMod.Ledger())
	opts = append([]Option{WithClock(clock.Now), WithRand(func(int) int { return 0 })}, opts...)
	mod, err := New(roles, eco, walletMod.Ledger(), dataver.New(0), proto, log, opts...)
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
		module:  mod,
		server:  server,
		proto:   proto,
		saves:   savesMod.Store(),
		ledger:  walletMod.Ledger(),
		roles:   roles,
		economy: eco,
		clock:   clock,
		stop: func() {
			server.Close()
			closeDB()
		},
	}
}

func (e *testEnv) seedRole(t *testing.T, accountID string, userID int64, name string) {
	t.Helper()
	if err := e.saves.PutRoleSave(t.Context(), saves.RoleSave{
		AccountID: accountID,
		UserID:    userID,
		SlotIndex: 1,
		Document:  []byte(roleDoc(userID, name)),
	}); err != nil {
		t.Fatalf("PutRoleSave(%q/%d) error = %v", accountID, userID, err)
	}
}

func (e *testEnv) call(t *testing.T, userID int64, method, path string, body map[string]any) map[string]any {
	t.Helper()
	return e.callAs(t, testAccount, userID, method, path, body)
}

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

func (e *testEnv) state(t *testing.T, userID int64) state {
	t.Helper()
	return e.stateAs(t, testAccount, userID)
}

func (e *testEnv) stateAs(t *testing.T, accountID string, userID int64) state {
	t.Helper()
	role, err := e.roles.Load(t.Context(), accountID, userID)
	if err != nil {
		t.Fatalf("loading role %d: %v", userID, err)
	}
	st, err := loadState(role)
	if err != nil {
		t.Fatalf("loadState(%d) error = %v", userID, err)
	}
	return st
}

func (e *testEnv) updateState(t *testing.T, userID int64, fn func(*state)) {
	t.Helper()
	err := e.roles.Update(t.Context(), testAccount, userID, func(role *roledata.Role) error {
		st, err := loadState(role)
		if err != nil {
			return err
		}
		fn(&st)
		return saveState(role, st)
	})
	if err != nil {
		t.Fatalf("updateState(%d) error = %v", userID, err)
	}
}

func (e *testEnv) item(t *testing.T, userID int64, itemID string) int64 {
	t.Helper()
	item, err := e.economy.Item(t.Context(), testAccount, userID, itemID)
	if err != nil {
		t.Fatalf("Item(%q) error = %v", itemID, err)
	}
	return item.Count
}

func (e *testEnv) yuanbao(t *testing.T) int64 {
	t.Helper()
	balance, err := e.ledger.Balance(t.Context(), testAccount, "42", wallet.AccountCurrency)
	if err != nil {
		t.Fatalf("reading yuanbao: %v", err)
	}
	return balance
}

func (e *testEnv) join(t *testing.T, userID int64) map[string]any {
	t.Helper()
	return mustData(t, e.call(t, userID, http.MethodGet, "/api/v5/join_room", nil))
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
	return stringAt(response, "errmsg")
}

func intAt(value map[string]any, key string) int64 {
	raw, ok := value[key]
	if !ok {
		return 0
	}
	switch typed := raw.(type) {
	case float64:
		return int64(typed)
	case json.Number:
		n, _ := typed.Int64()
		return n
	case string:
		n, _ := strconv.ParseInt(typed, 10, 64)
		return n
	default:
		return 0
	}
}

func stringAt(value map[string]any, key string) string {
	raw, ok := value[key]
	if !ok {
		return ""
	}
	text, _ := raw.(string)
	return text
}

func boolAt(value map[string]any, key string) bool {
	raw, ok := value[key]
	if !ok {
		return false
	}
	flag, _ := raw.(bool)
	return flag
}

func objectAt(t *testing.T, value map[string]any, key string) map[string]any {
	t.Helper()
	object, ok := value[key].(map[string]any)
	if !ok {
		t.Fatalf("%s is %T, want object (value = %v)", key, value[key], value)
	}
	return object
}

func listAt(t *testing.T, value map[string]any, key string) []any {
	t.Helper()
	list, ok := value[key].([]any)
	if !ok {
		t.Fatalf("%s is %T, want array (value = %v)", key, value[key], value)
	}
	return list
}
