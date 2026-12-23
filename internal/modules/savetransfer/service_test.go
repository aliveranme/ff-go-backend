package savetransfer

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"aliveranme.io/ff-go-backend/internal/modules/saves"
)

func TestExportListImportRoundTrip(t *testing.T) {
	env := newTestEnv(t)
	env.seedRoles()

	exported, archive := env.exportAs(testAccountA, testUserA)
	name, _ := exported["name"].(string)
	if !strings.HasPrefix(name, exportPrefix) || !strings.HasSuffix(name, ".zip") {
		t.Fatalf("name = %q", name)
	}
	if digest, _ := exported["sha256"].(string); len(digest) != 64 {
		t.Fatalf("sha256 = %q", digest)
	}
	if files := intAt(exported, "files"); files != 4 {
		t.Fatalf("files = %d, want 4 (slots, progress, and two roles)", files)
	}
	manifest := mustManifest(t, archive)
	if manifest.AccountID != testAccountA || manifest.Version != formatVersion {
		t.Fatalf("manifest = %+v", manifest)
	}
	if len(manifest.Roles) != 2 || len(manifest.Files) != 4 {
		t.Fatalf("manifest roles/files = %d/%d", len(manifest.Roles), len(manifest.Files))
	}
	if !env.backupExists(testAccountA, name) {
		t.Fatal("export did not persist a backup file")
	}

	rows := env.listAs(testAccountA, testUserA)
	if len(rows) != 1 || rows[0]["name"] != name {
		t.Fatalf("list = %v", rows)
	}
	if valid, _ := rows[0]["valid"].(bool); !valid {
		t.Fatalf("exported backup is not valid: %v", rows[0])
	}
	if rows[0]["accountId"] != testAccountA {
		t.Fatalf("list accountId = %v", rows[0]["accountId"])
	}

	originalA := env.saveBytes(testAccountA, testUserA)
	originalB := env.saveBytes(testAccountA, testUserB)
	env.putRole(testAccountA, testRoleA, testUserA, 1, roleDocument(testUserA, 999, "mutated-a"))
	env.putRole(testAccountA, testRoleB, testUserB, 2, roleDocument(testUserB, 777, "mutated-b"))

	imported := mustData(t, env.call("POST", "/api/v5/save_import", map[string]any{
		"name": name, "sha256": exported["sha256"],
	}))
	if digest, _ := imported["preimport"].(string); digest == "" {
		t.Fatalf("preimport missing: %v", imported)
	}
	if roles := intAt(imported, "roles"); roles != 2 {
		t.Fatalf("imported roles = %d", roles)
	}
	if files := intAt(imported, "files"); files != 4 {
		t.Fatalf("imported files = %d", files)
	}
	if got := env.saveBytes(testAccountA, testUserA); !bytes.Equal(got, originalA) {
		t.Fatalf("role A not restored:\n got %s\nwant %s", got, originalA)
	}
	if got := env.saveBytes(testAccountA, testUserB); !bytes.Equal(got, originalB) {
		t.Fatalf("role B not restored:\n got %s\nwant %s", got, originalB)
	}
	slots, err := env.saves.ListSlots(t.Context(), testAccountA)
	if err != nil {
		t.Fatal(err)
	}
	if len(slots) != 2 || !slots[1].Active || slots[1].UserID != testUserB {
		t.Fatalf("slots after import = %+v", slots)
	}

	rows = env.listAs(testAccountA, testUserA)
	if len(rows) != 2 {
		t.Fatalf("list after import = %d rows, want export + preimport", len(rows))
	}
	preimports := 0
	for _, row := range rows {
		if auto, _ := row["auto"].(bool); auto {
			preimports++
		}
	}
	if preimports != 1 {
		t.Fatalf("preimport rows = %d, want 1; rows = %v", preimports, rows)
	}

	// 幂等：同一备份再导入一次，角色档保持完全一致。
	mustData(t, env.call("POST", "/api/v5/save_import", map[string]any{"name": name}))
	if got := env.saveBytes(testAccountA, testUserA); !bytes.Equal(got, originalA) {
		t.Fatalf("repeat import changed role A: %s", got)
	}
	if got := env.saveBytes(testAccountA, testUserB); !bytes.Equal(got, originalB) {
		t.Fatalf("repeat import changed role B: %s", got)
	}
}

