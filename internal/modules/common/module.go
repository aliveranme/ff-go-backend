package common

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"sync/atomic"

	"aliveranme.io/ff-go-backend/internal/module"
	"aliveranme.io/ff-go-backend/internal/modules/roledata"
	"aliveranme.io/ff-go-backend/internal/modules/wallet"
	"aliveranme.io/ff-go-backend/internal/officialapi"
	"aliveranme.io/ff-go-backend/internal/platform/dataver"
	"aliveranme.io/ff-go-backend/internal/platform/protocol"
)

// 官方路由 (routes.php / service_routes.php / cron_routes.php)。
const (
	pathBuyLuckBoxGood = "POST /api/v5/buy_luck_box_good"
	pathDealReward     = "POST /api/v5/deal_reward"
	pathConfigFuben    = "POST /api/v5/get_config_fuben"
	pathGetLuckBoxGood = "POST /api/v5/get_luck_box_good"
	pathSpendInfo      = "GET /api/v5/get_spend_info/{action}"
	pathRedisCache     = "GET /api/service/redis_mysql_cache"
	pathUpdatePlan     = "POST /api/process/updatePlanUserData"
)

const maxInternalBody = 1 << 20

// Module 实现 CommonController 这批接口的 HTTP 契约。
type Module struct {
	service  *Service
	resp     officialapi.Responder
	proto    *protocol.Store
	log      *slog.Logger
	internal atomic.Bool
}

// Option 调整模块行为。
type Option func(*options)

type options struct {
	internal bool
}

// WithInternalRoutes 打开两条内部维护路由。默认关闭: 生产组合根不要调用它,
// 关闭时两个路径返回与未注册路由相同的明文 404。
func WithInternalRoutes(enabled bool) Option {
	return func(o *options) { o.internal = enabled }
}

// New 构造模块; proto 为空时只保留服务, 不挂路由。
func New(roles *roledata.Service, versions *dataver.Counter, ledger *wallet.Ledger, proto *protocol.Store, log *slog.Logger, opts ...Option) (*Module, error) {
	if log == nil {
		log = slog.Default()
	}
	content, err := loadContent()
	if err != nil {
		return nil, err
	}
	service, err := NewService(roles, versions, ledger, content, log)
	if err != nil {
		return nil, err
	}
	cfg := options{internal: envInternalEnabled()}
	for _, opt := range opts {
		opt(&cfg)
	}
	m := &Module{
		service: service,
		resp:    officialapi.NewResponder(proto, log),
		proto:   proto,
		log:     log,
	}
	m.internal.Store(cfg.internal)
	return m, nil
}

// envInternalEnabled 只认显式本地/测试开关; 未设置时保持关闭。
func envInternalEnabled() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("FF_COMMON_INTERNAL"))) {
	case "1", "true", "yes", "on", "test":
		return true
	}
	return false
}

// EnableInternal 在构造后切换内部路由 (测试与本地运维使用)。
func (m *Module) EnableInternal(enabled bool) {
	if m != nil {
		m.internal.Store(enabled)
	}
}

// Name 实现 module.Module。
func (m *Module) Name() string { return "common" }

// Migrations 实现 module.Module: 状态在角色档 _common, 无独立表。
func (m *Module) Migrations() fs.FS { return nil }

// Service 暴露领域服务。
func (m *Module) Service() *Service { return m.service }

// Register 挂载 7 条官方路由; 协议未配置时不暴露接口。
func (m *Module) Register(mux *http.ServeMux) {
	if m == nil || m.service == nil || m.resp.Proto == nil || mux == nil {
		return
	}
	mux.HandleFunc(pathBuyLuckBoxGood, m.endpoint(func(r *http.Request, params map[string]any) (map[string]any, error) {
		return m.service.BuyLuckBox(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), params)
	}))
	mux.HandleFunc(pathDealReward, m.endpoint(func(r *http.Request, params map[string]any) (map[string]any, error) {
		return m.service.DealReward(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), params)
	}))
	mux.HandleFunc(pathConfigFuben, m.endpoint(func(r *http.Request, params map[string]any) (map[string]any, error) {
		return m.service.ConfigFuben(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), params)
	}))
	mux.HandleFunc(pathGetLuckBoxGood, m.endpoint(func(r *http.Request, params map[string]any) (map[string]any, error) {
		return m.service.GetLuckBox(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), params)
	}))
	mux.HandleFunc(pathSpendInfo, m.endpoint(func(r *http.Request, params map[string]any) (map[string]any, error) {
		action := strings.TrimSpace(r.PathValue("action"))
		if action == "" {
			action = textParam(params, "action", "actionId", "action_id")
		}
		return m.service.SpendInfo(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), action)
	}))
	mux.HandleFunc(pathRedisCache, m.internalOnly(m.handleRedisCache))
	mux.HandleFunc(pathUpdatePlan, m.internalOnly(m.handleUpdatePlan))
}

