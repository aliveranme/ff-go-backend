package shenbing

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"testing"

	"aliveranme.io/ff-go-backend/internal/modules/economy"
	"aliveranme.io/ff-go-backend/internal/modules/roledata"
	"aliveranme.io/ff-go-backend/internal/modules/saves"
	"aliveranme.io/ff-go-backend/internal/modules/wallet"
	"aliveranme.io/ff-go-backend/internal/platform/database"
	"aliveranme.io/ff-go-backend/internal/platform/dataver"
	"aliveranme.io/ff-go-backend/internal/platform/protocol"
)

const (
	testAccount = "acct-shenbing"
	testUserID  = int64(7)
)

type testEnv struct {
	t      *testing.T
	module *Module
	roles  *roledata.Service
	ledger *wallet.Ledger
	proto  *protocol.Store
	server *httptest.Server
	db     *sql.DB
	store  *saves.Store
}

func newTestEnv(t *testing.T, doc string) *testEnv {
	t.Helper()
	db, err := database.Open(filepath.Join(t.TempDir(), "shenbing.db"))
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
	migrations, err := fs.Sub(migrationsFS, "migrations")
	if err != nil {
		t.Fatal(err)
	}
	if err := database.Migrate(t.Context(), db,
		database.Source{Name: savesMod.Name(), FS: savesMod.Migrations()},
		database.Source{Name: walletMod.Name(), FS: walletMod.Migrations()},
		database.Source{Name: "shenbing", FS: migrations},
	); err != nil {
		t.Fatal(err)
	}
	if err := savesMod.Store().PutRoleSave(t.Context(), saves.RoleSave{
		AccountID: testAccount, UserID: testUserID, SlotIndex: 1, Document: []byte(doc),
	}); err != nil {
		t.Fatal(err)
	}
	roles := roledata.New(savesMod.Store())
	ledger := wallet.NewLedger(db)
	economySvc := economy.NewService(roles, ledger)
	proto, err := protocol.New(protocol.Config{
		Key: bytes.Repeat([]byte{'k'}, 32),
		IV:  bytes.Repeat([]byte{'i'}, 16),
	})
	if err != nil {
		t.Fatal(err)
	}
	module, err := New(db, roles, economySvc, dataver.New(1), proto, log)
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	module.Register(mux)
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	return &testEnv{t: t, module: module, roles: roles, ledger: ledger, proto: proto, server: server, db: db, store: savesMod.Store()}
}

func (e *testEnv) call(method, path string, body any) map[string]any {
	e.t.Helper()
	return e.callAs(method, path, body, testUserID)
}

func (e *testEnv) callAs(method, path string, body any, userID int64) map[string]any {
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
	req.Header.Set("uuid", testAccount)
	req.Header.Set("userid", strconv.FormatInt(userID, 10))
	resp, err := e.server.Client().Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	encrypted, err := io.ReadAll(resp.Body)
	if err != nil {
		e.t.Fatal(err)
	}
	plain, err := e.proto.DecryptBusiness(encrypted)
	if err != nil {
		e.t.Fatalf("decrypt: %v (%s)", err, encrypted)
	}
	var decoded map[string]any
	if err := json.Unmarshal(plain, &decoded); err != nil {
		e.t.Fatalf("decode: %v (%s)", err, plain)
	}
	return decoded
}

func (e *testEnv) roleDoc(t *testing.T) map[string]any {
	t.Helper()
	role, err := e.roles.Load(t.Context(), testAccount, testUserID)
	if err != nil {
		t.Fatalf("loading role: %v", err)
	}
	return role.Doc
}

func (e *testEnv) seedWeapon(t *testing.T, weapon map[string]any) {
	t.Helper()
	err := e.roles.Update(t.Context(), testAccount, testUserID, func(role *roledata.Role) error {
		items := roleWeapons(role)
		items = append(items, weapon)
		setRoleWeapons(role, items)
		return nil
	})
	if err != nil {
		t.Fatalf("seeding weapon: %v", err)
	}
}

func errcode(response map[string]any) int64 {
	value, _ := asInt64(response["errcode"])
	return value
}

func dataOf(t *testing.T, response map[string]any) map[string]any {
	t.Helper()
	if code := errcode(response); code != 0 {
		t.Fatalf("errcode = %d, errmsg = %v (response = %v)", code, response["errmsg"], response)
	}
	data, ok := response["data"].(map[string]any)
	if !ok {
		t.Fatalf("data = %#v, want object (response = %v)", response["data"], response)
	}
	return data
}

func intOf(t *testing.T, object map[string]any, key string) int64 {
	t.Helper()
	value, ok := asInt64(object[key])
	if !ok {
		t.Fatalf("%q is %#v, want number (object = %v)", key, object[key], object)
	}
	return value
}
