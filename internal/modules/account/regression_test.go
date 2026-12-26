package account

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"testing"

	"aliveranme.io/ff-go-backend/internal/modules/saves"
	"aliveranme.io/ff-go-backend/internal/modules/wallet"
	"aliveranme.io/ff-go-backend/internal/platform/database"
	"aliveranme.io/ff-go-backend/internal/platform/protocol"
)

type regEnv struct {
	t      *testing.T
	proto  *protocol.Store
	server *httptest.Server
	db     *sql.DB
	saves  *saves.Store
	mod    *Module
}

func newRegEnv(t *testing.T) *regEnv {
	t.Helper()
	db, err := database.Open(filepath.Join(t.TempDir(), "account-regression.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	proto, err := protocol.New(protocol.Config{
		Key: bytes.Repeat([]byte{'k'}, 32),
		IV:  bytes.Repeat([]byte{'i'}, 16),
	})
	if err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	savesMod := saves.New(db, proto, log)
	walletMod := wallet.New(db)
	mod := New(db, savesMod.Store(), walletMod.Ledger(), proto, log)
	if err := database.Migrate(t.Context(), db,
		database.Source{Name: mod.Name(), FS: mod.Migrations()},
		database.Source{Name: savesMod.Name(), FS: savesMod.Migrations()},
		database.Source{Name: walletMod.Name(), FS: walletMod.Migrations()},
	); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mod.Register(mux)
	savesMod.Register(mux)
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	return &regEnv{t: t, proto: proto, server: server, db: db, saves: savesMod.Store(), mod: mod}
}

func (e *regEnv) call(method, path, accountID string, userID int64, body []byte) map[string]any {
	e.t.Helper()
	var reader io.Reader
	if body != nil {
		encrypted, err := e.proto.BusinessBytes(body)
		if err != nil {
			e.t.Fatal(err)
		}
		reader = bytes.NewReader(encrypted)
	}
	req, err := http.NewRequestWithContext(e.t.Context(), method, e.server.URL+path, reader)
	if err != nil {
		e.t.Fatal(err)
	}
	req.Header.Set("uuid", accountID)
	req.Header.Set("userid", strconv.FormatInt(userID, 10))
	resp, err := e.server.Client().Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		e.t.Fatal(err)
	}
	plain, err := e.proto.DecryptBusiness(raw)
	if err != nil {
		e.t.Fatalf("decrypt response: %v (%s)", err, raw)
	}
	var out map[string]any
	if err := json.Unmarshal(plain, &out); err != nil {
		e.t.Fatalf("decode response: %v (%s)", err, plain)
	}
	return out
}

func (e *regEnv) code(out map[string]any) int64 {
	e.t.Helper()
	value, ok := out["errcode"].(float64)
	if !ok {
		e.t.Fatalf("errcode missing: %v", out)
	}
	return int64(value)
}

func (e *regEnv) createRole(accountID string, headerUserID int64) int64 {
	e.t.Helper()
	out := e.call(http.MethodPost, "/api/v5/create_role", accountID, headerUserID, nil)
	if e.code(out) != 0 {
		e.t.Fatalf("create_role = %v", out)
	}
	return int64(out["data"].(map[string]any)["userid"].(float64))
}

func (e *regEnv) downloadRole(accountID string, userID int64) map[string]any {
	e.t.Helper()
	out := e.call(http.MethodGet, "/api/v5/download_user_file_2", accountID, userID, nil)
	if e.code(out) != 0 {
		e.t.Fatalf("download = %v", out)
	}
	encoded, _ := out["data"].(string)
	raw, err := e.proto.DecryptBusiness([]byte(encoded))
	if err != nil {
		e.t.Fatal(err)
	}
	var doc []map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		e.t.Fatalf("decode role: %v (%s)", err, raw)
	}
	return doc[0]
}

