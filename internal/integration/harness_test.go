// Package integration_test 启动真实组合根, 用 FZJH03/JHHU02 容器协议
// 驱动官方客户端接口。它不 mock 模块或数据库, 目标是验证 Go 后端可完整接管服务。
package integration_test

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"aliveranme.io/ff-go-backend/internal/app"
	"aliveranme.io/ff-go-backend/internal/platform/config"
	"aliveranme.io/ff-go-backend/internal/platform/protocol"
)

// harness 是一个真实进程内服务: 临时 SQLite + 全模块迁移 + 协议密钥文件。
type harness struct {
	t    testing.TB
	app  *app.App
	http *httptest.Server
	dir  string
	cfg  config.Config

	bootstrapKey []byte
	bootstrapIV  []byte
	sessionKey   []byte
	token        []byte

	accountID string
	userID    int64
}

func newHarness(t testing.TB) *harness {
	t.Helper()
	return newHarnessEnv(t, config.EnvDev)
}

func newHarnessEnv(t testing.TB, env string) *harness {
	t.Helper()
	if env == config.EnvProd {
		t.Setenv("FF_COMMON_INTERNAL", "0")
	} else {
		t.Setenv("FF_COMMON_INTERNAL", "1")
	}
	dir := t.TempDir()
	key := bytes.Repeat([]byte{'k'}, 32)
	iv := bytes.Repeat([]byte{'i'}, 16)
	cfg := config.Config{
		Env:             env,
		HTTPAddr:        ":0",
		LogLevel:        slog.LevelError,
		ShutdownTimeout: time.Second,
		DataDir:         dir,
		DBPath:          filepath.Join(dir, "game.db"),
		Protocol: config.ProtocolConfig{
			Enabled:        true,
			BootstrapMagic: protocol.DefaultBootstrapMagic,
			BootstrapKey:   key,
			BootstrapIV:    iv,
			BackendHost:    "http://127.0.0.1:7901/",
			SocketHost:     "127.0.0.1:7901",
			SessionKeyFile: filepath.Join(dir, "session_key.txt"),
			ClientKeyFile:  filepath.Join(dir, "client_key.txt"),
			TokenFile:      filepath.Join(dir, "token.txt"),
			UUIDFile:       filepath.Join(dir, "uuid.txt"),
		},
	}
	h := &harness{
		t: t, dir: dir, cfg: cfg,
		bootstrapKey: key, bootstrapIV: iv,
		accountID: "0123456789abcdef0123456789abcdef",
		userID:    -1,
	}
	h.start()
	t.Cleanup(h.close)
	h.bootstrapRole()
	return h
}

func (h *harness) start() {
	h.t.Helper()
	log := slog.New(slog.NewTextHandler(io.Discard, &slog.HandlerOptions{Level: slog.LevelError}))
	application, err := app.New(h.t.Context(), h.cfg, log)
	if err != nil {
		h.t.Fatalf("app.New: %v", err)
	}
	sessionKey, err := os.ReadFile(h.cfg.Protocol.SessionKeyFile)
	if err != nil {
		_ = application.Close()
		h.t.Fatalf("reading session key: %v", err)
	}
	h.app = application
	token, err := os.ReadFile(h.cfg.Protocol.TokenFile)
	if err != nil {
		_ = application.Close()
		h.t.Fatalf("reading token: %v", err)
	}
	h.sessionKey = sessionKey
	h.token = token
	h.http = httptest.NewServer(application.Handler())
}

func (h *harness) close() {
	if h.http != nil {
		h.http.Close()
	}
	if h.app != nil {
		if err := h.app.Close(); err != nil {
			h.t.Errorf("closing app: %v", err)
		}
	}
}

// Restart 用同一数据目录重启服务, 用于验证 SQLite/密钥文件的持久化。
func (h *harness) restart() {
	h.t.Helper()
	h.close()
	h.http = nil
	h.app = nil
	h.start()
}

