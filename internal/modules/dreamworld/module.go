package dreamworld

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"

	"aliveranme.io/ff-go-backend/internal/module"
	"aliveranme.io/ff-go-backend/internal/modules/economy"
	"aliveranme.io/ff-go-backend/internal/modules/roledata"
	"aliveranme.io/ff-go-backend/internal/officialapi"
	"aliveranme.io/ff-go-backend/internal/platform/dataver"
	"aliveranme.io/ff-go-backend/internal/platform/protocol"
)

// 官方路由 (routes.php:1345-1398)。get_fond_dream_role 由 miscsystems 负责,
// 本模块不重复注册。
const (
	pathDreamGoods     = "GET /api/v5/get_dream_goods"
	pathBuyGoods       = "POST /api/v5/buy_dream_goods"
	pathDreamFloor     = "POST /api/v5/dream_floor_complete"
	pathDreamComplete  = "POST /api/v5/dreamworld_complete"
	pathDreamRole      = "GET /api/v5/get_dream_role"
	pathUploadRole     = "POST /api/v5/upload_dream_role"
	pathUploadFondRole = "POST /api/v5/upload_fond_dream_role"
	pathEventRecord    = "GET /api/v5/get_event_record"
	pathUploadEvent    = "POST /api/v5/upload_event_record"
	pathFondFloor      = "POST /api/v5/fond_dream_floor_complete"
	pathFondComplete   = "POST /api/v5/fond_dreamworld_complete"
	pathFondReward     = "POST /api/v5/get_fond_dream_reward"
	pathWebReward      = "POST /api/v5/get_web_reward"
)

// Module 实现梦境/南柯域的官方 HTTP 契约。
type Module struct {
	service *Service
	resp    officialapi.Responder
	log     *slog.Logger
}

// New 构造梦境模块; proto 为空时只保留服务, 不挂路由。
func New(roles *roledata.Service, eco *economy.Service, versions *dataver.Counter, proto *protocol.Store, log *slog.Logger) (*Module, error) {
	if log == nil {
		log = slog.Default()
	}
	content, err := loadContent()
	if err != nil {
		return nil, err
	}
	service, err := NewService(roles, eco, versions, content, log)
	if err != nil {
		return nil, err
	}
	return &Module{
		service: service,
		resp:    officialapi.NewResponder(proto, log),
		log:     log,
	}, nil
}

// Name 实现 module.Module。
func (m *Module) Name() string { return "dreamworld" }

// Migrations 实现 module.Module: 状态在角色档 _dreamworld, 无独立表。
func (m *Module) Migrations() fs.FS { return nil }

// Service 暴露领域服务, 供测试与组合根使用。
func (m *Module) Service() *Service { return m.service }

// Register 挂载 13 条官方路由。
func (m *Module) Register(mux *http.ServeMux) {
	if m == nil || m.service == nil || m.resp.Proto == nil || mux == nil {
		return
	}
	mux.HandleFunc(pathDreamGoods, m.endpoint(func(r *http.Request, _ map[string]any) (map[string]any, error) {
		return m.service.DreamGoods(r.Context(), officialapi.AccountID(r), officialapi.UserID(r))
	}))
	mux.HandleFunc(pathBuyGoods, m.endpoint(func(r *http.Request, params map[string]any) (map[string]any, error) {
		return m.service.BuyDreamGoods(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), params)
	}))
	mux.HandleFunc(pathDreamFloor, m.endpoint(func(r *http.Request, params map[string]any) (map[string]any, error) {
		return m.service.FloorComplete(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), params)
	}))
	mux.HandleFunc(pathDreamComplete, m.endpoint(func(r *http.Request, params map[string]any) (map[string]any, error) {
		return m.service.Settlement(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), params)
	}))
	mux.HandleFunc(pathDreamRole, m.endpoint(func(r *http.Request, _ map[string]any) (map[string]any, error) {
		return m.service.DreamRole(r.Context(), officialapi.AccountID(r), officialapi.UserID(r))
	}))
	mux.HandleFunc(pathUploadRole, m.endpoint(func(r *http.Request, params map[string]any) (map[string]any, error) {
		return m.service.UploadDreamRole(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), params)
	}))
	mux.HandleFunc(pathUploadFondRole, m.endpoint(func(r *http.Request, params map[string]any) (map[string]any, error) {
		return m.service.UploadFondDreamRole(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), params)
	}))
	mux.HandleFunc(pathEventRecord, m.endpoint(func(r *http.Request, _ map[string]any) (map[string]any, error) {
		return m.service.Events(r.Context(), officialapi.AccountID(r), officialapi.UserID(r))
	}))
	mux.HandleFunc(pathUploadEvent, m.endpoint(func(r *http.Request, params map[string]any) (map[string]any, error) {
		return m.service.UploadEvents(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), params)
	}))
	mux.HandleFunc(pathFondFloor, m.endpoint(func(r *http.Request, params map[string]any) (map[string]any, error) {
		return m.service.FondFloorComplete(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), params)
	}))
	mux.HandleFunc(pathFondComplete, m.endpoint(func(r *http.Request, params map[string]any) (map[string]any, error) {
		return m.service.FondSettlement(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), params)
	}))
	mux.HandleFunc(pathFondReward, m.endpoint(func(r *http.Request, params map[string]any) (map[string]any, error) {
		return m.service.FondReward(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), params)
	}))
	mux.HandleFunc(pathWebReward, m.endpoint(func(r *http.Request, params map[string]any) (map[string]any, error) {
		return m.service.WebReward(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), params)
	}))
}

// OfficialPatterns 告知 fallback 这些官方端点已实现。
func (m *Module) OfficialPatterns() []string {
	return []string{
		pathDreamGoods,
		pathBuyGoods,
		pathDreamFloor,
		pathDreamComplete,
		pathDreamRole,
		pathUploadRole,
		pathUploadFondRole,
		pathEventRecord,
		pathUploadEvent,
		pathFondFloor,
		pathFondComplete,
		pathFondReward,
		pathWebReward,
	}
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

// fail 映射官方 errcode; 未预期错误只记日志, 对外回 errcode 3。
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
		m.resp.Error(w, r, codeBusiness, "梦境状态读取失败")
		return
	}
	if errors.Is(err, roledata.ErrUnsupportedShape) {
		m.resp.Error(w, r, codeBusiness, "存档格式不支持")
		return
	}
	m.log.Error("dreamworld request failed", "path", r.URL.Path, "err", fmt.Sprint(err))
	m.resp.Error(w, r, codeInternal, "服务器内部错误")
}
