package saves

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"aliveranme.io/ff-go-backend/internal/platform/database"
	"aliveranme.io/ff-go-backend/internal/platform/protocol"
)

type saveTestEnv struct {
	t      *testing.T
	module *Module
	proto  *protocol.Store
	server *httptest.Server
	store  *Store
	db     *sql.DB
}

func newSaveTestEnv(t *testing.T) *saveTestEnv {
	t.Helper()
	db, err := database.Open(filepath.Join(t.TempDir(), "saves-regression.db"))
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
	mod := New(db, proto, log)
	if err := database.Migrate(t.Context(), db, database.Source{Name: mod.Name(), FS: mod.Migrations()}); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mod.Register(mux)
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	return &saveTestEnv{t: t, module: mod, proto: proto, server: server, store: mod.Store(), db: db}
}

func (e *saveTestEnv) call(method, path, account string, userID int64, plain []byte) map[string]any {
	e.t.Helper()
	var body []byte
	if plain != nil {
		var err error
		body, err = e.proto.BusinessBytes(plain)
		if err != nil {
			e.t.Fatal(err)
		}
	}
	req, err := http.NewRequestWithContext(e.t.Context(), method, e.server.URL+path, bytes.NewReader(body))
	if err != nil {
		e.t.Fatal(err)
	}
	req.Header.Set("uuid", account)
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
	inner, err := e.proto.DecryptBusiness(raw)
	if err != nil {
		e.t.Fatalf("decrypt response: %v (%s)", err, raw)
	}
	var out map[string]any
	if err := json.Unmarshal(inner, &out); err != nil {
		e.t.Fatalf("decode response: %v (%s)", err, inner)
	}
	return out
}

func (e *saveTestEnv) downloadDoc(account string, userID int64) map[string]any {
	e.t.Helper()
	out := e.call(http.MethodGet, "/api/v5/download_user_file_2", account, userID, nil)
	if out["errcode"].(float64) != 0 {
		e.t.Fatalf("download = %v", out)
	}
	encoded, _ := out["data"].(string)
	raw, err := e.proto.DecryptBusiness([]byte(encoded))
	if err != nil {
		e.t.Fatal(err)
	}
	var doc []map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		e.t.Fatalf("decode inner role: %v (%s)", err, raw)
	}
	if len(doc) == 0 {
		e.t.Fatalf("empty role doc: %s", raw)
	}
	return doc[0]
}

func errcodeOf(t *testing.T, out map[string]any) int64 {
	t.Helper()
	value, ok := out["errcode"].(float64)
	if !ok {
		t.Fatalf("errcode missing: %v", out)
	}
	return int64(value)
}

func TestLuaSingleQuoteEscapeIsRepaired(t *testing.T) {
	env := newSaveTestEnv(t)
	const account = "acc-lua-escape"
	role := []byte(`[{"userid":42,"name":"Alice","note":"bad argument #3 to \'min\'"}]`)
	out := env.call(http.MethodPost, "/api/v5/upload_user_file_3/3/3", account, 42, role)
	if code := errcodeOf(t, out); code != 0 {
		t.Fatalf("upload errcode = %d (%v)", code, out)
	}
	down := env.downloadDoc(account, 42)
	if got, _ := down["note"].(string); !strings.Contains(got, "'min'") || strings.Contains(got, `\'`) {
		t.Fatalf("note = %q, want apostrophes repaired", down["note"])
	}
}

func TestUploadSanitizesNumbersAndClampsTimes(t *testing.T) {
	env := newSaveTestEnv(t)
	const account = "acc-sanitize"
	future := time.Now().Add(48 * time.Hour).Unix()
	role := []byte(`[{"userid":42,"name":"Alice","money":1e30,"neili":5e12,"read_book":{"startTime":"` + strconv.FormatInt(future, 10) + `"},"_flags":{"打坐时间":` + strconv.FormatInt(future, 10) + `}}]`)
	out := env.call(http.MethodPost, "/api/v5/upload_user_file_3/3/3", account, 42, role)
	if code := errcodeOf(t, out); code != 0 {
		t.Fatalf("upload errcode = %d (%v)", code, out)
	}
	down := env.downloadDoc(account, 42)
	if got := down["money"].(float64); got != 1e12 {
		t.Fatalf("money = %v, want capped 1e12", got)
	}
	if got := down["neili"].(float64); got != 1e9 {
		t.Fatalf("neili = %v, want capped 1e9", got)
	}
	book := down["read_book"].(map[string]any)
	if start, _ := book["startTime"].(float64); start > float64(time.Now().Add(2*time.Minute).Unix()) {
		t.Fatalf("read_book.startTime not clamped: %v", start)
	}
	flags := down["_flags"].(map[string]any)
	if start, _ := flags["打坐时间"].(float64); start > float64(time.Now().Add(2*time.Minute).Unix()) {
		t.Fatalf("打坐时间 not clamped: %v", start)
	}
}

