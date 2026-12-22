package app_test

import (
	"bytes"
	"encoding/json/v2"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"uuid"

	"aliveranme.io/ff-go-backend/internal/app"
	"aliveranme.io/ff-go-backend/internal/platform/config"
	"aliveranme.io/ff-go-backend/internal/platform/protocol"
	"aliveranme.io/ff-go-backend/internal/version"
)

type playerDTO struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Level int64  `json:"level"`
	Gold  int64  `json:"gold"`
}

type listDTO struct {
	Players []playerDTO `json:"players"`
	Count   int         `json:"count"`
}

type errorDTO struct {
	Error struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

func newTestServer(t *testing.T) *httptest.Server {
	t.Helper()

	dir := t.TempDir()
	cfg := config.Config{
		Env:             config.EnvDev,
		HTTPAddr:        ":0",
		LogLevel:        slog.LevelDebug,
		ShutdownTimeout: time.Second,
		DataDir:         dir,
		DBPath:          filepath.Join(dir, "game.db"),
	}
	log := slog.New(slog.NewTextHandler(io.Discard, &slog.HandlerOptions{Level: slog.LevelDebug}))

	application, err := app.New(t.Context(), cfg, log)
	if err != nil {
		t.Fatalf("app.New() error = %v", err)
	}
	t.Cleanup(func() {
		if err := application.Close(); err != nil {
			t.Errorf("closing app: %v", err)
		}
	})

	server := httptest.NewServer(application.Handler())
	t.Cleanup(server.Close)
	return server
}

func doRequest(t *testing.T, client *http.Client, method, url string, payload []byte) (int, http.Header, []byte) {
	t.Helper()

	var body io.Reader
	if payload != nil {
		body = bytes.NewReader(payload)
	}
	req, err := http.NewRequestWithContext(t.Context(), method, url, body)
	if err != nil {
		t.Fatalf("building request: %v", err)
	}
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("doing request: %v", err)
	}
	defer func() {
		if err := resp.Body.Close(); err != nil {
			t.Errorf("closing response body: %v", err)
		}
	}()

	data, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("reading response body: %v", err)
	}
	return resp.StatusCode, resp.Header, data
}

func doJSON(t *testing.T, client *http.Client, method, url string, payload any) (int, http.Header, []byte) {
	t.Helper()

	var raw []byte
	if payload != nil {
		data, err := json.Marshal(payload)
		if err != nil {
			t.Fatalf("marshaling request: %v", err)
		}
		raw = data
	}
	return doRequest(t, client, method, url, raw)
}

func decodeErrorCode(t *testing.T, body []byte) string {
	t.Helper()

	var parsed errorDTO
	if err := json.Unmarshal(body, &parsed); err != nil {
		t.Fatalf("响应不是错误 JSON: %v (%s)", err, body)
	}
	return parsed.Error.Code
}

func createPlayer(t *testing.T, client *http.Client, baseURL, name string) playerDTO {
	t.Helper()

	status, _, body := doJSON(t, client, http.MethodPost, baseURL+"/api/v1/players", map[string]string{"name": name})
	if status != http.StatusCreated {
		t.Fatalf("创建玩家 status = %d, body = %s", status, body)
	}
	var created playerDTO
	if err := json.Unmarshal(body, &created); err != nil {
		t.Fatalf("解析玩家: %v", err)
	}
	return created
}

