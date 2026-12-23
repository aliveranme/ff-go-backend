package savetransfer

import (
	"archive/zip"
	"bytes"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"aliveranme.io/ff-go-backend/internal/modules/account"
	"aliveranme.io/ff-go-backend/internal/modules/mailbox"
	"aliveranme.io/ff-go-backend/internal/modules/saves"
	"aliveranme.io/ff-go-backend/internal/modules/wallet"
	"aliveranme.io/ff-go-backend/internal/platform/database"
	"aliveranme.io/ff-go-backend/internal/platform/dataver"
	"aliveranme.io/ff-go-backend/internal/platform/protocol"
)

const (
	testAccountA = "acct-savetransfer-a"
	testAccountB = "acct-savetransfer-b"
	testUserA    = int64(910001)
	testUserB    = int64(910002)
	testRoleA    = "role-a"
	testRoleB    = "role-b"
)

type testClock struct {
	now time.Time
}

func (c *testClock) Now() time.Time { return c.now }

type testEnv struct {
	t       *testing.T
	module  *Module
	service *Service
	server  *httptest.Server
	proto   *protocol.Store
	saves   *saves.Store
	db      *sql.DB
	dataDir string
	clock   *testClock
}

func newTestEnv(t *testing.T) *testEnv {
	t.Helper()
	dir := t.TempDir()
	db, err := database.Open(filepath.Join(dir, "savetransfer.db"))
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
	if err := database.Migrate(t.Context(), db,
		database.Source{Name: savesMod.Name(), FS: savesMod.Migrations()},
	); err != nil {
		t.Fatal(err)
	}
	clock := &testClock{now: time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)}
	module, err := New(db, dir, dataver.New(1), mustProtocol(t), log, WithClock(clock.Now))
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	module.Register(mux)
	module.RegisterLocalArchives(mux)
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	return &testEnv{
		t:       t,
		module:  module,
		service: module.Service(),
		server:  server,
		proto:   module.proto,
		saves:   savesMod.Store(),
		db:      db,
		dataDir: dir,
		clock:   clock,
	}
}

func newPortableTestEnv(t *testing.T) *testEnv {
	t.Helper()
	env := newTestEnv(t)
	accountModule := account.New(env.db, env.saves, nil, nil, nil)
	walletModule := wallet.New(env.db)
	mailboxModule := mailbox.New(env.db, nil, walletModule.Ledger(), nil, nil)
	if err := database.Migrate(t.Context(), env.db,
		database.Source{Name: accountModule.Name(), FS: accountModule.Migrations()},
		database.Source{Name: walletModule.Name(), FS: walletModule.Migrations()},
		database.Source{Name: mailboxModule.Name(), FS: mailboxModule.Migrations()},
	); err != nil {
		t.Fatal(err)
	}
	return env
}

func (e *testEnv) exec(query string, args ...any) {
	e.t.Helper()
	if _, err := e.db.ExecContext(e.t.Context(), query, args...); err != nil {
		e.t.Fatal(err)
	}
}

func (e *testEnv) callRaw(path, accountID, contentType, checksum string, raw []byte) (*http.Response, []byte) {
	e.t.Helper()
	req, err := http.NewRequestWithContext(e.t.Context(), http.MethodPost, e.server.URL+path, bytes.NewReader(raw))
	if err != nil {
		e.t.Fatal(err)
	}
	req.Header.Set("uuid", accountID)
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("X-Save-SHA256", checksum)
	// The raw endpoints must ignore owner selectors outside the uuid header.
	req.Header.Set("userid", strconv.FormatInt(testUserA, 10))
	resp, err := e.server.Client().Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		e.t.Fatal(err)
	}
	return resp, body
}

func mustProtocol(t *testing.T) *protocol.Store {
	t.Helper()
	proto, err := protocol.New(protocol.Config{
		Key: bytes.Repeat([]byte{'k'}, 32),
		IV:  bytes.Repeat([]byte{'i'}, 16),
	})
	if err != nil {
		t.Fatal(err)
	}
	return proto
}

