package hanguptask

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"time"

	"aliveranme.io/ff-go-backend/internal/module"
	"aliveranme.io/ff-go-backend/internal/modules/roledata"
	"aliveranme.io/ff-go-backend/internal/officialapi"
	"aliveranme.io/ff-go-backend/internal/platform/dataver"
	"aliveranme.io/ff-go-backend/internal/platform/protocol"
)

// 官方路由 (routes.php:1567-1577)。
const (
	pathStart    = "/api/v5/start_hang_up_task"
	pathStop     = "/api/v5/stop_hang_up_task"
	pathYashi    = "/api/v5/get_hangUp_yashi_time"
	pathClick    = "/api/v5/record_click_task"
	pathAbnormal = "/api/v5/upload_abnormal_hangUp_task"
	// pathInfo 是 Python 单机扩展，用于登录/GM 面板对账当前挂机记录。
	pathInfo = "/api/v5/get_hangUp_task_info"
)

// Module 实现挂机任务的官方 HTTP 契约。
type Module struct {
	service *Service
	resp    officialapi.Responder
	log     *slog.Logger
}

// Option 调整模块行为。
type Option func(*options)

type options struct {
	now func() time.Time
}

// WithClock 注入结算/换日用的时钟 (默认 time.Now)。
func WithClock(now func() time.Time) Option {
	return func(o *options) {
		if now != nil {
			o.now = now
		}
	}
}

// New 构造模块; proto 为空时只保留服务, 不挂路由。
func New(roles *roledata.Service, versions *dataver.Counter, proto *protocol.Store, log *slog.Logger, opts ...Option) (*Module, error) {
	if log == nil {
		log = slog.Default()
	}
	cfg := options{now: time.Now}
	for _, opt := range opts {
		opt(&cfg)
	}
	service, err := NewService(roles, versions)
	if err != nil {
		return nil, err
	}
	service.now = cfg.now
	return &Module{
		service: service,
		resp:    officialapi.NewResponder(proto, log),
		log:     log,
	}, nil
}

// Name 实现 module.Module。
func (m *Module) Name() string { return "hanguptask" }

// Migrations 实现 module.Module: 状态在角色档 _hangup, 无独立表。
func (m *Module) Migrations() fs.FS { return nil }

// Service 暴露领域服务, 供测试与组合根使用。
func (m *Module) Service() *Service { return m.service }

// Register 挂载官方路由。
//
// 官方 routes.php 把 get_hangUp_yashi_time 注册为 POST; 这里同时接受 GET,
// 因为对外契约把它列为 GET, 两个方法走同一处理逻辑 (客户端 ipairs data)。
func (m *Module) Register(mux *http.ServeMux) {
	if m == nil || m.service == nil || m.resp.Proto == nil || mux == nil {
		return
	}
	mux.HandleFunc("POST "+pathStart, m.endpoint(func(r *http.Request, params map[string]any) (map[string]any, error) {
		req, err := parseStart(params)
		if err != nil {
			return nil, err
		}
		return m.service.Start(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), req)
	}))
	mux.HandleFunc("POST "+pathStop, m.endpoint(func(r *http.Request, params map[string]any) (map[string]any, error) {
		req, err := parseStop(params)
		if err != nil {
			return nil, err
		}
		return m.service.Stop(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), req)
	}))
	mux.HandleFunc("POST "+pathClick, m.endpoint(func(r *http.Request, params map[string]any) (map[string]any, error) {
		req, err := parseClick(params)
		if err != nil {
			return nil, err
		}
		return m.service.RecordClick(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), req)
	}))
	mux.HandleFunc("POST "+pathAbnormal, m.endpoint(func(r *http.Request, params map[string]any) (map[string]any, error) {
		req, err := parseAbnormal(params)
		if err != nil {
			return nil, err
		}
		return m.service.UploadAbnormal(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), req)
	}))
	mux.HandleFunc("GET "+pathYashi, m.handleYashiTime)
	mux.HandleFunc("POST "+pathYashi, m.handleYashiTime)
	mux.HandleFunc("POST "+pathInfo, m.endpoint(func(r *http.Request, _ map[string]any) (map[string]any, error) {
		return m.service.Info(r.Context(), officialapi.AccountID(r), officialapi.UserID(r))
	}))
	mux.HandleFunc("GET "+pathInfo, m.endpoint(func(r *http.Request, _ map[string]any) (map[string]any, error) {
		return m.service.Info(r.Context(), officialapi.AccountID(r), officialapi.UserID(r))
	}))
}