func TestUploadRejectsInvalidDocumentExplicitly(t *testing.T) {
	env := newSaveTestEnv(t)
	const account = "acc-invalid"
	out := env.call(http.MethodPost, "/api/v5/upload_user_file_3/3/3", account, 42, []byte(`{"broken":`))
	if code := errcodeOf(t, out); code == 0 {
		t.Fatalf("invalid save must not report success: %v", out)
	}
}

func TestDownloadCorruptSaveFallsBackToLastGoodAndAvoidsNoSave(t *testing.T) {
	env := newSaveTestEnv(t)
	const account = "acc-corrupt"
	first := []byte(`[{"userid":42,"name":"Good","money":100}]`)
	if out := env.call(http.MethodPost, "/api/v5/upload_user_file_3/3/3", account, 42, first); errcodeOf(t, out) != 0 {
		t.Fatalf("first upload = %v", out)
	}
	second := []byte(`[{"userid":42,"name":"Newer","money":200}]`)
	if out := env.call(http.MethodPost, "/api/v5/upload_user_file_3/3/3", account, 42, second); errcodeOf(t, out) != 0 {
		t.Fatalf("second upload = %v", out)
	}
	if _, err := env.db.ExecContext(t.Context(),
		`UPDATE role_saves SET document = ?, sha256 = 'deadbeef' WHERE account_id = ? AND userid = 42`,
		[]byte(`{not json`), account,
	); err != nil {
		t.Fatal(err)
	}
	out := env.call(http.MethodGet, "/api/v5/download_user_file_2", account, 42, nil)
	if code := errcodeOf(t, out); code != 0 {
		t.Fatalf("corrupt save download errcode = %d, want recovered 0 (%v)", code, out)
	}
	down := env.downloadDoc(account, 42)
	if down["name"] != "Good" {
		t.Fatalf("fallback name = %v, want lastgood Good", down["name"])
	}
}

func TestDownloadUnrecoverableCorruptionReturnsTwo(t *testing.T) {
	env := newSaveTestEnv(t)
	const account = "acc-corrupt2"
	role := []byte(`[{"userid":42,"name":"Alice"}]`)
	if out := env.call(http.MethodPost, "/api/v5/upload_user_file_3/3/3", account, 42, role); errcodeOf(t, out) != 0 {
		t.Fatalf("upload = %v", out)
	}
	if _, err := env.db.ExecContext(t.Context(),
		`UPDATE role_saves SET document = ?, sha256 = 'deadbeef' WHERE account_id = ? AND userid = 42`,
		[]byte(`{not json`), account,
	); err != nil {
		t.Fatal(err)
	}
	out := env.call(http.MethodGet, "/api/v5/download_user_file_2", account, 42, nil)
	if code := errcodeOf(t, out); code != 2 {
		t.Fatalf("unrecoverable download errcode = %d, want 2 (never 1/无存档) (%v)", code, out)
	}
}

