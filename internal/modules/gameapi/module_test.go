package gameapi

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

func newTestServer(t *testing.T) (*protocol.Store, *httptest.Server) {
	t.Helper()

	proto, err := protocol.New(protocol.Config{Key: testKey, IV: testIV})
	if err != nil {
		t.Fatalf("protocol.New() error = %v", err)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	mux := http.NewServeMux()
	New(proto, log).Register(mux)
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	return proto, server
}

func getBody(t *testing.T, client *http.Client, url string) []byte {
	t.Helper()
	resp, err := client.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return body
}

func TestGameConfigAndExchange(t *testing.T) {
	proto, server := newTestServer(t)
	client := server.Client()

	configBody := getBody(t, client, server.URL+"/api/service/get_game_config")
	configPlain, err := protocol.DecryptContainer(configBody, "JHHU02", testKey, testIV)
	if err != nil {
		t.Fatalf("game config decrypt error = %v", err)
	}
	var config map[string]json.RawMessage
	if err := json.Unmarshal(configPlain, &config); err != nil {
		t.Fatal(err)
	}
	var inner string
	if err := json.Unmarshal(config["data"], &inner); err != nil {
		t.Fatalf("data is not a string: %v", err)
	}
	if !bytes.Contains([]byte(inner), []byte("serverList")) || !bytes.Contains([]byte(inner), []byte("_common")) {
		t.Fatalf("unexpected inner config: %s", inner)
	}
	if !bytes.Contains([]byte(inner), []byte("http://127.0.0.1:7901/")) ||
		!bytes.Contains([]byte(inner), []byte("127.0.0.1:7901")) {
		t.Fatalf("bootstrap hosts are not local: %s", inner)
	}

	resp, err := client.Post(server.URL+"/api/service/exchange_publickey", "application/json", bytes.NewReader(nil))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	keyBody, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	keyPlain, err := protocol.DecryptContainer(keyBody, "JHHU02", testKey, testIV)
	if err != nil {
		t.Fatalf("exchange decrypt error = %v", err)
	}
	if !bytes.Contains(keyPlain, []byte(proto.SessionKey())) || !bytes.Contains(keyPlain, []byte("FZJH03")) {
		t.Fatalf("key table missing session key: %s", keyPlain)
	}
}

func TestTimeTokenAndSignature(t *testing.T) {
	proto, server := newTestServer(t)
	client := server.Client()

	timeBody := getBody(t, client, server.URL+"/api/v5/get_time")
	timePlain, err := proto.DecryptBusiness(timeBody)
	if err != nil {
		t.Fatalf("time decrypt error = %v", err)
	}
	var timePayload struct {
		Errcode int `json:"errcode"`
		Data    struct {
			Time int64 `json:"time"`
		} `json:"data"`
	}
	if err := json.Unmarshal(timePlain, &timePayload); err != nil {
		t.Fatal(err)
	}
	if timePayload.Errcode != 0 || timePayload.Data.Time == 0 {
		t.Fatalf("time payload = %s", timePlain)
	}

	tokenBody := getBody(t, client, server.URL+"/api/v5/get_token")
	tokenPlain, err := proto.DecryptBusiness(tokenBody)
	if err != nil {
		t.Fatalf("token decrypt error = %v", err)
	}
	var tokenPayload struct {
		Errcode int `json:"errcode"`
		Data    struct {
			Token string `json:"token"`
		} `json:"data"`
	}
	if err := json.Unmarshal(tokenPlain, &tokenPayload); err != nil {
		t.Fatal(err)
	}
	if len(tokenPayload.Data.Token) != 32 {
		t.Fatalf("token = %q", tokenPayload.Data.Token)
	}

	resp, err := client.Get(server.URL + "/api/v5/get_partition_list2")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	partsBody, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if got := resp.Header.Get("signature"); got != protocol.Signature(
		resp.Header.Get("time"), resp.Header.Get("nonce"), partsBody, proto.Token(),
	) {
		t.Fatalf("signature header mismatch")
	}
	partsPlain, err := proto.DecryptBusiness(partsBody)
	if err != nil {
		t.Fatalf("partitions decrypt error = %v", err)
	}
	if !bytes.Contains(partsPlain, []byte(`"list"`)) {
		t.Fatalf("partitions payload = %s", partsPlain)
	}
}

func TestDeviceUUID(t *testing.T) {
	_, server := newTestServer(t)
	body := getBody(t, server.Client(), server.URL+"/api/service_android/get_uuid")
	plain, err := protocol.DecryptContainer(body, "JHHU02", testKey, testIV)
	if err != nil {
		t.Fatalf("get_uuid decrypt error = %v", err)
	}
	var payload struct {
		Errcode int `json:"errcode"`
		Data    struct {
			UUID string `json:"uuid"`
		} `json:"data"`
	}
	if err := json.Unmarshal(plain, &payload); err != nil {
		t.Fatal(err)
	}
	if payload.Errcode != 0 || len(payload.Data.UUID) != 32 {
		t.Fatalf("get_uuid payload = %s", plain)
	}
}

func TestUpdateVersionDefaults(t *testing.T) {
	proto, err := protocol.New(protocol.Config{Key: testKey, IV: testIV})
	if err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	mux := http.NewServeMux()
	New(proto, log, WithUpdateDefaults(2102, "2.1.02", false)).Register(mux)
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)

	resp, err := server.Client().Post(server.URL+"/api/service_android/get_version_info", "application/json", nil)
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if err != nil {
		t.Fatal(err)
	}
	plain, err := protocol.DecryptContainer(body, "JHHU02", testKey, testIV)
	if err != nil {
		t.Fatal(err)
	}
	var payload struct {
		Data map[string]any `json:"data"`
	}
	if err := json.Unmarshal(plain, &payload); err != nil {
		t.Fatal(err)
	}
	if payload.Data["versionCode"] != float64(2102) || payload.Data["versionName"] != "2.1.02" {
		t.Fatalf("version defaults = %v", payload.Data)
	}
	if payload.Data["isOpen"] != "no" || payload.Data["url"] != "" {
		t.Fatalf("no-manifest update gate = %v", payload.Data)
	}
}

func TestUpdateGates(t *testing.T) {
	_, server := newTestServer(t)
	client := server.Client()

	for path, want := range map[string]int{
		"/v1/getMd5List":     5,
		"/v1/checkUpdate":    1,
		"/v1/updateFileList": 1,
	} {
		body := getBody(t, client, server.URL+path)
		plain, err := protocol.DecryptContainer(body, "JHHU02", testKey, testIV)
		if err != nil {
			t.Fatalf("%s decrypt error = %v", path, err)
		}
		var payload struct {
			Errcode int `json:"errcode"`
		}
		if err := json.Unmarshal(plain, &payload); err != nil {
			t.Fatal(err)
		}
		if payload.Errcode != want {
			t.Errorf("%s errcode = %d, want %d", path, payload.Errcode, want)
		}
	}
}