func TestCreateRoleResetReusesActiveSlotAndCarriesAccountState(t *testing.T) {
	env := newRegEnv(t)
	const accountID = "acc-reset"
	if code := env.code(env.call(http.MethodPost, "/api/v5/create_account", accountID, -1, nil)); code != 0 {
		t.Fatalf("create_account = %d", code)
	}
	oldUser := env.createRole(accountID, 0)
	oldDoc := []byte(`[{"userid":` + strconv.FormatInt(oldUser, 10) + `,"name":"Old","_homeland":{"fq":{"dpId":"x"}},"_shop":{"privilege":{"yueka_expired_time":123456},"orders":{"o1":{"t":1}},"boxes":[{"id":1,"extra":{"itemId":"chuwuxiang001"}}]},"_miscextra":{"recharge":{"total":5},"yash":{"point":9}}}]`)
	if err := env.saves.PutRoleSave(t.Context(), saves.RoleSave{
		AccountID: accountID, UserID: oldUser, SlotIndex: 1, Document: oldDoc,
	}); err != nil {
		t.Fatal(err)
	}
	// Reset: client sends the current role's userid in the header.
	newUser := env.createRole(accountID, oldUser)
	if newUser == oldUser || newUser <= 0 {
		t.Fatalf("reset userid = %d, old = %d", newUser, oldUser)
	}
	slots, err := env.saves.ListSlots(t.Context(), accountID)
	if err != nil {
		t.Fatal(err)
	}
	if len(slots) != 1 || slots[0].SlotIndex != 1 || slots[0].UserID != newUser || !slots[0].Active {
		t.Fatalf("slots after reset = %+v", slots)
	}
	var oldSaves, roleCount, backupCount int
	if err := env.db.QueryRowContext(t.Context(), `SELECT COUNT(*) FROM role_saves WHERE account_id = ? AND userid = ?`, accountID, oldUser).Scan(&oldSaves); err != nil {
		t.Fatal(err)
	}
	if oldSaves != 0 {
		t.Fatalf("old role save still live: %d", oldSaves)
	}
	if err := env.db.QueryRowContext(t.Context(), `SELECT COUNT(*) FROM account_roles WHERE account_id = ?`, accountID).Scan(&roleCount); err != nil {
		t.Fatal(err)
	}
	if roleCount != 1 {
		t.Fatalf("account_roles = %d, want 1", roleCount)
	}
	if err := env.db.QueryRowContext(t.Context(), `SELECT COUNT(*) FROM account_role_backups WHERE account_id = ? AND userid = ?`, accountID, oldUser).Scan(&backupCount); err != nil {
		t.Fatal(err)
	}
	if backupCount != 1 {
		t.Fatalf("role backup rows = %d, want 1", backupCount)
	}

	// New role's first client upload merges account-level paid state from the seed.
	upload := []byte(`[{"userid":` + strconv.FormatInt(newUser, 10) + `,"name":"New","_homeland":{"fq":{"dpId":"hacked"}}}]`)
	if out := env.call(http.MethodPost, "/api/v5/upload_user_file_3/3/3", accountID, newUser, upload); env.code(out) != 0 {
		t.Fatalf("new role upload = %v", out)
	}
	down := env.downloadRole(accountID, newUser)
	shop, _ := down["_shop"].(map[string]any)
	if shop == nil {
		t.Fatalf("_shop missing after reset upload: %v", down)
	}
	priv, _ := shop["privilege"].(map[string]any)
	if priv == nil || priv["yueka_expired_time"].(float64) != 123456 {
		t.Fatalf("privilege not carried over: %v", shop)
	}
	if orders, _ := shop["orders"].(map[string]any); orders == nil || orders["o1"] == nil {
		t.Fatalf("orders not carried over: %v", shop)
	}
	if _, ok := shop["boxes"]; ok {
		t.Fatalf("role-level shop boxes must not be carried over: %v", shop)
	}
	if _, ok := down["_homeland"]; ok {
		t.Fatalf("role-level homeland state must be cleared on reset: %v", down)
	}
	if extra, _ := down["_miscextra"].(map[string]any); extra == nil || extra["recharge"] == nil {
		t.Fatalf("_miscextra.recharge not carried over: %v", down["_miscextra"])
	}
}

func TestCreateRoleResetRejectsUnclaimedMail(t *testing.T) {
	env := newRegEnv(t)
	const accountID = "acc-reset-mail"
	if code := env.code(env.call(http.MethodPost, "/api/v5/create_account", accountID, -1, nil)); code != 0 {
		t.Fatalf("create_account = %d", code)
	}
	userID := env.createRole(accountID, 0)
	if _, err := env.db.ExecContext(t.Context(),
		`CREATE TABLE mailbox_messages (
			account_id TEXT NOT NULL, user_id INTEGER NOT NULL, mail_id INTEGER NOT NULL,
			title TEXT, contents TEXT, is_read INTEGER, is_get INTEGER, expire_at INTEGER, attachments TEXT,
			seq INTEGER PRIMARY KEY AUTOINCREMENT)`); err != nil {
		t.Fatal(err)
	}
	if _, err := env.db.ExecContext(t.Context(),
		`INSERT INTO mailbox_messages (account_id,user_id,mail_id,title,is_get,attachments)
		 VALUES (?, ?, 1, 'gift', 1, '{"loc_items":[{"id":"x","num":1,"state":0}]}')`, accountID, userID); err != nil {
		t.Fatal(err)
	}
	out := env.call(http.MethodPost, "/api/v5/create_role", accountID, userID, nil)
	if code := env.code(out); code != 7 {
		t.Fatalf("reset with unclaimed mail errcode = %d, want 7 (%v)", code, out)
	}
	var count int
	if err := env.db.QueryRowContext(t.Context(), `SELECT COUNT(*) FROM account_roles WHERE account_id = ? AND userid = ?`, accountID, userID).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("role changed after rejected reset: %d", count)
	}
}

