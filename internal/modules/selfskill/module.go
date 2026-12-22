package selfskill

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"net/http"
	"strings"

	"aliveranme.io/ff-go-backend/internal/module"
	"aliveranme.io/ff-go-backend/internal/modules/roledata"
	"aliveranme.io/ff-go-backend/internal/modules/wallet"
	"aliveranme.io/ff-go-backend/internal/officialapi"
	"aliveranme.io/ff-go-backend/internal/platform/dataver"
	"aliveranme.io/ff-go-backend/internal/platform/protocol"
)

// 官方路由 (routes.php 1415-1447 / docs/compat/official-routes.json)。
const (
	pathBooks      = "GET /api/v5/get_books"
	pathCreateZhao = "POST /api/v5/create_zhao"
	pathComplete   = "POST /api/v5/complete_book"
	pathLearn      = "POST /api/v5/learn_book"
	pathDelete     = "POST /api/v5/delete_book"

	pathColors           = "GET /api/v5/get_zhaoColors"
	pathUnlockColor      = "POST /api/v5/unlock_zhaoColor"
	pathDscs             = "POST /api/v5/get_zhaoDscs"
	pathUnlockSeries     = "POST /api/v5/unlock_zhaoDsc_xiLie"
	pathAffixs           = "GET /api/v5/get_skillName_affixs"
	pathUnlockAffix      = "POST /api/v5/unlock_skillName_affixs"
	pathRate             = "POST /api/v5/get_successRate"
	pathSetAttr          = "POST /api/v5/set_zhao_attr"
	pathTestAddZhaoTrait = "POST /api/v5/test_add_zhaoTrait"
)

// Module 实现自创武学的 13 条官方 HTTP 契约。
type Module struct {
	service  *Service
	resp     officialapi.Responder
	proto    *protocol.Store
	versions *dataver.Counter
	log      *slog.Logger
}

// New 构造自创武学模块; proto 为空时只保留服务, 不挂路由。
func New(roles *roledata.Service, ledger *wallet.Ledger, versions *dataver.Counter, proto *protocol.Store, log *slog.Logger, opts ...Option) (*Module, error) {
	if log == nil {
		log = slog.Default()
	}
	service, err := NewService(roles, ledger, log, opts...)
	if err != nil {
		return nil, err
	}
	if versions == nil {
		versions = dataver.New(0)
	}
	return &Module{
		service:  service,
		resp:     officialapi.NewResponder(proto, log),
		proto:    proto,
		versions: versions,
		log:      log,
	}, nil
}

// Name 实现 module.Module。
func (m *Module) Name() string { return "selfskill" }

// Migrations 实现 module.Module: 状态在角色档 _selfskill, 无独立表。
func (m *Module) Migrations() fs.FS { return nil }

// Service 暴露领域服务, 供测试与组合根使用。
func (m *Module) Service() *Service { return m.service }

