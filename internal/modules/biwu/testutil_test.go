package biwu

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

	"aliveranme.io/ff-go-backend/internal/modules/fight"
	"aliveranme.io/ff-go-backend/internal/modules/roledata"
	"aliveranme.io/ff-go-backend/internal/modules/saves"
	"aliveranme.io/ff-go-backend/internal/modules/wallet"
	"aliveranme.io/ff-go-backend/internal/platform/database"
	"aliveranme.io/ff-go-backend/internal/platform/dataver"
	"aliveranme.io/ff-go-backend/internal/platform/protocol"
)

const (
	testAccount = "acct-biwu"
	testUserID  = int64(42)
)

const seededRoleDoc = `{
	"userid": 42,
	"name": "测试侠客",
	"sex": "男",
	"looks": 22,
	"lv": 90,
	"money": 1000,
	"family": {"name": "huashan", "level": 3},
	"items": [],
	"portrait": {"id": "", "lv": 1},
	"equips": {},
	"skills": {}
}`

type fakeClock struct {
	mu  sync.Mutex
	now time.Time
}

func newFakeClock() *fakeClock {
	return &fakeClock{now: time.Date(2026, 12, 23, 12, 0, 0, 0, time.Local)} // Wednesday noon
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
	server *httptest.Server
	proto  *protocol.Store
	saves  *saves.Store
	ledger *wallet.Ledger
	roles  *roledata.Service
	clock  *fakeClock
}

func newTestEnv(t *testing.T) *testEnv {
	t.Helper()
	return newTestEnvWith(t, seededRoleDoc, 1000)
}

func newTestEnvWith(t *testing.T, roleDoc string, yuanbao int64) *testEnv {
	t.Helper()

	env := openTestEnv(t, filepath.Join(t.TempDir(), "biwu.db"), newFakeClock())
	env.seed(t, roleDoc, yuanbao)
	return env
}

func openTestEnv(t *testing.T, path string, clock *fakeClock) *testEnv {
	t.Helper()
	db, err := database.Open(path)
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

	mod, err := New(roles, walletMod.Ledger(), dataver.New(0), proto, log, WithClock(clock.Now))
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	legacy, err := fight.New(roles, walletMod.Ledger(), dataver.New(0), proto, log, fight.WithClock(clock.Now))
	if err != nil {
		t.Fatalf("fight.New() error = %v", err)
	}
	if err := database.Migrate(t.Context(), db,
		database.Source{Name: savesMod.Name(), FS: savesMod.Migrations()},
		database.Source{Name: walletMod.Name(), FS: walletMod.Migrations()},
		database.Source{Name: mod.Name(), FS: mod.Migrations()},
		database.Source{Name: legacy.Name(), FS: legacy.Migrations()},
	); err != nil {
		t.Fatalf("database.Migrate() error = %v", err)
	}

	mux := http.NewServeMux()
	mod.Register(mux)
	legacy.Register(mux)
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)

	return &testEnv{
		module: mod,
		server: server,
		proto:  proto,
		saves:  savesMod.Store(),
		ledger: walletMod.Ledger(),
		roles:  roles,
		clock:  clock,
	}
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

func (e *testEnv) call(t *testing.T, method, path string, body map[string]any) map[string]any {
	t.Helper()
	return e.callAs(t, testAccount, method, path, body)
}

func (e *testEnv) callAs(t *testing.T, accountID string, method, path string, body map[string]any) map[string]any {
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

func (e *testEnv) state(t *testing.T) state {
	t.Helper()
	role, err := e.roles.Load(t.Context(), testAccount, testUserID)
	if err != nil {
		t.Fatalf("loading role: %v", err)
	}
	st, err := loadState(role)
	if err != nil {
		t.Fatalf("loadState() error = %v", err)
	}
	return st
}

func (e *testEnv) updateState(t *testing.T, fn func(*state)) {
	t.Helper()
	err := e.roles.Update(t.Context(), testAccount, testUserID, func(role *roledata.Role) error {
		st, err := loadState(role)
		if err != nil {
			return err
		}
		st.roll(e.clock.Now())
		fn(&st)
		return saveState(role, st)
	})
	if err != nil {
		t.Fatalf("updateState() error = %v", err)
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

func (e *testEnv) yuanbao(t *testing.T) int64 {
	t.Helper()
	balance, err := e.ledger.Balance(t.Context(), testAccount, roleBucket(testUserID), wallet.AccountCurrency)
	if err != nil {
		t.Fatalf("reading yuanbao: %v", err)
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
	return stringAt(response, "errmsg")
}

func intAt(value map[string]any, key string) int64 {
	raw, ok := value[key]
	if !ok {
		return 0
	}
	switch v := raw.(type) {
	case float64:
		return int64(v)
	case json.Number:
		n, _ := v.Int64()
		return n
	case string:
		n, _ := strconv.ParseInt(v, 10, 64)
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

// joinAndFight 上台并打一场, 返回 fid 与战斗 id。
func (e *testEnv) joinAndFight(t *testing.T) (fid, id int64) {
	t.Helper()
	join := mustData(t, e.call(t, http.MethodPost, "/api/v5/join_fight2", nil))
	fid = intAt(join, "fid")
	if fid <= 0 {
		t.Fatalf("join fid = %d, response = %v", fid, join)
	}
	fight := mustData(t, e.call(t, http.MethodPost, "/api/v5/fight2/2", map[string]any{"fid": fid}))
	id = intAt(fight, "id")
	if id <= 0 {
		t.Fatalf("fight id = %d, response = %v", id, fight)
	}
	return fid, id
}
