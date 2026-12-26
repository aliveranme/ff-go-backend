package dailymisc

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"aliveranme.io/ff-go-backend/internal/modules/economy"
	"aliveranme.io/ff-go-backend/internal/modules/roledata"
	"aliveranme.io/ff-go-backend/internal/modules/wallet"
	"aliveranme.io/ff-go-backend/internal/officialapi"
	"aliveranme.io/ff-go-backend/internal/platform/dataver"
	"aliveranme.io/ff-go-backend/internal/platform/protocol"
)

// Module 承接 fz_api/misc_daily.py 的散件域: 每日点/每日奖励、分级引导、
// 科举与登录奖励、门派红包、端午龙舟、香囊/夺宝兑换、晋升材料与埋点记录。
type Module struct {
	roles      *roledata.Service
	economy    *economy.Service
	ledger     *wallet.Ledger
	counter    *dataver.Counter
	resp       officialapi.Responder
	proto      *protocol.Store
	log        *slog.Logger
	now        func() time.Time
	production bool
	// propValidator 校验 add_prop 的 propId 是否为官方 selfCreatedSkill
	// propMap 里的创作/改良道具（组合根注入 inheritskin.Service.HasProp）。
	propValidator func(string) bool
}

// New 构造散件域模块; proto 为空时不挂路由 (不伪造成功)。
func New(
	roles *roledata.Service,
	economySvc *economy.Service,
	ledger *wallet.Ledger,
	counter *dataver.Counter,
	proto *protocol.Store,
	log *slog.Logger,
	opts ...Option,
) *Module {
	if log == nil {
		log = slog.Default()
	}
	if counter == nil {
		counter = dataver.New(1)
	}
	m := &Module{
		roles:   roles,
		economy: economySvc,
		ledger:  ledger,
		counter: counter,
		resp:    officialapi.NewResponder(proto, log),
		proto:   proto,
		log:     log,
		now:     func() time.Time { return time.Now().In(cstZone) },
	}
	for _, opt := range opts {
		opt(m)
	}
	return m
}

// cstZone 统一使用官方 UTC+8 时区做日切。
var cstZone = time.FixedZone("CST", 8*3600)

// Option 调整模块运行参数。
type Option func(*Module)

// WithProduction 设置生产环境; 测试路由只对 uuid 含 fzjhtest 的账号开放。
func WithProduction(production bool) Option {
	return func(m *Module) { m.production = production }
}

// WithPropValidator 注入自创武学道具表校验（唯一真账本仍是 _misc.prop，
// 与 inheritskin 的 get_propList/use_create_prop/use_improve_prop 共用）。
func WithPropValidator(validator func(string) bool) Option {
	return func(m *Module) { m.propValidator = validator }
}

// Name 实现 module.Module。
func (m *Module) Name() string { return "dailymisc" }

// Migrations 实现 module.Module; 本模块只用角色档与钱包, 没有独立表。
func (m *Module) Migrations() fs.FS { return nil }

type endpoint struct {
	pattern string
	handler http.HandlerFunc
}

// endpoints 逐条对应 docs/compat/official-routes.json 的方法与路径。
// 末尾 4 条 (supplement) 是 Python 私服遗留、官方路由表里没有的入口,
// 路径按客户端 HttpManager 的既有调用注册, 不计入 OfficialPatterns。
func (m *Module) endpoints() []endpoint {
	return []endpoint{
		// 每日点 / 每日奖励 / 分级引导
		{"GET /api/v5/get_guide_task_point", m.handleGuidePoint},
		{"POST /api/v5/add_guide_task_point", m.handleGuideAdd},
		{"GET /api/v5/get_daily_point", m.handleDailyPoint},
		{"GET /api/v5/get_daily_board", m.handleDailyBoard},
		{"POST /api/v5/get_daily_reward", m.handleDailyClaim},
		{"GET /api/v5/get_daily_reward_list", m.handleDailyRewardList},
		{"GET /api/v5/roll_daily_reward", m.handleDailyRollback},
		{"GET /api/v5/get_daily_Notice", m.handleDailyNotice},
		{"GET /api/v5/create_daily_order", m.handleCreateDailyOrder},
		{"POST /api/v5/get_growth_info", m.handleGrowthInfo},
		{"POST /api/v5/test_newdaily_award", m.handleTestNewDailyAward},

		// 科举 / 登录 / 通用奖励 / 门派红包
		{"POST /api/v5/get_exam_reward", m.handleExamReward},
		{"GET /api/v5/get_login_yuanbao", m.handleLoginYuanbao},
		{"GET /api/v5/get_reward/{event_type}", m.handleGetReward},
		{"POST /api/v5/get_menpai_hongbao", m.handleMenpaiHongbao},

		// 端午 / 龙舟
		{"GET /api/v5/can_get_duanwu_reward", m.handleDuanwuReward},
		{"POST /api/v5/update_boat_point", m.handleBoatPoint},

		// 香囊 / 夺宝兑换
		{"GET /api/v5/get_sachet_attic_list/{activity_id}", m.handleSachetList},
		{"POST /api/v5/exchange_award_to_sachet", m.handleSachetExchange},
		{"GET /api/v5/get_lottery_treasure_exchange_shop", m.handleLegacyTreasureShop},
		{"POST /api/v5/lottery_treasure_exchange_goods", m.handleLegacyTreasureExchange},

		// 晋升材料
		{"POST /api/v5/get_zhao_upgrade_matters", m.handleZhaoMatters},
		{"POST /api/v5/get_martial_upgrade_currency", m.handleMartialCurrency},

		// 仆人 / 称号 / 家园 / 道具 / 调试
		{"POST /api/v5/make_servant_change", m.handleServantChange},
		{"GET /api/v5/set_sole_title", m.handleSoleTitle},
		{"POST /api/v5/add_homebw", m.handleAddHomeBW},
		{"POST /api/v5/add_money_ceiling", m.handleAddMoneyCeiling},
		{"POST /api/v5/add_prop", m.handleAddProp},
		{"POST /api/v5/set_auction_time", m.handleSetAuctionTime},
		{"POST /api/v5/find_roommate", m.handleFindRoommate},
		{"GET /api/v5/is_visitor_shop_open", m.handleVisitorShop},
		{"GET /api/v5/respect_teacher", m.handleRespectTeacher},
		{"POST /api/v5/roll_back_exchange", m.handleRollBackExchange},
		{"POST /api/v5/check_failed_normal_sign", m.handleCheckFailedSign},
		{"GET /api/v5/get_sign_list", m.handleSignList},
		{"POST /api/v5/get_sign_prize", m.handleSignPrize},
		{"POST /api/v5/get_sign_history_prize", m.handleSignHistoryPrize},
		{"POST /api/v5/challengemap_leave", m.handleChallengeLeave},
		{"POST /api/v5/transfer_homegate_group", m.handleTransferHomegate},
		{"GET /api/v5/all_qixi_delete", m.handleAllQixiDelete},
		{"GET /api/v5/reset_anniversary_reward_list", m.handleResetAnniversary},
		{"POST /api/v5/reset_xianshilibao_points", m.handleResetXianshi},
		{"GET /api/v5/all_menpai_top", m.handleAllMenpaiTop},

		// 记录 / 埋点
		{"POST /api/v5/update_unlock_record", m.handleUnlockRecord},
		{"GET /api/v5/submit_event_record", m.handleEventRecord},
		{"POST /api/v5/add_incident_log", m.handleIncidentLog},
		{"POST /api/v5/count_multi_record", m.handleMultiRecord},
	}
}

