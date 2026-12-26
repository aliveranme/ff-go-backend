package saves

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"aliveranme.io/ff-go-backend/internal/platform/database"
	"aliveranme.io/ff-go-backend/internal/platform/protocol"
)

func newTestStore(t *testing.T) *Store {
	t.Helper()

	db, err := database.Open(filepath.Join(t.TempDir(), "saves.db"))
	if err != nil {
		t.Fatalf("database.Open() error = %v", err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Errorf("closing database: %v", err)
		}
	})

	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	mod := New(db, nil, log)
	if err := database.Migrate(t.Context(), db, database.Source{Name: mod.Name(), FS: mod.Migrations()}); err != nil {
		t.Fatalf("database.Migrate() error = %v", err)
	}
	return mod.Store()
}

func newTestServer(t *testing.T) (*protocol.Store, *httptest.Server) {
	t.Helper()

	db, err := database.Open(filepath.Join(t.TempDir(), "saves-http.db"))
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
	mod := New(db, proto, log)
	if err := database.Migrate(t.Context(), db, database.Source{Name: mod.Name(), FS: mod.Migrations()}); err != nil {
		t.Fatalf("database.Migrate() error = %v", err)
	}

	mux := http.NewServeMux()
	mod.Register(mux)
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	return proto, server
}

type uploadResponse struct {
	Errcode int `json:"errcode"`
	Data    struct {
		PrimeryKey string `json:"primeryKey"`
	} `json:"data"`
	Errmsg string `json:"errmsg"`
}