func (e *testEnv) seedRoles() {
	e.t.Helper()
	e.putRole(testAccountA, testRoleA, testUserA, 1, roleDocument(testUserA, 100, "alpha"))
	e.putRole(testAccountA, testRoleB, testUserB, 2, roleDocument(testUserB, 200, "beta"))
}

func (e *testEnv) putRole(account, roleID string, userID int64, slot int, document []byte) {
	e.t.Helper()
	if err := e.saves.PutRoleSave(e.t.Context(), saves.RoleSave{
		AccountID: account,
		RoleID:    roleID,
		UserID:    userID,
		SlotIndex: slot,
		Document:  document,
	}); err != nil {
		e.t.Fatal(err)
	}
}

func (e *testEnv) saveBytes(account string, userID int64) []byte {
	e.t.Helper()
	saved, err := e.saves.GetRoleSave(e.t.Context(), account, userID)
	if err != nil {
		e.t.Fatalf("getting role save %s/%d: %v", account, userID, err)
	}
	return saved.Document
}

func roleDocument(userID, money int64, tag string) []byte {
	return []byte(fmt.Sprintf(
		`{"userid":%d,"money":%d,"tag":%q,"_selfskill":{"books":[%q]}}`,
		userID, money, tag, tag,
	))
}

// call 发一次 FZJH03 加密请求并解出应答。
func (e *testEnv) call(method, path string, body any) map[string]any {
	e.t.Helper()
	return e.callAs(testAccountA, testUserA, method, path, body)
}

func (e *testEnv) callAs(account string, userID int64, method, path string, body any) map[string]any {
	e.t.Helper()
	plain := []byte("{}")
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			e.t.Fatal(err)
		}
		plain = encoded
	}
	encrypted, err := e.proto.BusinessBytes(plain)
	if err != nil {
		e.t.Fatal(err)
	}
	req, err := http.NewRequestWithContext(e.t.Context(), method, e.server.URL+path, bytes.NewReader(encrypted))
	if err != nil {
		e.t.Fatal(err)
	}
	req.Header.Set("uuid", account)
	req.Header.Set("userid", strconv.FormatInt(userID, 10))
	resp, err := e.server.Client().Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer func() {
		if err := resp.Body.Close(); err != nil {
			e.t.Errorf("closing response: %v", err)
		}
	}()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		e.t.Fatal(err)
	}
	decrypted, err := e.proto.DecryptBusiness(raw)
	if err != nil {
		e.t.Fatalf("decrypt (%s): %v", raw, err)
	}
	var out map[string]any
	if err := json.Unmarshal(decrypted, &out); err != nil {
		e.t.Fatalf("decode (%s): %v", decrypted, err)
	}
	return out
}

func mustData(t *testing.T, response map[string]any) map[string]any {
	t.Helper()
	if code := intAt(response, "errcode"); code != 0 {
		t.Fatalf("errcode = %v (%v), want 0; response = %v", code, response["errmsg"], response)
	}
	data, ok := response["data"].(map[string]any)
	if !ok {
		t.Fatalf("data = %T, want object; response = %v", response["data"], response)
	}
	return data
}

func mustErr(t *testing.T, response map[string]any, contains string) {
	t.Helper()
	if code := intAt(response, "errcode"); code == 0 {
		t.Fatalf("errcode = 0, want failure; response = %v", response)
	}
	message, _ := response["errmsg"].(string)
	if contains != "" && !bytes.Contains([]byte(message), []byte(contains)) {
		t.Fatalf("errmsg = %q, want substring %q", message, contains)
	}
}

func intAt(response map[string]any, key string) int64 {
	value, _ := toInt64(response[key])
	return value
}

func toInt64(value any) (int64, bool) {
	switch typed := value.(type) {
	case float64:
		return int64(typed), true
	case json.Number:
		out, err := typed.Int64()
		return out, err == nil
	case int64:
		return typed, true
	case int:
		return int64(typed), true
	case string:
		out, err := strconv.ParseInt(typed, 10, 64)
		return out, err == nil
	default:
		return 0, false
	}
}