// supplementPatterns 是官方路由表里没有的私服遗留入口。
var supplementPatterns = map[string]struct{}{
	"GET /api/v5/can_get_duanwu_reward":              {},
	"GET /api/v5/get_lottery_treasure_exchange_shop": {},
	"POST /api/v5/lottery_treasure_exchange_goods":   {},
	"POST /api/v5/roll_back_exchange":                {},
}

// Register 注册全部路由; 协议未配置时不暴露接口。
func (m *Module) Register(mux *http.ServeMux) {
	if m.proto == nil || m.roles == nil {
		return
	}
	for _, ep := range m.endpoints() {
		mux.HandleFunc(ep.pattern, ep.handler)
	}
}

// OfficialPatterns 告知 fallback 这些官方端点已由本模块实现。
// 私服遗留入口不在官方路由表里, 因此不返回。
func (m *Module) OfficialPatterns() []string {
	out := make([]string, 0, len(m.endpoints())-len(supplementPatterns))
	for _, ep := range m.endpoints() {
		if _, legacy := supplementPatterns[ep.pattern]; legacy {
			continue
		}
		out = append(out, ep.pattern)
	}
	return out
}

// call 是一次官方请求的入参视图 (正文 + query + path)。
type call struct {
	ctx     context.Context
	account string
	userID  int64
	params  map[string]any
	raw     any
	request *http.Request
}

func (m *Module) newCall(r *http.Request) (*call, error) {
	userID := officialapi.UserID(r)
	if userID <= 0 {
		return nil, newFail(1, "缺少角色标识")
	}
	c := &call{
		ctx:     r.Context(),
		account: officialapi.AccountID(r),
		userID:  userID,
		params:  map[string]any{},
		request: r,
	}
	if body, err := m.resp.Decode(r); err == nil && len(body) > 0 {
		var decoded any
		if json.Unmarshal(body, &decoded) == nil {
			c.raw = decoded
			if object, ok := decoded.(map[string]any); ok {
				for key, value := range object {
					c.params[key] = value
				}
			}
		}
	}
	for key, values := range r.URL.Query() {
		if len(values) > 0 {
			if _, exists := c.params[key]; !exists {
				c.params[key] = values[0]
			}
		}
	}
	return c, nil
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

// businessError 是官方 errcode + errmsg 的领域错误。
type businessError struct {
	code    int
	message string
}

func (e *businessError) Error() string { return e.message }

func newFail(code int, message string) error {
	return &businessError{code: code, message: message}
}

func fail(message string) error { return &businessError{code: 1, message: message} }

func reason(err error) (int, string) {
	var business *businessError
	if errors.As(err, &business) {
		return business.code, business.message
	}
	return 1, "活动数据异常"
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
			m.log.Error("dailymisc request failed", "path", r.URL.Path, "err", err)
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

// today 返回本地日期 yyyymmdd (每日账按本地 0 点滚动)。
func (m *Module) today() string { return m.now().Format("20060102") }
func (m *Module) day() string   { return m.now().Format("2006-01-02") }
func (m *Module) unix() int64   { return m.now().Unix() }

func (m *Module) nextDataVer() int64 { return m.counter.Next() }
