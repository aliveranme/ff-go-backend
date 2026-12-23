package savetransfer

import (
	"bytes"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json/v2"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"testing"

	"aliveranme.io/ff-go-backend/internal/modules/mailbox"
	"aliveranme.io/ff-go-backend/internal/modules/wallet"
	"aliveranme.io/ff-go-backend/internal/platform/database"
)

const targetAccount = "other-installation-account"

func TestRawExportWithoutProtocolKeys(t *testing.T) {
	t.Parallel()
	env := newTestEnv(t)
	env.seedRoles()
	module, err := New(env.db, env.dataDir, nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	module.Register(mux)
	module.RegisterLocalArchives(mux)
	req := httptest.NewRequest(http.MethodPost, "/api/v5/save_export_archive", nil)
	req.RemoteAddr = "[::1]:1234"
	req.Header.Set("uuid", testAccountA)
	resp := httptest.NewRecorder()
	mux.ServeHTTP(resp, req)
	if resp.Code != http.StatusOK || resp.Header().Get("Content-Type") != "application/zip" {
		t.Fatalf("HTTP %d, type %s", resp.Code, resp.Header().Get("Content-Type"))
	}
	if got := mustManifest(t, resp.Body.Bytes()).AccountID; got != testAccountA {
		t.Fatalf("export account = %q", got)
	}
}

func TestPortableArchiveAcrossInstallations(t *testing.T) {
	t.Parallel()
	source := newPortableTestEnv(t)
	source.seedRoles()
	seedProfile(source, testAccountA, testUserA, "original hero", 1)
	seedProfile(source, testAccountA, testUserB, "another hero", 2)
	source.exec(`UPDATE accounts SET slots_bought = 4 WHERE account_id = ?`, testAccountA)
	document := fmt.Appendf(nil, `[{"userid":"%d","money":9007199254740993,"primeryKey":"source-primery-key",`+
		`"_account":"{\"profile\":{\"nameChangedAt\":15},\"realname\":{\"ai\":\"source-ai\"},\"sessions\":[{}]}",`+
		`"_social":{"wishes":[1],"realname":{"idcard":"source-idcard"}}},{"opaque":9007199254740995}]`, testUserA)
	source.putRole(testAccountA, testRoleA, testUserA, 1, document)
	source.exec(`INSERT INTO primery_keys VALUES (?, ?, 'source-dedicated-token', 0)`, testAccountA, testUserA)
	seedBalance(source, testAccountA, "", "yuanbao", 150)
	seedBalance(source, testAccountA, strconv.FormatInt(testUserA, 10), "mingbi", 21)
	seedBalance(source, testAccountA, strconv.FormatInt(testUserB, 10), "mingbi", 44)
	seedMailbox(source, testAccountA, testUserA, "portable gold", 3)
	source.exec(`INSERT INTO wallet_transactions
		(idempotency_key, account_id, currency, delta, balance_after, reference, created_at_ms)
		VALUES (?, ?, 'yuanbao', 3, 150, 'mailbox', 0), ('source-payment-token', ?, 'yuanbao', 50, 50, 'payment', 0)`,
		mailClaimPrefix(testAccountA, testUserA)+"1:yuanbao", testAccountA, testAccountA,
	)
	source.exec(`INSERT INTO mailbox_notices (account_id,user_id,notice_key,title,contents,delivered_at)
		VALUES (?, ?, 'delivered', 'old title', 'old message', 10), (?, ?, 'pending', 'pending title', 'pending message', NULL)`,
		testAccountA, testUserA, testAccountA, testUserA,
	)
	response, archive := source.callRaw("/api/v5/save_export_archive", testAccountA, "", "", nil)
	if response.StatusCode != http.StatusOK || response.Header.Get("Content-Type") != "application/zip" {
		t.Fatalf("export HTTP %d: %s", response.StatusCode, archive)
	}
	sum := sha256.Sum256(archive)
	digest := hex.EncodeToString(sum[:])
	if response.Header.Get("X-Save-SHA256") != digest || response.Header.Get("Content-Disposition") == "" {
		t.Fatalf("download headers: %v", response.Header)
	}
	manifest := mustManifest(t, archive)
	if manifest.Format != formatName || manifest.Version != formatVersion || manifest.AccountID != testAccountA {
		t.Fatalf("unexpected manifest: %+v", manifest)
	}
	for _, entry := range readZipEntries(t, archive) {
		for _, secret := range []string{"source-primery-key", "source-ai", "source-idcard", "source-dedicated-token", "source-payment-token"} {
			if bytes.Contains(entry.Data, []byte(secret)) {
				t.Fatalf("%s contains sensitive state %q", entry.Name, secret)
			}
		}
	}

	target := newPortableTestEnv(t)
	const existingUser = 31
	seedProfile(target, targetAccount, existingUser, "previous hero", 4)
	target.putRole(targetAccount, "old-save-key", existingUser, 1, []byte(`{"userid":31,"money":1,"_account":"{\"realname\":{\"ai\":\"destination-ai\"}}"}`))
	// The source IDs already belong to another account on the target installation.
	seedProfile(target, testAccountA, testUserA, "unrelated local hero", 5)
	seedProfile(target, testAccountA, testUserB, "unrelated local second hero", 6)
	target.putRole(testAccountA, testRoleA, testUserA, 1, roleDocument(testUserA, 40, "unrelated"))
	// Save-only legacy rows also reserve their numeric IDs.
	target.putRole(testAccountA, "legacy-role", testUserB+1, 3, roleDocument(testUserB+1, 80, "legacy"))
	seedBalance(target, testAccountA, "", "yuanbao", 30)
	seedMailbox(target, testAccountA, testUserA, "untouched mailbox", 0)
	target.exec(`INSERT INTO primery_keys VALUES (?, ?, 'destination-token', 0)`, targetAccount, existingUser)
	target.exec(`INSERT INTO wallet_transactions
		(idempotency_key, account_id, currency, delta, balance_after, reference, created_at_ms)
		VALUES ('destination-payment', ?, 'yuanbao', 9, 9, 'payment', 0)`, targetAccount,
	)
	target.exec(`INSERT INTO mailbox_notices (account_id,user_id,notice_key,title,contents,delivered_at)
		VALUES (?, ?, 'delivered', 'destination title', 'destination message', 20)`, targetAccount, existingUser,
	)

	checkImport := func() []int64 {
		t.Helper()
		resp, body := target.callRaw("/api/v5/save_import_archive", targetAccount, "application/zip", digest, archive)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("import HTTP %d: %s", resp.StatusCode, body)
		}
		var payload struct {
			Data struct {
				AccountID string `json:"accountId"`
				Preimport string `json:"preimport"`
			} `json:"data"`
		}
		if err := json.Unmarshal(body, &payload); err != nil {
			t.Fatal(err)
		}
		if payload.Data.AccountID != targetAccount || !target.backupExists(targetAccount, payload.Data.Preimport) {
			t.Fatalf("bad import response: %s", body)
		}
		slots, err := target.saves.ListSlots(t.Context(), targetAccount)
		if err != nil || len(slots) != 2 {
			t.Fatalf("restored slots: %+v, %v", slots, err)
		}
		if slots[0].UserID != existingUser || slots[0].RoleID != "31" || !slots[0].Active || slots[1].UserID != testUserB+2 || slots[1].Active {
			t.Fatalf("incorrect destination user mapping: %+v", slots)
		}
		return []int64{slots[0].UserID, slots[1].UserID}
	}
	ids := checkImport()
	if repeated := checkImport(); repeated[0] != ids[0] || repeated[1] != ids[1] {
		t.Fatalf("repeat upload changed destination ids: %v to %v", ids, repeated)
	}
	got := target.saveBytes(targetAccount, ids[0])
	for _, field := range []string{`"userid":"31"`, `"money":9007199254740993`, `"opaque":9007199254740995`, `nameChangedAt`, `"wishes":[1]`, `destination-ai`} {
		if !bytes.Contains(got, []byte(field)) {
			t.Errorf("restored save missing %s: %s", field, got)
		}
	}
	if got := target.saveBytes(targetAccount, ids[1]); !bytes.Contains(got, fmt.Appendf(nil, `"userid":%d`, ids[1])) {
		t.Fatalf("missed second role userid: %s", got)
	}
	if got := target.saveBytes(testAccountA, testUserA); !bytes.Equal(got, roleDocument(testUserA, 40, "unrelated")) {
		t.Fatalf("source account selector overwrote another account: %s", got)
	}

	assertSQL(t, target.db, `SELECT active_userid FROM accounts WHERE account_id = ?`, int64(existingUser), targetAccount)
	assertSQL(t, target.db, `SELECT slots_bought FROM accounts WHERE account_id = ?`, int64(4), targetAccount)
	assertSQL(t, target.db, `SELECT cid FROM accounts WHERE account_id = ?`, int64(4), targetAccount)
	assertSQL(t, target.db, `SELECT channel FROM accounts WHERE account_id = ?`, "local-channel", targetAccount)
	assertSQL(t, target.db, `SELECT role_id FROM account_roles WHERE userid = ?`, "profile-31", existingUser)
	assertSQL(t, target.db, `SELECT name FROM account_roles WHERE userid = ?`, "original hero", existingUser)
	assertSQL(t, target.db, `SELECT name FROM account_roles WHERE userid = ?`, "another hero", ids[1])
	assertSQL(t, target.db, `SELECT name FROM account_roles WHERE userid = ?`, "unrelated local hero", testUserA)
	assertSQL(t, target.db, `SELECT primery_key FROM primery_keys WHERE account_id = ? AND userid = ?`, "destination-token", targetAccount, existingUser)
	assertSQL(t, target.db, `SELECT COUNT(*) FROM wallet_transactions WHERE idempotency_key = 'destination-payment'`, int64(1))
	assertSQL(t, target.db, `SELECT COUNT(*) FROM wallet_transactions WHERE idempotency_key = 'source-payment-token'`, int64(0))
	assertSQL(t, target.db, `SELECT COUNT(*) FROM wallet_transactions WHERE idempotency_key = ?`, int64(1), mailClaimPrefix(targetAccount, existingUser)+"1:yuanbao")
	assertSQL(t, target.db, `SELECT delivered_at FROM mailbox_notices WHERE notice_key = 'delivered' AND account_id = ?`, int64(20), targetAccount)
	assertSQL(t, target.db, `SELECT title FROM mailbox_notices WHERE notice_key = 'delivered' AND account_id = ?`, "destination title", targetAccount)
	assertSQL(t, target.db, `SELECT COUNT(*) FROM mailbox_notices WHERE notice_key = 'pending' AND account_id = ? AND delivered_at IS NULL`, int64(1), targetAccount)

	ledger := wallet.NewLedger(target.db)
	for _, test := range []struct {
		account, role, currency string
		balance                 int64
	}{
		{account: targetAccount, currency: "yuanbao", balance: 150},
		{account: targetAccount, role: "31", currency: "mingbi", balance: 21},
		{account: targetAccount, role: strconv.FormatInt(ids[1], 10), currency: "mingbi", balance: 44},
		{account: testAccountA, currency: "yuanbao", balance: 30},
	} {
		balance, err := ledger.Balance(t.Context(), test.account, test.role, test.currency)
		if err != nil || balance != test.balance {
			t.Errorf("%s/%s %s balance = %d, %v, want %d", test.account, test.role, test.currency, balance, err, test.balance)
		}
	}
	box := mailbox.NewStore(target.db)
	mails, err := box.Mails(t.Context(), targetAccount, existingUser)
	if err != nil || len(mails) != 1 || mails[0].Title != "portable gold" || mails[0].IsRead != mailbox.IsRead || mails[0].IsGet != mailbox.GetAward {
		t.Fatalf("restored mail: %+v, %v", mails, err)
	}
	state, err := box.EnsureState(t.Context(), targetAccount, existingUser, 100)
	if err != nil || state.NextID != 2 || state.CurrencyVersion != 8 {
		t.Fatalf("restored mailbox state: %+v, %v", state, err)
	}
	assertSQL(t, target.db, `SELECT title FROM mailbox_messages WHERE account_id = ? AND user_id = ?`, "untouched mailbox", testAccountA, testUserA)

	target.server.Close()
	if err := target.db.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := database.Open(filepath.Join(target.dataDir, "savetransfer.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := reopened.Close(); err != nil {
			t.Error(err)
		}
	})
	assertSQL(t, reopened, `SELECT CAST(document AS TEXT) FROM role_saves WHERE account_id = ? AND userid = ?`, string(got), targetAccount, existingUser)
	assertSQL(t, reopened, `SELECT balance FROM wallets WHERE account_id = ? AND currency = 'yuanbao'`, int64(150), targetAccount)
	assertSQL(t, reopened, `SELECT title FROM mailbox_messages WHERE account_id = ? AND user_id = ?`, "portable gold", targetAccount, existingUser)
}