func (h *harness) bootstrapRole() {
	h.t.Helper()
	if got := h.callAs(http.MethodPost, "/api/v5/create_account", nil, h.accountID, -1); num(got["errcode"]) != 0 {
		h.t.Fatalf("create_account: %v", got)
	}
	role := h.callAs(http.MethodPost, "/api/v5/create_role", nil, h.accountID, 0)
	if num(role["errcode"]) != 0 {
		h.t.Fatalf("create_role: %v", role)
	}
	data, _ := role["data"].(map[string]any)
	h.userID = int64(num(data["userid"]))
	if h.userID <= 0 {
		h.t.Fatalf("create_role userid = %v", role)
	}
	// 官方流程在 create_role 后马上上传初始存档; 领域模块都依赖它。
	doc := []byte(`[{"userid":` + strconv.FormatInt(h.userID, 10) + `,"name":"Integration"}]`)
	upload := h.callPlain(http.MethodPost, "/api/v5/upload_user_file_3/3/3", doc, h.accountID, h.userID)
	if num(upload["errcode"]) != 0 {
		h.t.Fatalf("initial save upload = %v", upload)
	}
}

// call 用业务会话密钥发送并解密一个 /api/v5 请求。
func (h *harness) call(method, path string, body any) map[string]any {
	h.t.Helper()
	return h.callAs(method, path, body, h.accountID, h.userID)
}

func (h *harness) callAs(method, path string, body any, accountID string, userID int64) map[string]any {
	h.t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		h.t.Fatalf("marshal %s: %v", path, err)
	}
	if body == nil {
		raw = []byte(`{}`)
	}
	return h.callPlain(method, path, raw, accountID, userID)
}

// callPlain 加密任意原始请求体 (存档上传等非 JSON 对象接口)。
func (h *harness) callPlain(method, path string, raw []byte, accountID string, userID int64) map[string]any {
	h.t.Helper()
	var encrypted []byte
	var err error
	if raw != nil {
		encrypted, err = protocol.EncryptContainer(raw, protocol.DefaultSessionMagic, h.sessionKey, h.bootstrapIV)
		if err != nil {
			h.t.Fatalf("encrypt %s: %v", path, err)
		}
	}
	status, respBody := h.do(method, path, encrypted, map[string]string{
		"uuid": accountID, "userid": strconv.FormatInt(userID, 10),
	})
	if status != http.StatusOK {
		h.t.Fatalf("%s status = %d, body = %s", path, status, respBody)
	}
	plain, err := protocol.DecryptContainer(respBody, protocol.DefaultSessionMagic, h.sessionKey, h.bootstrapIV)
	if err != nil {
		h.t.Fatalf("decrypt %s: %v; body = %s", path, err, respBody)
	}
	var out map[string]any
	if err := json.Unmarshal(plain, &out); err != nil {
		h.t.Fatalf("decode %s: %v; body = %s", path, err, plain)
	}
	return out
}

func (h *harness) do(method, path string, body []byte, headers map[string]string) (int, []byte) {
	h.t.Helper()
	status, _, respBody := h.doWithHeaders(method, path, body, headers)
	return status, respBody
}

func (h *harness) doWithHeaders(method, path string, body []byte, headers map[string]string) (int, http.Header, []byte) {
	h.t.Helper()
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(h.t.Context(), method, h.http.URL+path, reader)
	if err != nil {
		h.t.Fatalf("new request %s: %v", path, err)
	}
	req.Header.Set("Content-Type", "application/json")
	for name, value := range headers {
		req.Header.Set(name, value)
	}
	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		h.t.Fatalf("%s: %v", path, err)
	}
	defer func() {
		if err := resp.Body.Close(); err != nil {
			h.t.Errorf("closing %s: %v", path, err)
		}
	}()
	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		h.t.Fatalf("reading %s: %v", path, err)
	}
	return resp.StatusCode, resp.Header, respBody
}

// plainCall 用于明文/引导通道接口, 返回原始响应。
func (h *harness) plainCall(method, path string, body []byte) (int, []byte) {
	h.t.Helper()
	return h.do(method, path, body, nil)
}

func (h *harness) decryptBootstrap(raw []byte) ([]byte, error) {
	return protocol.DecryptContainer(raw, protocol.DefaultBootstrapMagic, h.bootstrapKey, h.bootstrapIV)
}

func num(value any) float64 {
	switch v := value.(type) {
	case float64:
		return v
	case int64:
		return float64(v)
	case int:
		return float64(v)
	case json.Number:
		f, _ := v.Float64()
		return f
	default:
		return 0
	}
}

func dataMap(t testing.TB, value map[string]any) map[string]any {
	t.Helper()
	data, ok := value["data"].(map[string]any)
	if !ok {
		t.Fatalf("response data is not an object: %v", value)
	}
	return data
}
