package zhenpinge

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"net/http"

	"aliveranme.io/ff-go-backend/internal/module"
	"aliveranme.io/ff-go-backend/internal/modules/roledata"
	"aliveranme.io/ff-go-backend/internal/officialapi"
	"aliveranme.io/ff-go-backend/internal/platform/dataver"
	"aliveranme.io/ff-go-backend/internal/platform/protocol"
)

// 官方路由 (docs/compat/official-routes.json / routes.php:206-209)。
const (
	pathList     = "GET /api/v5/get_zhenpinge_lottery_list/{activity_id}"
	pathDraw     = "POST /api/v5/do_zhenpinge_lottery"
	pathExchange = "POST /api/v5/exchange_zhenpinge_goods"
)

// Module 实现江湖珍品阁的官方 HTTP 契约。
type Module struct {
	service *Service
	resp    officialapi.Responder
	proto   *protocol.Store
	log     *slog.Logger
}

// New 构造珍品阁模块; proto 为空时只保留服务, 不挂路由。
func New(roles *roledata.Service, versions *dataver.Counter, proto *protocol.Store, log *slog.Logger) (*Module, error) {
	if log == nil {
		log = slog.Default()
	}
	service, err := NewService(roles, versions, log)
	if err != nil {
		return nil, err
	}
	return &Module{
		service: service,
		resp:    officialapi.NewResponder(proto, log),
		proto:   proto,
		log:     log,
	}, nil
}

// Name 实现 module.Module。
func (m *Module) Name() string { return "zhenpinge" }

// Migrations 实现 module.Module: 状态在角色档 _zhenpinge, 无独立表。
func (m *Module) Migrations() fs.FS { return nil }

// Service 暴露领域服务, 供测试与组合根使用。
func (m *Module) Service() *Service { return m.service }

// Register 挂载 3 条官方珍品阁接口。
func (m *Module) Register(mux *http.ServeMux) {
	if m == nil || m.proto == nil || m.service == nil || mux == nil {
		return
	}
	mux.HandleFunc(pathList, m.endpoint(func(r *http.Request, p map[string]any) (map[string]any, error) {
		return m.service.List(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), p)
	}))
	mux.HandleFunc(pathDraw, m.endpoint(func(r *http.Request, p map[string]any) (map[string]any, error) {
		return m.service.Draw(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), p)
	}))
	mux.HandleFunc(pathExchange, m.endpoint(func(r *http.Request, p map[string]any) (map[string]any, error) {
		return m.service.Exchange(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), p)
	}))
}

// OfficialPatterns 告知 fallback 这些端点已实现。
func (m *Module) OfficialPatterns() []string {
	return []string{pathList, pathDraw, pathExchange}
}

var _ module.Module = (*Module)(nil)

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
		return nil, failf(codeBusiness, ErrInvalidRequest, "请求解析失败")
	}
	if len(bytes.TrimSpace(plain)) == 0 {
		return map[string]any{}, nil
	}
	decoder := json.NewDecoder(bytes.NewReader(plain))
	decoder.UseNumber()
	var body map[string]any
	if err := decoder.Decode(&body); err != nil {
		return nil, failf(codeBusiness, ErrInvalidRequest, "请求 JSON 无效")
	}
	if body == nil {
		body = map[string]any{}
	}
	return body, nil
}

// params 合并 query、body 与路径参数 (路径参数优先级最高)。
func (m *Module) params(r *http.Request, body map[string]any) map[string]any {
	out := make(map[string]any, len(body)+6)
	for key, values := range r.URL.Query() {
		if len(values) > 0 {
			out[key] = values[0]
		}
	}
	for key, value := range body {
		out[key] = value
	}
	for _, key := range []string{"activity_id", "activityId", "times", "id", "num"} {
		if value := r.PathValue(key); value != "" {
			out[key] = value
		}
	}
	return out
}

// ok 写出成功应答; 缺少 dataVer 时补进程级单调版本号 (列表接口也带)。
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
	if errors.Is(err, roledata.ErrNotFound) {
		m.resp.Error(w, r, codeBusiness, "角色存档不存在")
		return
	}
	if errors.Is(err, roledata.ErrUnsupportedShape) {
		m.resp.Error(w, r, codeBusiness, "存档格式不支持")
		return
	}
	if errors.Is(err, ErrCorruptState) {
		m.resp.Error(w, r, codeBusiness, "活动状态读取或迁移失败")
		return
	}
	code, message := faultCode(err)
	if code == codeInternal && !isFault(err) {
		m.log.Error("zhenpinge request failed", "path", r.URL.Path, "err", err)
		message = "服务器内部错误"
	}
	m.resp.Error(w, r, code, message)
}

func isFault(err error) bool {
	var target *fault
	return errors.As(err, &target)
}