func TestPortableArchiveRejectsWrongOwnersAndCorruption(t *testing.T) {
	t.Parallel()
	source := newPortableTestEnv(t)
	source.seedRoles()
	seedBalance(source, testAccountA, "", "yuanbao", 10)
	_, archive := source.exportAs(testAccountA, testUserA)
	target := newPortableTestEnv(t)

	for _, test := range []struct {
		name    string
		archive []byte
		digest  string
		status  int
	}{
		{name: "malformed zip", archive: []byte("invalid"), status: http.StatusUnprocessableEntity},
		{name: "wrong whole-file checksum", archive: archive, digest: "bad", status: http.StatusUnprocessableEntity},
		{
			name: "tampered member checksum", status: http.StatusUnprocessableEntity,
			archive: mutateManifest(t, archive, func(m *Manifest) { m.Files[0].SHA256 = string(bytes.Repeat([]byte{'0'}, 64)) }),
		},
		{
			name: "foreign wallet owner", status: http.StatusUnprocessableEntity,
			archive: replaceArchiveMember(t, archive, progressArc, []byte(`{"slotsBought":2,"profiles":[],"mailboxes":[],"notices":[],"wallets":[{"userid":666,"currency":"mingbi","balance":100}]}`)),
		},
		{
			name: "credential field", status: http.StatusUnprocessableEntity,
			archive: replaceArchiveMember(t, archive, progressArc, []byte(`{"slotsBought":2,"profiles":[],"mailboxes":[],"notices":[],"wallets":[],"token":"forbidden"}`)),
		},
		{
			name: "duplicate json keys", status: http.StatusUnprocessableEntity,
			archive: replaceArchiveMember(t, archive, progressArc, []byte(`{"slotsBought":1,"slotsBought":3,"profiles":[],"mailboxes":[],"notices":[],"wallets":[]}`)),
		},
		{
			name: "duplicate role owner", status: http.StatusUnprocessableEntity,
			archive: mutateManifest(t, archive, func(m *Manifest) { m.Roles[0].UserID, m.Roles[0].DisplayUserID = testUserB, testUserB }),
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			resp, body := target.callRaw("/api/v5/save_import_archive", targetAccount, "application/zip", test.digest, test.archive)
			if resp.StatusCode != test.status {
				t.Fatalf("HTTP %d, want %d: %s", resp.StatusCode, test.status, body)
			}
		})
	}
	assertSQL(t, target.db, `SELECT COUNT(*) FROM accounts`, int64(0))
	if rows := target.listAs(targetAccount, 0); len(rows) != 0 {
		t.Fatalf("rejected uploads created preimport backups: %v", rows)
	}

	req := httptest.NewRequest(http.MethodPost, "/api/v5/save_import_archive", nil)
	req.Header.Set("uuid", targetAccount)
	req.Header.Set("X-Forwarded-For", "127.0.0.1")
	mux := http.NewServeMux()
	target.module.Register(mux)
	target.module.RegisterLocalArchives(mux)
	recorder := httptest.NewRecorder()
	mux.ServeHTTP(recorder, req)
	if recorder.Code != http.StatusForbidden {
		t.Fatalf("non-loopback upload HTTP %d, want 403", recorder.Code)
	}

	req = httptest.NewRequest(http.MethodPost, "/api/v5/save_import_archive", nil)
	req.RemoteAddr = "127.0.0.1:1234"
	req.Header.Set("uuid", targetAccount)
	req.Header.Set("Content-Type", "application/zip")
	req.ContentLength = maxArchiveBytes + 1
	recorder = httptest.NewRecorder()
	mux.ServeHTTP(recorder, req)
	if recorder.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized upload HTTP %d, want 413", recorder.Code)
	}
}

