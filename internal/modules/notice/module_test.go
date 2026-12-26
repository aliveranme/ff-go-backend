package notice

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"aliveranme.io/ff-go-backend/internal/platform/protocol"
)

var (
	testKey = bytes.Repeat([]byte{'k'}, 32)
	testIV  = bytes.Repeat([]byte{'i'}, 16)
)

func newTestStore(t *testing.T) *protocol.Store {
	t.Helper()
	proto, err := protocol.New(protocol.Config{Key: testKey, IV: testIV})
	if err != nil {
		t.Fatalf("protocol.New() error = %v", err)
	}
	return proto
}

func newTestServer(t *testing.T, proto *protocol.Store, opts ...Option) *httptest.Server {
	t.Helper()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	mux := http.NewServeMux()
	New(proto, log, opts...).Register(mux)
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	return server
}

func getEncrypted(t *testing.T, server *httptest.Server, proto *protocol.Store, path string) map[string]any {
	t.Helper()

	resp, err := server.Client().Get(server.URL + path)
	if err != nil {
		t.Fatalf("GET %s: %v", path, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET %s status = %d, want 200", path, resp.StatusCode)
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("reading body: %v", err)
	}

	timeText := resp.Header.Get("time")
	nonce := resp.Header.Get("nonce")
	signature := resp.Header.Get("signature")
	if timeText == "" || nonce == "" || signature == "" {
		t.Fatalf("missing signature headers: time=%q nonce=%q signature=%q", timeText, nonce, signature)
	}
	if want := protocol.Signature(timeText, nonce, body, proto.Token()); signature != want {
		t.Fatalf("signature = %q, want %q", signature, want)
	}

	plain, err := proto.DecryptBusiness(body)
	if err != nil {
		t.Fatalf("decrypting body: %v", err)
	}
	var payload map[string]any
	if err := json.Unmarshal(plain, &payload); err != nil {
		t.Fatalf("decoding body: %v", err)
	}
	return payload
}

func TestHistoryNotice(t *testing.T) {
	proto := newTestStore(t)
	server := newTestServer(t, proto, WithHistoryURL("http://127.0.0.1:7901/local/info"))

	payload := getEncrypted(t, server, proto, "/api/v5/get_history_notice")
	if code, _ := payload["errcode"].(float64); code != 0 {
		t.Fatalf("errcode = %v, want 0", payload["errcode"])
	}
	data, _ := payload["data"].(map[string]any)
	if got, _ := data["url"].(string); got != "http://127.0.0.1:7901/local/info" {
		t.Fatalf("url = %q, want configured history URL", got)
	}
}

func TestHelpDocument(t *testing.T) {
	proto := newTestStore(t)
	server := newTestServer(t, proto)

	payload := getEncrypted(t, server, proto, "/api/v5/get_help_document")
	if code, _ := payload["errcode"].(float64); code != 0 {
		t.Fatalf("errcode = %v, want 0", payload["errcode"])
	}
	data, _ := payload["data"].(map[string]any)
	if _, exists := data["url"]; exists {
		t.Fatalf("url must be omitted when no help document is configured, got %#v", data["url"])
	}
}

func TestNilProtocolSkipsRoutes(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	mux := http.NewServeMux()
	New(nil, log).Register(mux)

	req := httptest.NewRequest(http.MethodGet, "/api/v5/get_history_notice", nil)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", rec.Code)
	}
}
