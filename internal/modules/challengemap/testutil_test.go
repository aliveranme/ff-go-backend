package challengemap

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

const testDoc = `{"name":"tester"}`

type testEnv struct {
	t      *testing.T
	module *Module
	roles  *roledata.Service
	eco    *economy.Service
	proto  *protocol.Store
	server *httptest.Server
	now    time.Time
}

func newTestEnv(t *testing.T) *testEnv {
	t.Helper()
	db, err := database.Open(filepath.Join(t.TempDir(), "challengemap.db"))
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
		AccountID: "acc", UserID: 1, SlotIndex: 1, Document: []byte(testDoc),
	}); err != nil {
		t.Fatal(err)
	}
	roles := roledata.New(savesMod.Store())
	ledger := wallet.NewLedger(db)
	proto, err := protocol.New(protocol.Config{
		Key: bytes.Repeat([]byte{'k'}, 32),
		IV:  bytes.Repeat([]byte{'i'}, 16),
	})
	if err != nil {
		t.Fatal(err)
	}
	module, err := New(roles, economy.NewService(roles, ledger), dataver.New(1), proto, log)
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	module.Register(mux)
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	env := &testEnv{
		t:      t,
		module: module,
		roles:  roles,
		eco:    module.service.economy,
		proto:  proto,
		server: server,
		now:    time.Date(2026, 12, 22, 12, 0, 0, 0, time.Local),
	}
	module.service.now = func() time.Time { return env.now }
	return env
}

func (e *testEnv) call(method, path string, body any) map[string]any {
	e.t.Helper()
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			e.t.Fatal(err)
		}
		encrypted, err := e.proto.BusinessBytes(raw)
		if err != nil {
			e.t.Fatal(err)
		}
		reader = bytes.NewReader(encrypted)
	}
	req, err := http.NewRequestWithContext(e.t.Context(), method, e.server.URL+path, reader)
	if err != nil {
		e.t.Fatal(err)
	}
	req.Header.Set("uuid", "acc")
	req.Header.Set("userid", "1")
	resp, err := e.server.Client().Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	out, err := io.ReadAll(resp.Body)
	if err != nil {
		e.t.Fatal(err)
	}
	plain, err := e.proto.DecryptBusiness(out)
	if err != nil {
		e.t.Fatalf("decrypt: %v (%s)", err, out)
	}
	var decoded map[string]any
	if err := json.Unmarshal(plain, &decoded); err != nil {
		e.t.Fatalf("decode: %v (%s)", err, plain)
	}
	return decoded
}

func (e *testEnv) role() *roledata.Role {
	e.t.Helper()
	role, err := e.roles.Load(e.t.Context(), "acc", 1)
	if err != nil {
		e.t.Fatal(err)
	}
	return role
}

func (e *testEnv) update(fn func(*roledata.Role) error) {
	e.t.Helper()
	if err := e.roles.Update(e.t.Context(), "acc", 1, fn); err != nil {
		e.t.Fatal(err)
	}
}

// seedAnecdote 写入 _anecdote; day 为空时用当前游戏日。
func (e *testEnv) seedAnecdote(number, max int64, day string) {
	e.t.Helper()
	if day == "" {
		day = gameDay(e.now)
	}
	e.update(func(role *roledata.Role) error {
		role.Doc[anecdoteKey] = map[string]any{
			"number":     number,
			"max_number": max,
			"day":        day,
		}
		return nil
	})
}

func (e *testEnv) anecdote() (int64, int64) {
	e.t.Helper()
	role := e.role()
	value := loadAnecdote(role, e.now)
	return value.Number, value.Max
}

func (e *testEnv) state() *state {
	e.t.Helper()
	st, err := loadState(e.role())
	if err != nil {
		e.t.Fatal(err)
	}
	return st
}

func dataOf(t *testing.T, response map[string]any) map[string]any {
	t.Helper()
	if code := number(response["errcode"]); code != 0 {
		t.Fatalf("errcode = %v, errmsg = %v", response["errcode"], response["errmsg"])
	}
	data, ok := response["data"].(map[string]any)
	if !ok {
		t.Fatalf("response data = %#v", response["data"])
	}
	return data
}

func failOf(t *testing.T, response map[string]any, message string) {
	t.Helper()
	if code := number(response["errcode"]); code != 1 {
		t.Fatalf("errcode = %v, want 1 (%v)", response["errcode"], response["errmsg"])
	}
	if got, _ := response["errmsg"].(string); got != message {
		t.Fatalf("errmsg = %q, want %q", got, message)
	}
}

func number(value any) int64 {
	switch typed := value.(type) {
	case float64:
		return int64(typed)
	case json.Number:
		parsed, _ := typed.Int64()
		return parsed
	case int64:
		return typed
	case string:
		parsed, _ := strconv.ParseInt(typed, 10, 64)
		return parsed
	default:
		return -1
	}
}

func (e *testEnv) enter(mapID string) map[string]any {
	e.t.Helper()
	return e.call(http.MethodPost, "/api/v5/challengemap_enter", map[string]any{"map_id": mapID})
}

func (e *testEnv) confirm(mapID string, consume []any) map[string]any {
	e.t.Helper()
	if consume == nil {
		consume = []any{}
	}
	return e.call(http.MethodPost, "/api/v5/challengemap_confirm_consume", map[string]any{
		"map_id":      mapID,
		"consume_map": consume,
	})
}

func (e *testEnv) finish(mapID string, finishType int64) map[string]any {
	e.t.Helper()
	return e.call(http.MethodPost, "/api/v5/challengemap_finish", map[string]any{
		"map_id":      mapID,
		"finish_type": finishType,
	})
}

func (e *testEnv) award(mapID string, finishType, grantType int64, list []any) map[string]any {
	e.t.Helper()
	if list == nil {
		list = []any{}
	}
	return e.call(http.MethodPost, "/api/v5/challengemap_award", map[string]any{
		"type":            grantType,
		"map_id":          mapID,
		"award_list":      list,
		"finish_type":     finishType,
		"currencyVersion": 1,
	})
}

func (e *testEnv) reenter() map[string]any {
	e.t.Helper()
	return e.call(http.MethodGet, "/api/v5/reenter_challengemap", nil)
}

func (e *testEnv) isCustoms(mapID string) map[string]any {
	e.t.Helper()
	return e.call(http.MethodPost, "/api/v5/challengemap_is_customs", map[string]any{"map_id": mapID})
}

func (e *testEnv) abort(mapID string) map[string]any {
	e.t.Helper()
	body := map[string]any{}
	if mapID != "" {
		body["map_id"] = mapID
	}
	return e.call(http.MethodPost, "/api/v5/challengemap_abort_entry", body)
}

func findAward(t *testing.T, data map[string]any, id string) map[string]any {
	t.Helper()
	list, ok := data["award_list"].([]any)
	if !ok {
		t.Fatalf("award_list = %#v", data["award_list"])
	}
	for _, entry := range list {
		item, ok := entry.(map[string]any)
		if !ok {
			continue
		}
		if item["id"] == id {
			return item
		}
	}
	t.Fatalf("award %q not found in %#v", id, list)
	return nil
}
