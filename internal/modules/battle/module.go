package battle

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"aliveranme.io/ff-go-backend/internal/module"
	"aliveranme.io/ff-go-backend/internal/modules/account"
	"aliveranme.io/ff-go-backend/internal/modules/roledata"
	"aliveranme.io/ff-go-backend/internal/officialapi"
	"aliveranme.io/ff-go-backend/internal/platform/dataver"
	"aliveranme.io/ff-go-backend/internal/platform/protocol"
)

// 官方路由 (src/service_routes.php:129-134, docs/compat/official-routes.json)。
const (
	pathVerifyUser  = "/api/service/verify_user"
	pathVerifyUser2 = "/api/service/verify_user_2"
	pathUpload      = "/api/service/upload_fight_result"
)

// Module 实现 PVP/账号服之间的官方 HTTP 契约。
type Module struct {
	service *Service
	resp    officialapi.Responder
	log     *slog.Logger
}

// Option 调整模块行为。
type Option func(*options)

type options struct {
	now        func() time.Time
	sources    []string
	signingKey []byte
}

// WithClock 注入上传记录时间 (默认 time.Now)。
func WithClock(now func() time.Time) Option {
	return func(o *options) {
		if now != nil {
			o.now = now
		}
	}
}

// WithUploadSources 覆盖 upload_fight_result 的调用方 IP 白名单。
// 传空列表表示不限制 (仅建议在完全受控的内网使用)。
func WithUploadSources(ips ...string) Option {
	return func(o *options) {
		o.sources = make([]string, len(ips))
		copy(o.sources, ips)
	}
}

// WithResultSignatureKey 配置可选的上传签名密钥。官方 PHP 没有签名字段;
// 配置后要求 upload_fight_result 的 signature/sign 字段是
// HMAC-SHA256(key, roleId|targetId|fightKey|result|filePath|version) 的 hex。
func WithResultSignatureKey(key []byte) Option {
	return func(o *options) { o.signingKey = append([]byte(nil), key...) }
}

// New 构造模块; proto 为空时只保留服务, 不挂路由。
func New(
	db *sql.DB,
	roles *roledata.Service,
	versions *dataver.Counter,
	proto *protocol.Store,
	log *slog.Logger,
	opts ...Option,
) (*Module, error) {
	if log == nil {
		log = slog.Default()
	}
	if db == nil {
		return nil, errors.New("battle: database is required")
	}
	cfg := options{now: time.Now}
	for _, opt := range opts {
		opt(&cfg)
	}
	service, err := NewService(roles, account.NewStore(db), versions)
	if err != nil {
		return nil, err
	}
	service.now = cfg.now
	if cfg.sources != nil {
		service.sources = make(map[string]struct{}, len(cfg.sources))
		for _, ip := range cfg.sources {
			service.sources[ip] = struct{}{}
		}
	}
	service.signingKey = cfg.signingKey
	return &Module{
		service: service,
		resp:    officialapi.NewResponder(proto, log),
		log:     log,
	}, nil
}

// Name 实现 module.Module。
func (m *Module) Name() string { return "battle" }

// Migrations 实现 module.Module: 状态在角色档 _battle, 无独立表。
func (m *Module) Migrations() fs.FS { return nil }

// Service 暴露领域服务, 供测试与组合根使用。
func (m *Module) Service() *Service { return m.service }

// Register 挂载官方路由; 协议或依赖未配置时不暴露接口 (不伪造成功)。
func (m *Module) Register(mux *http.ServeMux) {
	if m == nil || m.service == nil || m.resp.Proto == nil || mux == nil {
		return
	}
	mux.HandleFunc("POST "+pathVerifyUser, m.handleVerifyUser)
	mux.HandleFunc("POST "+pathVerifyUser2, m.handleVerifyUser2)
	mux.HandleFunc("POST "+pathUpload, m.handleUpload)
}

// OfficialPatterns 告知 fallback 这些官方端点已实现。
func (m *Module) OfficialPatterns() []string {
	return []string{
		"POST " + pathVerifyUser,
		"POST " + pathVerifyUser2,
		"POST " + pathUpload,
	}
}

var _ module.Module = (*Module)(nil)

func (m *Module) handleVerifyUser(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	req, err := parseVerifyBody(m.params(r, body))
	if err != nil {
		m.fail(w, r, err)
		return
	}
	data, err := m.service.Verify(r.Context(), req, false)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	m.ok(w, r, data)
}

