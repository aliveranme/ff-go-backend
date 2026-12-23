// Package gameapi 实现官方客户端启动与握手阶段的 HTTP 契约。
package gameapi

import (
	"io/fs"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"aliveranme.io/ff-go-backend/internal/platform/protocol"
)

// Module 负责引导、密钥交换、时间/token 与更新闸门。
type Module struct {
	proto *protocol.Store
	log   *slog.Logger

	mu           sync.Mutex
	exchanged    map[string]bool
	handshakes   map[string]*handshake
	production   bool
	singlePlayer bool
}

type handshake struct {
	clientData string
	target     string
	sessionKey string
	clientKey  string
	tempKey    int
}

// New 构造握手模块。
func New(proto *protocol.Store, log *slog.Logger, opts ...Option) *Module {
	if log == nil {
		log = slog.Default()
	}
	m := &Module{
		proto:      proto,
		log:        log,
		exchanged:  map[string]bool{},
		handshakes: map[string]*handshake{},
	}
	for _, opt := range opts {
		opt(m)
	}
	return m
}

// Option 调整握手模块行为。
type Option func(*Module)

// WithProduction 设置生产环境; 更新文件测试路由只对 uuid 含 fzjhtest 放行。
func WithProduction(production bool) Option {
	return func(m *Module) { m.production = production }
}

// WithSinglePlayer disables advertising hints sent to the local client.
func WithSinglePlayer(enabled bool) Option {
	return func(m *Module) { m.singlePlayer = enabled }
}

// Name 实现 module.Module。
func (m *Module) Name() string { return "gameapi" }

// Migrations 实现 module.Module：握手阶段没有表。
func (m *Module) Migrations() fs.FS { return nil }

// Register 实现 module.Module。
// OfficialPatterns 返回本模块已实现的官方路由，供 officialapi.InstallAll 跳过 fallback。
func (m *Module) OfficialPatterns() []string {
	return []string{
		"GET /api/service/get_game_config",
		"POST /api/service/exchange_publickey",
		"POST /api/service_ios/check_cdn",
		"POST /api/service_ios/check_connect",
		"GET /api/service/check_update",
		"POST /api/v5/generate_update_files",
		"POST /api/service/get_publickey_2",
		"POST /api/service/verify_publickey",
		"POST /api/service/verify_publickey_2",
		"POST /api/service_android/get_version_info",
		"GET /api/service_android/get_uuid",
		"POST /api/service_android/update_uuid",
		"GET /api/v5/get_time",
		"GET /api/v5/get_token",
		"GET /api/v5/get_partition_list2",
	}
}

func (m *Module) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/service/get_game_config", m.handleGameConfig)
	mux.HandleFunc("POST /api/service/exchange_publickey", m.handleExchange)
	mux.HandleFunc("POST /api/service_ios/check_cdn", m.handleUpdateReport("check_cdn"))
	mux.HandleFunc("POST /api/service_ios/check_connect", m.handleUpdateReport("check_connect"))
	mux.HandleFunc("GET /api/service/check_update", m.handleCheckUpdateService)
	mux.HandleFunc("POST /api/v5/generate_update_files", m.handleGenerateUpdateFiles)
	mux.HandleFunc("POST /api/service/get_publickey_2", m.handleGetPublicKey2)
	mux.HandleFunc("POST /api/service/verify_publickey", m.handleVerifyPublicKey)
	mux.HandleFunc("POST /api/service/verify_publickey_2", m.handleVerifyPublicKey2)
	mux.HandleFunc("POST /api/service_android/get_version_info", m.handleVersionInfo)
	mux.HandleFunc("GET /api/service_android/get_uuid", m.handleGetUUID)
	mux.HandleFunc("POST /api/service_android/update_uuid", m.handleUpdateUUID)
	mux.HandleFunc("GET /v1/checkUpdate", m.handleCheckUpdate)
	mux.HandleFunc("GET /v1/getMd5List", m.handleMd5List)
	mux.HandleFunc("GET /v1/updateFileList", m.handleUpdateFileList)
	mux.HandleFunc("GET /api/v5/get_time", m.handleTime)
	mux.HandleFunc("GET /api/v5/get_token", m.handleToken)
	mux.HandleFunc("GET /api/v5/get_partition_list2", m.handlePartitions)
}

