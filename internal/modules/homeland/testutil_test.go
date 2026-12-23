package homeland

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

const (
	testAccount = "acct-homeland"
	testUserID  = int64(42)
	testMid     = "1"
)

type testEnv struct {
	module  *Module
	proto   *protocol.Store
	server  *httptest.Server
	saves   *saves.Store
	roles   *roledata.Service
	ledger  *wallet.Ledger
	service *Service
	now     time.Time
}

func defaultRoleDoc() map[string]any {
	return map[string]any{
		"userid":  testUserID,
		"dataVer": 3,
		"name":    "测试侠客",
		"lv":      60,
		"zhengqi": 1000,
		"kongfu":  1000,
		"money":   100000,
		"yinpiao": 50000,
		"items": []any{
			map[string]any{"itemId": "zhuozi001", "count": 3},
			map[string]any{"itemId": "menkecard1", "count": 1},
			map[string]any{"itemId": "homebw1", "count": 2},
		},
		"Homeland": map[string]any{
			"fq": map[string]any{
				"fqId": "yangzhou001", "mid": testMid, "dpId": "", "location": "",
			},
		},
		"_homeland": map[string]any{
			"ver": 1,
			"employees": []any{
				map[string]any{
					"rwId": "guanjia1001", "objId": "guanjia1001", "jobType": "guanjia001",
					"name": "李管家", "sex": "男", "age": 40, "looks": 20,
					"modal": "moban001", "character": "xingge004",
					"defaultZhongCheng": 3000, "speedZhongCheng": 1,
					"price": 1500, "price_unit": "yinpiao", "traitVal": 200,
					"shenShi": "", "trait1": "", "trait2": "", "trait3": "",
					"mobanSkill": map[string]any{}, "extra": map[string]any{},
					"mid": testMid, "fjId": "fb319_03",
				},
			},
		},
	}
}

func newTestEnv(t *testing.T, doc map[string]any) *testEnv {
	t.Helper()
	return newTestEnvWith(t, doc, false)
}

// newTestEnvWith builds the module with the official is_production() flag so
// the test backdoor guard can be exercised.
func newTestEnvWith(t *testing.T, doc map[string]any, production bool) *testEnv {
	t.Helper()
	if doc == nil {
		doc = defaultRoleDoc()
	}
	env, _ := openTestEnv(t, filepath.Join(t.TempDir(), "homeland.db"), production)
	env.seed(t, doc)
	if _, err := env.ledger.Credit(t.Context(), wallet.Entry{
		IdempotencyKey: "seed-yuanbao", AccountID: testAccount,
		RoleID: roleBucket(testUserID), Currency: "yuanbao", Amount: 20000,
		Reference: "seed",
	}); err != nil {
		t.Fatalf("seeding yuanbao: %v", err)
	}
	return env
}

func openTestEnv(t *testing.T, dbPath string, production bool) (*testEnv, func()) {
	t.Helper()
	db, err := database.Open(dbPath)
	if err != nil {
		t.Fatalf("database.Open() error = %v", err)
	}
	var cleanup sync.Once
	closeDB := func() {
		cleanup.Do(func() {
			if err := db.Close(); err != nil {
				t.Errorf("closing database: %v", err)
			}
		})
	}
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
	counter := dataver.New(0)
	economySvc := economy.NewService(roles, walletMod.Ledger())
	mod := New(
		roles,
		economySvc,
		walletMod.Ledger(),
		counter,
		proto,
		log,
		WithProduction(production),
		WithLandDatabase(db),
	)

	sources := []database.Source{
		{Name: savesMod.Name(), FS: savesMod.Migrations()},
		{Name: walletMod.Name(), FS: walletMod.Migrations()},
	}
	if migrations := mod.Migrations(); migrations != nil {
		sources = append(sources, database.Source{Name: mod.Name(), FS: migrations})
	}
	if err := database.Migrate(t.Context(), db, sources...); err != nil {
		t.Fatalf("database.Migrate() error = %v", err)
	}

	mux := http.NewServeMux()
	mod.Register(mux)
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)

	env := &testEnv{
		module: mod, proto: proto, server: server,
		saves: savesMod.Store(), roles: roles, ledger: walletMod.Ledger(),
		service: mod.Service(), now: time.Date(2026, 12, 22, 12, 0, 0, 0, time.Local),
	}
	env.service.now = func() time.Time { return env.now }
	return env, func() {
		server.Close()
		closeDB()
	}
}

