package fight

import (
	"errors"
	"io/fs"
	"log/slog"
	"net/http"

	"aliveranme.io/ff-go-backend/internal/module"
	"aliveranme.io/ff-go-backend/internal/modules/fight/feed"
	"aliveranme.io/ff-go-backend/internal/modules/roledata"
	"aliveranme.io/ff-go-backend/internal/modules/wallet"
	"aliveranme.io/ff-go-backend/internal/officialapi"
	"aliveranme.io/ff-go-backend/internal/platform/dataver"
	"aliveranme.io/ff-go-backend/internal/platform/protocol"
)

// 官方路由 (routes.php:806-834, FightController 旧版) 与客户端
// HttpManager.lua:584-649 的旧方法。同时注册 /fight 与官方
// /fight/{type}; 后者从路径取出 type 写入参数。
const (
	pathMessages   = "GET /api/v5/get_fight_msg"
	pathTimes      = "GET /api/v5/get_fight_times"
	pathJoin       = "POST /api/v5/join_fight"
	pathFight      = "POST /api/v5/fight"
	pathFightTyped = "POST /api/v5/fight/{type}"
	pathReport     = "POST /api/v5/report_fight_result"
)

var officialPatterns = []string{
	pathMessages,
	pathTimes,
	pathJoin,
	pathFight,
	pathFightTyped,
	pathReport,
}

// Module 实现旧版论剑/比武 (FightController) 的官方 HTTP 契约。
type Module struct {
	service  *Service
	resp     officialapi.Responder
	proto    *protocol.Store
	log      *slog.Logger
	versions *dataver.Counter
}

// New 构造比武模块; proto 为空时只保留服务, 不挂路由。
func New(
	roles *roledata.Service,
	ledger *wallet.Ledger,
	versions *dataver.Counter,
	proto *protocol.Store,
	log *slog.Logger,
	opts ...Option,
) (*Module, error) {
	if log == nil {
		log = slog.Default()
	}
	service, err := NewService(roles, ledger, versions, log, opts...)
	if err != nil {
		return nil, err
	}
	return &Module{
		service:  service,
		resp:     officialapi.NewResponder(proto, log),
		proto:    proto,
		log:      log,
		versions: service.versions,
	}, nil
}

// Name 实现 module.Module。
func (m *Module) Name() string { return "fight" }

// Migrations returns the local history schema shared with biwu.
func (m *Module) Migrations() fs.FS { return feed.Migrations() }

// Service 暴露领域服务。
func (m *Module) Service() *Service { return m.service }

// Register 挂载 5 条旧版比武接口。
func (m *Module) Register(mux *http.ServeMux) {
	if m == nil || m.proto == nil || m.service == nil || mux == nil {
		return
	}
	mux.HandleFunc(pathMessages, m.endpoint(func(r *http.Request, _ map[string]any) (any, error) {
		return m.service.Messages(r.Context(), officialapi.AccountID(r), officialapi.UserID(r))
	}, true))
	mux.HandleFunc(pathTimes, m.endpoint(func(r *http.Request, _ map[string]any) (any, error) {
		return m.service.Times(r.Context(), officialapi.AccountID(r), officialapi.UserID(r))
	}, true))
	mux.HandleFunc(pathJoin, m.endpoint(func(r *http.Request, _ map[string]any) (any, error) {
		return m.service.Join(r.Context(), officialapi.AccountID(r), officialapi.UserID(r))
	}, true))
	fight := m.endpoint(func(r *http.Request, p map[string]any) (any, error) {
		return m.service.Fight(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), intParam(p, "type"), p)
	}, true)
	mux.HandleFunc(pathFight, fight)
	mux.HandleFunc(pathFightTyped, fight)
	mux.HandleFunc(pathReport, m.endpoint(func(r *http.Request, p map[string]any) (any, error) {
		return m.service.Report(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), p)
	}, true))
}

// OfficialPatterns 告知 fallback 这些端点已实现。
func (m *Module) OfficialPatterns() []string {
	out := make([]string, len(officialPatterns))
	copy(out, officialPatterns)
	return out
}

var _ module.Module = (*Module)(nil)

// endpoint 统一解密请求、合并参数并映射业务错误。
func (m *Module) endpoint(fn func(*http.Request, map[string]any) (any, error), addVer bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		plain, err := m.resp.Decode(r)
		if err != nil {
			m.fail(w, r, failf(codeInvalidParam, ErrInvalidRequest, "请求解析失败"))
			return
		}
		params, err := decodeParams(plain)
		if err != nil {
			m.fail(w, r, failf(codeInvalidParam, ErrInvalidRequest, "请求 JSON 无效"))
			return
		}
		for key, values := range r.URL.Query() {
			if len(values) > 0 {
				if _, exists := params[key]; !exists {
					params[key] = values[0]
				}
			}
		}
		if value := r.PathValue("type"); value != "" {
			params["type"] = value
		}
		data, err := fn(r, params)
		if err != nil {
			m.fail(w, r, err)
			return
		}
		m.ok(w, r, data, addVer)
	}
}

func (m *Module) ok(w http.ResponseWriter, r *http.Request, data any, addVer bool) {
	if data == nil {
		data = map[string]any{}
	}
	if addVer {
		if object, ok := data.(map[string]any); ok {
			object["dataVer"] = m.versions.Next()
		}
	}
	m.resp.Business(w, r, map[string]any{
		"errcode": 0,
		"errmsg":  "",
		"data":    data,
		"rand_t":  officialapi.RandT(),
	})
}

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
		m.resp.Error(w, r, codeBusiness, "比武状态读取或迁移失败")
		return
	}
	code, message := faultCode(err)
	if code == codeInternal && !isFault(err) {
		m.log.Error("fight request failed", "path", r.URL.Path, "err", err)
		message = "服务器内部错误"
	}
	if data := faultData(err); data != nil {
		m.resp.Business(w, r, map[string]any{
			"errcode": code,
			"errmsg":  message,
			"data":    data,
			"rand_t":  officialapi.RandT(),
		})
		return
	}
	m.resp.Error(w, r, code, message)
}