func TestCreateAccountMinusOneExistingAndMinusThreeIdempotent(t *testing.T) {
	env := newRegEnv(t)
	const accountA = "acc-minus-one"
	if code := env.code(env.call(http.MethodPost, "/api/v5/create_account", accountA, -1, nil)); code != 0 {
		t.Fatalf("fresh create_account(-1) = %d, want 0", code)
	}
	if code := env.code(env.call(http.MethodPost, "/api/v5/create_account", accountA, -1, nil)); code != 1 {
		t.Fatalf("existing create_account(-1) = %d, want 1", code)
	}

	const accountB = "acc-minus-three"
	doc := []byte(`[{"userid":0,"name":"Solo","money":10}]`)
	first := env.call(http.MethodPost, "/api/v5/create_account", accountB, -3, doc)
	if code := env.code(first); code != 0 {
		t.Fatalf("create_account(-3) first = %v", first)
	}
	firstID := int64(first["data"].(map[string]any)["userid"].(float64))
	second := env.call(http.MethodPost, "/api/v5/create_account", accountB, -3, doc)
	if code := env.code(second); code != 0 {
		t.Fatalf("create_account(-3) second = %v", second)
	}
	secondID := int64(second["data"].(map[string]any)["userid"].(float64))
	if firstID != secondID {
		t.Fatalf("create_account(-3) not idempotent: %d vs %d", firstID, secondID)
	}
	var roles int
	if err := env.db.QueryRowContext(t.Context(), `SELECT COUNT(*) FROM account_roles WHERE account_id = ?`, accountB).Scan(&roles); err != nil {
		t.Fatal(err)
	}
	if roles != 1 {
		t.Fatalf("roles after repeated -3 = %d, want 1", roles)
	}
}

func TestLoginPayloadHomeSwitchReadsMapState(t *testing.T) {
	env := newRegEnv(t)
	const accountID = "acc-home-switch"
	if code := env.code(env.call(http.MethodPost, "/api/v5/create_account", accountID, -1, nil)); code != 0 {
		t.Fatalf("create_account = %d", code)
	}
	userID := env.createRole(accountID, 0)
	doc := []byte(`[{"userid":` + strconv.FormatInt(userID, 10) + `,"name":"Home",` +
		`"_inherit_flags":{"家园引导":2},` +
		`"_map":{"home_switch":{"switchs":"2","create_time":1,"update_time":2}}}]`)
	if err := env.saves.PutRoleSave(t.Context(), saves.RoleSave{
		AccountID: accountID, UserID: userID, SlotIndex: 1, Document: doc,
	}); err != nil {
		t.Fatal(err)
	}
	out := env.call(http.MethodPost, "/api/v5/get_game_user_info_2", accountID, userID, nil)
	if code := env.code(out); code != 0 {
		t.Fatalf("get_game_user_info_2 = %v", out)
	}
	data := out["data"].(map[string]any)
	if data["jiayuantch"] != true {
		t.Fatalf("jiayuantch = %v, want true", data["jiayuantch"])
	}
	hometch, _ := data["hometch"].(map[string]any)
	if got, _ := hometch["switchs"].(float64); got != 2 {
		t.Fatalf("hometch.switchs = %v, want 2 (closed state reflected)", hometch)
	}

	// 只有 _map.home_switch 没有角色标记时也视为已开启（get_home_switch 成功）。
	doc2 := []byte(`[{"userid":` + strconv.FormatInt(userID, 10) + `,"name":"Home",` +
		`"_map":{"home_switch":{"switchs":"1","create_time":1}}}]`)
	if err := env.saves.PutRoleSave(t.Context(), saves.RoleSave{
		AccountID: accountID, UserID: userID, SlotIndex: 1, Document: doc2,
	}); err != nil {
		t.Fatal(err)
	}
	out = env.call(http.MethodPost, "/api/v5/get_game_user_info_2", accountID, userID, nil)
	data = out["data"].(map[string]any)
	if data["jiayuantch"] != true {
		t.Fatalf("jiayuantch with home_switch = %v, want true", data["jiayuantch"])
	}
	if hometch, _ := data["hometch"].(map[string]any); hometch["switchs"] != float64(1) {
		t.Fatalf("hometch = %v, want switchs 1", data["hometch"])
	}
}