func (e *testEnv) seedAccount(t *testing.T, account string, doc map[string]any) {
	t.Helper()
	raw, err := json.Marshal(doc)
	if err != nil {
		t.Fatalf("encoding seed document: %v", err)
	}
	if err := e.saves.PutRoleSave(t.Context(), saves.RoleSave{
		AccountID: account, UserID: testUserID, SlotIndex: 1, Document: raw,
	}); err != nil {
		t.Fatalf("PutRoleSave() error = %v", err)
	}
}

func (e *testEnv) seed(t *testing.T, doc map[string]any) {
	t.Helper()
	raw, err := json.Marshal(doc)
	if err != nil {
		t.Fatalf("encoding seed document: %v", err)
	}
	if err := e.saves.PutRoleSave(t.Context(), saves.RoleSave{
		AccountID: testAccount, UserID: testUserID, SlotIndex: 1, Document: raw,
	}); err != nil {
		t.Fatalf("PutRoleSave() error = %v", err)
	}
}

func (e *testEnv) call(t *testing.T, method, path string, body map[string]any) map[string]any {
	t.Helper()
	out, status := e.callAs(t, method, path, body, testAccount)
	if out == nil {
		t.Fatalf("%s %s: status = %d, want an encrypted business response", method, path, status)
	}
	return out
}

// callAs sends the request with a chosen uuid header and also returns the HTTP
// status, so tests can assert the plain 404 the guard writes.
func (e *testEnv) callAs(t *testing.T, method, path string, body map[string]any, account string) (map[string]any, int) {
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
	if resp.StatusCode != http.StatusOK {
		return nil, resp.StatusCode
	}
	decrypted, err := e.proto.DecryptBusiness(raw)
	if err != nil {
		t.Fatalf("decrypting response (%s): %v", raw, err)
	}
	var out map[string]any
	if err := json.Unmarshal(decrypted, &out); err != nil {
		t.Fatalf("decoding response (%s): %v", decrypted, err)
	}
	return out, resp.StatusCode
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
	if _, ok := data["dataVer"]; !ok {
		t.Fatalf("data.dataVer missing (data = %v)", data)
	}
	return data
}

func mustArray(t *testing.T, response map[string]any) []any {
	t.Helper()
	if code := intAt(response, "errcode"); code != 0 {
		t.Fatalf("errcode = %d, response = %v", code, response)
	}
	rows, ok := response["data"].([]any)
	if !ok {
		t.Fatalf("data is %T, want array (response = %v)", response["data"], response)
	}
	return rows
}

func mustFail(t *testing.T, response map[string]any) (int64, string) {
	t.Helper()
	code := intAt(response, "errcode")
	if code == 0 {
		t.Fatalf("errcode = 0, want failure (response = %v)", response)
	}
	message, _ := response["errmsg"].(string)
	if message == "" {
		t.Fatalf("errmsg is empty (response = %v)", response)
	}
	return code, message
}

func (e *testEnv) role(t *testing.T) *roledata.Role {
	t.Helper()
	role, err := e.roles.Load(t.Context(), testAccount, testUserID)
	if err != nil {
		t.Fatalf("loading role: %v", err)
	}
	return role
}

func (e *testEnv) state(t *testing.T) *state {
	t.Helper()
	st, err := loadState(e.role(t))
	if err != nil {
		t.Fatalf("loading state: %v", err)
	}
	return st
}

func (e *testEnv) yinpiao(t *testing.T) int64 {
	t.Helper()
	return e.role(t).Currency("yinpiao")
}

func intAt(body map[string]any, key string) int64 {
	n, _ := toInt64(body[key])
	return n
}

func dataInt(t *testing.T, data map[string]any, key string) int64 {
	t.Helper()
	n, ok := toInt64(data[key])
	if !ok {
		t.Fatalf("data.%s is %T, want number (data = %v)", key, data[key], data)
	}
	return n
}