// OfficialPatterns 告知 fallback 这些官方端点已实现。
func (m *Module) OfficialPatterns() []string {
	return []string{
		"POST " + pathStart,
		"POST " + pathStop,
		"GET " + pathYashi,
		"POST " + pathYashi,
		"POST " + pathClick,
		"POST " + pathAbnormal,
	}
}

var _ module.Module = (*Module)(nil)

// handleYashiTime 直接写数组 data: 客户端对 data 做 ipairs, 不能塞对象;
// dataVer 因此放在应答封套上, 不污染数组。
func (m *Module) handleYashiTime(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	version, err := parseVersion(m.params(r, body))
	if err != nil {
		m.fail(w, r, err)
		return
	}
	items, err := m.service.YashiTime(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), version)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	m.resp.Business(w, r, map[string]any{
		"errcode": 0,
		"errmsg":  "",
		"data":    items,
		"dataVer": m.service.versions.Next(),
		"rand_t":  officialapi.RandT(),
	})
}

// endpoint 统一解密请求、合并参数并映射业务错误。
func (m *Module) endpoint(fn func(*http.Request, map[string]any) (map[string]any, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		body, err := m.decodeBody(r)
		if err != nil {
			m.fail(w, r, err)
			return
		}
		data, err := fn(r, m.params(r, body))
		if err != nil {
			m.fail(w, r, err)
			return
		}
		m.ok(w, r, data)
	}
}

// decodeBody 解出官方请求体 (FZJH03 解密 + 本地探针明文回退)。
func (m *Module) decodeBody(r *http.Request) (map[string]any, error) {
	plain, err := m.resp.Decode(r)
	if err != nil {
		return nil, fail(codeBusiness, "请求解析失败")
	}
	if len(bytes.TrimSpace(plain)) == 0 {
		return map[string]any{}, nil
	}
	decoder := json.NewDecoder(bytes.NewReader(plain))
	decoder.UseNumber()
	var body map[string]any
	if err := decoder.Decode(&body); err != nil {
		return nil, fail(codeBusiness, "请求 JSON 无效")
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
		data["dataVer"] = m.service.versions.Next()
	}
	m.resp.Business(w, r, map[string]any{
		"errcode": 0,
		"errmsg":  "",
		"data":    data,
		"rand_t":  officialapi.RandT(),
	})
}

// fail 把领域错误映射成官方 errcode; 未预期错误只记日志, 对外回 errcode 3。
func (m *Module) fail(w http.ResponseWriter, r *http.Request, err error) {
	if code, message, ok := faultInfo(err); ok {
		m.resp.Error(w, r, code, message)
		return
	}
	if errors.Is(err, roledata.ErrNotFound) {
		m.resp.Error(w, r, codeBusiness, "角色存档不存在")
		return
	}
	if errors.Is(err, ErrCorruptState) {
		m.resp.Error(w, r, codeBusiness, "挂机数据读取失败")
		return
	}
	if errors.Is(err, roledata.ErrUnsupportedShape) {
		m.resp.Error(w, r, codeBusiness, "存档格式不支持")
		return
	}
	m.log.Error("hanguptask request failed", "path", r.URL.Path, "err", fmt.Sprint(err))
	m.resp.Error(w, r, codeInternal, "服务器内部错误")
}