func TestImportPendingBlocksStaleUploadUntilReceiptReturned(t *testing.T) {
	env := newSaveTestEnv(t)
	const account = "acc-pending"
	pending, err := newTestImportPending(t, env.db, account)
	if err != nil {
		t.Fatal(err)
	}
	// 客户端拿着的旧档下载时附带 m_fzImportReceipt。
	out := env.call(http.MethodGet, "/api/v5/download_user_file_2", account, 42, nil)
	if _, ok := out["errcode"]; !ok {
		t.Fatalf("download response = %v", out)
	}
	down := env.downloadDoc(account, 42)
	receipt, _ := down["m_fzImportReceipt"].(string)
	if receipt != pending {
		t.Fatalf("download receipt = %q, want %q", receipt, pending)
	}
	stale := []byte(`[{"userid":42,"name":"Stale"}]`)
	blocked := env.call(http.MethodPost, "/api/v5/upload_user_file_3/3/3", account, 42, stale)
	if code := errcodeOf(t, blocked); code != 409 {
		t.Fatalf("stale upload errcode = %d, want 409 (%v)", code, blocked)
	}
	data, _ := blocked["data"].(map[string]any)
	if data["importPending"] != true || data["saveStored"] != false {
		t.Fatalf("blocked upload data = %v", data)
	}
	// 带正确 receipt 的导入档上传成功并清除 pending。
	withReceipt := []byte(`[{"userid":42,"name":"Imported","m_fzImportReceipt":"` + pending + `"}]`)
	if code := errcodeOf(t, env.call(http.MethodPost, "/api/v5/upload_user_file_3/3/3", account, 42, withReceipt)); code != 0 {
		t.Fatalf("upload with receipt failed: %v", code)
	}
	if _, ok, err := env.store.ImportPending(t.Context(), account); err != nil || ok {
		t.Fatalf("pending marker not cleared: ok=%v err=%v", ok, err)
	}
}

func newTestImportPending(t *testing.T, db *sql.DB, account string) (string, error) {
	t.Helper()
	// Ensure a save exists so download can attach the receipt.
	if _, err := db.ExecContext(t.Context(),
		`INSERT INTO role_saves (account_id, role_id, userid, slot_index, document, sha256, updated_at_ms)
		 VALUES (?, 'r1', 42, 1, ?, ?, 0)`,
		account, []byte(`[{"userid":42,"name":"Imported"}]`), sha256HexOf([]byte(`[{"userid":42,"name":"Imported"}]`)),
	); err != nil {
		return "", err
	}
	receipt := strings.Repeat("ab", 24)
	if _, err := db.ExecContext(t.Context(),
		`INSERT INTO save_import_pending (account_id, receipt, imported_at_ms) VALUES (?, ?, 0)`,
		account, receipt,
	); err != nil {
		return "", err
	}
	return receipt, nil
}

