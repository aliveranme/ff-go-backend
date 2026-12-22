package archive

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"sync"
	"testing"
	"time"

	"aliveranme.io/ff-go-backend/internal/modules/account"
	"aliveranme.io/ff-go-backend/internal/modules/saves"
	"aliveranme.io/ff-go-backend/internal/modules/wallet"
	"aliveranme.io/ff-go-backend/internal/platform/database"
	"aliveranme.io/ff-go-backend/internal/platform/protocol"
)

type testEnv struct {
	db       *sql.DB
	proto    *protocol.Store
	server   *httptest.Server
	accounts *account.Store
	saves    *saves.Store
	ledger   *wallet.Ledger
	module   *Module
}

func newTestEnv(t *testing.T) *testEnv {
	t.Helper()

	db, err := database.Open(filepath.Join(t.TempDir(), "archive.db"))
	if err != nil {
		t.Fatalf("database.Open() error = %v", err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Errorf("closing database: %v", err)
		}
	})

	proto, err := protocol.New(protocol.Config{
		Key: bytes.Repeat([]byte{'k'}, 32),
		IV:  bytes.Repeat([]byte{'i'}, 16),
	})
	if err != nil {
		t.Fatalf("protocol.New() error = %v", err)
	}

	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	savesMod := saves.New(db, nil, log)
	walletMod := wallet.New(db)
	accountMod := account.New(db, savesMod.Store(), walletMod.Ledger(), nil, log)
	archiveMod := New(db, savesMod.Store(), nil, proto, log)

	if err := database.Migrate(t.Context(), db,
		database.Source{Name: accountMod.Name(), FS: accountMod.Migrations()},
		database.Source{Name: savesMod.Name(), FS: savesMod.Migrations()},
		database.Source{Name: walletMod.Name(), FS: walletMod.Migrations()},
		database.Source{Name: archiveMod.Name(), FS: archiveMod.Migrations()},
	); err != nil {
		t.Fatalf("database.Migrate() error = %v", err)
	}

	mux := http.NewServeMux()
	archiveMod.Register(mux)
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)

	return &testEnv{
		db:       db,
		proto:    proto,
		server:   server,
		accounts: account.NewStore(db),
		saves:    savesMod.Store(),
		ledger:   walletMod.Ledger(),
		module:   archiveMod,
	}
}

type requestOptions struct {
	uuid    string
	userID  int64
	body    any
	headers map[string]string
}

func (e *testEnv) call(t *testing.T, method, path string, opts requestOptions) map[string]any {
	t.Helper()

	var body []byte
	if opts.body != nil {
		plain, err := json.Marshal(opts.body)
		if err != nil {
			t.Fatalf("marshalling request body: %v", err)
		}
		body, err = e.proto.BusinessBytes(plain)
		if err != nil {
			t.Fatalf("encrypting request body: %v", err)
		}
	}
	req, err := http.NewRequestWithContext(t.Context(), method, e.server.URL+path, bytes.NewReader(body))
	if err != nil {
		t.Fatalf("building request: %v", err)
	}
	if opts.uuid != "" {
		req.Header.Set("uuid", opts.uuid)
	}
	req.Header.Set("userid", strconv.FormatInt(opts.userID, 10))
	for name, value := range opts.headers {
		req.Header.Set(name, value)
	}
	resp, err := e.server.Client().Do(req)
	if err != nil {
		t.Fatalf("request %s %s: %v", method, path, err)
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
	plain, err := e.proto.DecryptBusiness(raw)
	if err != nil {
		t.Fatalf("decrypting response: %v (%s)", err, raw)
	}
	var out map[string]any
	if err := json.Unmarshal(plain, &out); err != nil {
		t.Fatalf("decoding response: %v (%s)", err, plain)
	}
	return out
}

func (e *testEnv) ensureAccount(t *testing.T, accountID string) {
	t.Helper()
	if err := e.accounts.EnsureAccount(t.Context(), accountID, "test"); err != nil {
		t.Fatalf("EnsureAccount() error = %v", err)
	}
}

func (e *testEnv) createRole(t *testing.T, accountID, name string, slot int) (int64, string) {
	t.Helper()
	ctx := t.Context()
	userID, err := e.accounts.CreateRole(ctx, accountID, name)
	if err != nil {
		t.Fatalf("CreateRole() error = %v", err)
	}
	var roleID string
	if err := e.db.QueryRowContext(ctx,
		`SELECT role_id FROM account_roles WHERE userid = ?`, userID,
	).Scan(&roleID); err != nil {
		t.Fatalf("reading role id: %v", err)
	}
	document := fmt.Sprintf(
		`[{"userid":%d,"name":%q,"exp":120,"lv":7,"family":{"name":"huashan"},"createTime":%d,"yuekaTime":123}]`,
		userID, name, time.Now().Unix(),
	)
	if err := e.saves.PutRoleSave(ctx, saves.RoleSave{
		AccountID: accountID,
		RoleID:    roleID,
		UserID:    userID,
		SlotIndex: slot,
		Document:  []byte(document),
	}); err != nil {
		t.Fatalf("PutRoleSave() error = %v", err)
	}
	return userID, roleID
}

func (e *testEnv) activeRole(t *testing.T, accountID string) (int64, int) {
	t.Helper()
	var userID int64
	if err := e.db.QueryRowContext(t.Context(),
		`SELECT active_userid FROM accounts WHERE account_id = ?`, accountID,
	).Scan(&userID); err != nil {
		t.Fatalf("reading active role: %v", err)
	}
	var slot int
	err := e.db.QueryRowContext(t.Context(),
		`SELECT slot_index FROM account_slots WHERE account_id = ? AND active = 1`, accountID,
	).Scan(&slot)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("reading active slot: %v", err)
	}
	return userID, slot
}