func TestCreateAndGetPlayer(t *testing.T) {
	server := newTestServer(t)
	client := server.Client()

	status, header, body := doJSON(t, client, http.MethodPost, server.URL+"/api/v1/players", map[string]string{"name": "Alice"})
	if status != http.StatusCreated {
		t.Fatalf("status = %d, body = %s", status, body)
	}
	if got := header.Get("Location"); got == "" {
		t.Error("Location 头为空")
	}

	var created playerDTO
	if err := json.Unmarshal(body, &created); err != nil {
		t.Fatalf("解析创建结果: %v", err)
	}
	if created.ID == "" || created.Name != "Alice" || created.Level != 1 || created.Gold != 0 {
		t.Errorf("创建结果不符合预期: %+v", created)
	}

	status, _, body = doJSON(t, client, http.MethodGet, server.URL+"/api/v1/players/"+created.ID, nil)
	if status != http.StatusOK {
		t.Fatalf("查询玩家 status = %d, body = %s", status, body)
	}
	var fetched playerDTO
	if err := json.Unmarshal(body, &fetched); err != nil {
		t.Fatalf("解析查询结果: %v", err)
	}
	if fetched.ID != created.ID || fetched.Name != "Alice" {
		t.Errorf("查询结果 = %+v, want %+v", fetched, created)
	}
}

func TestCreatePlayerValidation(t *testing.T) {
	tests := []struct {
		name       string
		payload    string
		wantStatus int
		wantCode   string
	}{
		{name: "blank name", payload: `{"name":"   "}`, wantStatus: http.StatusBadRequest, wantCode: "invalid_name"},
		{name: "name too long", payload: `{"name":"` + strings.Repeat("a", 33) + `"}`, wantStatus: http.StatusBadRequest, wantCode: "invalid_name"},
		{name: "unknown field", payload: `{"name":"ok","nickname":"n"}`, wantStatus: http.StatusBadRequest, wantCode: "invalid_body"},
		{name: "malformed json", payload: `{`, wantStatus: http.StatusBadRequest, wantCode: "invalid_body"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := newTestServer(t)

			status, _, body := doRequest(t, server.Client(), http.MethodPost, server.URL+"/api/v1/players", []byte(tt.payload))
			if status != tt.wantStatus {
				t.Fatalf("status = %d, want %d, body = %s", status, tt.wantStatus, body)
			}
			if code := decodeErrorCode(t, body); code != tt.wantCode {
				t.Errorf("code = %q, want %q", code, tt.wantCode)
			}
		})
	}
}

func TestGetPlayerErrors(t *testing.T) {
	server := newTestServer(t)
	client := server.Client()

	t.Run("unknown player", func(t *testing.T) {
		status, _, body := doJSON(t, client, http.MethodGet, server.URL+"/api/v1/players/"+uuid.New().String(), nil)
		if status != http.StatusNotFound {
			t.Fatalf("status = %d, want 404, body = %s", status, body)
		}
		if code := decodeErrorCode(t, body); code != "player_not_found" {
			t.Errorf("code = %q, want player_not_found", code)
		}
	})

	t.Run("malformed id", func(t *testing.T) {
		status, _, body := doJSON(t, client, http.MethodGet, server.URL+"/api/v1/players/not-a-uuid", nil)
		if status != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400, body = %s", status, body)
		}
		if code := decodeErrorCode(t, body); code != "invalid_id" {
			t.Errorf("code = %q, want invalid_id", code)
		}
	})
}

func TestCreatePlayerNameConflict(t *testing.T) {
	server := newTestServer(t)
	client := server.Client()

	createPlayer(t, client, server.URL, "Alice")

	status, _, body := doJSON(t, client, http.MethodPost, server.URL+"/api/v1/players", map[string]string{"name": "alice"})
	if status != http.StatusConflict {
		t.Fatalf("status = %d, want 409, body = %s", status, body)
	}
	if code := decodeErrorCode(t, body); code != "name_taken" {
		t.Errorf("code = %q, want name_taken", code)
	}
}