func sha256HexOf(raw []byte) string {
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func TestChongzhiRejectsUnclaimedMail(t *testing.T) {
	env := newSaveTestEnv(t)
	const account = "acc-mail"
	if _, err := env.db.ExecContext(t.Context(),
		`CREATE TABLE mailbox_messages (
			account_id TEXT NOT NULL, user_id INTEGER NOT NULL, mail_id INTEGER NOT NULL,
			title TEXT, contents TEXT, is_read INTEGER, is_get INTEGER, expire_at INTEGER, attachments TEXT,
			seq INTEGER PRIMARY KEY AUTOINCREMENT)`); err != nil {
		t.Fatal(err)
	}
	if _, err := env.db.ExecContext(t.Context(),
		`INSERT INTO mailbox_messages (account_id,user_id,mail_id,title,is_get,attachments)
		 VALUES (?, 42, 1, 'gift', 1, '{"loc_items":[{"id":"x","num":1,"state":0}]}')`, account,
	); err != nil {
		t.Fatal(err)
	}
	role := []byte(`[{"userid":42,"name":"Alice"}]`)
	out := env.call(http.MethodPost, "/api/v5/upload_user_file_3/chongzhi/3", account, 42, role)
	if code := errcodeOf(t, out); code != 7 {
		t.Fatalf("chongzhi unclaimed errcode = %d, want 7 (%v)", code, out)
	}
	if _, err := env.db.ExecContext(t.Context(),
		`UPDATE mailbox_messages SET attachments = '{"loc_items":[{"id":"x","num":1,"state":1}]}' WHERE account_id = ?`, account,
	); err != nil {
		t.Fatal(err)
	}
	out = env.call(http.MethodPost, "/api/v5/upload_user_file_3/chongzhi/3", account, 42, role)
	if code := errcodeOf(t, out); code != 0 {
		t.Fatalf("chongzhi claimed errcode = %d, want 0 (%v)", code, out)
	}
}

func TestUploadOwnershipAndBlacklistGuards(t *testing.T) {
	env := newSaveTestEnv(t)
	for _, stmt := range []string{
		`CREATE TABLE accounts (account_id TEXT PRIMARY KEY, active_userid INTEGER NOT NULL DEFAULT 0, slots_bought INTEGER NOT NULL DEFAULT 1)`,
		`CREATE TABLE account_roles (userid INTEGER PRIMARY KEY, account_id TEXT NOT NULL, role_id TEXT NOT NULL, name TEXT)`,
		`CREATE TABLE archive_accounts (account_id TEXT PRIMARY KEY, blacklisted INTEGER NOT NULL DEFAULT 0)`,
	} {
		if _, err := env.db.ExecContext(t.Context(), stmt); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := env.db.ExecContext(t.Context(),
		`INSERT INTO accounts (account_id, active_userid) VALUES ('acc-owner', 42), ('acc-other', 7)`); err != nil {
		t.Fatal(err)
	}
	if _, err := env.db.ExecContext(t.Context(),
		`INSERT INTO account_roles (userid, account_id, role_id, name) VALUES (42, 'acc-owner', 'r42', 'A'), (99, 'acc-other', 'r99', 'B')`); err != nil {
		t.Fatal(err)
	}
	role := []byte(`[{"userid":42,"name":"Alice"}]`)
	foreign := env.call(http.MethodPost, "/api/v5/upload_user_file_3/3/3", "acc-owner", 99, []byte(`[{"userid":99,"name":"Eve"}]`))
	if code := errcodeOf(t, foreign); code != 409 {
		t.Fatalf("foreign role upload errcode = %d, want 409 (%v)", code, foreign)
	}
	if code := errcodeOf(t, env.call(http.MethodPost, "/api/v5/upload_user_file_3/3/3", "acc-owner", 42, role)); code != 0 {
		t.Fatalf("own upload failed: %d", code)
	}
	if _, err := env.db.ExecContext(t.Context(),
		`INSERT INTO archive_accounts (account_id, blacklisted) VALUES ('acc-owner', 1)`); err != nil {
		t.Fatal(err)
	}
	blocked := env.call(http.MethodPost, "/api/v5/upload_user_file_3/3/3", "acc-owner", 42, role)
	if code := errcodeOf(t, blocked); code != 1 {
		t.Fatalf("blacklisted upload errcode = %d, want 1 (%v)", code, blocked)
	}
}

func TestUploadStaleRoleDoesNotStealActivePointer(t *testing.T) {
	env := newSaveTestEnv(t)
	for _, stmt := range []string{
		`CREATE TABLE accounts (account_id TEXT PRIMARY KEY, active_userid INTEGER NOT NULL DEFAULT 0, slots_bought INTEGER NOT NULL DEFAULT 1)`,
		`CREATE TABLE account_roles (userid INTEGER PRIMARY KEY, account_id TEXT NOT NULL, role_id TEXT NOT NULL, name TEXT)`,
	} {
		if _, err := env.db.ExecContext(t.Context(), stmt); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := env.db.ExecContext(t.Context(),
		`INSERT INTO accounts (account_id, active_userid, slots_bought) VALUES ('acc-active', 200, 2)`); err != nil {
		t.Fatal(err)
	}
	if _, err := env.db.ExecContext(t.Context(),
		`INSERT INTO account_roles (userid, account_id, role_id, name) VALUES (100, 'acc-active', 'r100', 'A'), (200, 'acc-active', 'r200', 'B')`); err != nil {
		t.Fatal(err)
	}
	if _, err := env.db.ExecContext(t.Context(),
		`INSERT INTO account_slots (account_id, slot_index, role_id, userid, active, updated_at_ms) VALUES
		 ('acc-active', 1, 'r100', 100, 0, 0), ('acc-active', 2, 'r200', 200, 1, 0)`); err != nil {
		t.Fatal(err)
	}
	role := []byte(`[{"userid":100,"name":"A"}]`)
	if code := errcodeOf(t, env.call(http.MethodPost, "/api/v5/upload_user_file_3/3/3", "acc-active", 100, role)); code != 0 {
		t.Fatalf("stale role upload failed: %d", code)
	}
	var activeUser, slotActive int
	if err := env.db.QueryRowContext(t.Context(), `SELECT active_userid FROM accounts WHERE account_id = 'acc-active'`).Scan(&activeUser); err != nil {
		t.Fatal(err)
	}
	if activeUser != 200 {
		t.Fatalf("active_userid = %d, want 200", activeUser)
	}
	if err := env.db.QueryRowContext(t.Context(), `SELECT active FROM account_slots WHERE account_id = 'acc-active' AND slot_index = 2`).Scan(&slotActive); err != nil {
		t.Fatal(err)
	}
	if slotActive != 1 {
		t.Fatalf("slot2 active = %d, want 1", slotActive)
	}
	if err := env.db.QueryRowContext(t.Context(), `SELECT active FROM account_slots WHERE account_id = 'acc-active' AND slot_index = 1`).Scan(&slotActive); err != nil {
		t.Fatal(err)
	}
	if slotActive != 0 {
		t.Fatalf("slot1 active = %d, want 0", slotActive)
	}
}

func TestDownloadFallsBackToActiveSlotForStaleUserID(t *testing.T) {
	env := newSaveTestEnv(t)
	for _, stmt := range []string{
		`CREATE TABLE accounts (account_id TEXT PRIMARY KEY, active_userid INTEGER NOT NULL DEFAULT 0, slots_bought INTEGER NOT NULL DEFAULT 1)`,
		`CREATE TABLE account_roles (userid INTEGER PRIMARY KEY, account_id TEXT NOT NULL, role_id TEXT NOT NULL, name TEXT)`,
	} {
		if _, err := env.db.ExecContext(t.Context(), stmt); err != nil {
			t.Fatal(err)
		}
	}
	// role 200 exists and is active; header 999 is an unowned stale local id.
	if _, err := env.db.ExecContext(t.Context(),
		`INSERT INTO accounts (account_id, active_userid) VALUES ('acc-fallback', 200)`); err != nil {
		t.Fatal(err)
	}
	if _, err := env.db.ExecContext(t.Context(),
		`INSERT INTO account_roles (userid, account_id, role_id, name) VALUES (200, 'acc-fallback', 'r200', 'B')`); err != nil {
		t.Fatal(err)
	}
	if _, err := env.db.ExecContext(t.Context(),
		`INSERT INTO account_slots (account_id, slot_index, role_id, userid, active, updated_at_ms) VALUES ('acc-fallback', 1, 'r200', 200, 1, 0)`); err != nil {
		t.Fatal(err)
	}
	doc := []byte(`[{"userid":200,"name":"B"}]`)
	if _, err := env.db.ExecContext(t.Context(),
		`INSERT INTO role_saves (account_id, role_id, userid, slot_index, document, sha256, updated_at_ms) VALUES ('acc-fallback', 'r200', 200, 1, ?, ?, 0)`,
		doc, sha256HexOf(doc)); err != nil {
		t.Fatal(err)
	}
	down := env.downloadDoc("acc-fallback", 999)
	if down["name"] != "B" {
		t.Fatalf("fallback download name = %v, want B", down["name"])
	}
	// 属于其他账号的 userid 不参与 active slot 回落。
	if _, err := env.db.ExecContext(t.Context(),
		`INSERT INTO account_roles (userid, account_id, role_id, name) VALUES (888, 'acc-someone-else', 'r888', 'X')`); err != nil {
		t.Fatal(err)
	}
	cross := env.call(http.MethodGet, "/api/v5/download_user_file_2", "acc-fallback", 888, nil)
	if code := errcodeOf(t, cross); code == 0 {
		t.Fatalf("foreign role download must fail: %v", cross)
	}
}

func TestUploadMergesCkLimitByMaxAndAppliesStorageBoxes(t *testing.T) {
	env := newSaveTestEnv(t)
	const account = "acc-ck"
	stored := []byte(`[{"userid":42,"name":"Alice","ckLimit":502,"baseCkLimit":30}]`)
	uploaded := []byte(`[{"userid":42,"name":"Alice","ckLimit":500,"baseCkLimit":30}]`)
	store := env.store
	if err := store.PutRoleSave(t.Context(), RoleSave{AccountID: account, UserID: 42, SlotIndex: 1, Document: stored}); err != nil {
		t.Fatal(err)
	}
	if code := errcodeOf(t, env.call(http.MethodPost, "/api/v5/upload_user_file_3/3/3", account, 42, uploaded)); code != 0 {
		t.Fatalf("upload failed: %d", code)
	}
	down := env.downloadDoc(account, 42)
	if got, _ := down["ckLimit"].(float64); got != 502 {
		t.Fatalf("ckLimit = %v, want max 502", down["ckLimit"])
	}
	withBoxes := []byte(`[{"userid":42,"name":"Alice","ckLimit":30,"baseCkLimit":30,"_shop":{"boxes":[{"id":1,"extra":{"itemId":"chuwuxiang001"}}]}}]`)
	if code := errcodeOf(t, env.call(http.MethodPost, "/api/v5/upload_user_file_3/3/3", account, 42, withBoxes)); code != 0 {
		t.Fatalf("upload with boxes failed: %d", code)
	}
	down = env.downloadDoc(account, 42)
	if got, _ := down["ckLimit"].(float64); got != 502 {
		t.Fatalf("ckLimit must never decrease: %v, want 502", down["ckLimit"])
	}
	const fresh = "acc-ck-fresh"
	if code := errcodeOf(t, env.call(http.MethodPost, "/api/v5/upload_user_file_3/3/3", fresh, 42, withBoxes)); code != 0 {
		t.Fatalf("fresh upload with boxes failed: %d", code)
	}
	down = env.downloadDoc(fresh, 42)
	if got, _ := down["ckLimit"].(float64); got != 32 {
		t.Fatalf("fresh ckLimit with wood box = %v, want 32", down["ckLimit"])
	}
}

func TestSaveDownloadForcesOfflinePVPFlag(t *testing.T) {
	env := newSaveTestEnv(t)
	const account = "acc-pvp"
	role := []byte(`[{"userid":42,"name":"Pvp","_flags":{"PVP战斗状态":"在线中","打坐时间":1}}]`)
	if out := env.call(http.MethodPost, "/api/v5/upload_user_file_3/3/3", account, 42, role); errcodeOf(t, out) != 0 {
		t.Fatalf("upload = %v", out)
	}
	down := env.downloadDoc(account, 42)
	flags, ok := down["_flags"].(map[string]any)
	if !ok {
		t.Fatalf("_flags = %T, want object", down["_flags"])
	}
	if got, _ := flags["PVP战斗状态"].(string); got != "离线模式" {
		t.Fatalf("PVP战斗状态 = %q, want 离线模式", got)
	}
}

func TestUploadClampsNegativeCurrencyToZero(t *testing.T) {
	env := newSaveTestEnv(t)
	const account = "acc-negative-currency"
	role := []byte(`[{"userid":42,"name":"Neg","money":-100,"yinpiao":-1,"spcl":5}]`)
	if out := env.call(http.MethodPost, "/api/v5/upload_user_file_3/3/3", account, 42, role); errcodeOf(t, out) != 0 {
		t.Fatalf("upload = %v", out)
	}
	down := env.downloadDoc(account, 42)
	if got, _ := down["money"].(float64); got != 0 {
		t.Fatalf("money = %v, want 0", down["money"])
	}
	if got, _ := down["yinpiao"].(float64); got != 0 {
		t.Fatalf("yinpiao = %v, want 0", down["yinpiao"])
	}
	if got, _ := down["spcl"].(float64); got != 5 {
		t.Fatalf("spcl = %v, want 5", down["spcl"])
	}
}

type staticYuanbaoProjector struct {
	balance int64
}

func (p *staticYuanbaoProjector) YuanbaoBalance(_ context.Context, _ string, _ int64) (int64, error) {
	return p.balance, nil
}

func TestSaveProjectsWalletYuanbaoInsteadOfClientValue(t *testing.T) {
	env := newSaveTestEnv(t)
	projector := &staticYuanbaoProjector{balance: 777}
	env.module.SetYuanbaoProjector(projector)
	const account = "acc-yuanbao-project"

	role := []byte(`[{"userid":42,"name":"Alice","yuanbao":9999999,"money":999}]`)
	if out := env.call(http.MethodPost, "/api/v5/upload_user_file_3/3/3", account, 42, role); errcodeOf(t, out) != 0 {
		t.Fatalf("upload = %v", out)
	}
	down := env.downloadDoc(account, 42)
	if got := down["yuanbao"].(float64); got != 777 {
		t.Fatalf("download yuanbao = %v, want wallet 777", got)
	}
	if got := down["money"].(float64); got != 999 {
		t.Fatalf("money = %v, want client value 999 (role currency)", got)
	}
	// 客户端旧档再次上传也不会把钱包余额冲掉。
	stale := []byte(`[{"userid":42,"name":"Alice","yuanbao":0,"money":999}]`)
	if out := env.call(http.MethodPost, "/api/v5/upload_user_file_3/3/3", account, 42, stale); errcodeOf(t, out) != 0 {
		t.Fatalf("stale upload = %v", out)
	}
	projector.balance = 42
	down = env.downloadDoc(account, 42)
	if got := down["yuanbao"].(float64); got != 42 {
		t.Fatalf("download yuanbao after wallet change = %v, want 42", got)
	}
}