func doEncrypted(t *testing.T, client *http.Client, method, url string, plain []byte, proto *protocol.Store) ([]byte, http.Header) {
	t.Helper()

	var body []byte
	if plain != nil {
		body, _ = proto.BusinessBytes(plain)
	}
	req, err := http.NewRequestWithContext(t.Context(), method, url, bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("uuid", "test-uuid-000000000000000000000000")
	req.Header.Set("userid", "42")
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return data, resp.Header
}

func decryptOuter(t *testing.T, proto *protocol.Store, body []byte) map[string]json.RawMessage {
	t.Helper()
	plain, err := proto.DecryptBusiness(body)
	if err != nil {
		t.Fatalf("DecryptBusiness() error = %v body=%s", err, body)
	}
	var out map[string]json.RawMessage
	if err := json.Unmarshal(plain, &out); err != nil {
		t.Fatalf("outer JSON error = %v: %s", err, plain)
	}
	return out
}

func TestUploadDownloadRoundTrip(t *testing.T) {
	proto, server := newTestServer(t)
	client := server.Client()

	role := []byte(`[{"userid":42,"name":"Alice","money":1234567890.123456789}]`)
	body, _ := doEncrypted(t, client, http.MethodPost,
		server.URL+"/api/v5/upload_user_file_3/3/3", role, proto)
	outer := decryptOuter(t, proto, body)
	var upload uploadResponse
	if err := json.Unmarshal(outer["errcode"], &upload.Errcode); err != nil {
		t.Fatal(err)
	}
	if string(outer["errcode"]) != "0" {
		t.Fatalf("upload errcode = %s", outer["errcode"])
	}
	if err := json.Unmarshal(outer["data"], &upload.Data); err != nil {
		t.Fatal(err)
	}
	if upload.Data.PrimeryKey == "" {
		t.Fatal("upload primeryKey is empty")
	}

	downBody, headers := doEncrypted(t, client, http.MethodGet,
		server.URL+"/api/v5/download_user_file_2", nil, proto)
	down := decryptOuter(t, proto, downBody)
	if string(down["errcode"]) != "0" {
		t.Fatalf("download errcode = %s", down["errcode"])
	}
	var innerHex string
	if err := json.Unmarshal(down["data"], &innerHex); err != nil {
		t.Fatalf("download data is not a string: %v", err)
	}
	innerPlain, err := proto.DecryptBusiness([]byte(innerHex))
	if err != nil {
		t.Fatalf("inner decrypt error = %v", err)
	}
	var doc []map[string]json.RawMessage
	if err := json.Unmarshal(innerPlain, &doc); err != nil {
		t.Fatalf("role JSON error = %v: %s", err, innerPlain)
	}
	if string(doc[0]["name"]) != `"Alice"` {
		t.Errorf("name = %s", doc[0]["name"])
	}
	if string(doc[0]["money"]) != "1234567890.123456789" {
		t.Errorf("money lost precision: %s", doc[0]["money"])
	}
	var downloadedKey string
	if err := json.Unmarshal(doc[0]["primeryKey"], &downloadedKey); err != nil {
		t.Fatal(err)
	}
	if downloadedKey == "" || downloadedKey == upload.Data.PrimeryKey {
		t.Errorf("primeryKey not rotated: upload=%q download=%q", upload.Data.PrimeryKey, downloadedKey)
	}

	timeHeader := headers.Get("time")
	nonce := headers.Get("nonce")
	signature := headers.Get("signature")
	if timeHeader == "" || nonce == "" || signature == "" {
		t.Fatalf("missing signature headers: time=%q nonce=%q sig=%q", timeHeader, nonce, signature)
	}
	if want := protocol.Signature(timeHeader, nonce, downBody, proto.Token()); signature != want {
		t.Errorf("signature = %q, want %q", signature, want)
	}
}

func TestUpload4QuarantinesWithoutOverwriting(t *testing.T) {
	proto, server := newTestServer(t)
	client := server.Client()

	role := []byte(`[{"userid":42,"name":"Alice"}]`)
	doEncrypted(t, client, http.MethodPost,
		server.URL+"/api/v5/upload_user_file_3/3/3", role, proto)

	body, _ := doEncrypted(t, client, http.MethodPost,
		server.URL+"/api/v5/upload_user_file_4/3/3", []byte(`{"broken":true}`), proto)
	outer := decryptOuter(t, proto, body)
	if string(outer["errcode"]) != "0" {
		t.Fatalf("errcode = %s", outer["errcode"])
	}

	downBody, _ := doEncrypted(t, client, http.MethodGet,
		server.URL+"/api/v5/download_user_file_2", nil, proto)
	down := decryptOuter(t, proto, downBody)
	var innerHex string
	if err := json.Unmarshal(down["data"], &innerHex); err != nil {
		t.Fatal(err)
	}
	innerPlain, err := proto.DecryptBusiness([]byte(innerHex))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(innerPlain, []byte(`"Alice"`)) {
		t.Fatalf("upload 4 overwrote live save: %s", innerPlain)
	}
}

func TestUploadDownloadInjectsServerUserID(t *testing.T) {
	proto, server := newTestServer(t)
	client := server.Client()

	role := []byte(`[{"name":"NoID","money":10}]`)
	body, _ := doEncrypted(t, client, http.MethodPost,
		server.URL+"/api/v5/upload_user_file_3/3/3", role, proto)
	outer := decryptOuter(t, proto, body)
	if string(outer["errcode"]) != "0" {
		t.Fatalf("upload errcode = %s", outer["errcode"])
	}

	downBody, _ := doEncrypted(t, client, http.MethodGet,
		server.URL+"/api/v5/download_user_file_2", nil, proto)
	down := decryptOuter(t, proto, downBody)
	var innerHex string
	if err := json.Unmarshal(down["data"], &innerHex); err != nil {
		t.Fatalf("download data is not a string: %v", err)
	}
	innerPlain, err := proto.DecryptBusiness([]byte(innerHex))
	if err != nil {
		t.Fatalf("inner decrypt error = %v", err)
	}
	var doc []map[string]json.RawMessage
	if err := json.Unmarshal(innerPlain, &doc); err != nil {
		t.Fatalf("role JSON error = %v: %s", err, innerPlain)
	}
	if string(doc[0]["userid"]) != "42" {
		t.Fatalf("userid = %s, want 42", doc[0]["userid"])
	}
}

func TestUploadRejectsOtherRole(t *testing.T) {
	proto, server := newTestServer(t)
	client := server.Client()

	body, _ := doEncrypted(t, client, http.MethodPost,
		server.URL+"/api/v5/upload_user_file_3/3/3",
		[]byte(`[{"userid":99,"name":"Eve"}]`), proto)
	outer := decryptOuter(t, proto, body)
	if string(outer["errcode"]) != "409" {
		t.Fatalf("errcode = %s, want 409", outer["errcode"])
	}
}