// Register 挂载 13 条官方自创武学接口。
func (m *Module) Register(mux *http.ServeMux) {
	if m == nil || m.proto == nil || m.service == nil || mux == nil {
		return
	}
	mux.HandleFunc(pathBooks, m.endpoint(func(r *http.Request, _ map[string]any) (map[string]any, error) {
		return m.service.Books(r.Context(), officialapi.AccountID(r), officialapi.UserID(r))
	}))
	mux.HandleFunc(pathCreateZhao, m.endpoint(func(r *http.Request, p map[string]any) (map[string]any, error) {
		return m.service.CreateZhao(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), p)
	}))
	mux.HandleFunc(pathComplete, m.endpoint(func(r *http.Request, p map[string]any) (map[string]any, error) {
		return m.service.CompleteBook(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), p)
	}))
	mux.HandleFunc(pathLearn, m.endpoint(func(r *http.Request, p map[string]any) (map[string]any, error) {
		return m.service.LearnBook(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), p)
	}))
	mux.HandleFunc(pathDelete, m.endpoint(func(r *http.Request, p map[string]any) (map[string]any, error) {
		return m.service.DeleteBook(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), p)
	}))
	mux.HandleFunc(pathColors, m.endpoint(func(r *http.Request, _ map[string]any) (map[string]any, error) {
		return m.service.ZhaoColors(r.Context(), officialapi.AccountID(r), officialapi.UserID(r))
	}))
	mux.HandleFunc(pathUnlockColor, m.endpoint(func(r *http.Request, p map[string]any) (map[string]any, error) {
		return m.service.UnlockZhaoColor(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), p)
	}))
	mux.HandleFunc(pathDscs, m.endpoint(func(r *http.Request, p map[string]any) (map[string]any, error) {
		return m.service.ZhaoDscs(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), p)
	}))
	mux.HandleFunc(pathUnlockSeries, m.endpoint(func(r *http.Request, p map[string]any) (map[string]any, error) {
		return m.service.UnlockZhaoSeries(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), p)
	}))
	mux.HandleFunc(pathAffixs, m.endpoint(func(r *http.Request, _ map[string]any) (map[string]any, error) {
		return m.service.SkillNameAffixs(r.Context(), officialapi.AccountID(r), officialapi.UserID(r))
	}))
	mux.HandleFunc(pathUnlockAffix, m.endpoint(func(r *http.Request, p map[string]any) (map[string]any, error) {
		return m.service.UnlockSkillNameAffix(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), p)
	}))
	mux.HandleFunc(pathRate, m.endpoint(func(r *http.Request, p map[string]any) (map[string]any, error) {
		return m.service.SuccessRate(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), p)
	}))
	mux.HandleFunc(pathSetAttr, m.endpoint(func(r *http.Request, p map[string]any) (map[string]any, error) {
		return m.service.SetZhaoAttr(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), p)
	}))
	mux.HandleFunc(pathTestAddZhaoTrait, func(w http.ResponseWriter, r *http.Request) {
		if m.service.production && !strings.Contains(r.Header.Get("uuid"), "fzjhtest") {
			http.NotFound(w, r)
			return
		}
		m.endpoint(func(r *http.Request, p map[string]any) (map[string]any, error) {
			return m.service.TestAddZhaoTrait(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), p)
		})(w, r)
	})
}

// OfficialPatterns 告知 fallback 这些端点已实现。
func (m *Module) OfficialPatterns() []string {
	return []string{
		pathBooks,
		pathCreateZhao,
		pathComplete,
		pathLearn,
		pathDelete,
		pathColors,
		pathUnlockColor,
		pathDscs,
		pathUnlockSeries,
		pathAffixs,
		pathUnlockAffix,
		pathRate,
		pathSetAttr,
		pathTestAddZhaoTrait,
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

// params 合并 query 与 body (body 优先)。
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

// ok 写出成功应答; 缺少 dataVer 时补进程级单调版本号。
func (m *Module) ok(w http.ResponseWriter, r *http.Request, data map[string]any) {
	if data == nil {
		data = map[string]any{}
	}
	if _, exists := data["dataVer"]; !exists {
		data["dataVer"] = m.versions.Next()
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
		m.resp.Error(w, r, 1, "角色存档不存在")
		return
	}
	if errors.Is(err, roledata.ErrUnsupportedShape) {
		m.resp.Error(w, r, 1, "存档格式不支持")
		return
	}
	if errors.Is(err, ErrCorruptState) {
		m.resp.Error(w, r, 1, "自创武学状态读取失败")
		return
	}
	var target *fault
	if errors.As(err, &target) {
		if target.Data != nil {
			m.resp.Business(w, r, map[string]any{
				"errcode": target.Code,
				"errmsg":  target.Msg,
				"data":    target.Data,
				"rand_t":  officialapi.RandT(),
			})
			return
		}
		m.resp.Error(w, r, target.Code, target.Msg)
		return
	}
	m.log.Error("selfskill request failed", "path", r.URL.Path, "err", err)
	m.resp.Error(w, r, 3, "服务器内部错误")
}