func errcodeOf(t *testing.T, out map[string]any) int {
	t.Helper()
	value, ok := out["errcode"].(float64)
	if !ok {
		t.Fatalf("errcode missing or not numeric: %#v", out)
	}
	return int(value)
}

func objectData(t *testing.T, out map[string]any) map[string]any {
	t.Helper()
	data, ok := out["data"].(map[string]any)
	if !ok {
		t.Fatalf("data is not an object: %#v", out)
	}
	return data
}

func arrayData(t *testing.T, out map[string]any) []any {
	t.Helper()
	data, ok := out["data"].([]any)
	if !ok {
		t.Fatalf("data is not an array: %#v", out)
	}
	return data
}

func TestArchiveListAndSwitchIsolation(t *testing.T) {
	env := newTestEnv(t)
	const accountID = "uuid-archive-switch"
	env.ensureAccount(t, accountID)

	firstID, _ := env.createRole(t, accountID, "Alice", 1)
	purchased, err := env.module.Service().Purchase(t.Context(), accountID)
	if err != nil {
		t.Fatalf("Purchase() error = %v", err)
	}
	if purchased.Index != 2 {
		t.Fatalf("Purchase() index = %d, want 2", purchased.Index)
	}
	secondID, _ := env.createRole(t, accountID, "Bob", 2)

	for _, seed := range []struct {
		roleID   string
		currency string
		amount   int64
	}{
		{strconv.FormatInt(firstID, 10), "money", 10},
		{strconv.FormatInt(secondID, 10), "money", 20},
		{"", "yuanbao", 100},
	} {
		if _, err := env.ledger.Credit(t.Context(), wallet.Entry{
			IdempotencyKey: "seed-" + seed.roleID + "-" + seed.currency,
			AccountID:      accountID,
			RoleID:         seed.roleID,
			Currency:       seed.currency,
			Amount:         seed.amount,
			Reference:      "test",
		}); err != nil {
			t.Fatalf("Crediting %s: %v", seed.currency, err)
		}
	}

	list := env.call(t, http.MethodGet, "/api/v5/get_archive_list", requestOptions{uuid: accountID})
	if code := errcodeOf(t, list); code != 0 {
		t.Fatalf("get_archive_list errcode = %d, want 0: %#v", code, list)
	}
	items := arrayData(t, list)
	if len(items) != 2 {
		t.Fatalf("get_archive_list items = %d, want 2", len(items))
	}
	first := items[0].(map[string]any)
	if first["name"] != "Alice" || first["menpai"] != "华山" {
		t.Fatalf("first slot meta = %#v", first)
	}
	if int64(first["userid"].(float64)) != firstID {
		t.Fatalf("first slot userid = %v, want %d", first["userid"], firstID)
	}
	second := items[1].(map[string]any)
	if second["name"] != "Bob" || int64(second["userid"].(float64)) != secondID {
		t.Fatalf("second slot meta = %#v", second)
	}

	switchOut := env.call(t, http.MethodGet, "/api/v5/switch_archive/1", requestOptions{uuid: accountID, userID: secondID})
	if code := errcodeOf(t, switchOut); code != 0 {
		t.Fatalf("switch_archive/1 errcode = %d: %#v", code, switchOut)
	}
	switchData := objectData(t, switchOut)
	if int64(switchData["userid"].(float64)) != firstID || int(switchData["changed"].(float64)) != 1 {
		t.Fatalf("switch data = %#v", switchData)
	}
	activeUser, activeSlot := env.activeRole(t, accountID)
	if activeUser != firstID || activeSlot != 1 {
		t.Fatalf("active role/slot = %d/%d, want %d/1", activeUser, activeSlot, firstID)
	}

	repeated := env.call(t, http.MethodGet, "/api/v5/switch_archive/1", requestOptions{uuid: accountID, userID: firstID})
	if code := errcodeOf(t, repeated); code != 0 {
		t.Fatalf("idempotent switch errcode = %d: %#v", code, repeated)
	}
	if changed := int(objectData(t, repeated)["changed"].(float64)); changed != 0 {
		t.Fatalf("idempotent switch changed = %d, want 0", changed)
	}

	toSecond := env.call(t, http.MethodGet, "/api/v5/switch_archive/2", requestOptions{uuid: accountID, userID: firstID})
	if code := errcodeOf(t, toSecond); code != 0 {
		t.Fatalf("switch_archive/2 errcode = %d: %#v", code, toSecond)
	}
	activeUser, activeSlot = env.activeRole(t, accountID)
	if activeUser != secondID || activeSlot != 2 {
		t.Fatalf("active role/slot = %d/%d, want %d/2", activeUser, activeSlot, secondID)
	}

	for _, balance := range []struct {
		roleID   string
		currency string
		want     int64
	}{
		{strconv.FormatInt(firstID, 10), "money", 10},
		{strconv.FormatInt(secondID, 10), "money", 20},
		{"", "yuanbao", 100},
	} {
		got, err := env.ledger.Balance(t.Context(), accountID, balance.roleID, balance.currency)
		if err != nil {
			t.Fatalf("Balance(%s): %v", balance.currency, err)
		}
		if got != balance.want {
			t.Fatalf("Balance(%s/%s) = %d, want %d", balance.roleID, balance.currency, got, balance.want)
		}
	}

	firstSave, err := env.saves.GetRoleSave(t.Context(), accountID, firstID)
	if err != nil {
		t.Fatalf("GetRoleSave(first) error = %v", err)
	}
	if !bytes.Contains(firstSave.Document, []byte("Alice")) {
		t.Fatalf("first role save was overwritten: %s", firstSave.Document)
	}
	secondSave, err := env.saves.GetRoleSave(t.Context(), accountID, secondID)
	if err != nil {
		t.Fatalf("GetRoleSave(second) error = %v", err)
	}
	if !bytes.Contains(secondSave.Document, []byte("Bob")) {
		t.Fatalf("second role save was overwritten: %s", secondSave.Document)
	}

}