func (e *testEnv) exportAs(account string, userID int64) (map[string]any, []byte) {
	e.t.Helper()
	data := mustData(e.t, e.callAs(account, userID, "POST", "/api/v5/save_export", nil))
	encoded, ok := data["archive"].(string)
	if !ok || encoded == "" {
		e.t.Fatalf("archive = %T, want base64 string; data = %v", data["archive"], data)
	}
	raw, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		e.t.Fatalf("decoding archive: %v", err)
	}
	return data, raw
}

func (e *testEnv) listAs(account string, userID int64) []map[string]any {
	e.t.Helper()
	data := mustData(e.t, e.callAs(account, userID, "GET", "/api/v5/save_import_list", nil))
	values, ok := data["list"].([]any)
	if !ok {
		e.t.Fatalf("list = %T, want array; data = %v", data["list"], data)
	}
	rows := make([]map[string]any, 0, len(values))
	for _, value := range values {
		row, ok := value.(map[string]any)
		if !ok {
			e.t.Fatalf("list row = %T, want object", value)
		}
		rows = append(rows, row)
	}
	return rows
}

func (e *testEnv) putBackup(account, name string, data []byte) {
	e.t.Helper()
	dir := e.service.accountDir(account)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		e.t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name), data, 0o600); err != nil {
		e.t.Fatal(err)
	}
}

func (e *testEnv) backupExists(account, name string) bool {
	e.t.Helper()
	_, err := os.Stat(filepath.Join(e.service.accountDir(account), name))
	return err == nil
}

type testZipEntry struct {
	Name string
	Data []byte
}

func readZipEntries(t *testing.T, raw []byte) []testZipEntry {
	t.Helper()
	reader, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		t.Fatalf("opening zip: %v", err)
	}
	out := make([]testZipEntry, 0, len(reader.File))
	for _, file := range reader.File {
		stream, err := file.Open()
		if err != nil {
			t.Fatalf("opening %s: %v", file.Name, err)
		}
		data, err := io.ReadAll(stream)
		_ = stream.Close()
		if err != nil {
			t.Fatalf("reading %s: %v", file.Name, err)
		}
		out = append(out, testZipEntry{Name: file.Name, Data: data})
	}
	return out
}

func writeZipEntries(t *testing.T, entries []testZipEntry) []byte {
	t.Helper()
	var buffer bytes.Buffer
	writer := zip.NewWriter(&buffer)
	for _, entry := range entries {
		stream, err := writer.Create(entry.Name)
		if err != nil {
			t.Fatalf("writing %s: %v", entry.Name, err)
		}
		if _, err := stream.Write(entry.Data); err != nil {
			t.Fatalf("writing %s data: %v", entry.Name, err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatalf("closing zip: %v", err)
	}
	return buffer.Bytes()
}

func mutateManifest(t *testing.T, raw []byte, mutate func(*Manifest)) []byte {
	t.Helper()
	entries := readZipEntries(t, raw)
	found := false
	for i := range entries {
		if entries[i].Name != manifestPath {
			continue
		}
		found = true
		var manifest Manifest
		if err := json.Unmarshal(entries[i].Data, &manifest); err != nil {
			t.Fatalf("decoding manifest: %v", err)
		}
		mutate(&manifest)
		encoded, err := json.Marshal(manifest)
		if err != nil {
			t.Fatalf("encoding manifest: %v", err)
		}
		entries[i].Data = encoded
	}
	if !found {
		t.Fatal("manifest.json not found")
	}
	return writeZipEntries(t, entries)
}

func mustManifest(t *testing.T, raw []byte) Manifest {
	t.Helper()
	reader, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		t.Fatalf("opening zip: %v", err)
	}
	for _, file := range reader.File {
		if file.Name != manifestPath {
			continue
		}
		stream, err := file.Open()
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(stream)
		_ = stream.Close()
		if err != nil {
			t.Fatal(err)
		}
		var manifest Manifest
		if err := json.Unmarshal(data, &manifest); err != nil {
			t.Fatalf("decoding manifest: %v", err)
		}
		return manifest
	}
	t.Fatal("manifest.json not found")
	return Manifest{}
}
