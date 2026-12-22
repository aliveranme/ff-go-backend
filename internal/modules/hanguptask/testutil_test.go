package hanguptask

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

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
	"aliveranme.io/ff-go-backend/internal/modules/saves"
	"aliveranme.io/ff-go-backend/internal/platform/database"
	"aliveranme.io/ff-go-backend/internal/platform/dataver"
	"aliveranme.io/ff-go-backend/internal/platform/protocol"
)

const (
	testAccount = "acc"
	testUserID  = int64(1)
	testDoc     = `{"name":"tester","sex":"男","looks":22,"lv":30,"menpai":"emei","kongfu":100,"money":1200,"yinpiao":10,"currencyVersion":3}`
)

type testEnv struct {
	t      *testing.T
	module *Module
	roles  *roledata.Service
	saves  *saves.Store
	proto  *protocol.Store
	server *httptest.Server
	now    time.Time
}

func newTestEnv(t *testing.T) *testEnv {
	t.Helper()
	db, err := database.Open(filepath.Join(t.TempDir(), "hanguptask.db"))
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
	if err := database.Migrate(t.Context(), db, database.Source{Name: savesMod.Name(), FS: savesMod.Migrations()}); err != nil {
		t.Fatal(err)
	}
	if err := savesMod.Store().PutRoleSave(t.Context(), saves.RoleSave{
		AccountID: testAccount, UserID: testUserID, SlotIndex: 1, Document: []byte(testDoc),
	}); err != nil {
		t.Fatal(err)
	}
	roles := roledata.New(savesMod.Store())
	proto, err := protocol.New(protocol.Config{
		Key: bytes.Repeat([]byte{'k'}, 32),
		IV:  bytes.Repeat([]byte{'i'}, 16),
	})
	if err != nil {
		t.Fatal(err)
	}
	env := &testEnv{
		t:     t,
		roles: roles,
		saves: savesMod.Store(),
		proto: proto,
		now:   time.Date(2026, 8, 1, 12, 0, 0, 0, time.Local),
	}
	module, err := New(roles, dataver.New(1), proto, log, WithClock(func() time.Time { return env.now }))
	if err != nil {
		t.Fatal(err)
	}
	env.module = module
	mux := http.NewServeMux()
	module.Register(mux)
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	env.server = server
	return env
}

func (e *testEnv) call(method, path string, body any) map[string]any {
	e.t.Helper()
	response, status := e.callStatus(method, path, body)
	if status != http.StatusOK {
		e.t.Fatalf("%s %s status = %d, want 200", method, path, status)
	}
	return response
}

func (e *testEnv) callStatus(method, path string, body any) (map[string]any, int) {
	e.t.Helper()
	plain := []byte("{}")
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			e.t.Fatalf("encoding request body: %v", err)
		}
		plain = encoded
	}
	encrypted, err := e.proto.BusinessBytes(plain)
	if err != nil {
		e.t.Fatalf("encrypting request: %v", err)
	}
	req, err := http.NewRequestWithContext(e.t.Context(), method, e.server.URL+path, bytes.NewReader(encrypted))
	if err != nil {
		e.t.Fatalf("creating request: %v", err)
	}
	req.Header.Set("uuid", testAccount)
	req.Header.Set("userid", strconv.FormatInt(testUserID, 10))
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
	if resp.StatusCode != http.StatusOK {
		return nil, resp.StatusCode
	}
	decrypted, err := e.proto.DecryptBusiness(raw)
	if err != nil {
		e.t.Fatalf("decrypting response (%s): %v", raw, err)
	}
	var out map[string]any
	if err := json.Unmarshal(decrypted, &out); err != nil {
		e.t.Fatalf("decoding response (%s): %v", decrypted, err)
	}
	return out, resp.StatusCode
}

func (e *testEnv) advance(d time.Duration) { e.now = e.now.Add(d) }

func (e *testEnv) update(fn func(*roledata.Role) error) {
	e.t.Helper()
	if err := e.roles.Update(e.t.Context(), testAccount, testUserID, fn); err != nil {
		e.t.Fatalf("updating role: %v", err)
	}
}

func (e *testEnv) role() *roledata.Role {
	e.t.Helper()
	role, err := e.roles.Load(e.t.Context(), testAccount, testUserID)
	if err != nil {
		e.t.Fatalf("loading role: %v", err)
	}
	return role
}