func TestSwitchArchiveErrorCodes(t *testing.T) {
	env := newTestEnv(t)
	const accountID = "uuid-archive-switch-errors"
	const otherAccountID = "uuid-archive-switch-other"
	env.ensureAccount(t, accountID)
	env.ensureAccount(t, otherAccountID)

	firstID, firstRole := env.createRole(t, accountID, "Alice", 1)
	for slot := 2; slot <= 4; slot++ {
		if _, err := env.module.Service().Purchase(t.Context(), accountID); err != nil {
			t.Fatalf("Purchase(slot %d) error = %v", slot, err)
		}
	}
	secondID, _ := env.createRole(t, accountID, "Bob", 2)
	_, otherRole := env.createRole(t, otherAccountID, "Mallory", 1)

	if _, err := env.db.ExecContext(t.Context(),
		`UPDATE account_slots SET role_id = ?, userid = ? WHERE account_id = ? AND slot_index = 3`,
		otherRole, 0, accountID,
	); err != nil {
		t.Fatalf("assigning foreign role to slot 3: %v", err)
	}
	if _, err := env.db.ExecContext(t.Context(),
		`UPDATE account_slots SET role_id = ?, userid = ? WHERE account_id = ? AND slot_index = 4`,
		firstRole, firstID, accountID,
	); err != nil {
		t.Fatalf("duplicating role in slot 4: %v", err)
	}

	cases := []struct {
		name    string
		path    string
		errcode int
		errmsg  string
	}{
		{name: "zero index", path: "/api/v5/switch_archive/0", errcode: 1, errmsg: "切换存档 参数使用出错 switchArchive"},
		{name: "non numeric", path: "/api/v5/switch_archive/abc", errcode: 1, errmsg: "切换存档 参数使用出错 switchArchive"},
		{name: "not purchased", path: "/api/v5/switch_archive/5", errcode: 1, errmsg: "该存档位尚未购买"},
		{name: "foreign role", path: "/api/v5/switch_archive/3", errcode: 1, errmsg: "存档数据异常"},
		{name: "duplicate role", path: "/api/v5/switch_archive/4", errcode: 1, errmsg: "存档位角色重复"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			out := env.call(t, http.MethodGet, tc.path, requestOptions{uuid: accountID, userID: secondID})
			if code := errcodeOf(t, out); code != tc.errcode || out["errmsg"] != tc.errmsg {
				t.Fatalf("%s = %#v, want errcode=%d errmsg=%q", tc.name, out, tc.errcode, tc.errmsg)
			}
			if activeUser, activeSlot := env.activeRole(t, accountID); activeUser != secondID || activeSlot != 2 {
				t.Fatalf("%s changed active role/slot to %d/%d, want %d/2", tc.name, activeUser, activeSlot, secondID)
			}
		})
	}
}