func (m *Module) handleGameConfig(w http.ResponseWriter, _ *http.Request) {
	body, err := m.proto.BootstrapConfig()
	if err != nil {
		m.log.Error("encoding game config", "err", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	m.writeRaw(w, body)
}

func (m *Module) handleExchange(w http.ResponseWriter, r *http.Request) {
	body, err := m.proto.ExchangePublicKey()
	if err != nil {
		m.log.Error("encoding public key exchange", "err", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	m.writeRaw(w, body)
	if uuid := strings.TrimSpace(r.Header.Get("uuid")); uuid != "" {
		m.mu.Lock()
		m.exchanged[uuid] = true
		m.mu.Unlock()
	}
}

func (m *Module) handleVersionInfo(w http.ResponseWriter, _ *http.Request) {
	ads := "youmi"
	if m.singlePlayer {
		ads = ""
	}
	m.writeBootstrap(w, map[string]any{
		"errcode": 0,
		"data": map[string]any{
			"versionCode": 1, "versionName": "2.1.02", "lowestVersionCode": 1,
			"isOpen": "no", "url": "", "md5": "", "size": 0,
			"updateWay": "false", "ads": ads,
		},
	})
}

func (m *Module) handleGetUUID(w http.ResponseWriter, _ *http.Request) {
	m.writeBootstrap(w, map[string]any{
		"errcode": 0,
		"data":    map[string]any{"uuid": m.proto.PrivateUUID()},
		"rand_t":  now(),
	})
}

func (m *Module) handleUpdateUUID(w http.ResponseWriter, _ *http.Request) {
	m.writeBootstrap(w, map[string]any{"errcode": 0, "rand_t": now()})
}

func (m *Module) handleCheckUpdate(w http.ResponseWriter, _ *http.Request) {
	m.writeBootstrap(w, map[string]any{"errcode": 1, "errmsg": "opps"})
}

func (m *Module) handleMd5List(w http.ResponseWriter, _ *http.Request) {
	// errcode=5 是官方跳过全量 MD5 校验的合法分支。
	m.writeBootstrap(w, map[string]any{"errcode": 5, "errmsg": ""})
}

func (m *Module) handleUpdateFileList(w http.ResponseWriter, _ *http.Request) {
	m.writeBootstrap(w, map[string]any{"errcode": 1, "errmsg": "opps"})
}

func (m *Module) handleTime(w http.ResponseWriter, r *http.Request) {
	m.writeBusiness(w, r, map[string]any{
		"errcode": 0,
		"data":    map[string]any{"time": time.Now().Unix()},
		"rand_t":  now(),
	})
}

func (m *Module) handleToken(w http.ResponseWriter, r *http.Request) {
	token, err := m.proto.RotateToken()
	if err != nil {
		m.log.Error("rotating token", "err", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	m.writeBusiness(w, r, map[string]any{
		"errcode": 0,
		"data":    map[string]any{"token": token},
		"rand_t":  now(),
	})
}

func (m *Module) handlePartitions(w http.ResponseWriter, r *http.Request) {
	m.writeBusiness(w, r, map[string]any{
		"errcode": 0,
		"data": map[string]any{
			"list": []map[string]any{
				{
					"id": 1, "partition_name": "wudong", "platform": "android",
					"channel": "wudong", "channel_num": 1,
					"partition_title": "武动仙途 [1区]",
					"partition_desc":  "水墨江湖 · 本地服务器",
					"is_open":         "Y", "should_select_migrate": false,
				},
				{
					"id": 2, "partition_name": "wudong_2", "platform": "android",
					"channel": "wudong", "channel_num": 2,
					"partition_title": "武动仙途 [2区]",
					"partition_desc":  "来自本地服务器的分区",
					"is_open":         "Y", "should_select_migrate": false,
				},
			},
			"user": map[string]any{"active_partition": 0},
		},
		"rand_t": now(),
	})
}

func (m *Module) writeBootstrap(w http.ResponseWriter, payload any) {
	body, err := m.proto.BootstrapJSON(payload)
	if err != nil {
		m.log.Error("encoding bootstrap response", "err", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	m.writeRaw(w, body)
}

func (m *Module) writeBusiness(w http.ResponseWriter, r *http.Request, payload any) {
	body, err := m.proto.BusinessJSON(payload)
	if err != nil {
		m.log.Error("encoding business response", "err", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	for name, value := range m.proto.Headers(r.URL.Path, body) {
		w.Header().Set(name, value)
	}
	m.writeRaw(w, body)
}

func (m *Module) writeRaw(w http.ResponseWriter, body []byte) {
	w.Header().Set("Content-Type", "application/json;charset=utf-8")
	w.WriteHeader(http.StatusOK)
	if _, err := w.Write(body); err != nil {
		m.log.Debug("writing protocol response", "err", err)
	}
}

func now() float64 { return float64(time.Now().UnixNano()) / 1e9 }