func TestImportLegacyNamedBackupPreservesIndependentProgress(t *testing.T) {
	t.Parallel()
	env := newPortableTestEnv(t)
	env.seedRoles()
	seedBalance(env, testAccountA, "", "yuanbao", 67)
	seedMailbox(env, testAccountA, testUserA, "mailbox unchanged", 0)
	_, archive := env.exportAs(testAccountA, testUserA)
	entries := slices.DeleteFunc(readZipEntries(t, archive), func(entry testZipEntry) bool {
		return entry.Name == progressArc
	})
	var accountData []byte
	for _, entry := range entries {
		if entry.Name == accountArc {
			accountData = bytes.Replace(entry.Data, []byte(accountFormat), []byte(legacyAccount), 1)
		}
	}
	legacy := replaceArchiveMember(t, writeZipEntries(t, entries), accountArc, accountData)
	legacy = mutateManifest(t, legacy, func(m *Manifest) {
		m.Format = legacyFormat
		m.Version = legacyVersion
		m.Files = slices.DeleteFunc(m.Files, func(file ManifestFile) bool { return file.Path == progressArc })
	})
	name := "fzjh_save_20261222_120000_987654.zip"
	env.putBackup(testAccountA, name, legacy)
	env.putRole(testAccountA, testRoleA, testUserA, 1, roleDocument(testUserA, 99, "changed"))
	resp, _ := env.callRaw("/api/v5/save_import_archive", targetAccount, "application/zip", "", legacy)
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("legacy upload HTTP %d, want 422", resp.StatusCode)
	}
	listed := env.listAs(testAccountA, testUserA)
	if !slices.ContainsFunc(listed, func(row map[string]any) bool {
		return row["name"] == name && intAt(row, "version") == legacyVersion && row["valid"] == true
	}) {
		t.Fatalf("legacy backup missing from list: %v", listed)
	}
	mustData(t, env.call("POST", "/api/v5/save_import", map[string]any{"name": name}))
	if got := env.saveBytes(testAccountA, testUserA); !bytes.Equal(got, roleDocument(testUserA, 100, "alpha")) {
		t.Fatalf("legacy role not restored: %s", got)
	}
	assertSQL(t, env.db, `SELECT balance FROM wallets WHERE account_id = ?`, int64(67), testAccountA)
	assertSQL(t, env.db, `SELECT title FROM mailbox_messages WHERE account_id = ?`, "mailbox unchanged", testAccountA)

	// A legacy archive that names an existing role on another local account
	// cannot take ownership even when the archive's account_id matches its path.
	seedProfile(env, testAccountB, testUserA, "other account", 2)
	mustErr(t, env.call("POST", "/api/v5/save_import", map[string]any{"name": name}), "其他账号")
	assertSQL(t, env.db, `SELECT account_id FROM account_roles WHERE userid = ?`, testAccountB, testUserA)
}