func TestConcurrentSlotSwitchStaysConsistent(t *testing.T) {
	env := newTestEnv(t)
	const accountID = "uuid-archive-concurrent"
	env.ensureAccount(t, accountID)
	firstID, _ := env.createRole(t, accountID, "Alice", 1)
	if _, err := env.module.Service().Purchase(t.Context(), accountID); err != nil {
		t.Fatalf("Purchase(slot 2) error = %v", err)
	}
	secondID, _ := env.createRole(t, accountID, "Bob", 2)

	errs := make(chan error, 32)
	var wg sync.WaitGroup
	for i := range 32 {
		slot := 1 + i%2
		wg.Add(1)
		go func(slot int) {
			defer wg.Done()
			if _, err := env.module.Service().Switch(t.Context(), accountID, slot); err != nil {
				errs <- err
			}
		}(slot)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent switch error = %v", err)
	}

	activeUser, activeSlot := env.activeRole(t, accountID)
	switch activeSlot {
	case 1:
		if activeUser != firstID {
			t.Fatalf("active slot 1 points at userid %d, want %d", activeUser, firstID)
		}
	case 2:
		if activeUser != secondID {
			t.Fatalf("active slot 2 points at userid %d, want %d", activeUser, secondID)
		}
	default:
		t.Fatalf("active slot = %d, want 1 or 2", activeSlot)
	}
}

func TestPurchaseSlotLimit(t *testing.T) {
	env := newTestEnv(t)
	const accountID = "uuid-archive-purchase"
	env.ensureAccount(t, accountID)

	for index := 2; index <= MaxSlots; index++ {
		result, err := env.module.Service().Purchase(t.Context(), accountID)
		if err != nil {
			t.Fatalf("Purchase() #%d error = %v", index, err)
		}
		if result.Index != index || result.SlotsBought != index || result.Price != SlotPrice {
			t.Fatalf("Purchase() = %+v, want index %d", result, index)
		}
	}
	if _, err := env.module.Service().Purchase(t.Context(), accountID); !errors.Is(err, ErrSlotsFull) {
		t.Fatalf("Purchase() over limit error = %v, want ErrSlotsFull", err)
	}

	var bought int
	if err := env.db.QueryRowContext(t.Context(),
		`SELECT slots_bought FROM accounts WHERE account_id = ?`, accountID,
	).Scan(&bought); err != nil {
		t.Fatalf("reading slots_bought: %v", err)
	}
	if bought != MaxSlots {
		t.Fatalf("slots_bought = %d, want %d", bought, MaxSlots)
	}
}

