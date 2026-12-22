package intelligence

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"aliveranme.io/ff-go-backend/internal/module"
	"aliveranme.io/ff-go-backend/internal/modules/roledata"
	"aliveranme.io/ff-go-backend/internal/modules/wallet"
	"aliveranme.io/ff-go-backend/internal/officialapi"
	"aliveranme.io/ff-go-backend/internal/platform/dataver"
	"aliveranme.io/ff-go-backend/internal/platform/protocol"
)

// 官方路由 (routes.php:1493-1501 与测试块 2118-2120)。
const (
	pathGetData       = "/api/v5/get_intelligence_data"
	pathUpload        = "/api/v5/upload_intelligence_data"
	pathBuy           = "/api/v5/buy_day_intelligence"
	pathTechniqueList = "/api/v5/get_technique_list"
	pathRead          = "/api/v5/read_intelligence"
	pathDeleteDay     = "/api/v5/delete_day_intelligence"
	pathDeleteBought  = "/api/v5/delete_bought_intelligence"
)

// Module 实现江湖情报系统的官方 HTTP 契约。
type Module struct {
	service    *Service
	resp       officialapi.Responder
	proto      *protocol.Store
	log        *slog.Logger
	production bool
}

// Option 调整模块行为。
type Option func(*options)

type options struct {
	production bool
	now        func() time.Time
}

// WithProduction 复现 routes.php 测试块的开关: 为 true 时只有 uuid 头包含
// "fzjhtest" 的请求能到达 delete_day/delete_bought_intelligence,
// 其它请求拿到与"官方生产没注册该路由"一样的 404。
func WithProduction(production bool) Option {
	return func(o *options) { o.production = production }
}

// WithClock 注入换日用的时钟 (默认 time.Now)。
func WithClock(now func() time.Time) Option {
	return func(o *options) {
		if now != nil {
			o.now = now
		}
	}
}

// New 构造模块; proto 为空时只保留服务, 不挂路由。
func New(roles *roledata.Service, ledger *wallet.Ledger, versions *dataver.Counter, proto *protocol.Store, log *slog.Logger, opts ...Option) (*Module, error) {
	if log == nil {
		log = slog.Default()
	}
	cfg := options{now: time.Now}
	for _, opt := range opts {
		opt(&cfg)
	}
	service, err := NewService(roles, ledger, versions)
	if err != nil {
		return nil, err
	}
	service.now = cfg.now
	return &Module{
		service:    service,
		resp:       officialapi.NewResponder(proto, log),
		proto:      proto,
		log:        log,
		production: cfg.production,
	}, nil
}

// Name 实现 module.Module。
func (m *Module) Name() string { return "intelligence" }

// Migrations 实现 module.Module: 状态在角色档 _intelligence, 无独立表。
func (m *Module) Migrations() fs.FS { return nil }

// Service 暴露领域服务, 供测试与组合根使用。
func (m *Module) Service() *Service { return m.service }

// Register 挂载 7 条官方路由; 两条 delete_* 是 routes.php 测试路由, 受 production 闸门保护。
func (m *Module) Register(mux *http.ServeMux) {
	if m == nil || m.service == nil || m.resp.Proto == nil || mux == nil {
		return
	}
	mux.HandleFunc("GET "+pathGetData, m.handleGetData)
	mux.HandleFunc("POST "+pathUpload, m.endpoint(func(r *http.Request, params map[string]any) (map[string]any, error) {
		req, err := parseUpload(params)
		if err != nil {
			return nil, err
		}
		return m.service.UploadIntelligenceData(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), req)
	}))
	mux.HandleFunc("GET "+pathBuy, m.endpoint(func(r *http.Request, _ map[string]any) (map[string]any, error) {
		return m.service.BuyDayIntelligence(r.Context(), officialapi.AccountID(r), officialapi.UserID(r))
	}))
	mux.HandleFunc("GET "+pathTechniqueList, m.endpoint(func(r *http.Request, _ map[string]any) (map[string]any, error) {
		return m.service.TechniqueList(r.Context(), officialapi.AccountID(r), officialapi.UserID(r))
	}))
	mux.HandleFunc("POST "+pathRead, m.endpoint(func(r *http.Request, params map[string]any) (map[string]any, error) {
		req, err := parseRead(params)
		if err != nil {
			return nil, err
		}
		return m.service.ReadIntelligence(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), req)
	}))
	mux.HandleFunc("GET "+pathDeleteDay, m.guard(m.endpoint(func(r *http.Request, _ map[string]any) (map[string]any, error) {
		return m.service.DeleteDayIntelligence(r.Context(), officialapi.AccountID(r), officialapi.UserID(r))
	})))
	mux.HandleFunc("POST "+pathDeleteBought, m.guard(m.endpoint(func(r *http.Request, params map[string]any) (map[string]any, error) {
		kind, err := parseDeleteBought(params)
		if err != nil {
			return nil, err
		}
		return m.service.DeleteBoughtIntelligence(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), kind)
	})))
}

// OfficialPatterns 告知 fallback 这些官方端点已实现。
func (m *Module) OfficialPatterns() []string {
	return []string{
		"GET " + pathGetData,
		"POST " + pathUpload,
		"GET " + pathBuy,
		"GET " + pathTechniqueList,
		"POST " + pathRead,
		"GET " + pathDeleteDay,
		"POST " + pathDeleteBought,
	}
}

var _ module.Module = (*Module)(nil)

// guard 复现 routes.php 测试块的守卫:
//
//	if (!is_production() || strpos($req->getHeaderLine('uuid'), "fzjhtest") !== false)
func (m *Module) guard(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if m.production && !strings.Contains(r.Header.Get("uuid"), "fzjhtest") {
			http.NotFound(w, r)
			return
		}
		next(w, r)
	}
}

// handleGetData 直接写三态应答: errcode 1/2 也带 data, 不能走通用 ok()。
func (m *Module) handleGetData(w http.ResponseWriter, r *http.Request) {
	if _, err := m.decodeBody(r); err != nil {
		m.fail(w, r, err)
		return
	}
	view, err := m.service.GetIntelligenceData(r.Context(), officialapi.AccountID(r), officialapi.UserID(r))
	if err != nil {
		m.fail(w, r, err)
		return
	}
	data := view.Data
	if data == nil {
		data = map[string]any{}
	}
	if _, exists := data["dataVer"]; !exists {
		data["dataVer"] = m.service.versions.Next()
	}
	m.resp.Business(w, r, map[string]any{
		"errcode": view.Code,
		"errmsg":  "",
		"data":    data,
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
		m.resp.Error(w, r, codeBusiness, "情报数据读取失败")
		return
	}
	if errors.Is(err, roledata.ErrUnsupportedShape) {
		m.resp.Error(w, r, codeBusiness, "存档格式不支持")
		return
	}
	m.log.Error("intelligence request failed", "path", r.URL.Path, "err", fmt.Sprint(err))
	m.resp.Error(w, r, codeInternal, "服务器内部错误")
}