// OfficialPatterns 告知 fallback 这些官方端点已实现。
func (m *Module) OfficialPatterns() []string {
	return []string{
		pathBuyLuckBoxGood,
		pathDealReward,
		pathConfigFuben,
		pathGetLuckBoxGood,
		pathSpendInfo,
		pathRedisCache,
		pathUpdatePlan,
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

// internalOnly 是两条内部路由的统一门: 默认 (以及生产配置未显式打开时)
// 返回明文 404, 且不读取任何客户端身份头。
func (m *Module) internalOnly(fn http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if m == nil || !m.internal.Load() {
			http.NotFound(w, r)
			return
		}
		fn(w, r)
	}
}

// handleRedisCache 是官方 redisMysqlCache 的只读占位: 本服务没有需要
// 异步回刷的 Redis 账, 因此绝不执行 flush/删除, 只应答维护探针。
func (m *Module) handleRedisCache(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodPost {
		http.NotFound(w, r)
		return
	}
	m.log.Debug("common: redis_mysql_cache probe", "mode", "readonly")
	m.writePlain(w, http.StatusOK, map[string]any{
		"errcode": 0,
		"errmsg":  "",
		"data": map[string]any{
			"mode":    "readonly",
			"flushed": false,
			"tasks":   int64(0),
		},
	})
}

// handleUpdatePlan 接收官方 cron 的明文 JSON, 不走客户端加密与身份头。
func (m *Module) handleUpdatePlan(w http.ResponseWriter, r *http.Request) {
	params, err := decodePlainBody(r)
	if err != nil {
		m.writePlain(w, http.StatusOK, map[string]any{"errcode": codeBusiness, "errmsg": "invalid param"})
		return
	}
	userID, ok := positiveParam(params, "userid", "userId", "uid")
	if !ok {
		m.writePlain(w, http.StatusOK, map[string]any{"errcode": codeBusiness, "errmsg": "invalid param"})
		return
	}
	accountID := textParam(params, "uuid", "account_id", "accountId")
	if accountID == "" {
		accountID = fmt.Sprintf("%d", userID)
	}
	data, err := m.service.UpdatePlanUserData(r.Context(), accountID, userID, params)
	if err != nil && errors.Is(err, roledata.ErrNotFound) {
		// 官方体只带 cid; 部署把账号存在 cid 下时再按 cid 找一次。
		if cid := textParam(params, "cid"); cid != "" && cid != accountID {
			data, err = m.service.UpdatePlanUserData(r.Context(), cid, userID, params)
		}
	}
	if err != nil {
		code, message, ok := faultInfo(err)
		if !ok {
			m.log.Error("common: internal update failed", "err", boundedMessage(err))
			code, message = codeInternal, "服务器内部错误"
		}
		m.writePlain(w, http.StatusOK, map[string]any{"errcode": code, "errmsg": message})
		return
	}
	if data == nil {
		data = map[string]any{}
	}
	m.writePlain(w, http.StatusOK, map[string]any{"errcode": 0, "errmsg": "", "data": data})
}

// decodePlainBody 读明文 JSON; 内部路由不假设客户端加密格式。
func decodePlainBody(r *http.Request) (map[string]any, error) {
	if r == nil || r.Body == nil {
		return map[string]any{}, nil
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, maxInternalBody))
	if err != nil {
		return nil, err
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		return map[string]any{}, nil
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var body map[string]any
	if err := decoder.Decode(&body); err != nil {
		return nil, err
	}
	if body == nil {
		body = map[string]any{}
	}
	return body, nil
}

// writePlain 写明文 JSON 应答 (内部路由与官方 admin/cron 口径一致)。
func (m *Module) writePlain(w http.ResponseWriter, status int, payload any) {
	raw, err := json.Marshal(payload)
	if err != nil {
		m.log.Error("common: encoding internal response", "err", boundedMessage(err))
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if _, err := w.Write(raw); err != nil {
		m.log.Debug("common: writing internal response", "err", boundedMessage(err))
	}
}

// decodeBody 解出官方请求体 (FZJH 解密 + 本地探针明文回退)。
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

// params 合并 query 与 body; 路径参数由 handler 单独读取。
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

// fail 映射官方 errcode; 未预期错误只记有界日志。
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
		m.resp.Error(w, r, codeBusiness, "数据状态读取失败")
		return
	}
	if errors.Is(err, roledata.ErrUnsupportedShape) {
		m.resp.Error(w, r, codeBusiness, "存档格式不支持")
		return
	}
	m.log.Error("common request failed", "path", r.URL.Path, "err", boundedMessage(err))
	m.resp.Error(w, r, codeInternal, "服务器内部错误")
}