func TestSingleSlotArchiveList(t *testing.T) {
	env := newTestEnv(t)
	const accountID = "uuid-archive-single"
	env.ensureAccount(t, accountID)
	userID, _ := env.createRole(t, accountID, "Solo", 1)

	out := env.call(t, http.MethodGet, "/api/v5/get_archive_list", requestOptions{uuid: accountID})
	if code := errcodeOf(t, out); code != 1 {
		t.Fatalf("single slot errcode = %d, want 1: %#v", code, out)
	}
	data := objectData(t, out)
	if int64(data["yuanbao"].(float64)) != SlotPrice {
		t.Fatalf("single slot yuanbao = %v, want %d", data["yuanbao"], SlotPrice)
	}
	if int64(data["userid"].(float64)) != userID || data["name"] != "Solo" {
		t.Fatalf("single slot data = %#v", data)
	}
}

func TestLoginValidation(t *testing.T) {
	env := newTestEnv(t)
	const accountID = "uuid-archive-login"
	env.ensureAccount(t, accountID)
	firstID, _ := env.createRole(t, accountID, "Alice", 1)
	if _, err := env.module.Service().Purchase(t.Context(), accountID); err != nil {
		t.Fatalf("Purchase(slot 2) error = %v", err)
	}
	secondID, _ := env.createRole(t, accountID, "Bob", 2)

	login := env.call(t, http.MethodPost, "/api/v5/login",
		requestOptions{uuid: accountID, userID: secondID, body: map[string]any{"exp": 1}})
	if code := errcodeOf(t, login); code != 0 {
		t.Fatalf("login errcode = %d: %#v", code, login)
	}
	role := objectData(t, login)["role"].(map[string]any)
	if role["yueka"] != false || int64(role["expired_time"].(float64)) != 123 {
		t.Fatalf("login role = %#v", role)
	}
	if _, ok := objectData(t, login)["account"]; ok {
		t.Fatalf("login must not return data.account: %#v", login)
	}
	if activeUser, activeSlot := env.activeRole(t, accountID); activeUser != secondID || activeSlot != 2 {
		t.Fatalf("login active role/slot = %d/%d, want %d/2", activeUser, activeSlot, secondID)
	}

	if _, err := env.module.Service().Purchase(t.Context(), accountID); err != nil {
		t.Fatalf("Purchase(slot 3) error = %v", err)
	}
	if out := env.call(t, http.MethodGet, "/api/v5/switch_archive/3", requestOptions{uuid: accountID}); errcodeOf(t, out) != 0 {
		t.Fatalf("switch_archive/3 failed: %#v", out)
	}
	empty := env.call(t, http.MethodPost, "/api/v5/login", requestOptions{uuid: accountID, userID: 0})
	if code := errcodeOf(t, empty); code != 552 || empty["errmsg"] != "该存档位尚未创建角色" {
		t.Fatalf("empty slot login = %#v", empty)
	}

	unknown := env.call(t, http.MethodPost, "/api/v5/login", requestOptions{uuid: accountID, userID: 999999})
	if code := errcodeOf(t, unknown); code != 552 || unknown["errmsg"] != "userid not exists" {
		t.Fatalf("unknown login = %#v", unknown)
	}

	missingUUID := env.call(t, http.MethodPost, "/api/v5/login", requestOptions{userID: firstID})
	if code := errcodeOf(t, missingUUID); code != 551 || missingUUID["errmsg"] != "invalid uuid" {
		t.Fatalf("missing uuid login = %#v", missingUUID)
	}

	if err := env.module.Store().SetBlacklisted(t.Context(), accountID, true); err != nil {
		t.Fatalf("SetBlacklisted() error = %v", err)
	}
	blacklisted := env.call(t, http.MethodPost, "/api/v5/login", requestOptions{uuid: accountID, userID: firstID})
	if code := errcodeOf(t, blacklisted); code != 1 || blacklisted["errmsg"] != "blacklist" {
		t.Fatalf("blacklisted login = %#v", blacklisted)
	}
}