func TestLoginPayloadDerivesChallengeMapsVolumesAndLevels(t *testing.T) {
	env := newRegEnv(t)
	const accountID = "acc-login-derive"
	if code := env.code(env.call(http.MethodPost, "/api/v5/create_account", accountID, -1, nil)); code != 0 {
		t.Fatalf("create_account = %d", code)
	}
	userID := env.createRole(accountID, 0)
	doc := []byte(`[{"userid":` + strconv.FormatInt(userID, 10) + `,"name":"Derive",` +
		`"_challengemap":"{\"finished\":{\"fb02\":1,\"fb01\":2,\"fb03\":0}}",` +
		`"_economy":"{\"bagLevel\":1001,\"warehouseLevel\":1002,\"arsenalLevel\":3,\"weaponholdLevel\":5}"}]`)
	if err := env.saves.PutRoleSave(t.Context(), saves.RoleSave{
		AccountID: accountID, UserID: userID, SlotIndex: 1, Document: doc,
	}); err != nil {
		t.Fatal(err)
	}
	out := env.call(http.MethodPost, "/api/v5/get_game_user_info_2", accountID, userID, nil)
	if code := env.code(out); code != 0 {
		t.Fatalf("get_game_user_info_2 = %v", out)
	}
	data := out["data"].(map[string]any)
	completed, ok := data["challengeMapCompleted"].([]any)
	if !ok || len(completed) != 2 || completed[0] != "fb01" || completed[1] != "fb02" {
		t.Fatalf("challengeMapCompleted = %v", data["challengeMapCompleted"])
	}
	for key, want := range map[string]float64{
		"bag_level": 1001, "warehouse_level": 1002, "arsenal_level": 3, "weaponhold_level": 5,
	} {
		if got, _ := data[key].(float64); got != want {
			t.Fatalf("%s = %v, want %v", key, data[key], want)
		}
	}
	account := data["account"].(map[string]any)
	guanqia := account["guanqialimit"].(map[string]any)
	if guanqia["volume_1"] != float64(1) || guanqia["volume_8"] != float64(1) {
		t.Fatalf("guanqialimit = %v", guanqia)
	}
}

func TestLoginInfoRejectsBlacklistedAccount(t *testing.T) {
	env := newRegEnv(t)
	const accountID = "acc-black"
	if code := env.code(env.call(http.MethodPost, "/api/v5/create_account", accountID, -1, nil)); code != 0 {
		t.Fatalf("create_account = %d", code)
	}
	userID := env.createRole(accountID, 0)
	doc := []byte(`[{"userid":` + strconv.FormatInt(userID, 10) + `,"name":"Black"}]`)
	if err := env.saves.PutRoleSave(t.Context(), saves.RoleSave{
		AccountID: accountID, UserID: userID, SlotIndex: 1, Document: doc,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := env.db.ExecContext(t.Context(),
		`CREATE TABLE archive_accounts (account_id TEXT PRIMARY KEY, blacklisted INTEGER NOT NULL DEFAULT 0)`); err != nil {
		t.Fatal(err)
	}
	if _, err := env.db.ExecContext(t.Context(),
		`INSERT INTO archive_accounts (account_id, blacklisted) VALUES (?, 1)`, accountID); err != nil {
		t.Fatal(err)
	}
	out := env.call(http.MethodPost, "/api/v5/get_game_user_info_2", accountID, userID, nil)
	if code := env.code(out); code != 1 || out["errmsg"] != "blacklist" {
		t.Fatalf("blacklisted login info = %v", out)
	}
	legacy := env.call(http.MethodPost, "/api/v5/get_game_user_info", accountID, userID, nil)
	if code := env.code(legacy); code != 1 || legacy["errmsg"] != "blacklist" {
		t.Fatalf("blacklisted legacy login info = %v", legacy)
	}
}
