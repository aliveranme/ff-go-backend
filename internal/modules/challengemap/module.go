package challengemap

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

// 官方路由 (routes.php:1609-1633)。
const (
	pathAnecdote       = "GET /api/v5/get_user_anecdote"
	pathEnter          = "POST /api/v5/challengemap_enter"
	pathConfirmConsume = "POST /api/v5/challengemap_confirm_consume"
	pathFinish         = "POST /api/v5/challengemap_finish"
	pathAward          = "POST /api/v5/challengemap_award"
	pathIsCustoms      = "POST /api/v5/challengemap_is_customs"
	pathReenter        = "GET /api/v5/reenter_challengemap"
	pathUnfinished     = "GET /api/v5/challengemap_unfinished"

	// pathAbortEntry 是 fz_api/challenge_map.py 的私服补丁入口, 官方
	// routes.php 没有该端点; 路径按单机 Python 的端点名注册。
	pathAbortEntry = "POST /api/v5/challengemap_abort_entry"
)

const (
	codeBusiness = 1
	codeInternal = 3
)

// Module 实现挑战副本域的官方 HTTP 契约。
type Module struct {
	service *Service
	resp    officialapi.Responder
	log     *slog.Logger
}

// New 构造挑战副本模块; proto 为空时只保留服务, 不挂路由。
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
func (m *Module) Name() string { return "challengemap" }

// Migrations 实现 module.Module: 状态在角色档 _challengemap / _anecdote, 无独立表。
func (m *Module) Migrations() fs.FS { return nil }

// Service 暴露领域服务, 供测试与组合根使用。
func (m *Module) Service() *Service { return m.service }

// Register 挂载 7 条官方路由 + 1 条私服补丁入口。
//
// 已由其它模块实现的同名端点不重复注册: challengemap_leave 在 dailymisc,
// challengemap_unfinished / challengemap_task_* 不在本切片范围。
func (m *Module) Register(mux *http.ServeMux) {
	if m == nil || m.service == nil || m.resp.Proto == nil || mux == nil {
		return
	}
	mux.HandleFunc(pathAnecdote, m.endpoint(func(r *http.Request, params map[string]any) (map[string]any, error) {
		return m.service.Anecdote(r.Context(), officialapi.AccountID(r), officialapi.UserID(r))
	}))
	mux.HandleFunc(pathEnter, m.endpoint(func(r *http.Request, params map[string]any) (map[string]any, error) {
		req, err := parseEnter(params)
		if err != nil {
			return nil, err
		}
		return m.service.Enter(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), req.MapID)
	}))
	mux.HandleFunc(pathConfirmConsume, m.endpoint(func(r *http.Request, params map[string]any) (map[string]any, error) {
		req, err := parseConfirm(params)
		if err != nil {
			return nil, err
		}
		return m.service.ConfirmConsume(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), req.MapID, req.Consume)
	}))
	mux.HandleFunc(pathFinish, m.endpoint(func(r *http.Request, params map[string]any) (map[string]any, error) {
		req, err := parseFinish(params)
		if err != nil {
			return nil, err
		}
		return m.service.Finish(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), req.MapID, req.FinishType)
	}))
	mux.HandleFunc(pathAward, m.endpoint(func(r *http.Request, params map[string]any) (map[string]any, error) {
		req, err := parseAward(params)
		if err != nil {
			return nil, err
		}
		return m.service.Award(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), req)
	}))
	mux.HandleFunc(pathIsCustoms, m.endpoint(func(r *http.Request, params map[string]any) (map[string]any, error) {
		mapID, err := parseCustoms(params)
		if err != nil {
			return nil, err
		}
		return m.service.IsCustoms(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), mapID)
	}))
	mux.HandleFunc(pathReenter, m.endpoint(func(r *http.Request, params map[string]any) (map[string]any, error) {
		return m.service.Reenter(r.Context(), officialapi.AccountID(r), officialapi.UserID(r))
	}))
	mux.HandleFunc(pathUnfinished, m.endpoint(func(r *http.Request, params map[string]any) (map[string]any, error) {
		return m.service.Unfinished(r.Context(), officialapi.AccountID(r), officialapi.UserID(r))
	}))

	// 私服补丁入口: 不计入 OfficialPatterns, 避免把官方路由表覆盖率算高。
	mux.HandleFunc(pathAbortEntry, m.endpoint(func(r *http.Request, params map[string]any) (map[string]any, error) {
		return m.service.AbortEntry(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), parseAbort(params))
	}))
}

// OfficialPatterns 告知 fallback 这些官方端点已实现。
func (m *Module) OfficialPatterns() []string {
	return []string{
		pathAnecdote,
		pathEnter,
		pathConfirmConsume,
		pathFinish,
		pathAward,
		pathIsCustoms,
		pathReenter,
		pathUnfinished,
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
		return nil, fail("请求解析失败")
	}
	if len(bytes.TrimSpace(plain)) == 0 {
		return map[string]any{}, nil
	}
	decoder := json.NewDecoder(bytes.NewReader(plain))
	decoder.UseNumber()
	var body map[string]any
	if err := decoder.Decode(&body); err != nil {
		return nil, fail("请求 JSON 无效")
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
	if message, ok := businessMessage(err); ok {
		m.resp.Error(w, r, codeBusiness, message)
		return
	}
	if errors.Is(err, roledata.ErrNotFound) {
		m.resp.Error(w, r, codeBusiness, "角色存档不存在")
		return
	}
	if errors.Is(err, ErrCorruptState) {
		m.resp.Error(w, r, codeBusiness, "副本状态读取失败")
		return
	}
	if errors.Is(err, roledata.ErrUnsupportedShape) {
		m.resp.Error(w, r, codeBusiness, "存档格式不支持")
		return
	}
	m.log.Error("challengemap request failed", "path", r.URL.Path, "err", fmt.Sprint(err))
	m.resp.Error(w, r, codeInternal, "服务器内部错误")
}
