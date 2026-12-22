package saves

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestWriteAndReadV2Archive(t *testing.T) {
	dir := t.TempDir()
	filename := filepath.Join(dir, "fzjh_save_20261222.zip")
	files := []ArchiveFile{
		{Path: "account/account.json", Data: []byte(`{"active":1,"slots":[{"index":1,"roleId":"r1","userid":42}]}`)},
		{Path: "roles/r1/save.json", Data: []byte(`[{"userid":42,"name":"Alice","money":1234567890123}]`)},
		{Path: "roles/r1/state/items_state.json", Data: []byte(`{"items":[]}`)},
	}
	manifest := Manifest{
		Version: V2, AccountID: "acc", DisplayUserid: 42,
		Roles: []RoleMeta{{RoleID: "r1", DisplayUserid: 42, SlotIndex: 1, Active: true}},
	}
	if err := WriteArchive(filename, manifest, []byte("readme"), files); err != nil {
		t.Fatalf("WriteArchive() error = %v", err)
	}

	archive, err := ReadArchive(filename)
	if err != nil {
		t.Fatalf("ReadArchive() error = %v", err)
	}
	if archive.Manifest.Version != V2 {
		t.Errorf("version = %d, want %d", archive.Manifest.Version, V2)
	}
	if archive.Manifest.AccountID != "acc" {
		t.Errorf("accountId = %q", archive.Manifest.AccountID)
	}
	if len(archive.Files) != len(files) {
		t.Fatalf("files = %d, want %d", len(archive.Files), len(files))
	}
	if string(archive.Files[1].Data) != `[{"userid":42,"name":"Alice","money":1234567890123}]` {
		t.Errorf("role bytes changed: %s", archive.Files[1].Data)
	}
	if string(archive.README) != "readme" {
		t.Errorf("README = %q", archive.README)
	}
}

func TestReadLegacyV1WithoutVersion(t *testing.T) {
	dir := t.TempDir()
	filename := filepath.Join(dir, "legacy.zip")
	body := []byte(`{"wallet":{}}`)
	manifest := map[string]any{
		"format": Format,
		"files":  []map[string]any{{"path": "state/misc_state.json", "size": len(body), "sha256": digest(body)}},
	}
	writeZip(t, filename, manifest, map[string][]byte{"state/misc_state.json": body})

	archive, err := ReadArchive(filename)
	if err != nil {
		t.Fatalf("ReadArchive() error = %v", err)
	}
	if archive.Manifest.Version != V1 {
		t.Errorf("version = %d, want %d", archive.Manifest.Version, V1)
	}
}

func TestReadArchiveRejectsZipSlip(t *testing.T) {
	filename := filepath.Join(t.TempDir(), "slip.zip")
	body := []byte("x")
	manifest := map[string]any{
		"format": Format, "version": V2,
		"files": []map[string]any{{"path": "../evil.json", "size": 1, "sha256": digest(body)}},
	}
	writeZip(t, filename, manifest, map[string][]byte{"../evil.json": body})

	if _, err := ReadArchive(filename); err == nil {
		t.Fatal("ReadArchive() accepted zip slip path")
	}
}

func TestReadArchiveRejectsHashMismatch(t *testing.T) {
	filename := filepath.Join(t.TempDir(), "bad.zip")
	body := []byte("x")
	wrong := digest([]byte("y"))
	manifest := map[string]any{
		"format": Format, "version": V2,
		"files": []map[string]any{{"path": "roles/r/save.json", "size": 1, "sha256": wrong}},
	}
	writeZip(t, filename, manifest, map[string][]byte{"roles/r/save.json": body})

	if _, err := ReadArchive(filename); err == nil {
		t.Fatal("ReadArchive() accepted hash mismatch")
	}
}

func TestReadArchiveRejectsUnlistedEntry(t *testing.T) {
	filename := filepath.Join(t.TempDir(), "extra.zip")
	body := []byte("x")
	manifest := map[string]any{
		"format": Format, "version": V2,
		"files": []map[string]any{{"path": "roles/r/save.json", "size": 1, "sha256": digest(body)}},
	}
	writeZip(t, filename, manifest, map[string][]byte{
		"roles/r/save.json":  body,
		"roles/r/extra.json": []byte("z"),
	})

	if _, err := ReadArchive(filename); err == nil {
		t.Fatal("ReadArchive() accepted unlisted entry")
	}
}

func TestImportArchiveMaterializesRoleSave(t *testing.T) {
	dir := t.TempDir()
	filename := filepath.Join(dir, "backup.zip")
	role := []byte(`[{"userid":42,"name":"Alice"}]`)
	files := []ArchiveFile{
		{Path: "account/account.json", Data: []byte(`{"active":2,"slots":[{"index":2,"roleId":"r42","userid":42}]}`)},
		{Path: "roles/r42/save.json", Data: role},
	}
	if err := WriteArchive(filename, Manifest{Version: V2}, nil, files); err != nil {
		t.Fatal(err)
	}

	store := newTestStore(t)
	rec, err := store.ImportArchive(t.Context(), "acc", filename)
	if err != nil {
		t.Fatalf("ImportArchive() error = %v", err)
	}
	if rec.Version != V2 || rec.FilesCount != 2 {
		t.Errorf("record = %+v", rec)
	}
	save, err := store.GetRoleSave(t.Context(), "acc", 42)
	if err != nil {
		t.Fatalf("GetRoleSave() error = %v", err)
	}
	if save.RoleID != "r42" || save.SlotIndex != 2 {
		t.Errorf("save = %+v", save)
	}
}

func digest(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func writeZip(t *testing.T, filename string, manifest any, entries map[string][]byte) {
	t.Helper()
	f, err := os.Create(filename)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	for name, data := range entries {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	manifestRaw, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	w, err := zw.Create("manifest.json")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write(manifestRaw); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}