func TestPortableArchiveRestoresActiveEmptySlot(t *testing.T) {
	t.Parallel()
	source := newPortableTestEnv(t)
	source.seedRoles()
	source.exec(`UPDATE account_slots SET active = 0 WHERE account_id = ?`, testAccountA)
	source.exec(`INSERT INTO account_slots (account_id, slot_index, active, updated_at_ms) VALUES (?, 4, 1, 0)`, testAccountA)
	_, archive := source.exportAs(testAccountA, testUserA)
	target := newPortableTestEnv(t)
	response, raw := target.callRaw("/api/v5/save_import_archive", targetAccount, "application/zip", "", archive)
	if response.StatusCode != http.StatusOK {
		t.Fatalf("HTTP %d: %s", response.StatusCode, raw)
	}
	assertSQL(t, target.db, `SELECT active_userid FROM accounts WHERE account_id = ?`, int64(0), targetAccount)
	assertSQL(t, target.db, `SELECT slot_index FROM account_slots WHERE account_id = ? AND active = 1`, int64(4), targetAccount)
	assertSQL(t, target.db, `SELECT COUNT(*) FROM account_roles WHERE account_id = ?`, int64(2), targetAccount)
	var body struct {
		Data struct {
			Preimport string `json:"preimport"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		t.Fatal(err)
	}
	mustData(t, target.callAs(targetAccount, 0, "POST", "/api/v5/save_import", map[string]any{"name": body.Data.Preimport}))
	assertSQL(t, target.db, `SELECT COUNT(*) FROM account_slots WHERE account_id = ?`, int64(0), targetAccount)
	assertSQL(t, target.db, `SELECT COUNT(*) FROM account_roles WHERE account_id = ?`, int64(0), targetAccount)
}

func TestImportRejectsCorruptSHA256(t *testing.T) {
	env := newTestEnv(t)
	env.seedRoles()
	exported, archive := env.exportAs(testAccountA, testUserA)
	name := exported["name"].(string)

	env.putRole(testAccountA, testRoleA, testUserA, 1, roleDocument(testUserA, 999, "mutated-a"))
	tampered := mutateManifest(t, archive, func(manifest *Manifest) {
		if len(manifest.Files) == 0 {
			t.Fatal("manifest has no files")
		}
		manifest.Files[0].SHA256 = strings.Repeat("0", 64)
	})
	badName := "fzjh_save_20261222_120000_999999.zip"
	env.putBackup(testAccountA, badName, tampered)

	response := env.call("POST", "/api/v5/save_import", map[string]any{"name": badName})
	mustErr(t, response, "sha256")

	if got := env.saveBytes(testAccountA, testUserA); !bytes.Equal(got, roleDocument(testUserA, 999, "mutated-a")) {
		t.Fatalf("failed import changed role A: %s", got)
	}
	if !env.backupExists(testAccountA, name) {
		t.Fatal("original backup disappeared")
	}
}

func TestImportRejectsZipSlip(t *testing.T) {
	env := newTestEnv(t)
	env.seedRoles()
	_, archive := env.exportAs(testAccountA, testUserA)

	entries := readZipEntries(t, archive)
	slipped := make([]testZipEntry, 0, len(entries)+1)
	slipped = append(slipped, testZipEntry{Name: "../evil.json", Data: []byte(`{"evil":true}`)})
	slipped = append(slipped, entries...)
	name := "fzjh_save_20261222_120000_888888.zip"
	env.putBackup(testAccountA, name, writeZipEntries(t, slipped))

	response := env.call("POST", "/api/v5/save_import", map[string]any{"name": name})
	mustErr(t, response, "非法路径")

	for _, path := range []string{
		filepath.Join(env.dataDir, "evil.json"),
		filepath.Join(filepath.Dir(env.dataDir), "evil.json"),
	} {
		if _, err := os.Stat(path); err == nil {
			t.Fatalf("zip-slip wrote %s", path)
		}
	}
	if got := env.saveBytes(testAccountA, testUserA); !bytes.Equal(got, roleDocument(testUserA, 100, "alpha")) {
		t.Fatalf("failed zip-slip import changed role A: %s", got)
	}
}

func TestImportRejectsCrossAccountBackup(t *testing.T) {
	env := newTestEnv(t)
	env.seedRoles()
	exported, archive := env.exportAs(testAccountA, testUserA)
	name := exported["name"].(string)

	// 把 A 的备份手工放进 B 的目录；manifest.accountId 仍必须拦住导入。
	env.putBackup(testAccountB, name, archive)

	response := env.callAs(testAccountB, testUserB, "POST", "/api/v5/save_import", map[string]any{"name": name})
	mustErr(t, response, "其他账号")

	if _, err := env.saves.GetRoleSave(t.Context(), testAccountB, testUserB); !errors.Is(err, saves.ErrNoSave) {
		t.Fatalf("cross-account import created a save: %v", err)
	}
	rows := env.listAs(testAccountB, testUserB)
	if len(rows) != 1 {
		t.Fatalf("foreign backup list rows = %v", rows)
	}
	if valid, _ := rows[0]["valid"].(bool); valid {
		t.Fatalf("foreign backup listed as valid: %v", rows[0])
	}

	// B 可以删掉复制到自己目录里的那份（它自己的文件），但 A 的原件必须保留。
	mustData(t, env.callAs(testAccountB, testUserB, "POST", "/api/v5/save_delete", map[string]any{"name": name}))
	if env.backupExists(testAccountB, name) {
		t.Fatal("B's own copy was not deleted")
	}
	if !env.backupExists(testAccountA, name) {
		t.Fatal("cross-account delete removed A's backup")
	}
}

func TestImportRollsBackOnTransactionFailure(t *testing.T) {
	env := newTestEnv(t)
	env.seedRoles()
	env.exportAs(testAccountA, testUserA)
	rows := env.listAs(testAccountA, testUserA)
	backupName := rows[0]["name"].(string)

	mutatedA := roleDocument(testUserA, 999, "mutated-a")
	mutatedB := roleDocument(testUserB, 777, "mutated-b")
	env.putRole(testAccountA, testRoleA, testUserA, 1, mutatedA)
	env.putRole(testAccountA, testRoleB, testUserB, 2, mutatedB)

	// 在事务第二行插入时触发失败：若导入不是事务性的，role A 会被删/改。
	if _, err := env.db.ExecContext(t.Context(), `
		CREATE TRIGGER savetransfer_fail_import
		BEFORE INSERT ON role_saves
		WHEN NEW.role_id = 'role-b'
		BEGIN
			SELECT RAISE(ABORT, 'injected import failure');
		END;
	`); err != nil {
		t.Fatalf("creating trigger: %v", err)
	}

	response := env.call("POST", "/api/v5/save_import", map[string]any{"name": backupName})
	mustErr(t, response, "事务已回滚")

	if got := env.saveBytes(testAccountA, testUserA); !bytes.Equal(got, mutatedA) {
		t.Fatalf("rollback did not preserve role A: %s", got)
	}
	if got := env.saveBytes(testAccountA, testUserB); !bytes.Equal(got, mutatedB) {
		t.Fatalf("rollback did not preserve role B: %s", got)
	}
	rows = env.listAs(testAccountA, testUserA)
	if len(rows) != 2 {
		t.Fatalf("preimport backup missing after rollback: %v", rows)
	}
}

func TestDeleteOwnBackupOnly(t *testing.T) {
	env := newTestEnv(t)
	env.seedRoles()
	exported, _ := env.exportAs(testAccountA, testUserA)
	name := exported["name"].(string)
	digest := exported["sha256"].(string)

	deleted := mustData(t, env.call("POST", "/api/v5/save_delete", map[string]any{
		"name": name, "sha256": digest,
	}))
	if count := intAt(deleted, "count"); count != 1 {
		t.Fatalf("delete count = %d; data = %v", count, deleted)
	}
	if env.backupExists(testAccountA, name) {
		t.Fatal("backup still exists after delete")
	}
	if rows := env.listAs(testAccountA, testUserA); len(rows) != 0 {
		t.Fatalf("list after delete = %v", rows)
	}

	mustErr(t, env.call("POST", "/api/v5/save_delete", map[string]any{"name": name}), "不存在")

	// 重新导出一份，验证摘要不符/路径穿越/跨账号都不会删除它。
	second, _ := env.exportAs(testAccountA, testUserA)
	secondName := second["name"].(string)
	mustErr(t, env.call("POST", "/api/v5/save_delete", map[string]any{
		"name": secondName, "sha256": strings.Repeat("0", 64),
	}), "sha256")
	if !env.backupExists(testAccountA, secondName) {
		t.Fatal("wrong sha256 deleted the backup")
	}
	mustErr(t, env.call("POST", "/api/v5/save_delete", map[string]any{
		"name": "../" + secondName,
	}), "不合法")
	if !env.backupExists(testAccountA, secondName) {
		t.Fatal("path traversal deleted the backup")
	}
	mustErr(t, env.callAs(testAccountB, testUserB, "POST", "/api/v5/save_delete", map[string]any{
		"name": secondName,
	}), "不存在")
	if !env.backupExists(testAccountA, secondName) {
		t.Fatal("other account deleted the backup")
	}
	mustData(t, env.call("POST", "/api/v5/save_delete", map[string]any{
		"name": secondName, "sha256": second["sha256"],
	}))
}

func TestImportRejectsRoleUserIDMismatch(t *testing.T) {
	env := newTestEnv(t)
	env.seedRoles()
	_, archive := env.exportAs(testAccountA, testUserA)
	entries := readZipEntries(t, archive)
	found := false
	replacement := roleDocument(testUserA, 200, "beta-claimed-a")
	for i := range entries {
		if entries[i].Name != "roles/"+testRoleB+"/save.json" {
			continue
		}
		found = true
		entries[i].Data = replacement
	}
	if !found {
		t.Fatal("role B save entry not found")
	}
	sum := sha256.Sum256(replacement)
	tampered := mutateManifest(t, writeZipEntries(t, entries), func(manifest *Manifest) {
		for i := range manifest.Files {
			if manifest.Files[i].Path == "roles/"+testRoleB+"/save.json" {
				manifest.Files[i].Size = int64(len(replacement))
				manifest.Files[i].SHA256 = hex.EncodeToString(sum[:])
			}
		}
	})
	name := "fzjh_save_20261222_120000_555555.zip"
	env.putBackup(testAccountA, name, tampered)

	mustErr(t, env.call("POST", "/api/v5/save_import", map[string]any{"name": name}), "其他账号")
	if got := env.saveBytes(testAccountA, testUserB); !bytes.Equal(got, roleDocument(testUserB, 200, "beta")) {
		t.Fatalf("role B changed despite rejected import: %s", got)
	}
}

func TestImportRejectsUnsupportedManifestVersion(t *testing.T) {
	env := newTestEnv(t)
	env.seedRoles()
	_, archive := env.exportAs(testAccountA, testUserA)
	tampered := mutateManifest(t, archive, func(manifest *Manifest) { manifest.Version = 99 })
	name := "fzjh_save_20261222_120000_777777.zip"
	env.putBackup(testAccountA, name, tampered)

	mustErr(t, env.call("POST", "/api/v5/save_import", map[string]any{"name": name}), "内容无效")
}

func TestImportRejectsDuplicateEntries(t *testing.T) {
	env := newTestEnv(t)
	env.seedRoles()
	_, archive := env.exportAs(testAccountA, testUserA)
	entries := readZipEntries(t, archive)
	var duplicated testZipEntry
	found := false
	for _, entry := range entries {
		if entry.Name == "roles/"+testRoleA+"/save.json" {
			duplicated = entry
			found = true
			break
		}
	}
	if !found {
		t.Fatal("role A save entry not found")
	}
	entries = append(entries, duplicated)
	name := "fzjh_save_20261222_120000_666666.zip"
	env.putBackup(testAccountA, name, writeZipEntries(t, entries))

	mustErr(t, env.call("POST", "/api/v5/save_import", map[string]any{"name": name}), "重复")
}

func TestExportEmptyAccountAndList(t *testing.T) {
	env := newTestEnv(t)
	mustErr(t, env.call("POST", "/api/v5/save_export", nil), "没有可导出")
	if rows := env.listAs(testAccountA, testUserA); len(rows) != 0 {
		t.Fatalf("empty account list = %v", rows)
	}
}