func (e *testEnv) state() *state {
	e.t.Helper()
	st, err := loadState(e.role())
	if err != nil {
		e.t.Fatalf("loading state: %v", err)
	}
	return st
}

func (e *testEnv) setYashi(expiry int64) {
	e.t.Helper()
	e.update(func(role *roledata.Role) error {
		shop, ok := role.Doc["_shop"].(map[string]any)
		if !ok {
			shop = map[string]any{}
			role.Doc["_shop"] = shop
		}
		privilege, ok := shop["privilege"].(map[string]any)
		if !ok {
			privilege = map[string]any{}
			shop["privilege"] = privilege
		}
		privilege["yashi_expired_time"] = expiry
		return nil
	})
}

func codeOf(t *testing.T, response map[string]any) int64 {
	t.Helper()
	return intAt(t, response, "errcode")
}

func dataOf(t *testing.T, response map[string]any) map[string]any {
	t.Helper()
	data, ok := response["data"].(map[string]any)
	if !ok {
		t.Fatalf("data is %T, want object (response = %v)", response["data"], response)
	}
	return data
}

// arrayDataOf 读形如 get_hangUp_yashi_time 的数组 data; dataVer 在封套上。
func arrayDataOf(t *testing.T, response map[string]any) []map[string]any {
	t.Helper()
	if code := codeOf(t, response); code != 0 {
		t.Fatalf("errcode = %d, errmsg = %v, want 0", code, response["errmsg"])
	}
	if _, ok := response["dataVer"]; !ok {
		t.Fatalf("envelope dataVer missing (response = %v)", response)
	}
	raw, ok := response["data"].([]any)
	if !ok {
		t.Fatalf("data is %T, want array (response = %v)", response["data"], response)
	}
	out := make([]map[string]any, 0, len(raw))
	for _, entry := range raw {
		item, ok := entry.(map[string]any)
		if !ok {
			t.Fatalf("data entry is %T, want object", entry)
		}
		out = append(out, item)
	}
	return out
}

func mustOK(t *testing.T, response map[string]any) map[string]any {
	t.Helper()
	if code := codeOf(t, response); code != 0 {
		t.Fatalf("errcode = %d, errmsg = %v, want 0", code, response["errmsg"])
	}
	data := dataOf(t, response)
	if _, ok := data["dataVer"]; !ok {
		t.Fatalf("data.dataVer missing (data = %v)", data)
	}
	return data
}

func failOf(t *testing.T, response map[string]any, code int64, message string) {
	t.Helper()
	if got := codeOf(t, response); got != code {
		t.Fatalf("errcode = %d, want %d (response = %v)", got, code, response)
	}
	if message != "" {
		if got, _ := response["errmsg"].(string); got != message {
			t.Fatalf("errmsg = %q, want %q", got, message)
		}
	}
}

func intAt(t *testing.T, object map[string]any, key string) int64 {
	t.Helper()
	value, ok := toInt64(object[key])
	if !ok {
		t.Fatalf("%s is %T, want number (object = %v)", key, object[key], object)
	}
	return value
}

func numberAt(t *testing.T, object map[string]any, key string) float64 {
	t.Helper()
	switch value := object[key].(type) {
	case float64:
		return value
	case json.Number:
		parsed, err := value.Float64()
		if err != nil {
			t.Fatalf("%s = %v, want number", key, value)
		}
		return parsed
	default:
		t.Fatalf("%s is %T, want number (object = %v)", key, object[key], object)
		return 0
	}
}

func objectAt(t *testing.T, object map[string]any, key string) map[string]any {
	t.Helper()
	value, ok := object[key].(map[string]any)
	if !ok {
		t.Fatalf("%s is %T, want object (object = %v)", key, object[key], object)
	}
	return value
}

// freshState 用新的 roledata.Service 重新读存档, 验证状态真的落盘。
func (e *testEnv) freshState() *state {
	e.t.Helper()
	role, err := roledata.New(e.saves).Load(e.t.Context(), testAccount, testUserID)
	if err != nil {
		e.t.Fatalf("reloading role: %v", err)
	}
	st, err := loadState(role)
	if err != nil {
		e.t.Fatalf("loading persisted state: %v", err)
	}
	return st
}