func (m *Module) handleVerifyUser2(w http.ResponseWriter, r *http.Request) {
	req, err := parseVerifyHeaders(r.Header)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	data, err := m.service.Verify(r.Context(), req, true)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	m.ok(w, r, data)
}

func (m *Module) handleUpload(w http.ResponseWriter, r *http.Request) {
	if !m.service.sourceAllowed(requestIP(r)) {
		m.fail(w, r, fail(codeInvalid, "Forbidden"))
		return
	}
	body, err := m.decodeBody(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	req, err := parseUpload(m.params(r, body), r.Header)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	req.SourceIP = requestIP(r)
	if err := m.service.Upload(r.Context(), req); err != nil {
		m.fail(w, r, err)
		return
	}
	// 官方成功应答是 data = [] (success() 的空数组), 不是对象。
	m.resp.Business(w, r, map[string]any{
		"errcode": 0,
		"errmsg":  "",
		"data":    []any{},
		"dataVer": m.service.NextDataVer(),
		"rand_t":  officialapi.RandT(),
	})
}

// decodeBody 解出官方请求体 (FZJH03 解密 + 本地探针明文回退)。
func (m *Module) decodeBody(r *http.Request) (map[string]any, error) {
	plain, err := m.resp.Decode(r)
	if err != nil {
		return nil, fail(codeInvalid, "请求解析失败")
	}
	if len(bytes.TrimSpace(plain)) == 0 {
		return map[string]any{}, nil
	}
	decoder := json.NewDecoder(bytes.NewReader(plain))
	decoder.UseNumber()
	var body map[string]any
	if err := decoder.Decode(&body); err != nil {
		return nil, fail(codeInvalid, "请求 JSON 无效")
	}
	if body == nil {
		body = map[string]any{}
	}
	return body, nil
}

// params 合并 query 与 body; 本模块没有路径参数。
func (m *Module) params(r *http.Request, body map[string]any) map[string]any {
	out := make(map[string]any, len(body)+4)
	for key, values := range r.URL.Query() {
		if len(values) > 0 {
			out[key] = values[0]
		}
	}
	for key, value := range body {
		out[key] = value
	}
	return out
}

// ok 写出成功应答, 并补进程级单调 dataVer。
func (m *Module) ok(w http.ResponseWriter, r *http.Request, data map[string]any) {
	if data == nil {
		data = map[string]any{}
	}
	if _, exists := data["dataVer"]; !exists {
		data["dataVer"] = m.service.NextDataVer()
	}
	m.resp.Business(w, r, map[string]any{
		"errcode": 0,
		"errmsg":  "",
		"data":    data,
		"rand_t":  officialapi.RandT(),
	})
}

// fail 把领域错误映射成官方 errcode; 未预期错误只记有界日志, 对外回 errcode 3。
func (m *Module) fail(w http.ResponseWriter, r *http.Request, err error) {
	if code, message, ok := faultInfo(err); ok {
		m.resp.Error(w, r, code, message)
		return
	}
	if errors.Is(err, roledata.ErrNotFound) {
		m.resp.Error(w, r, codeNotFound, "user not exists")
		return
	}
	if errors.Is(err, ErrCorruptState) {
		m.resp.Error(w, r, codeInvalid, "战斗数据读取失败")
		return
	}
	if errors.Is(err, roledata.ErrUnsupportedShape) {
		m.resp.Error(w, r, codeInvalid, "存档格式不支持")
		return
	}
	m.log.Error("battle request failed",
		"path", r.URL.Path,
		"err", truncate(fmt.Sprint(err), 256),
	)
	m.resp.Error(w, r, codeInvalid, "服务器内部错误")
}

// requestIP 复现 Game::getClientIp 的取值顺序: X-Forwarded-For 第一段,
// 其次 X-Real-IP, 最后 RemoteAddr。
func requestIP(r *http.Request) string {
	if value := r.Header.Get("X-Forwarded-For"); value != "" {
		if first := strings.TrimSpace(strings.SplitN(value, ",", 2)[0]); first != "" {
			return first
		}
	}
	if value := strings.TrimSpace(r.Header.Get("X-Real-IP")); value != "" {
		return value
	}
	return r.RemoteAddr
}

func truncate(text string, max int) string {
	if len(text) <= max {
		return text
	}
	return text[:max] + "..."
}
