package miscextra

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

const testDoc = `{"name":"tester","sex":"男","looks":22,"lv":30,"menpai":"emei","kongfu":100,"money":1200,"yueli":3000,"currencyVersion":7,"bmaterials1":0}`

type testEnv struct {
	t      *testing.T
	module *Module
	saves  *saves.Store
	roles  *roledata.Service
	ledger *wallet.Ledger
	proto  *protocol.Store
	server *httptest.Server
	now    time.Time
}

func newTestEnv(t *testing.T) *testEnv {
	t.Helper()
	db, err := database.Open(filepath.Join(t.TempDir(), "miscextra.db"))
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
	walletMod := wallet.New(db)
	if err := database.Migrate(t.Context(), db, database.Source{Name: walletMod.Name(), FS: walletMod.Migrations()}); err != nil {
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
	module, err := New(roles, economy.NewService(roles, ledger), dataver.New(1), ledger, proto, log)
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
		saves:  savesMod.Store(),
		roles:  roles,
		ledger: ledger,
		proto:  proto,
		server: server,
		now:    time.Date(2026, 8, 1, 12, 0, 0, 0, time.Local),
	}
	module.service.now = func() time.Time { return env.now }
	return env
}

func (e *testEnv) call(method, path string, body any) map[string]any {
	e.t.Helper()
	return e.callAs(roledata.Identity{AccountID: "acc", UserID: 1}, method, path, body)
}

func (e *testEnv) callAs(role roledata.Identity, method, path string, body any) map[string]any {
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
	req.Header.Set("uuid", role.AccountID)
	req.Header.Set("userid", strconv.FormatInt(role.UserID, 10))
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

func (e *testEnv) seedDoc(key string, value any) {
	e.t.Helper()
	e.update(func(role *roledata.Role) error {
		role.Doc[key] = value
		return nil
	})
}

func (e *testEnv) seedFamily(familyID string) {
	e.t.Helper()
	e.seedDoc("family", map[string]any{"name": familyID})
}

func (e *testEnv) credit(currency string, amount int64) {
	e.t.Helper()
	key := "seed:" + currency + ":" + strconv.FormatInt(amount, 10)
	if _, err := e.ledger.Credit(e.t.Context(), wallet.Entry{
		IdempotencyKey: key,
		AccountID:      "acc",
		RoleID:         "1",
		Currency:       currency,
		Amount:         amount,
		Reference:      "test seed",
	}); err != nil {
		e.t.Fatal(err)
	}
}

func (e *testEnv) ledgerBalance(currency string) int64 {
	e.t.Helper()
	balance, err := e.ledger.Balance(e.t.Context(), "acc", "1", currency)
	if err != nil {
		e.t.Fatal(err)
	}
	return balance
}

func (e *testEnv) state() *state {
	e.t.Helper()
	st, err := loadState(e.role())
	if err != nil {
		e.t.Fatal(err)
	}
	return st
}

func (e *testEnv) saveState(fn func(*state)) {
	e.t.Helper()
	e.update(func(role *roledata.Role) error {
		st, err := loadState(role)
		if err != nil {
			return err
		}
		fn(st)
		return saveState(role, st)
	})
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

func listOf(t *testing.T, response map[string]any) []any {
	t.Helper()
	if code := number(response["errcode"]); code != 0 {
		t.Fatalf("errcode = %v, errmsg = %v", response["errcode"], response["errmsg"])
	}
	list, ok := response["data"].([]any)
	if !ok {
		t.Fatalf("response data = %#v", response["data"])
	}
	return list
}

func codeOf(t *testing.T, response map[string]any) int64 {
	t.Helper()
	return number(response["errcode"])
}

func failOf(t *testing.T, response map[string]any, code int64, message string) {
	t.Helper()
	if got := codeOf(t, response); got != code {
		t.Fatalf("errcode = %v, want %d (%v)", response["errcode"], code, response["errmsg"])
	}
	if message != "" {
		if got, _ := response["errmsg"].(string); got != message {
			t.Fatalf("errmsg = %q, want %q", got, message)
		}
	}
}

func objectAt(t *testing.T, value map[string]any, key string) map[string]any {
	t.Helper()
	child, ok := value[key].(map[string]any)
	if !ok {
		t.Fatalf("%s = %#v, want object", key, value[key])
	}
	return child
}

func intAt(t *testing.T, value map[string]any, key string) int64 {
	t.Helper()
	if _, exists := value[key]; !exists {
		t.Fatalf("%s missing in %#v", key, value)
	}
	return number(value[key])
}