func TestDeviceLoginChecks(t *testing.T) {
	env := newTestEnv(t)
	const accountID = "uuid-archive-device"
	env.ensureAccount(t, accountID)

	missingCode := env.call(t, http.MethodPost, "/api/v5/login_device_2", requestOptions{
		uuid: accountID,
		body: map[string]any{"send_type": "email", "email": "hero@example.com", "verify_code": "123456"},
	})
	if code := errcodeOf(t, missingCode); code != 1 || missingCode["errmsg"] != "请先获取验证码" {
		t.Fatalf("missing code login_device = %#v", missingCode)
	}

	if err := env.module.Store().IssueVerifyCode(t.Context(), "Hero@Example.com", "123456", 5*time.Minute); err != nil {
		t.Fatalf("IssueVerifyCode() error = %v", err)
	}
	login := env.call(t, http.MethodPost, "/api/v5/login_device_2", requestOptions{
		uuid: accountID,
		body: map[string]any{"send_type": "email", "email": "hero@example.com", "verify_code": "123456"},
	})
	if code := errcodeOf(t, login); code != 0 {
		t.Fatalf("login_device_2 errcode = %d: %#v", code, login)
	}
	if data := objectData(t, login); data["uuid"] != accountID || int(data["is_logout"].(float64)) != 0 {
		t.Fatalf("login_device_2 data = %#v", data)
	}
	state, err := env.module.Store().AccountState(t.Context(), accountID)
	if err != nil {
		t.Fatalf("AccountState() error = %v", err)
	}
	if state.Email != "hero@example.com" || state.BoundKey != "hero@example.com" || state.IsLogout {
		t.Fatalf("account state after device login = %+v", state)
	}

	reused := env.call(t, http.MethodPost, "/api/v5/login_device_2", requestOptions{
		uuid: accountID,
		body: map[string]any{"send_type": "email", "email": "hero@example.com", "verify_code": "123456"},
	})
	if code := errcodeOf(t, reused); code != 1 || reused["errmsg"] != "请先获取验证码" {
		t.Fatalf("reused code login = %#v", reused)
	}

	logout := env.call(t, http.MethodPost, "/api/v5/logout_device_2", requestOptions{
		uuid:    accountID,
		headers: map[string]string{"isBind": "0"},
	})
	if code := errcodeOf(t, logout); code != 0 {
		t.Fatalf("logout_device_2 errcode = %d: %#v", code, logout)
	}
	if data := objectData(t, logout); int(data["is_logout"].(float64)) != 1 {
		t.Fatalf("logout data = %#v", data)
	}
	state, err = env.module.Store().AccountState(t.Context(), accountID)
	if err != nil {
		t.Fatalf("AccountState() error = %v", err)
	}
	if !state.IsLogout || state.BoundKey != "" {
		t.Fatalf("account state after logout = %+v", state)
	}

	if err := env.module.Store().IssueVerifyCode(t.Context(), "13800000000", "654321", 5*time.Minute); err != nil {
		t.Fatalf("IssueVerifyCode(phone) error = %v", err)
	}
	phoneLogin := env.call(t, http.MethodPost, "/api/v5/login_device", requestOptions{
		uuid: accountID,
		body: map[string]any{"send_type": "phone", "phone": "13800000000", "verify_code": "654321"},
	})
	if code := errcodeOf(t, phoneLogin); code != 0 {
		t.Fatalf("login_device errcode = %d: %#v", code, phoneLogin)
	}
	state, err = env.module.Store().AccountState(t.Context(), accountID)
	if err != nil {
		t.Fatalf("AccountState() error = %v", err)
	}
	if state.Phone != "13800000000" || state.IsLogout {
		t.Fatalf("account state after phone login = %+v", state)
	}

	if err := env.module.Store().IssueVerifyCode(t.Context(), "13800000000", "111111", -time.Minute); err != nil {
		t.Fatalf("IssueVerifyCode(expired) error = %v", err)
	}
	expired := env.call(t, http.MethodPost, "/api/v5/logout_device_2", requestOptions{
		uuid: accountID,
		body: map[string]any{"send_type": "phone", "phone": "13800000000", "verify_code": "111111"},
	})
	if code := errcodeOf(t, expired); code != 1 || expired["errmsg"] != "验证码已过期" {
		t.Fatalf("expired code logout = %#v", expired)
	}
}

