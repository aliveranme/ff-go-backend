// Package gameapi 实现官方客户端启动与握手阶段的 HTTP 契约。
package gameapi

import (
	"encoding/json"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"aliveranme.io/ff-go-backend/internal/platform/protocol"
	"aliveranme.io/ff-go-backend/internal/platform/release"
)

// Module 负责引导、密钥交换、时间/token 与更新闸门。
type Module struct {
	proto *protocol.Store
	log   *slog.Logger

	mu           sync.Mutex
	exchanged    map[string]time.Time
	handshakes   map[string]*handshake
	production   bool
	singlePlayer bool

	releaseDir  string
	releaseBase string
	releaseKey  string
	manifest    *release.Manifest
	versionCode int64
	versionName string
	force       bool
}

// handshakeTTL bounds how long a bootstrap handshake or key exchange stays
// valid, so the per-uuid maps cannot grow without limit.
const handshakeTTL = 10 * time.Minute

type handshake struct {
	clientData string
	target     string
	sessionKey string
	clientKey  string
	tempKey    int
	expiresAt  time.Time
}

// pruneHandshakesLocked drops expired handshakes and key exchanges.
// The caller must hold m.mu.
func (m *Module) pruneHandshakesLocked(now time.Time) {
	for id, expiry := range m.exchanged {
		if !now.Before(expiry) {
			delete(m.exchanged, id)
		}
	}
	for id, hs := range m.handshakes {
		if !now.Before(hs.expiresAt) {
			delete(m.handshakes, id)
		}
	}
}

// New 构造握手模块。
func New(proto *protocol.Store, log *slog.Logger, opts ...Option) *Module {
	if log == nil {
		log = slog.Default()
	}
	m := &Module{
		proto:      proto,
		log:        log,
		exchanged:  map[string]time.Time{},
		handshakes: map[string]*handshake{},
	}
	for _, opt := range opts {
		opt(m)
	}
	if m.releaseDir != "" {
		manifest, err := release.Load(m.releaseDir)
		switch {
		case err == nil:
			if err := release.ValidateArtifacts(m.releaseDir, manifest); err != nil {
				m.log.Warn("release artifacts are invalid; update gate disabled", "dir", m.releaseDir, "err", err)
			} else if m.releaseKey != "" {
				if err := release.VerifyManifest(manifest, m.releaseKey); err != nil {
					m.log.Warn("release manifest signature is invalid; update gate disabled", "dir", m.releaseDir, "err", err)
				} else {
					m.manifest = manifest
				}
			} else {
				m.manifest = manifest
			}
		case !os.IsNotExist(err):
			m.log.Warn("loading local release manifest", "dir", m.releaseDir, "err", err)
		}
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

// WithRelease points the update gate at a local release directory. When
// manifest.json is present, get_version_info/checkUpdate serve that artifact;
// otherwise the module keeps the "no update" behaviour.
func WithRelease(dir, baseURL string) Option {
	return func(m *Module) {
		m.releaseDir = strings.TrimSpace(dir)
		m.releaseBase = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	}
}

// WithReleasePublicKey requires the manifest to carry a valid Ed25519
// signature verified with the PEM public key. When unset, startup keeps the
// legacy MD5/size-only check.
func WithReleasePublicKey(path string) Option {
	return func(m *Module) {
		m.releaseKey = strings.TrimSpace(path)
	}
}

// WithUpdateDefaults controls get_version_info when no release manifest is
// present, matching FF_UPDATE_VERSION_CODE/FF_UPDATE_VERSION_NAME/FF_UPDATE_FORCE.
func WithUpdateDefaults(versionCode int64, versionName string, force bool) Option {
	return func(m *Module) {
		if versionCode > 0 {
			m.versionCode = versionCode
		}
		if strings.TrimSpace(versionName) != "" {
			m.versionName = strings.TrimSpace(versionName)
		}
		m.force = force
	}
}

// Name 实现 module.Module。
func (m *Module) Name() string { return "gameapi" }

// Migrations 实现 module.Module：握手阶段没有表。
func (m *Module) Migrations() fs.FS { return nil }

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
	mux.HandleFunc("GET /local/update/manifest.json", m.handleReleaseManifest)
	mux.HandleFunc("GET /local/update/{file...}", m.handleReleaseFile)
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
		now := time.Now()
		m.mu.Lock()
		m.pruneHandshakesLocked(now)
		m.exchanged[uuid] = now.Add(handshakeTTL)
		m.mu.Unlock()
	}
}

