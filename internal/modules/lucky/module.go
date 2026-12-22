package lucky

import (
	"encoding/json"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"strconv"
	"strings"

	"aliveranme.io/ff-go-backend/internal/modules/economy"
	"aliveranme.io/ff-go-backend/internal/modules/roledata"
	"aliveranme.io/ff-go-backend/internal/officialapi"
	"aliveranme.io/ff-go-backend/internal/platform/dataver"
	"aliveranme.io/ff-go-backend/internal/platform/protocol"
)

// Module 实现 LuckyDrawController 的礼盒子集。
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
}

// WithProduction 注入官方 is_production() 标志: 为 true 时 del_money_ceiling
// 只对 uuid 头包含 "fzjhtest" 的请求开放, 其余按未注册路由 404。
func WithProduction(production bool) Option {
	return func(o *options) {
		o.production = production
	}
}

// productionDefault 在组合根未注入开关时退回环境变量, 避免测试后门在生产环境裸奔。
func productionDefault() bool { return os.Getenv("FF_ENV") == "prod" }

// New 构造好运来模块; proto 为空时只保留服务, 不挂路由。
func New(
	roles *roledata.Service,
	economySvc *economy.Service,
	counter *dataver.Counter,
	proto *protocol.Store,
	log *slog.Logger,
	opts ...Option,
) *Module {
	if log == nil {
		log = slog.Default()
	}
	service, err := NewService(roles, economySvc, counter)
	if err != nil {
		panic("lucky: " + err.Error())
	}
	cfg := options{production: productionDefault()}
	for _, opt := range opts {
		opt(&cfg)
	}
	return &Module{
		service:    service,
		resp:       officialapi.NewResponder(proto, log),
		proto:      proto,
		log:        log,
		production: cfg.production,
	}
}

// Name 实现 module.Module。
func (m *Module) Name() string { return "lucky" }

// Migrations 实现 module.Module: 状态在角色档内, 无独立表。
func (m *Module) Migrations() fs.FS { return nil }

// Service 暴露领域服务供组合根与测试使用。
func (m *Module) Service() *Service { return m.service }

type endpoint struct {
	pattern string
	handler http.HandlerFunc
}

// endpoints 逐条照抄官方路由表的方法与路径。
func (m *Module) endpoints() []endpoint {
	return []endpoint{
		{"POST /api/v5/buy_luckybox", m.handleBuyLuckyBox},
		{"POST /api/v5/del_money_ceiling", m.handleDelMoneyCeiling},
		{"GET /api/v5/get_lucky_point", m.handleLuckyPoint},
	}
}

// Register 注册官方路由; 协议未配置时不暴露接口 (不伪造成功)。
func (m *Module) Register(mux *http.ServeMux) {
	if m.proto == nil || m.service == nil {
		return
	}
	for _, ep := range m.endpoints() {
		mux.HandleFunc(ep.pattern, ep.handler)
	}
}

// OfficialPatterns 告知 fallback 这些端点已由本模块实现。
func (m *Module) OfficialPatterns() []string {
	eps := m.endpoints()
	out := make([]string, 0, len(eps))
	for _, ep := range eps {
		out = append(out, ep.pattern)
	}
	return out
}

// call 是一次官方请求的入参视图 (正文 + query + path)。
type call struct {
	account string
	userID  int64
	params  map[string]any
	request *http.Request
}

func (m *Module) newCall(r *http.Request) (*call, error) {
	userID := officialapi.UserID(r)
	if userID <= 0 {
		return nil, fail("缺少角色标识")
	}
	params := map[string]any{}
	if body, err := m.resp.Decode(r); err == nil && len(body) > 0 {
		var decoded map[string]any
		if json.Unmarshal(body, &decoded) == nil {
			for key, value := range decoded {
				params[key] = value
			}
		}
	}
	for key, values := range r.URL.Query() {
		if len(values) > 0 {
			if _, exists := params[key]; !exists {
				params[key] = values[0]
			}
		}
	}
	return &call{
		account: officialapi.AccountID(r),
		userID:  userID,
		params:  params,
		request: r,
	}, nil
}

// integer 读整数参数: 正文/query 优先, 其次 URL 尾段。
func (c *call) integer(name string, fallback int64) int64 {
	if value, ok := c.params[name]; ok {
		if parsed, ok := toInt64(value); ok {
			return parsed
		}
	}
	if value := c.request.PathValue(name); value != "" {
		if parsed, err := strconv.ParseInt(value, 10, 64); err == nil {
			return parsed
		}
	}
	return fallback
}

// text 读字符串参数: 正文/query 优先, 其次 URL 尾段。
func (c *call) text(name, fallback string) string {
	if value, ok := c.params[name]; ok {
		switch typed := value.(type) {
		case string:
			if typed != "" {
				return typed
			}
		case json.Number:
			return typed.String()
		case float64:
			return strconv.FormatInt(int64(typed), 10)
		}
	}
	if value := c.request.PathValue(name); value != "" {
		return value
	}
	return fallback
}

// stringParam 判断参数是否存在并取字符串值 (官方 isset($body[...]))。
func (c *call) stringParam(name string) (string, bool) {
	value, ok := c.params[name]
	if !ok || value == nil {
		return "", false
	}
	if text, ok := value.(string); ok {
		return text, true
	}
	return c.text(name, ""), true
}

// intParam 判断参数是否存在并取整数值 (官方 isset($body[...]))。
func (c *call) intParam(name string) (int64, bool) {
	value, ok := c.params[name]
	if !ok || value == nil {
		return 0, false
	}
	parsed, ok := toInt64(value)
	if !ok {
		return 0, true
	}
	return parsed, true
}

func toInt64(value any) (int64, bool) {
	switch typed := value.(type) {
	case float64:
		return int64(typed), true
	case float32:
		return int64(typed), true
	case int:
		return int64(typed), true
	case int64:
		return typed, true
	case json.Number:
		parsed, err := typed.Int64()
		if err != nil {
			asFloat, floatErr := typed.Float64()
			if floatErr != nil {
				return 0, false
			}
			return int64(asFloat), true
		}
		return parsed, true
	case string:
		text := strings.TrimSpace(typed)
		if text == "" {
			return 0, false
		}
		if parsed, err := strconv.ParseInt(text, 10, 64); err == nil {
			return parsed, true
		}
		if parsed, err := strconv.ParseFloat(text, 64); err == nil {
			return int64(parsed), true
		}
	}
	return 0, false
}

// invoke 统一处理入参解析、业务错误与加密应答。
func (m *Module) invoke(w http.ResponseWriter, r *http.Request, fn func(*call) (any, error)) {
	c, err := m.newCall(r)
	if err != nil {
		code, message := reason(err)
		m.resp.Error(w, r, code, message)
		return
	}
	data, err := fn(c)
	if err != nil {
		code, message := reason(err)
		if code == 1 && message == "活动数据异常" {
			m.log.Error("lucky request failed", "path", r.URL.Path, "err", err)
		}
		m.resp.Error(w, r, code, message)
		return
	}
	m.resp.Business(w, r, map[string]any{
		"errcode": 0,
		"data":    data,
		"rand_t":  officialapi.RandT(),
	})
}
