package savetransfer

import (
	"net/http"
	"strings"
	"testing"
)

func TestImportRecordsPendingMarkerAndResponseField(t *testing.T) {
	env := newPortableTestEnv(t)
	env.seedRoles()
	seedBalance(env, testAccountA, "", "yuanbao", 10)
	exported, archive := env.exportAs(testAccountA, testUserA)
	name := exported["name"].(string)

	imported := mustData(t, env.call("POST", "/api/v5/save_import", map[string]any{
		"name": name, "sha256": exported["sha256"],
	}))
	if imported["importPending"] != true {
		t.Fatalf("importPending = %v, want true (%v)", imported["importPending"], imported)
	}
	var receipt string
	if err := env.db.QueryRowContext(t.Context(),
		`SELECT receipt FROM save_import_pending WHERE account_id = ?`, testAccountA).Scan(&receipt); err != nil {
		t.Fatal(err)
	}
	if len(receipt) != 48 || strings.Trim(receipt, "0123456789abcdef") != "" {
		t.Fatalf("pending receipt = %q, want 48 hex chars", receipt)
	}

	// Raw upload also reports pending and rotates the receipt deterministically.
	resp, body := env.callRaw("/api/v5/save_import_archive", targetAccount, "application/zip", "", archive)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("upload import HTTP %d: %s", resp.StatusCode, body)
	}
	var receipt2 string
	if err := env.db.QueryRowContext(t.Context(),
		`SELECT receipt FROM save_import_pending WHERE account_id = ?`, targetAccount).Scan(&receipt2); err != nil {
		t.Fatal(err)
	}
	if receipt2 == "" || len(receipt2) != 48 {
		t.Fatalf("target pending receipt = %q", receipt2)
	}
	if !strings.Contains(string(body), `"importPending":true`) {
		t.Fatalf("import response missing importPending: %s", body)
	}
}

func TestImportRejectsSlotEntitlementBelowHighestSlot(t *testing.T) {
	env := newPortableTestEnv(t)
	env.seedRoles()
	_, archive := env.exportAs(testAccountA, testUserA)
	// roles occupy slots 1 and 2; a crafted progress.json claiming only slot 1
	// would hide the second role after import.
	compressed := replaceArchiveMember(t, archive, progressArc, []byte(
		`{"slotsBought":1,"profiles":[],"mailboxes":[],"notices":[],"wallets":[]}`))
	target := newPortableTestEnv(t)
	resp, body := target.callRaw("/api/v5/save_import_archive", targetAccount, "application/zip", "", compressed)
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("HTTP %d, want 422: %s", resp.StatusCode, body)
	}
	assertSQL(t, target.db, `SELECT COUNT(*) FROM accounts WHERE account_id = ?`, int64(0), targetAccount)
}

func TestImportRemovesOrphanAccountRoles(t *testing.T) {
	source := newPortableTestEnv(t)
	source.seedRoles()
	_, archive := source.exportAs(testAccountA, testUserA)

	target := newPortableTestEnv(t)
	const orphanUser = int64(55555)
	seedProfile(target, targetAccount, orphanUser, "orphan hero", 1)
	// Make sure the orphan has no save/slot; it is exactly the stale row a
	// previous import bug could leave behind.
	target.exec(`DELETE FROM account_slots WHERE account_id = ?`, targetAccount)
	target.exec(`DELETE FROM role_saves WHERE account_id = ?`, targetAccount)
	resp, body := target.callRaw("/api/v5/save_import_archive", targetAccount, "application/zip", "", archive)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("import HTTP %d: %s", resp.StatusCode, body)
	}
	assertSQL(t, target.db, `SELECT COUNT(*) FROM account_roles WHERE userid = ?`, int64(0), orphanUser)
	assertSQL(t, target.db, `SELECT COUNT(*) FROM account_roles WHERE account_id = ?`, int64(2), targetAccount)
}

func TestImportRollbackDoesNotLeavePendingMarker(t *testing.T) {
	source := newPortableTestEnv(t)
	source.seedRoles()
	seedMailbox(source, testAccountA, testUserA, "rejected message", 0)
	_, archive := source.exportAs(testAccountA, testUserA)

	target := newPortableTestEnv(t)
	target.exec(`CREATE TRIGGER reject_pending_mail BEFORE INSERT ON mailbox_messages
		WHEN NEW.title = 'rejected message' BEGIN SELECT RAISE(ABORT, 'injected import failure'); END`)
	resp, body := target.callRaw("/api/v5/save_import_archive", targetAccount, "application/zip", "", archive)
	if resp.StatusCode != http.StatusInternalServerError {
		t.Fatalf("HTTP %d: %s", resp.StatusCode, body)
	}
	assertSQL(t, target.db, `SELECT COUNT(*) FROM save_import_pending WHERE account_id = ?`, int64(0), targetAccount)
}
