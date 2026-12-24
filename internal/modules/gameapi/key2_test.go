package gameapi

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestGetAndVerifyPublicKey2(t *testing.T) {
	_, server := newTestServer(t)
	uuid := strings.Repeat("a", 32)

	body := `{"data":"abc12345"}`
	req, _ := http.NewRequest("POST", server.URL+"/api/service/get_publickey_2", strings.NewReader(body))
	req.Header.Set("uuid", uuid)
	resp, err := server.Client().Do(req)
	if err != nil {
		t.Fatalf("get_publickey_2: %v", err)
	}
	raw, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	encrypted, err := hex.DecodeString(string(raw))
	if err != nil {
		t.Fatalf("response is not hex: %v (%q)", err, raw)
	}
	// temp key = 45 (last two digits) XOR intval("abc123") = 45.
	plain := xorBytes(encrypted, 45)
	var payload map[string]any
	if err := json.Unmarshal(plain, &payload); err != nil {
		t.Fatalf("decoding payload %q: %v", plain, err)
	}
	for _, key := range []string{"sxxkey", "cxxkey", "target"} {
		if value, _ := payload[key].(string); value == "" {
			t.Fatalf("%s missing: %v", key, payload)
		}
	}

	verify := func(path string) map[string]any {
		req, _ := http.NewRequest("POST", server.URL+path, strings.NewReader("client-check"))
		req.Header.Set("uuid", uuid)
		resp, err := server.Client().Do(req)
		if err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		defer func() { _ = resp.Body.Close() }()
		raw, _ := io.ReadAll(resp.Body)
		var out map[string]any
		if err := json.Unmarshal(raw, &out); err != nil {
			t.Fatalf("%s response %q: %v", path, raw, err)
		}
		return out
	}
	if got := verify("/api/service/verify_publickey_2"); got["ret"] != "done" {
		t.Fatalf("verify_publickey_2 = %v", got)
	}
	if got := verify("/api/service/verify_publickey"); got["ret"] != "invalid request" {
		t.Fatalf("verify_publickey before exchange = %v", got)
	}

	exchange, err := server.Client().Post(server.URL+"/api/service/exchange_publickey", "application/json", bytes.NewReader(nil))
	if err != nil {
		t.Fatalf("exchange: %v", err)
	}
	_ = exchange.Body.Close()
	req, _ = http.NewRequest("POST", server.URL+"/api/service/exchange_publickey", bytes.NewReader(nil))
	req.Header.Set("uuid", uuid)
	exchange, err = server.Client().Do(req)
	if err != nil {
		t.Fatalf("exchange with uuid: %v", err)
	}
	_ = exchange.Body.Close()
	if got := verify("/api/service/verify_publickey"); got["ret"] != "done" {
		t.Fatalf("verify_publickey after exchange = %v", got)
	}
}

func TestExpiredHandshakesAreRejectedAndPruned(t *testing.T) {
	m := New(nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	mux := http.NewServeMux()
	m.Register(mux)
	server := httptest.NewServer(mux)
	defer server.Close()

	now := time.Now()
	uuid := strings.Repeat("b", 32)
	m.mu.Lock()
	m.handshakes[uuid] = &handshake{expiresAt: now.Add(-time.Minute)}
	m.exchanged[uuid] = now.Add(-time.Minute)
	m.mu.Unlock()

	verify := func(path string) map[string]any {
		t.Helper()
		req, _ := http.NewRequest("POST", server.URL+path, strings.NewReader("client-check"))
		req.Header.Set("uuid", uuid)
		resp, err := server.Client().Do(req)
		if err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		defer func() { _ = resp.Body.Close() }()
		raw, _ := io.ReadAll(resp.Body)
		var out map[string]any
		if err := json.Unmarshal(raw, &out); err != nil {
			t.Fatalf("%s response %q: %v", path, raw, err)
		}
		return out
	}
	if got := verify("/api/service/verify_publickey_2"); got["ret"] != "invalid request" {
		t.Fatalf("expired handshake accepted: %v", got)
	}
	if got := verify("/api/service/verify_publickey"); got["ret"] != "invalid request" {
		t.Fatalf("expired exchange accepted: %v", got)
	}

	m.mu.Lock()
	m.pruneHandshakesLocked(now)
	_, handshakeLeft := m.handshakes[uuid]
	_, exchangeLeft := m.exchanged[uuid]
	m.mu.Unlock()
	if handshakeLeft || exchangeLeft {
		t.Fatal("expired entries were not pruned")
	}
}

func TestGetPublicKey2RejectsBadInput(t *testing.T) {
	_, server := newTestServer(t)
	req, _ := http.NewRequest("POST", server.URL+"/api/service/get_publickey_2", strings.NewReader(`{"data":"x"}`))
	req.Header.Set("uuid", "short")
	resp, err := server.Client().Do(req)
	if err != nil {
		t.Fatalf("get_publickey_2: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, _ := io.ReadAll(resp.Body)
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("response %q: %v", raw, err)
	}
	if int(out["errcode"].(float64)) == 0 {
		t.Fatalf("short uuid accepted: %v", out)
	}
}