func TestListPlayers(t *testing.T) {
	server := newTestServer(t)
	client := server.Client()

	names := []string{"Alice", "Bob"}
	for _, name := range names {
		createPlayer(t, client, server.URL, name)
	}

	status, _, body := doJSON(t, client, http.MethodGet, server.URL+"/api/v1/players?limit=10", nil)
	if status != http.StatusOK {
		t.Fatalf("status = %d, body = %s", status, body)
	}
	var listed listDTO
	if err := json.Unmarshal(body, &listed); err != nil {
		t.Fatalf("解析列表: %v", err)
	}
	if listed.Count != len(names) {
		t.Errorf("count = %d, want %d", listed.Count, len(names))
	}
	got := make(map[string]bool, len(listed.Players))
	for _, p := range listed.Players {
		got[p.Name] = true
	}
	for _, name := range names {
		if !got[name] {
			t.Errorf("列表缺少玩家 %q", name)
		}
	}

	status, _, body = doJSON(t, client, http.MethodGet, server.URL+"/api/v1/players?limit=1", nil)
	if status != http.StatusOK {
		t.Fatalf("limit=1 status = %d, body = %s", status, body)
	}
	if err := json.Unmarshal(body, &listed); err != nil {
		t.Fatalf("解析 limit 列表: %v", err)
	}
	if listed.Count != 1 {
		t.Errorf("limit=1 count = %d, want 1", listed.Count)
	}

	status, _, body = doJSON(t, client, http.MethodGet, server.URL+"/api/v1/players?limit=abc", nil)
	if status != http.StatusBadRequest {
		t.Fatalf("limit=abc status = %d, want 400, body = %s", status, body)
	}
	if code := decodeErrorCode(t, body); code != "invalid_limit" {
		t.Errorf("code = %q, want invalid_limit", code)
	}
}

func newProtocolApplication(t *testing.T, env string) (*app.App, []byte, []byte, []byte) {
	t.Helper()
	dir := t.TempDir()
	key := bytes.Repeat([]byte{'k'}, 32)
	iv := bytes.Repeat([]byte{'i'}, 16)
	cfg := config.Config{
		Env: env, HTTPAddr: ":0", LogLevel: slog.LevelDebug,
		ShutdownTimeout: time.Second, DataDir: dir, DBPath: filepath.Join(dir, "game.db"),
		Protocol: config.ProtocolConfig{
			Enabled: true, BootstrapKey: key, BootstrapIV: iv,
			BackendHost: "http://127.0.0.1:7901/", SocketHost: "127.0.0.1:7901",
			SessionKeyFile: filepath.Join(dir, "session_key.txt"),
			ClientKeyFile:  filepath.Join(dir, "client_key.txt"),
			TokenFile:      filepath.Join(dir, "token.txt"),
			UUIDFile:       filepath.Join(dir, "uuid.txt"),
		},
	}
	log := slog.New(slog.NewTextHandler(io.Discard, &slog.HandlerOptions{Level: slog.LevelDebug}))
	application, err := app.New(t.Context(), cfg, log)
	if err != nil {
		t.Fatalf("app.New() error = %v", err)
	}
	t.Cleanup(func() {
		if err := application.Close(); err != nil {
			t.Errorf("closing app: %v", err)
		}
	})
	sessionKey, err := os.ReadFile(filepath.Join(dir, "session_key.txt"))
	if err != nil {
		t.Fatalf("reading session key: %v", err)
	}
	return application, key, iv, sessionKey
}

func TestProtocolBootstrapWiring(t *testing.T) {
	application, key, iv, _ := newProtocolApplication(t, config.EnvDev)
	if application.Wallet() == nil {
		t.Fatal("Wallet() = nil")
	}

	server := httptest.NewServer(application.Handler())
	t.Cleanup(server.Close)

	status, _, body := doJSON(t, server.Client(), http.MethodGet, server.URL+"/api/service/get_game_config", nil)
	if status != http.StatusOK {
		t.Fatalf("get_game_config status = %d", status)
	}
	plain, err := protocol.DecryptContainer(body, "JHHU02", key, iv)
	if err != nil {
		t.Fatalf("decrypting bootstrap config: %v", err)
	}
	if !bytes.Contains(plain, []byte("serverList")) {
		t.Fatalf("bootstrap payload = %s", plain)
	}

	status, _, body = doJSON(t, server.Client(), http.MethodGet, server.URL+"/api/v5/get_time", nil)
	if status != http.StatusOK {
		t.Fatalf("get_time status = %d", status)
	}
	// Session key is generated by the app; only verify the container magic here.
	if !bytes.HasPrefix(body, []byte("465a4a483033")) {
		t.Fatalf("get_time is not an FZJH03 container: %s", body)
	}
}

