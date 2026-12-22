package mapshop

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
	testAccount = "acct-mapshop"
	testUserID  = int64(42)
)

type testEnv struct {
	module *Module
	proto  *protocol.Store
	server *httptest.Server
	saves  *saves.Store
	roles  *roledata.Service
	ledger *wallet.Ledger
	now    time.Time
}

func defaultRoleDoc() map[string]any {
	return map[string]any{
		"userid":       testUserID,
		"dataVer":      3,
		"name":         "测试侠客",
		"lv":           60,
		"money":        100000,
		"yinpiao":      50000,
		"prestige":     1234,
		"isChangeName": "Y",
		"items":        []any{},
	}
}

func newTestEnv(t *testing.T, doc map[string]any, yuanbao int64) *testEnv {
	t.Helper()
	if doc == nil {
		doc = defaultRoleDoc()
	}
	db, err := database.Open(filepath.Join(t.TempDir(), "mapshop.db"))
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
	counter := dataver.New(0)
	economySvc := economy.NewService(roles, walletMod.Ledger())
	mod := New(roles, economySvc, walletMod.Ledger(), counter, proto, log)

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
		now: time.Date(2026, 12, 22, 12, 0, 0, 0, time.Local),
	}
	env.module.service.now = func() time.Time { return env.now }
	env.seed(t, doc)
	if yuanbao > 0 {
		if _, err := env.ledger.Credit(t.Context(), wallet.Entry{
			IdempotencyKey: "seed-yuanbao", AccountID: testAccount,
			RoleID: roleBucket(testUserID), Currency: "yuanbao", Amount: yuanbao,
			Reference: "seed",
		}); err != nil {
			t.Fatalf("seeding yuanbao: %v", err)
		}
	}
	return env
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
	balance, err := e.ledger.Balance(t.Context(), testAccount, roleBucket(testUserID), "yuanbao")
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
	return code, message
}

func intAt(object map[string]any, key string) int64 {
	raw, ok := object[key]
	if !ok {
		return 0
	}
	switch typed := raw.(type) {
	case float64:
		return int64(typed)
	case json.Number:
		value, _ := typed.Int64()
		return value
	case int64:
		return typed
	case int:
		return int64(typed)
	case string:
		value, _ := strconv.ParseInt(typed, 10, 64)
		return value
	default:
		return 0
	}
}