func TestPartitionEndpoints(t *testing.T) {
	env := newTestEnv(t)
	const accountID = "uuid-archive-partition"
	env.ensureAccount(t, accountID)

	list := env.call(t, http.MethodGet, "/api/v5/get_partition_list", requestOptions{uuid: accountID})
	if code := errcodeOf(t, list); code != 0 {
		t.Fatalf("get_partition_list errcode = %d: %#v", code, list)
	}
	data := objectData(t, list)
	partitions := data["list"].([]any)
	if len(partitions) != 2 {
		t.Fatalf("partition count = %d, want 2", len(partitions))
	}

	switched := env.call(t, http.MethodGet, "/api/v5/switch_partition/2", requestOptions{uuid: accountID})
	if code := errcodeOf(t, switched); code != 0 {
		t.Fatalf("switch_partition errcode = %d: %#v", code, switched)
	}
	if int64(objectData(t, switched)["serverId"].(float64)) != 2 {
		t.Fatalf("switch_partition data = %#v", switched)
	}

	state, err := env.module.Store().AccountState(t.Context(), accountID)
	if err != nil {
		t.Fatalf("AccountState() error = %v", err)
	}
	if state.PartitionID != 2 {
		t.Fatalf("partition id = %d, want 2", state.PartitionID)
	}

	secondVariant := env.call(t, http.MethodGet, "/api/v5/switch_partition2/1", requestOptions{uuid: accountID})
	if code := errcodeOf(t, secondVariant); code != 0 {
		t.Fatalf("switch_partition2 errcode = %d: %#v", code, secondVariant)
	}

	missing := env.call(t, http.MethodGet, "/api/v5/switch_partition/99", requestOptions{uuid: accountID})
	if code := errcodeOf(t, missing); code != 1 || missing["errmsg"] != "分区不存在" {
		t.Fatalf("missing partition = %#v", missing)
	}

	cleared := env.call(t, http.MethodGet, "/api/v5/partition_clear", requestOptions{uuid: accountID})
	if code := errcodeOf(t, cleared); code != 0 {
		t.Fatalf("partition_clear errcode = %d: %#v", code, cleared)
	}
	if int64(objectData(t, cleared)["cleared"].(float64)) != 1 {
		t.Fatalf("partition_clear data = %#v", cleared)
	}
	state, err = env.module.Store().AccountState(t.Context(), accountID)
	if err != nil {
		t.Fatalf("AccountState() error = %v", err)
	}
	if state.PartitionID != 0 {
		t.Fatalf("partition after clear = %d, want 0", state.PartitionID)
	}
}