func (m *Module) handleVersionInfo(w http.ResponseWriter, _ *http.Request) {
	ads := "youmi"
	if m.singlePlayer {
		ads = ""
	}
	versionCode := m.versionCode
	if versionCode <= 0 {
		versionCode = 1
	}
	versionName := m.versionName
	if versionName == "" {
		versionName = "2.1.02"
	}
	data := map[string]any{
		"versionCode": versionCode, "versionName": versionName, "lowestVersionCode": versionCode,
		"isOpen": "no", "url": "", "md5": "", "size": 0,
		"updateWay": "false", "ads": ads,
	}
	if m.manifest != nil {
		data["versionCode"] = m.manifest.Version
		if m.manifest.VersionName != "" {
			versionName = m.manifest.VersionName
		}
		data["versionName"] = versionName
		data["lowestVersionCode"] = m.manifest.Version
		if m.manifest.APK != nil {
			data["md5"] = m.manifest.APK.MD5
			data["size"] = m.manifest.APK.Size
			data["url"] = m.artifactURL(m.manifest.APK.File)
			if m.manifest.Force || m.force {
				data["isOpen"] = "yes"
				data["updateWay"] = "true"
			}
		}
	}
	m.writeBootstrap(w, map[string]any{"errcode": 0, "data": data})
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

func (m *Module) handleCheckUpdate(w http.ResponseWriter, r *http.Request) {
	if m.manifest != nil && m.manifest.HotUpdate != nil {
		hotver, _ := strconv.ParseInt(strings.TrimSpace(r.Header.Get("hotver")), 10, 64)
		if m.manifest.Version > hotver {
			m.writeBootstrap(w, map[string]any{
				"errcode": 0,
				"data": map[string]any{
					"new_ver": m.manifest.Version,
					"md5":     m.manifest.HotUpdate.MD5,
					"cdn":     m.artifactURL(m.manifest.HotUpdate.File),
					"size":    m.manifest.HotUpdate.Size,
				},
			})
			return
		}
		m.writeBootstrap(w, map[string]any{"errcode": 1, "errmsg": "game is newest version"})
		return
	}
	m.writeBootstrap(w, map[string]any{"errcode": 1, "errmsg": "opps"})
}

func (m *Module) handleMd5List(w http.ResponseWriter, _ *http.Request) {
	// errcode=5 是官方跳过全量 MD5 校验的合法分支。
	m.writeBootstrap(w, map[string]any{"errcode": 5, "errmsg": ""})
}

func (m *Module) handleUpdateFileList(w http.ResponseWriter, _ *http.Request) {
	m.writeBootstrap(w, map[string]any{"errcode": 1, "errmsg": "opps"})
}

func (m *Module) handleReleaseManifest(w http.ResponseWriter, _ *http.Request) {
	if m.manifest == nil {
		http.NotFound(w, nil)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(m.manifest)
}

func (m *Module) handleReleaseFile(w http.ResponseWriter, r *http.Request) {
	if m.releaseDir == "" {
		http.NotFound(w, r)
		return
	}
	artifact := m.releaseArtifact(r.PathValue("file"))
	if artifact == nil {
		http.NotFound(w, r)
		return
	}
	file, err := release.OpenVerified(m.releaseDir, artifact)
	if err != nil {
		m.log.Warn("release artifact failed runtime verification; refusing download", "file", artifact.File, "err", err)
		http.Error(w, "release artifact changed", http.StatusConflict)
		return
	}
	defer func() { _ = file.Close() }()
	info, err := file.Stat()
	if err != nil {
		m.log.Warn("stat verified release artifact", "file", artifact.File, "err", err)
		http.Error(w, "release artifact unavailable", http.StatusInternalServerError)
		return
	}
	clean, _ := release.SafeName(artifact.File)
	if strings.HasSuffix(strings.ToLower(clean), ".apk") || strings.HasSuffix(strings.ToLower(clean), ".zip") {
		w.Header().Set("Content-Disposition", `attachment; filename="`+filepath.Base(clean)+`"`)
	}
	w.Header().Set("Cache-Control", "no-store")
	http.ServeContent(w, r, filepath.Base(clean), info.ModTime(), file)
}

func (m *Module) releaseArtifact(name string) *release.Artifact {
	if m.manifest == nil || name == "" {
		return nil
	}
	name = strings.TrimPrefix(name, "/")
	if m.manifest.APK != nil && name == m.manifest.APK.File {
		return m.manifest.APK
	}
	if m.manifest.HotUpdate != nil && name == m.manifest.HotUpdate.File {
		return m.manifest.HotUpdate
	}
	return nil
}

func (m *Module) artifactURL(file string) string {
	base := m.releaseBase
	if base == "" && m.proto != nil {
		base = strings.TrimRight(m.proto.BackendHost(), "/")
	}
	return base + "/local/update/" + file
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