func TestMapShopRouteWiring(t *testing.T) {
	application, _, iv, sessionKey := newProtocolApplication(t, config.EnvDev)
	server := httptest.NewServer(application.Handler())
	t.Cleanup(server.Close)

	status, _, body := doRequest(t, server.Client(), http.MethodGet, server.URL+"/api/v5/check_can_play_boat", nil)
	if status != http.StatusOK {
		t.Fatalf("mapshop status = %d, want 200; body = %s", status, body)
	}
	plain, err := protocol.DecryptContainer(body, "FZJH03", sessionKey, iv)
	if err != nil {
		t.Fatalf("decrypting mapshop response: %v", err)
	}
	// No role exists for the default local/0 identity. The mounted module reports
	// that domain error; the official fallback would say "接口尚未实现" instead.
	if !bytes.Contains(plain, []byte("角色存档不存在")) || bytes.Contains(plain, []byte("接口尚未实现")) {
		t.Fatalf("mapshop route did not reach its module: %s", plain)
	}
}

func TestMiscSystemsRouteWiring(t *testing.T) {
	application, _, iv, sessionKey := newProtocolApplication(t, config.EnvDev)
	server := httptest.NewServer(application.Handler())
	t.Cleanup(server.Close)

	status, _, body := doRequest(t, server.Client(), http.MethodGet, server.URL+"/api/v5/get_viewing_hall", nil)
	if status != http.StatusOK {
		t.Fatalf("miscsystems status = %d, want 200; body = %s", status, body)
	}
	plain, err := protocol.DecryptContainer(body, "FZJH03", sessionKey, iv)
	if err != nil {
		t.Fatalf("decrypting miscsystems response: %v", err)
	}
	if !bytes.Contains(plain, []byte("获取存档失败")) || bytes.Contains(plain, []byte("接口尚未实现")) {
		t.Fatalf("miscsystems route did not reach its module: %s", plain)
	}
}

func TestGMProductionRouteWiring(t *testing.T) {
	application, _, _, _ := newProtocolApplication(t, config.EnvProd)
	server := httptest.NewServer(application.Handler())
	t.Cleanup(server.Close)

	// Without the GM module in app.New this request reaches the official
	// fallback and returns 200. The mounted official guard must instead behave
	// like an unregistered production route and return a plain 404.
	status, _, body := doRequest(t, server.Client(), http.MethodPost, server.URL+"/api/v5/test_currency", []byte(`{}`))
	if status != http.StatusNotFound {
		t.Fatalf("production GM status = %d, want 404; body = %s", status, body)
	}
}

func TestSystemEndpoints(t *testing.T) {
	server := newTestServer(t)
	client := server.Client()

	for _, path := range []string{"/healthz", "/readyz"} {
		status, _, body := doJSON(t, client, http.MethodGet, server.URL+path, nil)
		if status != http.StatusOK {
			t.Errorf("%s status = %d, body = %s", path, status, body)
		}
	}

	status, _, body := doJSON(t, client, http.MethodGet, server.URL+"/version", nil)
	if status != http.StatusOK {
		t.Fatalf("/version status = %d, body = %s", status, body)
	}
	var info version.Info
	if err := json.Unmarshal(body, &info); err != nil {
		t.Fatalf("解析版本信息: %v", err)
	}
	if info.GoVersion == "" {
		t.Error("GoVersion 为空")
	}
}