func TestCleanupEndpoints(t *testing.T) {
	env := newTestEnv(t)
	const accountID = "uuid-archive-cleanup"
	env.ensureAccount(t, accountID)

	for _, id := range []string{"a", "b"} {
		out := env.call(t, http.MethodGet, "/api/v5/count_single_record/kaoyan", requestOptions{
			uuid: accountID,
			body: map[string]any{"act": "kaoyan", "id": id, "type": "tiaoxi"},
		})
		if code := errcodeOf(t, out); code != 0 {
			t.Fatalf("count_single_record errcode = %d: %#v", code, out)
		}
		if count := int(objectData(t, out)["count"].(float64)); count != 1 {
			t.Fatalf("count_single_record count = %d, want 1", count)
		}
	}
	total := env.call(t, http.MethodGet, "/api/v5/count_single_record/kaoyan", requestOptions{
		uuid: accountID,
		body: map[string]any{"act": "kaoyan", "id": "c"},
	})
	if got := int(objectData(t, total)["total"].(map[string]any)["kaoyan"].(float64)); got != 3 {
		t.Fatalf("record total = %d, want 3", got)
	}

	deletedType := env.call(t, http.MethodPost, "/api/v5/del_data_by_type", requestOptions{
		uuid: accountID,
		body: map[string]any{"type": "tiaoxi"},
	})
	if got := int(objectData(t, deletedType)["deleted"].(float64)); got != 2 {
		t.Fatalf("del_data_by_type deleted = %d, want 2", got)
	}

	cleared := env.call(t, http.MethodPost, "/api/v5/clear_api_data", requestOptions{
		uuid: accountID,
		body: map[string]any{"act": "kaoyan"},
	})
	if got := int(objectData(t, cleared)["cleared"].(float64)); got != 1 {
		t.Fatalf("clear_api_data cleared = %d, want 1", got)
	}

	if out := env.call(t, http.MethodGet, "/api/v5/count_single_record/shop", requestOptions{
		uuid: accountID,
		body: map[string]any{"act": "shop", "shop_id": "7"},
	}); errcodeOf(t, out) != 0 {
		t.Fatalf("shop record insert failed: %#v", out)
	}
	shopCleared := env.call(t, http.MethodPost, "/api/v5/clear_my_shop_record", requestOptions{
		uuid: accountID,
		body: map[string]any{"shop_id": "7"},
	})
	if got := int(objectData(t, shopCleared)["cleared"].(float64)); got != 1 {
		t.Fatalf("clear_my_shop_record cleared = %d, want 1", got)
	}

	alias := env.call(t, http.MethodPost, "/api/v5/addSingleRecord", requestOptions{
		uuid: accountID,
		body: map[string]any{"act": "alias", "id": "x"},
	})
	if code := errcodeOf(t, alias); code != 0 {
		t.Fatalf("addSingleRecord alias errcode = %d: %#v", code, alias)
	}
	if got := int(objectData(t, alias)["count"].(float64)); got != 1 {
		t.Fatalf("addSingleRecord alias count = %d, want 1", got)
	}
	delAll := env.call(t, http.MethodPost, "/api/v5/del_all_data", requestOptions{
		uuid: accountID,
		body: map[string]any{"type": "alias"},
	})
	if got := int(objectData(t, delAll)["deleted"].(float64)); got != 1 {
		t.Fatalf("del_all_data deleted = %d, want 1", got)
	}
	if got := int64(objectData(t, delAll)["counter"].(float64)); got != 1 {
		t.Fatalf("del_all_data counter = %d, want 1", got)
	}

	firstTime := env.call(t, http.MethodPost, "/api/v5/up_day_gametime", requestOptions{
		uuid: accountID,
		body: map[string]any{"time": "100"},
	})
	if got := int64(objectData(t, firstTime)["time"].(float64)); got != 100 {
		t.Fatalf("first gametime total = %d, want 100", got)
	}
	secondTime := env.call(t, http.MethodPost, "/api/v5/up_day_gametime", requestOptions{
		uuid: accountID,
		body: map[string]any{"time": 250},
	})
	if got := int64(objectData(t, secondTime)["time"].(float64)); got != 250 {
		t.Fatalf("second gametime total = %d, want 250", got)
	}
	lowerTime := env.call(t, http.MethodPost, "/api/v5/up_day_gametime", requestOptions{
		uuid: accountID,
		body: map[string]any{"time": 50},
	})
	if got := int64(objectData(t, lowerTime)["time"].(float64)); got != 250 {
		t.Fatalf("lower gametime total = %d, want 250", got)
	}
	if got := int(objectData(t, lowerTime)["count"].(float64)); got != 3 {
		t.Fatalf("gametime reports = %d, want 3", got)
	}
	invalidTime := env.call(t, http.MethodPost, "/api/v5/up_day_gametime", requestOptions{
		uuid: accountID,
		body: map[string]any{"time": "soon"},
	})
	if code := errcodeOf(t, invalidTime); code != 1 || invalidTime["errmsg"] != "参数使用出错 upDayGameTime" {
		t.Fatalf("invalid gametime = %#v", invalidTime)
	}

	mark := env.call(t, http.MethodPost, "/api/v5/set_product_mark", requestOptions{
		uuid: accountID,
		body: map[string]any{"activity_id": "festival", "key": "day1"},
	})
	if code := errcodeOf(t, mark); code != 0 {
		t.Fatalf("set_product_mark errcode = %d: %#v", code, mark)
	}
}

func TestLoginRewardAndLogoutURL(t *testing.T) {
	env := newTestEnv(t)
	const accountID = "uuid-archive-static"
	env.ensureAccount(t, accountID)

	reward := env.call(t, http.MethodGet, "/api/v5/get_login_reward_info", requestOptions{uuid: accountID})
	if code := errcodeOf(t, reward); code != 0 {
		t.Fatalf("get_login_reward_info errcode = %d: %#v", code, reward)
	}
	data := objectData(t, reward)
	if data["name"] == "" || data["dsc"] == "" || data["item"] == nil {
		t.Fatalf("login reward data = %#v", data)
	}

	logoutURL := env.call(t, http.MethodGet, "/api/v5/get_logoutAccount_url", requestOptions{uuid: accountID})
	if code := errcodeOf(t, logoutURL); code != 0 {
		t.Fatalf("get_logoutAccount_url errcode = %d: %#v", code, logoutURL)
	}
	if got := objectData(t, logoutURL)["url"]; got != defaultLogoutAccountURL {
		t.Fatalf("logout url = %v, want %s", got, defaultLogoutAccountURL)
	}
}
