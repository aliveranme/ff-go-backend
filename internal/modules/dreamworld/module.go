package dreamworld

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"strings"

	"aliveranme.io/ff-go-backend/internal/module"
	"aliveranme.io/ff-go-backend/internal/modules/economy"
	"aliveranme.io/ff-go-backend/internal/modules/roledata"
	"aliveranme.io/ff-go-backend/internal/officialapi"
	"aliveranme.io/ff-go-backend/internal/platform/dataver"
	"aliveranme.io/ff-go-backend/internal/platform/protocol"
)

// 官方路由 (routes.php:1345-1398)。get_fond_dream_role / settle_overdue_dream /
// settle_overdue_fond_dream 都读写本模块的 _dreamworld 状态, 因此统一在这里注册。
const (
	pathFondRole       = "GET /api/v5/get_fond_dream_role"
	pathSettleOverdue  = "POST /api/v5/settle_overdue_dream"
	pathSettleFondOver = "POST /api/v5/settle_overdue_fond_dream"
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
	pathDreamLog       = "POST /api/v5/dream_world_log"
	pathDreamReward    = "POST /api/v5/dream_world_reward"
	pathTestTreasure   = "POST /api/v5/test_dream_treasurebox"
)

// bodyArrayKey 保存顶层为 JSON 数组的请求体 (dream_world_log 官方形状)。
const bodyArrayKey = "_body"

// Option 调整模块行为; 组合根不传时与官方 dev 环境一致。
type Option func(*Module)

// WithProduction 复刻官方 routes.php 测试块门禁:
//
//	if (!is_production() || strpos($req->getHeaderLine('uuid'), "fzjhtest") !== false)
//
// 生产环境只有 uuid 含 "fzjhtest" 的测试账号能访问 test_dream_treasurebox。
func WithProduction(production bool) Option {
	return func(m *Module) { m.production = production }
}

// Module 实现梦境/南柯域的官方 HTTP 契约。
type Module struct {
	service    *Service
	resp       officialapi.Responder
	log        *slog.Logger
	production bool
}

// New 构造梦境模块; proto 为空时只保留服务, 不挂路由。
func New(roles *roledata.Service, eco *economy.Service, versions *dataver.Counter, proto *protocol.Store, log *slog.Logger, opts ...Option) (*Module, error) {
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
	module := &Module{
		service: service,
		resp:    officialapi.NewResponder(proto, log),
		log:     log,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(module)
		}
	}
	return module, nil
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
	mux.HandleFunc(pathFondRole, m.endpointRole(func(r *http.Request, _ map[string]any) (map[string]any, error) {
		return m.service.FondDreamRole(r.Context(), officialapi.AccountID(r), officialapi.UserID(r))
	}))
	mux.HandleFunc(pathSettleOverdue, m.endpoint(func(r *http.Request, params map[string]any) (map[string]any, error) {
		return m.service.SettleOverdueDream(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), params)
	}))
	mux.HandleFunc(pathSettleFondOver, m.endpoint(func(r *http.Request, params map[string]any) (map[string]any, error) {
		return m.service.SettleOverdueFondDream(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), params)
	}))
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
	mux.HandleFunc(pathDreamRole, m.endpointRole(func(r *http.Request, _ map[string]any) (map[string]any, error) {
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
	mux.HandleFunc(pathDreamLog, m.endpoint(func(r *http.Request, params map[string]any) (map[string]any, error) {
		return m.service.DreamLog(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), params)
	}))
	mux.HandleFunc(pathDreamReward, m.rewardEndpoint(func(r *http.Request, params map[string]any) (map[string]any, error) {
		return m.service.DreamReward(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), params)
	}))
	mux.HandleFunc(pathTestTreasure, m.testGuard(m.endpoint(func(r *http.Request, params map[string]any) (map[string]any, error) {
		return m.service.TestTreasureBox(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), params)
	})))
}

// rewardEndpoint 复刻 DreamController::dreamWorldReward 的官方应答形状:
// reward_data 在顶层 (不是 data.reward_data), 同时保留进程级 dataVer。
func (m *Module) rewardEndpoint(fn func(*http.Request, map[string]any) (map[string]any, error)) http.HandlerFunc {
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
		payload := map[string]any{
			"errcode": 0,
			"errmsg":  "",
			"rand_t":  officialapi.RandT(),
			"dataVer": m.service.versions.Next(),
		}
		if reward, exists := data["reward_data"]; exists {
			payload["reward_data"] = reward
		}
		m.resp.Business(w, r, payload)
	}
}

// testGuard 按官方测试块门禁保护调试端点。
func (m *Module) testGuard(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if m.production && !strings.Contains(r.Header.Get("uuid"), "fzjhtest") {
			http.NotFound(w, r)
			return
		}
		next(w, r)
	}
}

// OfficialPatterns 告知 fallback 这些官方端点已实现。
func (m *Module) OfficialPatterns() []string {
	return []string{
		pathFondRole,
		pathSettleOverdue,
		pathSettleFondOver,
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
		pathDreamLog,
		pathDreamReward,
		pathTestTreasure,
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

// endpointRole 用于 get_dream_role / get_fond_dream_role: 官方 data 就是
// 梦境人物整表, 客户端会把它原样保存并在下次上传/结算时回传; 若在这里
// 注入 dataVer 会被当成梦境人物字段，并让每次取档后的结算签名都变化。
// 这两个只读接口不注入 dataVer。
func (m *Module) endpointRole(fn func(*http.Request, map[string]any) (map[string]any, error)) http.HandlerFunc {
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
		if data == nil {
			data = map[string]any{}
		}
		m.resp.Business(w, r, map[string]any{
			"errcode": 0,
			"errmsg":  "",
			"data":    data,
			"rand_t":  officialapi.RandT(),
		})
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
	var decoded any
	if err := decoder.Decode(&decoded); err != nil {
		return nil, fail(codeBusiness, "请求 JSON 无效")
	}
	switch typed := decoded.(type) {
	case nil:
		return map[string]any{}, nil
	case map[string]any:
		return typed, nil
	case []any:
		// dream_world_log 的官方请求体就是奖励数组; 其它端点仍按对象处理。
		return map[string]any{bodyArrayKey: typed}, nil
	default:
		return nil, fail(codeBusiness, "请求 JSON 无效")
	}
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
