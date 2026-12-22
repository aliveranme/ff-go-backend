package battle

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"testing"

	"aliveranme.io/ff-go-backend/internal/modules/account"
	"aliveranme.io/ff-go-backend/internal/modules/roledata"
	"aliveranme.io/ff-go-backend/internal/modules/saves"
	"aliveranme.io/ff-go-backend/internal/platform/database"
	"aliveranme.io/ff-go-backend/internal/platform/dataver"
	"aliveranme.io/ff-go-backend/internal/platform/protocol"
)

const (
	testAccount = "acct-battle"
	testChannel = "wudong"
)

type testEnv struct {
	module  *Module
	server  *httptest.Server
	proto   *protocol.Store
	saves   *saves.Store
	roles   *roledata.Service
	userID  int64
	account string
	t       *testing.T
}

// newTestEnv 起一套临时 SQLite + saves/account 迁移 + 合成协议的完整栈。
func newTestEnv(t *testing.T, opts ...Option) *testEnv {
	t.Helper()
	db, err := database.Open(filepath.Join(t.TempDir(), "battle.db"))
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
	accountMod := account.New(db, savesMod.Store(), nil, proto, log)
	if err := database.Migrate(t.Context(), db,
		database.Source{Name: savesMod.Name(), FS: savesMod.Migrations()},
		database.Source{Name: accountMod.Name(), FS: accountMod.Migrations()},
	); err != nil {
		t.Fatalf("database.Migrate() error = %v", err)
	}
	accountStore := account.NewStore(db)
	if err := accountStore.EnsureAccount(t.Context(), testAccount, testChannel); err != nil {
		t.Fatalf("EnsureAccount() error = %v", err)
	}
	userID, err := accountStore.CreateRole(t.Context(), testAccount, "tester")
	if err != nil {
		t.Fatalf("CreateRole() error = %v", err)
	}
	roles := roledata.New(savesMod.Store())
	mod, err := New(db, roles, dataver.New(1), proto, log, opts...)
	if err != nil {
		t.Fatalf("battle.New() error = %v", err)
	}
	mux := http.NewServeMux()
	mod.Register(mux)
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)

	env := &testEnv{
		module:  mod,
		server:  server,
		proto:   proto,
		saves:   savesMod.Store(),
		roles:   roles,
		userID:  userID,
		account: testAccount,
		t:       t,
	}
	doc := fmt.Sprintf(`{
		"userid": %d,
		"name": "tester",
		"sex": "男",
		"lv": 30,
		"age": 18,
		"money": 1200,
		"looks": 22,
		"str": 40,
		"int": 35,
		"con": 38,
		"dex": 41,
		"jing": 100,
		"jingMax": 150,
		"qi": 500,
		"qiMax": 800,
		"exp": 1234,
		"pot": 3,
		"familyName": "wudang",
		"familyLevel": 2,
		"isChangeName": "N"
	}`, userID)
	if err := savesMod.Store().PutRoleSave(t.Context(), saves.RoleSave{
		AccountID: testAccount,
		UserID:    userID,
		SlotIndex: 1,
		Document:  []byte(doc),
	}); err != nil {
		t.Fatalf("PutRoleSave() error = %v", err)
	}
	return env
}

func (e *testEnv) call(method, path string, body any) map[string]any {
	e.t.Helper()
	return e.callHeaders(method, path, body, map[string]string{
		"uuid":     e.account,
		"userid":   strconv.FormatInt(e.userID, 10),
		"platform": "android",
		"channel":  testChannel,
		"ver":      "2.1.02",
	})
}

func (e *testEnv) callHeaders(method, path string, body any, headers map[string]string) map[string]any {
	e.t.Helper()
	plain := []byte("{}")
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			e.t.Fatalf("encoding request body: %v", err)
		}
		plain = encoded
	}
	return e.callRaw(method, path, plain, headers)
}

func (e *testEnv) callRaw(method, path string, plain []byte, headers map[string]string) map[string]any {
	e.t.Helper()
	encrypted, err := e.proto.BusinessBytes(plain)
	if err != nil {
		e.t.Fatalf("encrypting request: %v", err)
	}
	req, err := http.NewRequestWithContext(e.t.Context(), method, e.server.URL+path, bytes.NewReader(encrypted))
	if err != nil {
		e.t.Fatalf("creating request: %v", err)
	}
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	resp, err := e.server.Client().Do(req)
	if err != nil {
		e.t.Fatalf("%s %s: %v", method, path, err)
	}
	defer func() {
		if err := resp.Body.Close(); err != nil {
			e.t.Errorf("closing response: %v", err)
		}
	}()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		e.t.Fatalf("reading response: %v", err)
	}
	decrypted, err := e.proto.DecryptBusiness(raw)
	if err != nil {
		e.t.Fatalf("decrypting response (%s): %v", raw, err)
	}
	var out map[string]any
	if err := json.Unmarshal(decrypted, &out); err != nil {
		e.t.Fatalf("decoding response (%s): %v", decrypted, err)
	}
	return out
}

// freshState 用同一 roledata.Service 重新读档, 验证状态真的落盘。
func (e *testEnv) freshState(t *testing.T) *state {
	t.Helper()
	role, err := e.roles.Load(t.Context(), e.account, e.userID)
	if err != nil {
		t.Fatalf("loading role: %v", err)
	}
	st, err := loadState(role)
	if err != nil {
		t.Fatalf("loadState() error = %v", err)
	}
	return st
}

func (e *testEnv) update(t *testing.T, fn func(*roledata.Role) error) {
	t.Helper()
	if err := e.roles.Update(t.Context(), e.account, e.userID, fn); err != nil {
		t.Fatalf("updating role: %v", err)
	}
}

func dataOf(t *testing.T, response map[string]any) map[string]any {
	t.Helper()
	mustOK(t, response)
	data, ok := response["data"].(map[string]any)
	if !ok {
		t.Fatalf("data is %T, want object: %v", response["data"], response)
	}
	return data
}

func mustOK(t *testing.T, response map[string]any) map[string]any {
	t.Helper()
	if code := intAt(response, "errcode"); code != 0 {
		t.Fatalf("errcode = %d, response = %v", code, response)
	}
	return response
}

func failOf(t *testing.T, response map[string]any, code int64, message string) {
	t.Helper()
	if got := intAt(response, "errcode"); got != code {
		t.Fatalf("errcode = %d, want %d, response = %v", got, code, response)
	}
	if got := textAt(response, "errmsg"); got != message {
		t.Fatalf("errmsg = %q, want %q, response = %v", got, message, response)
	}
}

func intAt(container map[string]any, key string) int64 {
	value, ok := container[key]
	if !ok {
		return 0
	}
	n, _ := toInt64(value)
	return n
}

func textAt(container map[string]any, key string) string {
	value, ok := container[key].(string)
	if !ok {
		return ""
	}
	return value
}