func TestPortableArchiveRollsBackProgress(t *testing.T) {
	t.Parallel()
	source := newPortableTestEnv(t)
	source.seedRoles()
	seedBalance(source, testAccountA, "", "yuanbao", 123)
	seedMailbox(source, testAccountA, testUserA, "rejected message", 0)
	_, archive := source.exportAs(testAccountA, testUserA)
	target := newPortableTestEnv(t)
	const targetUser = 11
	seedProfile(target, targetAccount, targetUser, "previous hero", 1)
	original := roleDocument(targetUser, 41, "original")
	target.putRole(targetAccount, "11", targetUser, 1, original)
	seedBalance(target, targetAccount, "", "yuanbao", 321)
	seedMailbox(target, targetAccount, targetUser, "original message", 0)
	target.exec(`CREATE TRIGGER reject_portable_mail BEFORE INSERT ON mailbox_messages
		WHEN NEW.title = 'rejected message' BEGIN SELECT RAISE(ABORT, 'injected import failure'); END`)
	resp, body := target.callRaw("/api/v5/save_import_archive", targetAccount, "application/zip", "", archive)
	if resp.StatusCode != http.StatusInternalServerError {
		t.Fatalf("HTTP %d: %s", resp.StatusCode, body)
	}
	if got := target.saveBytes(targetAccount, targetUser); !bytes.Equal(got, original) {
		t.Fatalf("restore did not roll back role: %s", got)
	}
	assertSQL(t, target.db, `SELECT COUNT(*) FROM account_roles WHERE account_id = ?`, int64(1), targetAccount)
	assertSQL(t, target.db, `SELECT name FROM account_roles WHERE userid = ?`, "previous hero", targetUser)
	assertSQL(t, target.db, `SELECT balance FROM wallets WHERE account_id = ? AND currency = 'yuanbao'`, int64(321), targetAccount)
	assertSQL(t, target.db, `SELECT title FROM mailbox_messages WHERE account_id = ? AND user_id = ?`, "original message", targetAccount, targetUser)
	rows := target.listAs(targetAccount, targetUser)
	if len(rows) != 1 || rows[0]["auto"] != true || rows[0]["valid"] != true {
		t.Fatalf("rollback did not leave a valid preimport backup: %v", rows)
	}
}

func seedProfile(env *testEnv, accountID string, userID int64, name string, cid int64) {
	env.t.Helper()
	env.exec(`INSERT INTO accounts (account_id, cid, channel, platform, created_at_ms, updated_at_ms)
		VALUES (?, ?, 'local-channel', 'local-platform', 1, 2) ON CONFLICT(account_id) DO NOTHING`, accountID, cid,
	)
	env.exec(`INSERT INTO account_roles (userid, account_id, role_id, name, created_at_ms, updated_at_ms)
		VALUES (?, ?, ?, ?, 42, 0)`, userID, accountID, fmt.Sprint("profile-", userID), name,
	)
}

func seedBalance(env *testEnv, accountID, roleID, currency string, balance int64) {
	env.t.Helper()
	env.exec(`INSERT INTO wallets VALUES (?, ?, ?, ?, 0)`, accountID, roleID, currency, balance)
}

func seedMailbox(env *testEnv, accountID string, userID int64, title string, attachment int64) {
	env.t.Helper()
	env.exec(`INSERT INTO mailbox_state VALUES (?, ?, 2, 8, 0)`, accountID, userID)
	env.exec(`INSERT INTO mailbox_messages (account_id, user_id, mail_id, title, is_read, is_get, attachments)
		VALUES (?, ?, 1, ?, 1, 2, ?)`, accountID, userID, title,
		fmt.Sprintf(`{"new_currencys":[{"id":"yuanbao","num":%d,"state":1}]}`, attachment),
	)
}

func assertSQL[T comparable](t *testing.T, db *sql.DB, query string, expected T, args ...any) {
	t.Helper()
	var result T
	if err := db.QueryRowContext(t.Context(), query, args...).Scan(&result); err != nil || result != expected {
		t.Errorf("%s = %v, %v, want %v", query, result, err, expected)
	}
}

func replaceArchiveMember(t *testing.T, archive []byte, path string, data []byte) []byte {
	t.Helper()
	entries := readZipEntries(t, archive)
	for i := range entries {
		if entries[i].Name == path {
			entries[i].Data = data
		}
	}
	sum := sha256.Sum256(data)
	return mutateManifest(t, writeZipEntries(t, entries), func(manifest *Manifest) {
		for i := range manifest.Files {
			if manifest.Files[i].Path == path {
				manifest.Files[i].Size = int64(len(data))
				manifest.Files[i].SHA256 = hex.EncodeToString(sum[:])
			}
		}
	})
}
